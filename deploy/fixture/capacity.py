#!/usr/bin/env python3
"""How many people can watch at once: capacity runs with real-weight media.

Each viewer plays the way the web app does. It asks for a play with a
desktop browser's profile (H.264 and AAC, no HEVC, a 1080p screen) or, for
direct plays, a TV's, keeps a 30-second buffer as hls.js does, starts once
its first segment has arrived (a direct play once 2 s have), plays at real
time, counts every stall and reports its position every 10 s. Steps start
viewers a few seconds apart, hold, stop them and record start times, stalls,
segment waits, refusals, conversion slots in use and how long browse
requests took meanwhile.

owned   Builds the server from this checkout, renders 1080p H.264, 1080p
        HEVC and 4K HDR HEVC media with ffmpeg, starts the server on loopback
        with a data folder of its own and removes all of it afterwards.
server  Drives a server someone already runs. It signs in by pairing code:
        one code for the test account's plays and, with --monitor, an
        admin's code that is only used to read Activity. The run stops as
        soon as any play that is not the test's own stalls. Use it only on a
        server you run, when the people watching on it agree.

The report holds no tokens and no file paths, and plays other than the
test's appear only by number.
"""
import argparse
import json
import os
import platform
import random
import secrets
import shutil
import signal
import socket
import statistics
import subprocess
import sys
import tempfile
import threading
import time
import urllib.error
import urllib.parse
import urllib.request
from pathlib import Path

SCHEMA = 'wmm-capacity-v1'
REPO = Path(__file__).resolve().parents[2]
BUFFER_TARGET = 30.0  # seconds ahead, as the web player keeps
HEARTBEAT = 10.0
BROWSER = {'name': 'web', 'containers': ['mp4', 'mov', 'webm'],
           'videoCodecs': ['h264', 'vp9', 'av1'], 'audioCodecs': ['aac', 'mp3', 'opus', 'flac'],
           'maxAudioChannels': 2, 'maxWidth': 1920, 'maxHeight': 1080, 'hdr': False,
           'subtitleFormats': ['vtt']}
TV = {'name': 'tv', 'containers': ['mp4', 'mov', 'mkv', 'matroska', 'mpegts', 'webm'],
      'videoCodecs': ['h264', 'hevc', 'vp9', 'av1', 'mpeg2video'],
      'audioCodecs': ['aac', 'ac3', 'eac3', 'mp3', 'flac', 'opus'], 'maxAudioChannels': 8,
      'maxWidth': 3840, 'maxHeight': 2160, 'hdr': True, 'hdrTypes': ['hdr10', 'hlg', 'dolbyvision'],
      'subtitleFormats': ['vtt', 'srt']}
# What each kind of viewer plays, the profile it asks with and what the
# server is expected to do with it.
KINDS = {
    'direct': (TV, 'direct'),
    'audio': (BROWSER, 'audio'),
    'hevc': (BROWSER, 'transcode'),
    'uhd': (BROWSER, 'transcode'),
}


class HTTPFailure(Exception):
    def __init__(self, status, body=''):
        super().__init__(f'HTTP {status}: {body[:200]}')
        self.status, self.body = status, body


class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        raise HTTPFailure(code, f'refused a redirect to {newurl}')


OPENER = urllib.request.build_opener(urllib.request.ProxyHandler({}), NoRedirect())


def origin(url):
    p = urllib.parse.urlsplit(url)
    return f'{p.scheme}://{p.netloc}'.lower()


def check_server_url(url, confirm_host):
    """A named server's URL, refused unless its host is repeated exactly."""
    p = urllib.parse.urlsplit(url)
    if p.scheme not in ('http', 'https') or not p.hostname:
        raise SystemExit('--url must be an http or https address')
    if p.username or p.password or p.query or p.fragment or p.path not in ('', '/'):
        raise SystemExit('--url takes only the scheme, host and port')
    if (confirm_host or '').lower() != p.hostname.lower():
        raise SystemExit(f'--confirm-host must repeat the host, {p.hostname}, to run against that server')
    return f'{p.scheme}://{p.netloc}'


class Client:
    def __init__(self, base, token=None):
        self.base, self.token = base.rstrip('/'), token

    def url(self, path):
        url = urllib.parse.urljoin(self.base + '/', path)
        if origin(url) != origin(self.base):
            raise HTTPFailure(0, 'refused a URL outside the server')
        return url

    def open(self, method, path, body=None, headers=None, timeout=120):
        data = json.dumps(body).encode() if body is not None else None
        h = {'Accept': 'application/json'}
        if data is not None:
            h['Content-Type'] = 'application/json'
        if self.token:
            h['Authorization'] = 'Bearer ' + self.token
        h.update(headers or {})
        req = urllib.request.Request(self.url(path), data=data, method=method, headers=h)
        try:
            return OPENER.open(req, timeout=timeout)
        except urllib.error.HTTPError as e:
            raise HTTPFailure(e.code, e.read().decode(errors='replace')) from None

    def call(self, method, path, body=None, timeout=120):
        with self.open(method, path, body, timeout=timeout) as r:
            raw = r.read()
        return json.loads(raw) if raw else {}


