import contextlib
import importlib.util
import json
import threading
import time
import unittest
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path

spec = importlib.util.spec_from_file_location('capacity_runner', Path(__file__).with_name('capacity.py'))
capacity = importlib.util.module_from_spec(spec)
spec.loader.exec_module(capacity)

PLAY_ID = '0123456789abcdef'


@contextlib.contextmanager
def stand_in(refuse=False, redirect=False):
    """A fictional server: one HLS play of ten 6 s segments, or a refusal."""
    requests = []

    class Handler(BaseHTTPRequestHandler):
        def log_message(self, *_args):
            pass

        def reply(self, status, body=b'', content_type='application/json', headers=None):
            self.send_response(status)
            self.send_header('Content-Type', content_type)
            self.send_header('Content-Length', str(len(body)))
            for k, v in (headers or {}).items():
                self.send_header(k, v)
            self.end_headers()
            self.wfile.write(body)

        def record(self):
            n = int(self.headers.get('Content-Length', 0))
            body = json.loads(self.rfile.read(n)) if n else None
            requests.append((self.command, self.path, body, dict(self.headers)))

        def do_GET(self):
            self.record()
            path = self.path.split('?')[0]
            if redirect:
                self.reply(302, headers={'Location': 'http://198.51.100.1/elsewhere'})
            elif path == '/api/playback/s1/index.m3u8':
                lines = ['#EXTM3U', '#EXT-X-TARGETDURATION:6', '#EXT-X-MAP:URI="init.mp4"']
                for i in range(10):
                    lines += ['#EXTINF:6.000,', f'{i}.m4s']
                self.reply(200, ('\n'.join(lines + ['#EXT-X-ENDLIST']) + '\n').encode(), 'application/vnd.apple.mpegurl')
            elif path.startswith('/api/playback/s1/'):
                self.reply(200, b'\0' * 1024, 'video/mp4')
            else:
                self.reply(200, b'{}')

        def do_POST(self):
            self.record()
            if refuse:
                self.reply(503, b'{"detail":"too many playback sessions (8)"}')
                return
            self.reply(200, json.dumps({'mode': 'transcode', 'protocol': 'hls', 'playlist': 'vod',
                                        'url': '/api/playback/s1/index.m3u8', 'playId': PLAY_ID, 'sessionId': 's1',
                                        'durationMs': 60000, 'bitrate': 8_000_000,
                                        'mediaToken': {'token': 'fictional-media-token'}}).encode())

        def do_PUT(self):
            self.record()
            self.reply(200, b'{}')

        def do_DELETE(self):
            self.record()
            self.reply(204)

    server = ThreadingHTTPServer(('127.0.0.1', 0), Handler)
    thread = threading.Thread(target=server.serve_forever, daemon=True)
    thread.start()
    try:
        yield f'http://127.0.0.1:{server.server_port}', requests
    finally:
        server.shutdown()
        server.server_close()
        thread.join()


class ServerURLTest(unittest.TestCase):
    def test_runs_only_when_the_host_is_repeated(self):
        self.assertEqual(capacity.check_server_url('http://192.0.2.10:27587', '192.0.2.10'), 'http://192.0.2.10:27587')
        self.assertEqual(capacity.check_server_url('https://Media.Example/', 'media.example'), 'https://Media.Example')
        for url, host in (('http://192.0.2.10:27587', '192.0.2.11'), ('http://192.0.2.10:27587', ''),
                          ('http://192.0.2.10:27587', None)):
            with self.assertRaises(SystemExit):
                capacity.check_server_url(url, host)

    def test_takes_only_an_origin(self):
        for url in ('ftp://192.0.2.10/', 'http://user:pw@192.0.2.10/', 'http://192.0.2.10/api', 'http://192.0.2.10/?x=1',
                    'http:///'):
            with self.assertRaises(SystemExit):
                capacity.check_server_url(url, '192.0.2.10')

    def test_client_refuses_urls_outside_the_server(self):
        client = capacity.Client('http://127.0.0.1:9')
        self.assertEqual(client.url('/api/x'), 'http://127.0.0.1:9/api/x')
        with self.assertRaises(capacity.HTTPFailure):
            client.url('http://198.51.100.1/api/x')
        with self.assertRaises(capacity.HTTPFailure):
            client.url('//198.51.100.1/api/x')

    def test_client_refuses_redirects(self):
        with stand_in(redirect=True) as (base, _):
            with self.assertRaises(capacity.HTTPFailure):
                capacity.Client(base).call('GET', '/api/server')


