import hashlib
import http.cookiejar
import json
import secrets
import signal
import statistics
import subprocess
import sys
import tempfile
import time
import urllib.error
import urllib.request
from collections import Counter
from datetime import datetime, timezone
from pathlib import Path


BASE = 'http://127.0.0.1:7245'
PROGRAM = '/suite/cinesail'
FFMPEG = '/usr/lib/jellyfin-ffmpeg/ffmpeg'
REPORT = Path('/report')
CLIP_SECONDS = 12
FPS = 24
MODES = ('direct', 'remux', 'video')
CAPS = {'containers': ['mp4', 'mse'], 'audio': ['aac'], 'video': [{'codec': 'h264', 'maxBitDepth': 8}]}


def stamp():
    return datetime.now(timezone.utc).isoformat(timespec='seconds')


def require(condition, message):
    if not condition:
        raise RuntimeError(message)


def digest(path):
    with path.open('rb') as stream:
        return hashlib.file_digest(stream, 'sha256').hexdigest()


def media_snapshot(folder):
    return {str(path.relative_to(folder)): digest(path) for path in folder.rglob('*') if path.is_file()}


def generate(media):
    def encode(*args):
        subprocess.run([FFMPEG, '-nostdin', '-hide_banner', '-v', 'error', *args], check=True, timeout=90)
    media.mkdir()
    direct = media / 'Direct.mp4'
    encode('-f', 'lavfi', '-i', f'testsrc2=size=640x360:rate={FPS}', '-f', 'lavfi', '-i', 'sine=frequency=440',
           '-t', str(CLIP_SECONDS), '-c:v', 'libx264', '-preset', 'veryfast', '-threads', '2', '-g', str(FPS * 2),
           '-c:a', 'aac', '-pix_fmt', 'yuv420p', '-movflags', '+faststart', direct)
    encode('-i', direct, '-c', 'copy', media / 'Remux.mkv')
    encode('-i', direct, '-c:v', 'mpeg4', '-q:v', '5', '-threads', '2', '-c:a', 'mp3', media / 'Video.avi')