def items(reply):
    return reply.get('items', []) if isinstance(reply, dict) else reply


def parse_playlist(text, source):
    """(variant URL or None, init URL, [(segment URL, seconds)], ended)."""
    variant, init, pending, segments = False, None, None, []
    for line in text.splitlines():
        line = line.strip()
        if line.startswith('#EXT-X-STREAM-INF'):
            variant = True
        elif line.startswith('#EXT-X-MAP:'):
            for part in line.split(':', 1)[1].split(','):
                if part.startswith('URI='):
                    init = urllib.parse.urljoin(source, part[4:].strip('"'))
        elif line.startswith('#EXTINF:'):
            pending = float(line.split(':', 1)[1].split(',')[0])
        elif line and not line.startswith('#'):
            url = urllib.parse.urljoin(source, line)
            if variant:
                return url, None, [], False
            segments.append((url, pending or 0.0))
            pending = None
    return None, init, segments, '#EXT-X-ENDLIST' in text


def with_token(url, token):
    if not token:
        return url
    return url + ('&' if '?' in url else '?') + 'access_token=' + urllib.parse.quote(token)


def percentile(values, p):
    if not values:
        return None
    s = sorted(values)
    return s[min(len(s) - 1, int(round(p / 100 * (len(s) - 1))))]


def parse_steps(specs):
    """'label:kind=n,kind=n' into [(label, [(kind, n)])]."""
    out = []
    for spec in specs:
        label, sep, mix = spec.partition(':')
        if not sep or not label:
            raise SystemExit(f'--step {spec!r}: write it as label:kind=n,kind=n')
        parts = []
        for part in mix.split(','):
            kind, eq, n = part.partition('=')
            kind = kind.strip()
            if not eq or kind not in KINDS or not n.strip().isdigit() or int(n) < 1:
                raise SystemExit(f'--step {spec!r}: kinds are {", ".join(KINDS)}, each with a count of at least 1')
            parts.append((kind, int(n)))
        out.append((label, parts))
    return out


def classify(files, min_minutes=20):
    """Sort a library's files into the kinds of viewer that would play them.

    Files shorter than min_minutes are left out, so a step never plays to the end."""
    kinds = {k: [] for k in KINDS}
    for f in files:
        v, a, h = f.get('videoCodec'), f.get('audioCodec'), f.get('height') or 0
        if f.get('status', 'present') != 'present' or f.get('probeError') or (f.get('durationMs') or 0) < min_minutes * 60_000:
            continue
        hdr = f.get('hdr')
        if v == 'hevc' and h >= 1600 and (hdr in ('hdr10', 'hlg') or (hdr == 'dolbyvision' and f.get('dvProfile') in (7, 8))):
            kinds['uhd'].append(f['id'])
        elif v == 'hevc' and 700 <= h <= 1100 and not hdr:
            kinds['hevc'].append(f['id'])
        elif v == 'h264' and 700 <= h <= 1100 and a in ('ac3', 'eac3', 'dts', 'truehd'):
            kinds['audio'].append(f['id'])
        if v == 'h264' and 700 <= h <= 1100 and a in ('aac', 'ac3', 'eac3'):
            kinds['direct'].append(f['id'])
    return kinds


def library_files(client):
    files = []
    for lib in items(client.call('GET', '/api/libraries')):
        if lib.get('type') != 'movie':
            continue
        offset = 0
        while True:
            page = client.call('GET', f'/api/libraries/{lib["id"]}/files?limit=500&offset={offset}')
            batch = items(page)
            files += batch
            offset += len(batch)
            if not batch or offset >= (page.get('total', 0) if isinstance(page, dict) else 0):
                break
    return files


