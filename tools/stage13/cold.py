import hashlib
import json
import os
import shutil
import sqlite3
import statistics
import subprocess
import tempfile
import time
import urllib.error
import urllib.request
from pathlib import Path


def start_once(program, data, log):
    client = urllib.request.build_opener(urllib.request.ProxyHandler({}))
    start = time.monotonic()
    server = subprocess.Popen([program, '--host', '127.0.0.1', '--port', '7246', '--data', data],
                              stdout=log, stderr=subprocess.STDOUT)
    try:
        while time.monotonic() - start < 25 and server.poll() is None:
            try:
                with client.open('http://127.0.0.1:7246/api/health', timeout=.1) as response:
                    if json.load(response)['status'] == 'ok':
                        return round((time.monotonic() - start) * 1000, 1)
            except (OSError, urllib.error.URLError):
                time.sleep(.01)
        raise RuntimeError('未在 25 秒内获得健康响应，见 cold-server.log')
    finally:
        server.terminate()
        server.wait(timeout=15)


def benchmark(work):
    media = Path('/media/scale')
    if not Path('/.dockerenv').is_file() or media.exists():
        raise RuntimeError('仅在没有 /media/scale 的全新隔离容器中运行')
    bound = Path('/input/cinesail')
    native = Path(shutil.copy2(bound, work / 'cinesail'))
    native.chmod(0o755)
    reference = work / 'reference'
    reference.mkdir()
    snapshot = Path(shutil.copyfile('/input/snapshot.db', reference / 'cinesail.db'))
    with sqlite3.connect(snapshot) as database:
        folders = {row[0] for row in database.execute('SELECT path FROM library_folders')}
        records = database.execute('SELECT path,size,mtime_ns FROM media_files WHERE missing_since IS NULL').fetchall()
        counts = dict(database.execute('SELECT type,count(*) FROM items GROUP BY type'))
    if folders != {str(media / 'movies'), str(media / 'series')} or len(records) != 10000 or counts != {'movie': 6000, 'series': 100, 'season': 200, 'episode': 4000}:
        raise RuntimeError('只接受 6000 部电影与 4000 个分集的专用规模测试快照')
    subprocess.run(['/input/genlibrary', '--output', media], check=True, timeout=90)
    for name, size, timestamp in records:
        path = Path(name).resolve()
        if not path.is_relative_to(media) or size != 1024 or path.stat().st_size != size:
            raise ValueError('素材与规模快照不符')
        os.utime(path, ns=(timestamp, timestamp))

    result = {'files': len(records), 'items': counts, 'processStartToHealthMs': {'linux': [], 'bind': []}}
    with native.open('rb') as binary:
        result['binarySHA256'] = hashlib.file_digest(binary, 'sha256').hexdigest()
    with Path('/report/cold-server.log').open('w') as log:
        result['preparationStartMs'] = start_once(native, reference, log)
        with sqlite3.connect(snapshot) as database:
            result['schema'] = database.execute('SELECT max(version) FROM schema_migrations').fetchone()[0]
            if database.execute('PRAGMA quick_check').fetchone() != ('ok',):
                raise RuntimeError('规模快照完整性检查失败')
        for index in range(5):
            order = [('linux', native), ('bind', bound)]
            for label, executable in (order if index % 2 == 0 else reversed(order)):
                with tempfile.TemporaryDirectory(dir=work) as data:
                    with sqlite3.connect(snapshot) as source, sqlite3.connect(Path(data, 'cinesail.db')) as target:
                        source.backup(target)
                    elapsed = start_once(executable, data, log)
                    result['processStartToHealthMs'][label].append(elapsed)
                    print(f'{label} #{index + 1}: {elapsed} ms', flush=True)
    result['medianMs'] = {key: statistics.median(values) for key, values in result['processStartToHealthMs'].items()}
    result['linuxAllUnder2s'] = max(result['processStartToHealthMs']['linux']) <= 2000
    Path('/report/cold.json').write_text(json.dumps(result, indent=2) + '\n')
    print(json.dumps(result), flush=True)
    return result['linuxAllUnder2s']


if __name__ == '__main__':
    with tempfile.TemporaryDirectory() as scratch:
        raise SystemExit(0 if benchmark(Path(scratch)) else 1)
