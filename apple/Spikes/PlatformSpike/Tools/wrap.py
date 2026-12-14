"""Spike: loopback server that serves a one-variant multivariant playlist pointing at a fixture media playlist,
optionally proxying the media playlist with changes (strip=1 drops EXT-X-DISCONTINUITY, adddisc=1 puts one
before the first segment, type=EVENT adds a type, codecs= overrides the variant's CODECS)."""
import http.server, urllib.parse, urllib.request
UP = 'http://127.0.0.1:28391/'
CODECS = {'event': 'avc1.42E01E,mp4a.40.2', 'live': 'avc1.64001F,mp4a.40.2'}
opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))
class H(http.server.BaseHTTPRequestHandler):
    def send(self, text):
        body = text.encode()
        self.send_response(200); self.send_header('Content-Type', 'application/vnd.apple.mpegurl')
        self.send_header('Content-Length', str(len(body))); self.end_headers(); self.wfile.write(body)
    def do_GET(self):
        parts = urllib.parse.urlsplit(self.path)
        q = urllib.parse.parse_qs(parts.query)
        target, kind = q['u'][0], q.get('k', ['event'])[0]
        if not target.startswith(UP):
            self.send_error(403); return
        if parts.path == '/wrap.m3u8':
            inner = target
            if 'strip' in q or 'type' in q or 'nostart' in q or 'adddisc' in q:
                rest = {k: v[0] for k, v in q.items() if k not in ('k', 'codecs')}
                inner = 'http://127.0.0.1:28392/media.m3u8?' + urllib.parse.urlencode(rest)
            self.send('#EXTM3U\n#EXT-X-VERSION:7\n#EXT-X-INDEPENDENT-SEGMENTS\n'
                      f'#EXT-X-STREAM-INF:BANDWIDTH=3000000,CODECS="{q.get("codecs", [CODECS[kind]])[0]}"\n{inner}\n')
        elif parts.path == '/media.m3u8':
            text = opener.open(target, timeout=20).read().decode()
            out = []
            added = False
            for line in text.splitlines():
                if 'adddisc' in q and not added and line.startswith('#EXTINF'):
                    out.append('#EXT-X-DISCONTINUITY'); added = True
                if 'strip' in q and line.startswith('#EXT-X-DISCONTINUITY'):
                    continue
                if 'nostart' in q and line.startswith('#EXT-X-START'):
                    continue
                if line.startswith('#EXT-X-MAP:URI="'):
                    uri = line.split('"')[1]
                    line = '#EXT-X-MAP:URI="' + urllib.parse.urljoin(target, uri) + '"'
                elif line and not line.startswith('#'):
                    line = urllib.parse.urljoin(target, line)
                out.append(line)
                if 'type' in q and line.startswith('#EXT-X-VERSION'):
                    out.append('#EXT-X-PLAYLIST-TYPE:' + q['type'][0])
            self.send('\n'.join(out) + '\n')
        else:
            self.send_error(404)
    def log_message(self, *a): pass
http.server.ThreadingHTTPServer(('127.0.0.1', 28392), H).serve_forever()