class Player:
    def __init__(self, client, index, kind, file_id, device):
        self.client, self.index, self.kind, self.file_id, self.device = client, index, kind, file_id, device
        self.lock, self.stop = threading.Lock(), threading.Event()
        self.buffer = self.position = 0.0
        self.started = self.waiting = False
        self.stalls, self.stall_s, self.bytes = 0, 0.0, 0
        self.decision, self.media_token, self.t0, self.thread = None, None, 0.0, None
        self.segment_ms = []
        self.r = {'viewer': index, 'kind': kind, 'fileId': file_id, 'mode': None, 'expectedMode': KINDS[kind][1],
                  'busy': False, 'decisionMs': None, 'startupMs': None, 'errors': []}

    def ms(self):
        return int((time.monotonic() - self.t0) * 1000)

    def start(self):
        self.thread = threading.Thread(target=self.run, daemon=True)
        self.thread.start()

    def run(self):
        self.t0 = time.monotonic()
        try:
            d = self.client.call('POST', f'/api/files/{self.file_id}/playback', {
                'profile': KINDS[self.kind][0], 'quality': 'original', 'playlist': 'vod',
                'client': {'deviceId': self.device, 'name': 'Capacity test', 'product': 'Capacity test', 'platform': 'test'}})
        except HTTPFailure as e:
            self.r['busy'] = e.status == 503
            self.r['errors'].append(str(e))
            return
        except Exception as e:  # noqa: BLE001 - a failed start is a result
            self.r['errors'].append(f'start {type(e).__name__}: {e}')
            return
        self.decision = d
        self.media_token = (d.get('mediaToken') or {}).get('token')
        video = d.get('video') or {}
        self.r.update(decisionMs=self.ms(), mode=d.get('mode'), reasons=d.get('reasons', []),
                      playlist=d.get('playlist'), bitrate=d.get('bitrate'),
                      video={k: video.get(k) for k in ('codec', 'width', 'height', 'toneMap', 'encoder')})
        fetcher = threading.Thread(target=self.fetch_loop, daemon=True)
        fetcher.start()
        last, next_beat = time.monotonic(), time.monotonic() + HEARTBEAT
        need = 2.0 if d.get('protocol') == 'file' else 0.5
        while not self.stop.wait(0.1):
            now = time.monotonic()
            with self.lock:
                dt, last = now - last, now
                if not self.started and self.buffer >= need:
                    self.started = True
                    self.r['startupMs'] = self.ms()
                if self.started:
                    played = min(dt, self.buffer)
                    self.position += played
                    self.buffer -= played
                    if self.buffer <= 0.001:
                        self.stalls += not self.waiting
                        self.waiting = True
                        self.stall_s += dt - played
                    else:
                        self.waiting = False
                body = {'playId': d['playId'], 'positionMs': int(self.position * 1000), 'durationMs': d.get('durationMs', 0),
                        'bufferedMs': int(self.buffer * 1000), 'state': 'playing' if self.started and not self.waiting else 'buffering',
                        'stalls': self.stalls, 'stallMs': int(self.stall_s * 1000)}
            if now >= next_beat:
                next_beat = now + HEARTBEAT
                try:
                    self.client.call('PUT', f'/api/files/{self.file_id}/progress', body, timeout=30)
                except Exception as e:  # noqa: BLE001
                    self.r['errors'].append(f'heartbeat {type(e).__name__}: {e}')
        fetcher.join(timeout=30)

    def get(self, url, headers=None, timeout=180):
        with self.client.open('GET', with_token(url, self.media_token), headers=headers, timeout=timeout) as resp:
            data = bytearray()
            while not self.stop.is_set():
                chunk = resp.read(64 << 10)
                if not chunk:
                    break
                data.extend(chunk)
        with self.lock:
            self.bytes += len(data)
        return bytes(data)

    def fetch_loop(self):
        d = self.decision
        try:
            source = self.client.url(d['url'])
            if d.get('protocol') == 'file':
                rate = max(d.get('bitrate') or 10_000_000, 1)
                offset, chunk = 0, 2 << 20
                while not self.stop.is_set():
                    if self.buffer >= BUFFER_TARGET:
                        self.stop.wait(0.1)
                        continue
                    data = self.get(source, headers={'Range': f'bytes={offset}-{offset + chunk - 1}'})
                    if not data:
                        return
                    offset += len(data)
                    with self.lock:
                        self.buffer += len(data) * 8 / rate
                return
            variant, init, segments, ended = parse_playlist(self.get(source).decode(), source)
            if variant:
                source = self.client.url(variant)
                _, init, segments, ended = parse_playlist(self.get(source).decode(), source)
            if init:
                self.get(self.client.url(init))
            i = 0
            while not self.stop.is_set():
                if i >= len(segments):
                    if ended:
                        return
                    self.stop.wait(1)
                    _, _, segments, ended = parse_playlist(self.get(source).decode(), source)
                    continue
                if self.buffer >= BUFFER_TARGET:
                    self.stop.wait(0.1)
                    continue
                url, seconds = segments[i]
                asked = time.monotonic()
                self.get(self.client.url(url))
                if self.stop.is_set():
                    return
                with self.lock:
                    self.buffer += seconds
                    self.segment_ms.append(int((time.monotonic() - asked) * 1000))
                i += 1
        except Exception as e:  # noqa: BLE001
            if not self.stop.is_set():
                self.r['errors'].append(f'media {type(e).__name__}: {e}')

    def finish(self):
        self.stop.set()
        if self.thread:
            self.thread.join(timeout=60)
        d = self.decision
        with self.lock:
            elapsed = max(time.monotonic() - self.t0, 1)
            self.r.update(stalls=self.stalls, stallMs=int(self.stall_s * 1000), positionS=round(self.position, 1),
                          mbps=round(self.bytes * 8 / elapsed / 1e6, 2),
                          segmentMs={'n': len(self.segment_ms), 'p50': percentile(self.segment_ms, 50),
                                     'p95': percentile(self.segment_ms, 95), 'max': max(self.segment_ms, default=None)})
        if d:
            try:
                self.client.call('PUT', f'/api/files/{self.file_id}/progress',
                                 {'playId': d['playId'], 'state': 'stopped', 'positionMs': int(self.position * 1000)}, timeout=30)
                if d.get('sessionId'):
                    self.client.call('DELETE', '/api/playback/' + d['sessionId'], timeout=30)
            except Exception as e:  # noqa: BLE001
                self.r['errors'].append(f'stop {e}')
        return self.r