class ParsingTest(unittest.TestCase):
    def test_steps(self):
        self.assertEqual(capacity.parse_steps(['four:hevc=2,uhd=2', 'one:direct=1']),
                         [('four', [('hevc', 2), ('uhd', 2)]), ('one', [('direct', 1)])])
        for bad in ('no-colon', ':hevc=1', 'x:film=1', 'x:hevc=0', 'x:hevc=two', 'x:hevc'):
            with self.assertRaises(SystemExit):
                capacity.parse_steps([bad])

    def test_playlists(self):
        source = 'http://127.0.0.1:9/api/playback/s1/index.m3u8'
        variant, *_ = capacity.parse_playlist('#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=1\nv.m3u8\n', source)
        self.assertEqual(variant, 'http://127.0.0.1:9/api/playback/s1/v.m3u8')
        variant, init, segments, ended = capacity.parse_playlist(
            '#EXTM3U\n#EXT-X-MAP:URI="init.mp4"\n#EXTINF:6.000,\n0.m4s\n#EXTINF:4.5,\n1.m4s\n', source)
        self.assertIsNone(variant)
        self.assertEqual(init, 'http://127.0.0.1:9/api/playback/s1/init.mp4')
        self.assertEqual(segments, [('http://127.0.0.1:9/api/playback/s1/0.m4s', 6.0), ('http://127.0.0.1:9/api/playback/s1/1.m4s', 4.5)])
        self.assertFalse(ended)
        self.assertTrue(capacity.parse_playlist('#EXTM3U\n#EXT-X-ENDLIST\n', source)[3])

    def test_classify(self):
        long = 90 * 60_000
        files = [
            {'id': 1, 'videoCodec': 'hevc', 'height': 2160, 'hdr': 'hdr10', 'audioCodec': 'eac3', 'durationMs': long},
            {'id': 2, 'videoCodec': 'hevc', 'height': 2160, 'hdr': 'dolbyvision', 'dvProfile': 5, 'durationMs': long},
            {'id': 3, 'videoCodec': 'hevc', 'height': 1080, 'audioCodec': 'aac', 'durationMs': long},
            {'id': 4, 'videoCodec': 'h264', 'height': 1080, 'audioCodec': 'truehd', 'durationMs': long},
            {'id': 5, 'videoCodec': 'h264', 'height': 1080, 'audioCodec': 'aac', 'durationMs': long},
            {'id': 6, 'videoCodec': 'h264', 'height': 1080, 'audioCodec': 'eac3', 'durationMs': long},
            {'id': 7, 'videoCodec': 'h264', 'height': 1080, 'audioCodec': 'aac', 'durationMs': 5 * 60_000},
            {'id': 8, 'videoCodec': 'h264', 'height': 1080, 'audioCodec': 'aac', 'durationMs': long, 'status': 'missing'},
        ]
        self.assertEqual(capacity.classify(files), {'uhd': [1], 'hevc': [3], 'audio': [4, 6], 'direct': [5, 6]})
        self.assertIn(7, capacity.classify(files, min_minutes=0)['direct'])


class OtherPlaysTest(unittest.TestCase):
    def play(self, play_id, user, stalls):
        return {'id': play_id, 'user': {'name': user}, 'item': {'title': 'A Real Title'}, 'device': {'name': 'Living room'},
                'stream': {'mode': 'direct'}, 'state': 'playing', 'stalls': stalls, 'stallMs': stalls * 500, 'bufferedMs': 40000}

    def test_a_stall_outside_the_test_stops_the_run(self):
        watch = capacity.HouseholdWatch(lambda name: name == 'tester')
        watch.observe([self.play('a', 'someone', 1), self.play('t', 'tester', 0)])
        watch.observe([self.play('a', 'someone', 1), self.play('t', 'tester', 3)])
        self.assertFalse(watch.stalled.is_set(), "the test's own stalls don't stop it")
        watch.observe([self.play('a', 'someone', 2)])
        self.assertTrue(watch.stalled.is_set())

    def test_other_plays_are_anonymous(self):
        watch = capacity.HouseholdWatch(lambda name: name == 'tester')
        watch.observe([self.play('a', 'someone', 1)])
        watch.observe([self.play('a', 'someone', 1)])
        summary = watch.summary()
        self.assertEqual(summary[0]['play'], 1)
        self.assertEqual(summary[0]['stallsDuringStep'], 0)
        text = json.dumps(summary)
        for private in ('someone', 'A Real Title', 'Living room'):
            self.assertNotIn(private, text)


class PlayerTest(unittest.TestCase):
    def test_plays_through_the_server_and_stops_its_session(self):
        with stand_in() as (base, requests):
            client = capacity.Client(base, 'fictional-device-token')
            player = capacity.Player(client, 1, 'hevc', 7, 'capacity-viewer-1')
            player.start()
            time.sleep(1.5)
            result = player.finish()
        self.assertEqual(result['mode'], 'transcode')
        self.assertEqual(result['errors'], [])
        self.assertIsNotNone(result['startupMs'])
        self.assertEqual(result['stalls'], 0)
        self.assertGreater(result['segmentMs']['n'], 0)
        start = next(r for r in requests if r[0] == 'POST')
        self.assertEqual(start[1], '/api/files/7/playback')
        self.assertNotIn('hevc', start[2]['profile']['videoCodecs'])
        media = [r for r in requests if r[0] == 'GET' and r[1].startswith('/api/playback/s1/')]
        self.assertTrue(media and all('access_token=fictional-media-token' in r[1] for r in media))
        self.assertTrue(all(r[3].get('Authorization') == 'Bearer fictional-device-token' for r in requests))
        stopped = [r for r in requests if r[0] == 'PUT' and r[2].get('state') == 'stopped']
        self.assertEqual(len(stopped), 1)
        self.assertIn(('DELETE', '/api/playback/s1'), [(r[0], r[1]) for r in requests])

    def test_a_refusal_is_counted_not_failed(self):
        with stand_in(refuse=True) as (base, _):
            player = capacity.Player(capacity.Client(base, 't'), 9, 'uhd', 7, 'capacity-viewer-9')
            player.start()
            result = player.finish()
        self.assertTrue(result['busy'])
        step = capacity.summarize('limit', [('uhd', 1)], 1, 0, [result], {'browseMs': {}}, False)
        self.assertEqual(step['kinds']['uhd']['refused'], 1)
        self.assertEqual(step['kinds']['uhd']['failed'], 0)

    def test_reports_hold_no_tokens(self):
        with stand_in() as (base, _):
            player = capacity.Player(capacity.Client(base, 'fictional-device-token'), 1, 'hevc', 7, 'capacity-viewer-1')
            player.start()
            time.sleep(0.5)
            result = player.finish()
        text = json.dumps(capacity.summarize('one', [('hevc', 1)], 1, 0, [result], {'browseMs': {}}, False))
        self.assertNotIn('fictional-device-token', text)
        self.assertNotIn('fictional-media-token', text)


if __name__ == '__main__':
    unittest.main()