class Site:
    def __init__(self):
        self.cookies = http.cookiejar.CookieJar()
        self.client = urllib.request.build_opener(urllib.request.ProxyHandler({}), urllib.request.HTTPCookieProcessor(self.cookies))

    def api(self, path, body=None, method=None):
        request = urllib.request.Request(BASE + path, data=None if body is None else json.dumps(body).encode(),
                                         method=method, headers={'Content-Type': 'application/json', 'X-Requested-With': 'CineSail'})
        with self.client.open(request, timeout=20) as response:
            if response.status != 204:
                return json.load(response)

    def initialize(self, media, server):
        deadline = time.monotonic() + 45
        while time.monotonic() < deadline:
            require(server.poll() is None, '服务提前退出，请看 server.log')
            try:
                if self.api('/api/health')['status'] == 'ok':
                    break
            except urllib.error.URLError:
                time.sleep(.2)
        else:
            raise TimeoutError('服务没有就绪')
        self.api('/api/setup', {'language': 'en', 'theme': 'dark', 'guest': False,
                                'admin': {'username': 'soak', 'password': secrets.token_urlsafe(24)},
                                'library': {'name': 'Soak', 'kind': 'movie', 'folders': [str(media)]}})
        self.api('/api/console/settings', {'transcode.hwaccel': 'none'}, 'PATCH')
        library = self.api('/api/console/libraries')['items'][0]
        self.scan_path = f"/api/console/libraries/{library['id']}/scan"
        self.wait_scan(0)
        items = self.api(f"/api/libraries/{library['id']}/items")['items']
        found = {item['title'].lower(): item['id'] for item in items}
        require(set(found) == set(MODES), '未找到三类合成媒体')
        return found

    def wait_scan(self, previous):
        deadline = time.monotonic() + 30
        while time.monotonic() < deadline:
            state = self.api(self.scan_path)
            if state['state'] == 'idle' and state.get('lastScanAt', 0) > previous:
                require(not state['lastScan']['warnings'], '扫描返回警告')
                return state['lastScanAt']
            time.sleep(.2)
        raise TimeoutError('未等到本轮扫描完成')

    def play_and_scan(self, mode, item, full):
        info = self.api('/api/playback/start', {'itemId': item, 'caps': CAPS, 'startMs': 0})
        session = '/api/playback/' + info['sessionId']
        try:
            require(info['mode'] == mode, f"期望 {mode}，实际为 {info['mode']}")
            path = info['stream']['url']
            require(path.startswith('/api/stream/'), '样片被交给了站外地址')
            cookie = '; '.join(entry.name + '=' + entry.value for entry in self.cookies)
            command = [FFMPEG, '-nostdin', '-hide_banner', '-loglevel', 'error', '-xerror', '-re',
                       '-headers', 'Cookie: ' + cookie + '\r\n', '-i', BASE + path, '-map', '0:v:0', '-map', '0:a:0',
                       '-threads', '1', '-progress', 'pipe:1', '-nostats', '-f', 'null', '-']
            decoder = subprocess.Popen(command, stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True)
            try:
                previous = self.api(self.scan_path).get('lastScanAt', 0)
                require(previous <= time.time() + 1, '系统时钟早于上次扫描')
                time.sleep(max(0, previous + 1 - time.time()))
                self.api(self.scan_path, {'full': full})
                completed = self.wait_scan(previous)
                self.api(session + '/progress', {'positionMs': 1000, 'paused': False})
                try:
                    output, errors = decoder.communicate(timeout=45)
                except subprocess.TimeoutExpired:
                    raise TimeoutError('样片未在 45 秒内完成解码') from None
                safe_errors = errors.replace(info['sessionId'], '<session>').replace(cookie, '<cookie>')
                require(decoder.returncode == 0, f'解码失败：{safe_errors[-500:]}')
            finally:
                if decoder.poll() is None:
                    decoder.kill()
                    decoder.wait(timeout=5)
            final = dict(line.split('=', 1) for line in output.splitlines() if '=' in line)
            frames = int(final.get('frame', 0))
            require(final.get('progress') == 'end' and frames >= CLIP_SECONDS * FPS - 1, '未读完整段视频画面')
            require(int(final.get('out_time_us', 0)) >= (CLIP_SECONDS - .2) * 1_000_000, '播放时长不足')
            return frames, completed
        finally:
            self.api(session + '/stop', {'positionMs': CLIP_SECONDS * 1000})


def residuals(site, cache):
    processes = []
    for entry in Path('/proc').glob('[0-9]*/comm'):
        try:
            name = entry.read_text().strip()
        except (FileNotFoundError, ProcessLookupError):
            continue
        if name in ('ffmpeg', 'ffprobe'):
            processes.append({'pid': entry.parent.name, 'name': name})
    return {'processes': processes, 'transcodeEntries': sorted(path.name for path in (cache / 'transcode').iterdir()),
            'sessions': len(site.api('/api/console/overview/live')['sessions'])}


def memory_trend(samples):
    hourly = []
    for hour in range(24):
        values = [rss for seconds, rss in samples if hour * 3600 <= seconds < (hour + 1) * 3600]
        require(len(values) >= 100, f'第 {hour + 1} 小时采样不足')
        hourly.append(round(statistics.median(values), 2))
    steady = hourly[2:]
    slopes = [(later - earlier) / (end - start) for start, earlier in enumerate(steady)
              for end, later in enumerate(steady) if end > start]
    growth = statistics.median(steady[-3:]) - statistics.median(steady[:3])
    slope = statistics.median(slopes)
    return {'hourlyMedianMiB': hourly, 'lateMinusEarlyMiB': round(growth, 2), 'slopeMiBPerHour': round(slope, 3),
            'withinGuardrails': growth <= 8 and slope <= .25}