def parse_cpu_time(t):
    seconds = 0.0
    for part in t.replace('-', ':').split(':'):
        seconds = seconds * 60 + float(part)
    return seconds


def process_tree(pid):
    """{pid: (cpu seconds, rss KiB, command)} for pid and its children (macOS and Linux)."""
    out = subprocess.run(['ps', '-A', '-o', 'pid=,ppid=,time=,rss=,comm='], capture_output=True, text=True, check=False).stdout
    rows, children = {}, {}
    for line in out.splitlines():
        parts = line.split(None, 4)
        if len(parts) == 5:
            p, pp = int(parts[0]), int(parts[1])
            rows[p] = (parse_cpu_time(parts[2]), int(parts[3]), os.path.basename(parts[4]))
            children.setdefault(pp, []).append(p)
    tree, todo = set(), [pid]
    while todo:
        p = todo.pop()
        if p in rows and p not in tree:
            tree.add(p)
            todo += children.get(p, [])
    return {p: rows[p] for p in tree}


class HouseholdWatch:
    """Activity's plays that aren't the test's: anonymous, and a stall stops the run.

    is_test says from a play's account name whether the play is the test's own."""

    def __init__(self, is_test):
        self.is_test, self.numbers, self.first, self.last = is_test, {}, {}, {}
        self.stalled = threading.Event()

    def observe(self, plays):
        for p in plays:
            if self.is_test((p.get('user') or {}).get('name')):
                continue
            n = self.numbers.setdefault(p.get('id'), len(self.numbers) + 1)
            now = {'play': n, 'mode': (p.get('stream') or {}).get('mode'), 'state': p.get('state'),
                   'stalls': p.get('stalls') or 0, 'stallMs': p.get('stallMs') or 0, 'bufferedMs': p.get('bufferedMs')}
            self.first.setdefault(n, now)
            before = self.last.get(n)
            if before and now['stalls'] > before['stalls']:
                self.stalled.set()
            self.last[n] = now

    def summary(self):
        return [{**v, 'stallsDuringStep': v['stalls'] - self.first[n]['stalls'],
                 'stallMsDuringStep': v['stallMs'] - self.first[n]['stallMs']} for n, v in self.last.items()]


class Monitor:
    def __init__(self, browser, browse_paths, pid=None, admin=None, is_test=lambda _name: True):
        self.browser, self.paths, self.pid, self.admin = browser, browse_paths, pid, admin
        self.household = HouseholdWatch(is_test)
        self.stop = threading.Event()
        self.cpu, self.activity, self.browse, self.browse_errors = [], [], [], 0

    def start(self):
        self.threads = [threading.Thread(target=self.probe, daemon=True)]
        if self.pid:
            self.threads.append(threading.Thread(target=self.sample_processes, daemon=True))
        if self.admin:
            self.threads.append(threading.Thread(target=self.watch_activity, daemon=True))
        for t in self.threads:
            t.start()

    def sample_processes(self):
        before, at = process_tree(self.pid), time.monotonic()
        while not self.stop.wait(2):
            now, rows = time.monotonic(), process_tree(self.pid)
            used = {p: (row[0] - before.get(p, (row[0],))[0]) / (now - at) * 100 for p, row in rows.items()}
            ffmpeg = [p for p, row in rows.items() if 'ffmpeg' in row[2]]
            self.cpu.append({'serverCpu': round(used.get(self.pid, 0), 1), 'ffmpegCpu': round(sum(used[p] for p in ffmpeg), 1),
                             'ffmpeg': len(ffmpeg), 'serverRssMB': round(rows.get(self.pid, (0, 0))[1] / 1024, 1)})
            before, at = rows, now

    def watch_activity(self):
        while not self.stop.wait(2):
            try:
                a = self.admin.call('GET', '/api/activity', timeout=20)
            except Exception:  # noqa: BLE001
                continue
            transcoder, summary = a.get('transcoder') or {}, a.get('summary') or {}
            self.activity.append({'slots': transcoder.get('sessions'), 'limit': transcoder.get('max'),
                                  'streams': summary.get('streams')})
            self.household.observe(a.get('plays') or [])

    def probe(self):
        while not self.stop.wait(1.5):
            for path in self.paths:
                t = time.monotonic()
                try:
                    self.browser.call('GET', path, timeout=30)
                    self.browse.append((time.monotonic() - t) * 1000)
                except Exception:  # noqa: BLE001
                    self.browse_errors += 1

    def finish(self):
        self.stop.set()
        for t in self.threads:
            t.join(timeout=10)
        cpu = self.cpu[1:] or self.cpu
        out = {'browseMs': {'n': len(self.browse), 'p50': round(percentile(self.browse, 50) or 0),
                            'p95': round(percentile(self.browse, 95) or 0),
                            'max': round(max(self.browse)) if self.browse else None, 'errors': self.browse_errors}}
        if cpu:
            out['cpuPercent'] = {'avg': round(statistics.mean(c['serverCpu'] + c['ffmpegCpu'] for c in cpu)),
                                 'max': round(max(c['serverCpu'] + c['ffmpegCpu'] for c in cpu))}
            out['ffmpegMax'] = max(c['ffmpeg'] for c in cpu)
            out['serverRssMaxMB'] = max(c['serverRssMB'] for c in cpu)
        if self.activity:
            out['slotsMax'] = max((a['slots'] or 0) for a in self.activity)
            out['slotLimit'] = self.activity[-1]['limit']
            out['streamsMax'] = max((a['streams'] or 0) for a in self.activity)
            out['otherPlays'] = self.household.summary()
        return out


