"""Spike: sign in to the owned loopback fixture and print stream URLs for the
legible probe. Loopback only; the fixture's accounts are fictional."""
import http.cookiejar
import json
import sys
import time
import urllib.parse
import urllib.request

BASE = 'http://127.0.0.1:28391'
opener = urllib.request.build_opener(urllib.request.ProxyHandler({}),
                                     urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar()))


def call(method, path, body=None):
    req = urllib.request.Request(BASE + path, method=method, data=None if body is None else json.dumps(body).encode(),
                                 headers={'Content-Type': 'application/json'})
    try:
        with opener.open(req, timeout=40) as r:
            data = r.read()
            return json.loads(data) if data else None
    except urllib.error.HTTPError as e:
        raise SystemExit(f'{method} {path}: {e.code} {e.read()[:300]!r}')


viewer = sys.argv[2] if len(sys.argv) > 2 else 'Stream Viewer 1'
call('POST', '/api/auth/login', {'name': viewer, 'password': 'fixture-password'})
token = call('POST', '/api/auth/media-token')['token']
kind = sys.argv[1]
profile = {'containers': ['mp4'], 'videoCodecs': ['h264'], 'audioCodecs': ['aac'], 'maxAudioChannels': 2}
client = {'name': 'Spike probe', 'platform': 'ios', 'deviceId': 'spike-probe-1'}
if kind == 'direct':
    d = call('POST', '/api/files/1/playback', {'profile': profile, 'quality': 'original', 'client': client})
elif kind in ('vod', 'event'):
    # E-AC-3 in Matroska with an AAC-only profile: the server remuxes and converts the audio to HLS.
    d = call('POST', '/api/files/3/playback', {'profile': profile, 'quality': 'original', 'playlist': kind,
                                                 'startMs': 0, 'client': client})
elif kind == 'vodeac3':
    p = dict(profile, audioCodecs=['aac', 'eac3', 'ac3'], maxAudioChannels=6)
    d = call('POST', '/api/files/3/playback', {'profile': p, 'quality': 'original', 'playlist': 'vod',
                                                 'startMs': 0, 'client': client})
elif kind == 'live':
    ch = call('GET', '/api/live-tv/channels')['items'][0]
    d = call('POST', '/api/live-tv/sessions', {'channelId': ch['id'], 'quality': '720', 'requestId': str(time.time()),
                                               'clientName': 'Spike probe'})
    for _ in range(200):
        if d.get('state') != 'starting':
            break
        time.sleep(0.2)
        d = call('GET', '/api/live-tv/sessions/' + d['id'])
else:
    raise SystemExit('kind: direct | vod | event | vodeac3 | live')
info = {k: d.get(k) for k in ('mode', 'protocol', 'playlist', 'mimeType', 'state', 'startMs', 'durationMs')}
print(json.dumps(info), file=sys.stderr)
print(BASE + d['url'] + ('&' if '?' in d['url'] else '?') + 'access_token=' + urllib.parse.quote(token))
