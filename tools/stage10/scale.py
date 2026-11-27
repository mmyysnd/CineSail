import argparse
import http.cookiejar
import json
import os
from pathlib import Path
import sqlite3
import subprocess
import tempfile
import time
import urllib.parse
import urllib.request


def measure(args):
    client = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar()))

    def api(path, body=None, method=None):
        request = urllib.request.Request(args.url + path, data=None if body is None else json.dumps(body).encode(), method=method,
                                         headers={'Content-Type': 'application/json', 'X-Requested-With': 'CineSail'})
        with client.open(request, timeout=30) as response:
            if response.status != 204:
                return json.load(response)

    admin = {'username': 'bench', 'password': os.environ['CINESAIL_BENCH_PASSWORD']}
    if args.play:
        api('/api/setup', {'language': 'en', 'theme': 'dark', 'guest': True, 'admin': admin,
                           'library': {'name': 'Films', 'kind': 'movie', 'folders': [args.root]}})
        api('/api/console/settings', {'transcode.hwaccel': 'none'}, 'PATCH')
        policy = api('/api/console/guest')['policy']
        api('/api/console/guest', {'policy': policy | {'videoTranscode': True}}, 'PUT')
        for _ in range(120):
            films = api('/api/console/libraries')['items'][0]
            if films['scanState'] == 'idle' and films['fileCount'] == 3:
                return
            time.sleep(1)
        raise TimeoutError('playback media scan did not finish')
    if args.setup:
        api('/api/setup', {'language': 'zh-CN', 'theme': 'auto', 'guest': True, 'admin': admin,
                           'library': {'name': 'Movies', 'kind': 'movie', 'folders': [args.root + '/movies']}})
        api('/api/console/libraries', {'name': 'Series', 'kind': 'series', 'folders': [args.root + '/series']})
    else:
        api('/api/auth/login', admin)

    def wait_scans(first):
        deadline = time.monotonic() + 3600
        while time.monotonic() < deadline:
            items = api('/api/console/libraries')['items']
            if sorted(item['name'] for item in items) != ['Movies', 'Series']:
                raise RuntimeError('Only run against the disposable Movies + Series benchmark site')
            if any(item['scanState'] == 'failed' for item in items):
                raise RuntimeError('scan failed')
            if all(item.get('lastScan') and item['scanState'] == 'idle' for item in items):
                result = [{key: item[key] for key in ('id', 'name', 'itemCount', 'fileCount', 'episodeCount')} |
                          {key: item['lastScan'][key] for key in ('added', 'updated', 'removed', 'durationMs')} |
                          {'warnings': len(item['lastScan']['warnings'])} for item in items]
                print('first' if first else 'incremental', json.dumps(result), flush=True)
                if first or all(item['added'] == item['updated'] == item['removed'] == 0 for item in result):
                    return items
                raise RuntimeError('Expected an unchanged scan')
            time.sleep(2)
        raise TimeoutError('scan did not finish')

    items = wait_scans(True)
    with sqlite3.connect('file:/db/cinesail.db?mode=ro', uri=True) as database:
        initial = [json.loads(row[0]) for row in database.execute("SELECT params FROM activity WHERE type = 'scan.done' ORDER BY id")]
        print('first scans with additions:', [scan for scan in initial if scan['added']], flush=True)
    for item in items:
        api('/api/console/libraries/%s/scan' % item['id'], {'full': False})
    wait_scans(False)
    paths = ['/api/home', '/api/libraries/%s/items?limit=60' % items[0]['id'],
             '/api/search/suggest?q=' + urllib.parse.quote('航线')]
    for path in paths:
        for _ in range(11):
            api(path)
    if args.quick:
        cold()
        return
    proc = Path('/proc', str(args.pid))

    def stats():
        fields = (proc / 'stat').read_text().split(') ', 1)[1].split()
        cpu_seconds = (int(fields[11]) + int(fields[12])) / os.sysconf('SC_CLK_TCK')
        rss_kib = int(next(line.split()[1] for line in (proc / 'status').read_text().splitlines() if line.startswith('VmRSS:')))
        return time.monotonic(), cpu_seconds, rss_kib

    start, cpu_start, _ = stats()
    ffmpeg_samples = 0
    while time.monotonic() - start < 600:
        for entry in Path('/proc').glob('[0-9]*/comm'):
            try:
                ffmpeg_samples += entry.read_text().strip() in ('ffmpeg', 'ffprobe')
            except ProcessLookupError:
                pass
            except FileNotFoundError:
                pass
        time.sleep(min(5, max(0, start + 600 - time.monotonic())))
    end, cpu_end, rss = stats()
    print('idle', json.dumps({'seconds': round(end - start, 2), 'cpuPercentOfOneCore': round((cpu_end - cpu_start) * 100 / (end - start), 4),
                              'rssKiB': rss, 'ffmpegOrProbeSamples': ffmpeg_samples}), flush=True)
    cold()


def cold():
    with tempfile.TemporaryDirectory() as temp:
        subprocess.run(['/tools/cinesail', 'backup', temp + '/cinesail.db', '--data', '/db'], check=True)
        started = time.monotonic()
        process = subprocess.Popen(['/tools/cinesail', '--host', '127.0.0.1', '--port', '7246', '--data', temp], stdout=subprocess.DEVNULL)
        try:
            while time.monotonic() - started < 10 and process.poll() is None:
                try:
                    with urllib.request.urlopen('http://127.0.0.1:7246/api/health', timeout=0.1) as response:
                        if json.load(response)['status'] == 'ok':
                            print('coldStartMs', round((time.monotonic() - started) * 1000), flush=True)
                            return
                except OSError:
                    time.sleep(0.01)
            raise TimeoutError('cold start failed')
        finally:
            process.terminate()
            process.wait(timeout=11)


if __name__ == '__main__':
    parser = argparse.ArgumentParser(description='Disposable Linux scale benchmark; never use a production site.')
    parser.add_argument('--url', default='http://127.0.0.1:7245')
    parser.add_argument('--pid', type=int, default=1, help='PID of the measured CineSail process')
    parser.add_argument('--root', default='/media/scale')
    parser.add_argument('--play', action='store_true', help='initialize only the isolated playback benchmark instead')
    parser.add_argument('--quick', action='store_true', help='repeat scan, requests and cold startup only (no idle measurement)')
    parser.add_argument('--setup', action='store_true', help='initialize a new disposable site and import both folders')
    measure(parser.parse_args())