def run_step(label, mix, files, make_client, browser, browse_paths, hold, stagger, pid=None, admin=None,
             is_test=lambda _name: True, offset=0, abort=None):
    used, players, n = {}, [], 0
    for kind, count in mix:
        ids = files.get(kind) or []
        if not ids:
            raise SystemExit(f'no files of kind {kind} to play')
        for _ in range(count):
            n += 1
            fid = ids[(offset + used.get(kind, 0)) % len(ids)]
            used[kind] = used.get(kind, 0) + 1
            players.append(Player(make_client(n), n, kind, fid, f'capacity-viewer-{n}'))
    monitor = Monitor(browser, browse_paths, pid, admin, is_test)
    monitor.start()
    began = time.monotonic()
    stopped_early = False
    for p in players:
        if monitor.household.stalled.is_set() or (abort and abort.is_set()):
            break
        p.start()
        time.sleep(stagger)
    while time.monotonic() - began < hold:
        if monitor.household.stalled.is_set() or (abort and abort.is_set()):
            stopped_early = True
            break
        time.sleep(0.5)
    results = [p.finish() for p in players if p.thread]
    server = monitor.finish()
    time.sleep(4)  # let stopped sessions wind down before the next step
    return summarize(label, mix, hold, stagger, results, server, stopped_early or monitor.household.stalled.is_set())


def summarize(label, mix, hold, stagger, results, server, stopped):
    kinds = {}
    for r in results:
        k = kinds.setdefault(r['kind'], {'viewers': 0, 'refused': 0, 'failed': 0, 'modes': {}, 'starts': [],
                                         'stalled': 0, 'stalls': 0, 'stallMs': 0, 'segmentP95': [], 'segmentMax': []})
        k['viewers'] += 1
        k['refused'] += r['busy']
        k['failed'] += bool(r['errors']) and not r['busy']
        if r['mode']:
            k['modes'][r['mode']] = k['modes'].get(r['mode'], 0) + 1
        if r['startupMs'] is not None:
            k['starts'].append(r['startupMs'])
        k['stalled'] += r.get('stalls', 0) > 0
        k['stalls'] += r.get('stalls', 0)
        k['stallMs'] += r.get('stallMs', 0)
        seg = r.get('segmentMs') or {}
        if seg.get('p95') is not None:
            k['segmentP95'].append(seg['p95'])
            k['segmentMax'].append(seg['max'])
    for k in kinds.values():
        starts = k.pop('starts')
        k['startMs'] = {'p50': percentile(starts, 50), 'max': max(starts, default=None),
                        'never': k['viewers'] - k['refused'] - len(starts)}
        k['segmentMs'] = {'p95': max(k.pop('segmentP95'), default=None), 'max': max(k.pop('segmentMax'), default=None)}
    return {'label': label, 'mix': dict(mix), 'holdS': hold, 'staggerS': stagger, 'stoppedForOtherPlay': stopped,
            'kinds': kinds, 'server': server, 'viewers': results}


def print_step(s):
    srv = s['server']
    line = f"\n== {s['label']}: browse p50/p95/max {srv['browseMs']['p50']}/{srv['browseMs']['p95']}/{srv['browseMs']['max']} ms"
    if 'cpuPercent' in srv:
        line += f", CPU avg/max {srv['cpuPercent']['avg']}/{srv['cpuPercent']['max']}%, ffmpeg max {srv['ffmpegMax']}"
    if 'slotsMax' in srv:
        line += f", conversion slots max {srv['slotsMax']} of {srv['slotLimit']}"
    print(line, flush=True)
    for other in srv.get('otherPlays', []):
        print(f"   other play {other['play']} ({other['mode']}, {other['state']}): {other['stallsDuringStep']} stalls this step, "
              f"{other['bufferedMs']} ms buffered", flush=True)
    for kind, k in s['kinds'].items():
        print(f"   {kind:6} {k['viewers']:2} viewers, modes {k['modes']}, refused {k['refused']}, failed {k['failed']}, "
              f"start p50/max {k['startMs']['p50']}/{k['startMs']['max']} ms, never started {k['startMs']['never']}, "
              f"stalled {k['stalled']} ({k['stallMs'] / 1000:.1f} s), segment p95/max {k['segmentMs']['p95']}/{k['segmentMs']['max']} ms",
              flush=True)
    for v in s['viewers']:
        if v['errors'] and not v['busy']:
            print(f"   ! viewer {v['viewer']} ({v['kind']}): {v['errors'][:2]}", flush=True)
        elif v['mode'] and v['mode'] != v['expectedMode']:
            print(f"   ? viewer {v['viewer']} ({v['kind']}) got {v['mode']}, expected {v['expectedMode']}", flush=True)
    if s['stoppedForOtherPlay']:
        print('   stopped: a play that is not the test\'s stalled', flush=True)