def exercise(mode, work, server, result):
    media, cache = work / 'media', work / 'cache'
    generate(media)
    before = media_snapshot(media)
    site = Site()
    items = site.initialize(media, server)
    samples, plays = [], Counter()
    started = time.monotonic()
    last_wall = time.time()
    duration = 86400 if mode == '--24h' else 55
    with (REPORT / 'samples.csv').open('w', buffering=1) as output:
        output.write('utc,elapsedSec,rssMiB,mode,frames,fullScan,lastScanAt\n')
        while time.monotonic() - started < duration:
            index = sum(plays.values())
            playback = MODES[index % len(MODES)]
            full = index % 2 == 0
            frames, scan = site.play_and_scan(playback, items[playback], full)
            now = time.time()
            require(0 < now - last_wall < 65, '负载中断超过 65 秒或系统时钟跳变，请重新约时长测')
            last_wall = now
            seconds = time.monotonic() - started
            status = Path(f'/proc/{server.pid}/status').read_text()
            rss = int(next(line.split()[1] for line in status.splitlines() if line.startswith('VmRSS:'))) / 1024
            samples.append((seconds, rss))
            plays[playback] += 1
            output.write(f'{stamp()},{seconds:.2f},{rss:.2f},{playback},{frames},{int(full)},{scan}\n')
            if index % 75 == 0:
                print(f'{stamp()}  已完成 {index + 1} 次播放与重扫；当前常驻内存 {rss:.2f} MiB。', flush=True)
    require(set(plays) == set(MODES), '缺少播放方式')
    elapsed = time.monotonic() - started
    result.update(elapsedSeconds=round(elapsed, 2), sourceSeconds=sum(plays.values()) * CLIP_SECONDS,
                  plays=dict(plays), scans=sum(plays.values()),
                  rssRangeMiB=[round(min(rss for _, rss in samples), 2), round(max(rss for _, rss in samples), 2)])
    deadline = time.monotonic() + 20
    while True:
        observed = residuals(site, cache)
        result['beforeShutdown'] = observed
        if not any(observed.values()):
            break
        require(time.monotonic() < deadline, f'服务仍运行时有残留：{observed}')
        time.sleep(.5)
    require(media_snapshot(media) == before, '媒体目录发生变化')
    result['mediaHashesUnchanged'] = True
    if mode == '--24h':
        result['memoryTrend'] = memory_trend(samples)
        require(result['memoryTrend']['withinGuardrails'], '内存趋势超出复核线，请检查 samples.csv')


def run(mode):
    require(mode in ('--24h', '--smoke'), '必须明确选择 --smoke 或 --24h')
    result = {'status': 'incomplete', 'test': mode[2:], 'startedUTC': stamp(), 'binarySHA256': digest(Path(PROGRAM)),
              'version': subprocess.check_output([PROGRAM, 'version'], text=True).strip()}
    def save():
        (REPORT / 'result.json').write_text(json.dumps(result, ensure_ascii=False, indent=2) + '\n')
    save()
    try:
        with tempfile.TemporaryDirectory() as scratch, (REPORT / 'server.log').open('w') as log:
            work = Path(scratch)
            server = subprocess.Popen([PROGRAM, '--host', '127.0.0.1', '--data', work / 'data', '--cache', work / 'cache',
                                       '--ffmpeg', FFMPEG, '--log-level', 'warn'], stdout=log, stderr=subprocess.STDOUT)
            try:
                exercise(mode, work, server, result)
            finally:
                server.terminate()
                try:
                    server.wait(timeout=15)
                except subprocess.TimeoutExpired:
                    server.kill()
                    server.wait()
                    raise RuntimeError('服务无法正常退出')
            require(server.returncode == 0, '服务未正常退出')
        result['status'] = 'passed-24h' if mode == '--24h' else 'passed-smoke-only'
    except (Exception, KeyboardInterrupt) as error:
        result.update(status='failed-or-interrupted', error=str(error) or 'interrupted')
        raise
    finally:
        result['endedUTC'] = stamp()
        save()
        print(json.dumps(result, ensure_ascii=False, indent=2), flush=True)


if __name__ == '__main__':
    signal.signal(signal.SIGTERM, signal.default_int_handler)
    run(sys.argv[1])