# --- owned mode -------------------------------------------------------------

def encoders(ffmpeg):
    out = subprocess.run([ffmpeg, '-hide_banner', '-encoders'], capture_output=True, text=True, check=True).stdout
    return {line.split()[1] for line in out.splitlines() if len(line.split()) > 1}


def render_media(ffmpeg, ffprobe, folder, seconds):
    """1080p H.264 + AAC (MP4), the same with E-AC-3 5.1 (MKV), 1080p HEVC
    (MKV) and 4K HDR10 HEVC + E-AC-3 (MP4, whose colour tags ffprobe reads),
    rendered as 60-second pieces and joined by stream copy."""
    have = encoders(ffmpeg)
    h264 = ['-c:v', 'h264_videotoolbox', '-profile:v', 'high'] if 'h264_videotoolbox' in have else ['-c:v', 'libx264', '-preset', 'veryfast']
    hevc = ['-c:v', 'hevc_videotoolbox', '-tag:v', 'hvc1'] if 'hevc_videotoolbox' in have else ['-c:v', 'libx265', '-preset', 'ultrafast', '-tag:v', 'hvc1']
    main10 = ['-profile:v', 'main10']
    hd = 'testsrc2=size=1920x1080:rate=24000/1001,noise=alls=10:allf=t+u'
    uhd = 'testsrc2=size=3840x2160:rate=24000/1001,noise=alls=10:allf=t+u'
    stereo = 'sine=frequency=440:sample_rate=48000,aformat=channel_layouts=stereo'
    surround = 'sine=frequency=440:sample_rate=48000,aformat=channel_layouts=5.1'
    piece = min(60, seconds)

    def run(*args):
        subprocess.run([ffmpeg, '-nostdin', '-hide_banner', '-v', 'error', '-y', *args], check=True)

    run('-f', 'lavfi', '-i', hd, '-f', 'lavfi', '-i', stereo, '-t', str(piece), *h264, '-b:v', '10M', '-maxrate', '14M',
        '-g', '48', '-c:a', 'aac', '-b:a', '192k', '-movflags', '+faststart', str(folder / 'direct.piece.mp4'))
    run('-i', str(folder / 'direct.piece.mp4'), '-f', 'lavfi', '-i', surround, '-t', str(piece), '-map', '0:v', '-map', '1:a',
        '-c:v', 'copy', '-c:a', 'eac3', '-b:a', '640k', str(folder / 'audio.piece.mkv'))
    run('-f', 'lavfi', '-i', hd, '-f', 'lavfi', '-i', stereo, '-t', str(piece), *hevc, '-b:v', '8M', '-g', '48',
        '-c:a', 'aac', '-b:a', '192k', str(folder / 'hevc.piece.mkv'))
    run('-f', 'lavfi', '-i', uhd, '-f', 'lavfi', '-i', surround, '-t', str(piece), '-vf', 'format=p010le', *hevc, *main10,
        '-b:v', '40M', '-g', '48', '-c:a', 'eac3', '-b:a', '640k', str(folder / 'uhd.piece.mkv'))
    repeats = max(1, -(-seconds // piece))
    out = {}
    for kind, ext, extra in (('direct', 'mp4', ['-movflags', '+faststart']), ('audio', 'mkv', []), ('hevc', 'mkv', []),
                             ('uhd', 'mp4', ['-bsf:v', 'hevc_metadata=colour_primaries=9:transfer_characteristics=16:matrix_coefficients=9',
                                             '-movflags', '+faststart'])):
        listing = folder / f'{kind}.txt'
        listing.write_text(''.join(f"file '{kind}.piece.{'mp4' if kind == 'direct' else 'mkv'}'\n" for _ in range(repeats)))
        target = folder / f'{kind}.{ext}'
        run('-f', 'concat', '-safe', '0', '-i', str(listing), '-map', '0', '-c', 'copy', *extra, str(target))
        out[kind] = target
    transfer = subprocess.run([ffprobe, '-v', 'error', '-select_streams', 'v', '-show_entries', 'stream=color_transfer',
                               '-of', 'csv=p=0', str(out['uhd'])], capture_output=True, text=True, check=True).stdout.strip()
    if transfer != 'smpte2084':
        raise SystemExit(f'the 4K file is not tagged HDR10 (color_transfer {transfer!r})')
    for p in folder.glob('*.piece.*'):
        p.unlink()
    return out


def lay_out_library(media, library, counts):
    """Hard links in movie folders, so each viewer has a file of its own."""
    years = {'direct': 2001, 'audio': 2002, 'hevc': 2003, 'uhd': 2004}
    for kind, n in counts.items():
        for i in range(1, n + 1):
            name = f'{kind.capitalize()} Capacity Film {i:02d} ({years[kind]})'
            folder = library / name
            folder.mkdir(parents=True)
            target = folder / f'{name}{media[kind].suffix}'
            try:
                os.link(media[kind], target)
            except OSError:
                shutil.copyfile(media[kind], target)


def free_port():
    with socket.socket() as s:
        s.bind(('127.0.0.1', 0))
        return s.getsockname()[1]


def wait_until(check, seconds, what):
    deadline = time.monotonic() + seconds
    while time.monotonic() < deadline:
        try:
            if check():
                return
        except Exception:  # noqa: BLE001
            pass
        time.sleep(0.5)
    raise SystemExit(f'gave up waiting for {what}')


def owned(args, steps):
    for tool in (args.ffmpeg, args.ffprobe, 'go'):
        if not shutil.which(tool):
            raise SystemExit(f'{tool} is not on PATH')
    counts = {k: 0 for k in KINDS}
    for _, mix in steps:
        for kind, n in mix:
            counts[kind] = max(counts[kind], n)
    counts = {k: n + 2 for k, n in counts.items() if n}
    work = Path(tempfile.mkdtemp(prefix='wmm-capacity-'))
    server = None
    try:
        print(f'building the server and rendering {args.media_seconds} s of each kind of media in {work}', flush=True)
        binary = work / 'watchmymedia'
        subprocess.run(['go', 'build', '-o', str(binary), './cmd/server'], cwd=REPO / 'server', check=True)
        media = work / 'media'
        media.mkdir()
        rendered = render_media(args.ffmpeg, args.ffprobe, media, args.media_seconds)
        lay_out_library(rendered, work / 'library', counts)
        port, data = free_port(), work / 'data'
        data.mkdir()
        (data / 'config.yaml').write_text(
            f'host: 127.0.0.1\nport: {port}\nlibraries:\n  movies: {json.dumps(str(work / "library"))}\n'
            f'network:\n  discovery: false\nupdates:\n  enabled: false\nffmpeg:\n  ffmpeg: {json.dumps(args.ffmpeg)}\n'
            f'  ffprobe: {json.dumps(args.ffprobe)}\ntranscode:\n  max_sessions: {args.max_sessions}\n')
        env = {**os.environ, 'WATCHMYMEDIA_DATA_DIR': str(data), 'WATCHMYMEDIA_CONFIG': str(data / 'config.yaml')}
        log = open(work / 'server.log', 'wb')  # noqa: SIM115 - closed with the server
        server = subprocess.Popen([str(binary)], cwd=data, env=env, stdout=log, stderr=subprocess.STDOUT)
        base = f'http://127.0.0.1:{port}'
        wait_until(lambda: Client(base).call('GET', '/api/server', timeout=2).get('setupRequired') is not None, 60, 'the server')
        password = secrets.token_urlsafe(18)
        admin = Client(base, Client(base).call('POST', '/api/setup', {
            'name': 'Capacity Admin', 'password': password,
            'client': {'deviceId': 'capacity-admin', 'name': 'Capacity admin', 'product': 'Capacity test', 'platform': 'test'}})['token'])
        viewers = max(sum(n for _, n in mix) for _, mix in steps)
        for name in ['Capacity Browser'] + [f'Capacity Viewer {i}' for i in range(1, viewers + 1)]:
            admin.call('POST', '/api/users', {'name': name, 'password': password})
        expected = sum(counts.values())
        wait_until(lambda: sum(1 for f in library_files(admin) if f.get('videoCodec')) >= expected, 300, 'the library scan')

        def sign_in(name, device):
            return Client(base, Client(base).call('POST', '/api/auth/login', {
                'name': name, 'password': password,
                'client': {'deviceId': device, 'name': device, 'product': 'Capacity test', 'platform': 'test'}})['token'])

        clients = {}

        def make_client(n):
            if n not in clients:
                clients[n] = sign_in(f'Capacity Viewer {n}', f'capacity-viewer-{n}')
            return clients[n]

        files = classify(library_files(admin), min_minutes=0)
        browser = sign_in('Capacity Browser', 'capacity-browser')
        info = {'mode': 'owned', 'maxSessions': args.max_sessions, 'mediaSeconds': args.media_seconds,
                'ffmpeg': subprocess.run([args.ffmpeg, '-version'], capture_output=True, text=True, check=False).stdout.split('\n')[0]}
        return execute(args, steps, files, make_client, browser, base, info, pid=server.pid, admin=admin,
                       is_test=lambda name: (name or '').startswith('Capacity '))
    finally:
        if server:
            server.send_signal(signal.SIGTERM)
            try:
                server.wait(timeout=30)
            except subprocess.TimeoutExpired:
                server.kill()
                server.wait()
        if args.keep:
            print(f'kept {work}', flush=True)
        else:
            shutil.rmtree(work, ignore_errors=True)


# --- server mode -------------------------------------------------------------

def pair(base, name, token_file):
    """A device token approved by a person, reused from token_file when it is there."""
    if token_file and Path(token_file).exists():
        return Path(token_file).read_text().strip()
    anon = Client(base)
    start = anon.call('POST', '/api/auth/pair', {'client': {'deviceId': 'capacity-' + name.lower().replace(' ', '-'),
                                                           'name': name, 'product': 'Capacity test', 'platform': 'test'}})
    print(f'Approve "{name}" with code {start["code"]}: open {start["linkPath"]} on any address of this server, '
          f'such as {base}{start["linkPath"]}, within 10 minutes', flush=True)
    deadline = time.monotonic() + 600
    while time.monotonic() < deadline:
        time.sleep(max(start.get('intervalMs', 2000), 500) / 1000)
        claim = anon.call('POST', '/api/auth/pair/claim', {'secret': start['secret']})
        if claim.get('status') == 'approved':
            if token_file:
                fd = os.open(token_file, os.O_WRONLY | os.O_CREAT | os.O_TRUNC, 0o600)
                with os.fdopen(fd, 'w') as f:
                    f.write(claim['token'])
            return claim['token']
    raise SystemExit(f'the code for "{name}" was not approved in time')


def named_server(args, steps):
    base = check_server_url(args.url, args.confirm_host)
    viewer = Client(base, pair(base, 'Capacity test viewers', args.viewer_token_file))
    me = viewer.call('GET', '/api/auth/me')
    admin = None
    if args.monitor:
        admin = Client(base, pair(base, 'Capacity test monitor', args.monitor_token_file))
        try:
            admin.call('GET', '/api/activity')
        except HTTPFailure as e:
            raise SystemExit(f'the monitor sign-in cannot read Activity ({e.status}); approve it as an admin') from None
    files = classify(library_files(viewer))
    rng = random.Random(7)
    for ids in files.values():
        rng.shuffle(ids)
    server = viewer.call('GET', '/api/server')
    info = {'mode': 'server', 'version': server.get('version'), 'platform': server.get('platform'),
            'testAccountIsAdmin': bool(me.get('isAdmin')), 'files': {k: len(v) for k, v in files.items()}}
    return execute(args, steps, files, lambda _n: viewer, viewer, base, info, admin=admin,
                   is_test=lambda name: name == me.get('name'))


def execute(args, steps, files, make_client, browser, base, info, pid=None, admin=None, is_test=lambda _name: True):
    libs = [lib['id'] for lib in items(browser.call('GET', '/api/libraries')) if lib.get('type') == 'movie']
    browse = ['/api/libraries'] + ([f'/api/libraries/{libs[0]}/movies?limit=60'] if libs else []) + ['/api/home']
    report = {'schema': SCHEMA, 'startedAt': time.strftime('%Y-%m-%dT%H:%M:%S%z'), 'host': platform.platform(),
              'machine': platform.machine(), 'server': info, 'holdS': args.hold, 'staggerS': args.stagger, 'steps': []}
    print(f"files by kind: {info.get('files') or {k: len(v) for k, v in files.items()}}", flush=True)
    failed = False
    for n, (label, mix) in enumerate(steps):
        step = run_step(label, mix, files, make_client, browser, browse, args.hold, args.stagger, pid, admin,
                        is_test, offset=n * 5)
        print_step(step)
        report['steps'].append(step)
        failed |= any(v['errors'] and not v['busy'] for v in step['viewers'])
        if args.output:
            Path(args.output).parent.mkdir(parents=True, exist_ok=True)
            Path(args.output).write_text(json.dumps(report, indent=1))
        if step['stoppedForOtherPlay']:
            print('stopped the run: a play that is not the test\'s stalled', flush=True)
            return 2
    return 1 if failed else 0


def main(argv=None):
    ap = argparse.ArgumentParser(description=__doc__.split('\n\n')[0])
    sub = ap.add_subparsers(dest='mode', required=True)
    for name in ('owned', 'server'):
        p = sub.add_parser(name)
        p.add_argument('--step', action='append', required=True, metavar='LABEL:KIND=N,...',
                       help=f'a step of the run; kinds: {", ".join(KINDS)}')
        p.add_argument('--hold', type=float, default=120, help='seconds each step plays (default 120)')
        p.add_argument('--stagger', type=float, default=2, help='seconds between starts (default 2)')
        p.add_argument('--output', default=str(REPO / 'build' / 'capacity' / f'{name}.json'))
        if name == 'owned':
            p.add_argument('--media-seconds', type=int, default=600, help='length of each test file (default 600)')
            p.add_argument('--max-sessions', type=int, default=0, help="the server's transcode.max_sessions (default 0: set from the encoder's measured speed)")
            p.add_argument('--ffmpeg', default='ffmpeg')
            p.add_argument('--ffprobe', default='ffprobe')
            p.add_argument('--keep', action='store_true', help='keep the media, data and server log')
        else:
            p.add_argument('--url', required=True, help='the server, such as http://192.0.2.10:27587')
            p.add_argument('--confirm-host', required=True, help='the same host again, to say you mean that server')
            p.add_argument('--monitor', action='store_true', help="also pair an admin's sign-in to read Activity")
            p.add_argument('--viewer-token-file', help='keep the viewers\' sign-in here (0600) and reuse it')
            p.add_argument('--monitor-token-file', help='the same for the monitor')
    args = ap.parse_args(argv)
    steps = parse_steps(args.step)
    return owned(args, steps) if args.mode == 'owned' else named_server(args, steps)


if __name__ == '__main__':
    sys.exit(main())
