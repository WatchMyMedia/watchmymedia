package logline

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"
)

// What Go, SQLite and ffmpeg say when something fails keeps its words, and
// loses the hosts, the addresses and the folders in it.
func TestCleanUsualErrors(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		// net/http.
		`Get "http://nas.films.example:8989/api/v3/queue?apikey=abc123": context deadline exceeded (Client.Timeout exceeded while awaiting headers)`: `Get "queue": context deadline exceeded (Client.Timeout exceeded while awaiting headers)`,
		`Post "https://192.168.1.5/x": net/http: request canceled (Client.Timeout or context cancellation while reading body)`:                       `Post "x": net/http: request canceled (Client.Timeout or context cancellation while reading body)`,
		`net/http: request canceled while waiting for connection (Client.Timeout exceeded while awaiting headers)`:                                   ``,
		`net/http: HTTP/1.x transport connection broken: malformed HTTP response "\x15\x03"`:                                                         ``,
		`http: server gave HTTP response to HTTPS client`:                                                                                            ``,
		`http: Server closed`:             ``,
		`net/http: TLS handshake timeout`: ``,
		`http2: server sent GOAWAY and closed the connection; LastStreamID=1999, ErrCode=NO_ERROR, debug=""`:            `http2: server sent GOAWAY and closed the connection; LastStreamID=1999, ErrCode=NO_ERROR, debug=""`,
		`stream error: stream ID 7; INTERNAL_ERROR; received from peer`:                                                 ``,
		`Get "/queue": unsupported protocol scheme ""`:                                                                  `Get "queue": unsupported protocol scheme ""`,
		`http: ContentLength=12 with Body length 0`:                                                                     ``,
		`http: superfluous response.WriteHeader call from watchmymedia/server/internal/api.(*recorder).Write (x.go:12)`: ``,
		`readLoopPeekFailLocked: read tcp 192.168.1.5:52345->192.168.1.9:8989: use of closed network connection`:        `readLoopPeekFailLocked: read tcp at home->at home: use of closed network connection`,
		// net.
		`dial tcp 192.168.1.9:8989: connect: connection refused`:                                         `dial tcp at home: connect: connection refused`,
		`dial tcp: lookup nas.films.example: no such host`:                                               `dial tcp: lookup away: no such host`,
		`dial tcp: lookup nas on [fe80::1%en0]:53: server misbehaving`:                                   `dial tcp: lookup at home on at home: server misbehaving`,
		`dial tcp: lookup nas.films.example on 1.1.1.1:53: read udp 10.0.0.2:5->1.1.1.1:53: i/o timeout`: `dial tcp: lookup away on away: read udp at home->away: i/o timeout`,
		`dial tcp [2001:db8::7]:443: connect: no route to host`:                                          `dial tcp away: connect: no route to host`,
		`listen tcp :27587: bind: address already in use`:                                                ``,
		`accept tcp [::]:27587: accept4: too many open files; retrying in 5ms`:                           `accept tcp at home: accept4: too many open files; retrying in 5ms`,
		`write tcp 10.0.0.2:27587->10.0.0.9:5010: write: broken pipe`:                                    `write tcp at home->at home: write: broken pipe`,
		`address nas: missing port in address`:                                                           ``,
		`x509: certificate signed by unknown authority`:                                                  ``,
		// tls and x509.
		`tls: failed to verify certificate: x509: certificate is valid for nas.films.example, not films.example`:                                                `tls: failed to verify certificate: x509: certificate is valid for away, not away`,
		`tls: failed to verify certificate: x509: certificate has expired or is not yet valid: current time 2026-12-01T20:00:00Z is after 2026-11-01T00:00:00Z`: ``,
		`x509: cannot validate certificate for 192.168.1.5 because it doesn't contain any IP SANs`:                                                              `x509: cannot validate certificate for at home because it doesn't contain any IP SANs`,
		`remote error: tls: bad certificate`:                           ``,
		`tls: first record does not look like a TLS handshake`:         ``,
		`tls: server selected unsupported protocol version 301`:        ``,
		`a tls.Client from tls.Client at tls.Conn on x509.Certificate`: ``,
		// The server's own and other Go names.
		`panic from playback.Manager at playback.(*Manager).Start on livetv.Sessions`:                 ``,
		`json: cannot unmarshal string into Go struct field Movie.tmdbId of type int64`:               ``,
		`json: cannot unmarshal number 1.5 into Go struct field Queue.records.size of type int64`:     ``,
		`interface conversion: interface {} is string, not map[string]interface {}`:                   ``,
		`runtime error: index out of range [5] with length 3`:                                         ``,
		`runtime error: invalid memory address or nil pointer dereference`:                            ``,
		`strconv.ParseInt: parsing "12x": invalid syntax`:                                             ``,
		`parsing time "yesterday" as "2006-01-02T15:04:05Z07:00": cannot parse "yesterday" as "2006"`: ``,
		`sync: negative WaitGroup counter`:                                                            ``,
		// context, os and exec.
		`context deadline exceeded`: ``,
		`context canceled`:          ``,
		`open /srv/films/Lantern Bay (2019)/Lantern Bay.mkv: no such file or directory`: `open Lantern Bay.mkv: no such file or directory`,
		`open C:\Films\Lantern Bay.mkv: The system cannot find the file specified.`:     `open Lantern Bay.mkv: The system cannot find the file specified.`,
		`stat /Volumes/films: input/output error`:                                       `stat films: input/output error`,
		`rename /data/a.tmp /data/a.json: read-only file system`:                        `rename a.tmp a.json: read-only file system`,
		`write /data/transcode/abc/v00012.m4s: no space left on device`:                 `write v00012.m4s: no space left on device`,
		`fork/exec /usr/lib/wmm/ffmpeg: exec format error`:                              `fork/exec ffmpeg: exec format error`,
		`exec: "ffmpeg": executable file not found in $PATH`:                            ``,
		`exit status 1`:       ``,
		`signal: killed`:      ``,
		`file already closed`: ``,
		// SQLite.
		`database is locked (5) (SQLITE_BUSY)`:                                                      ``,
		`disk I/O error (10)`:                                                                       ``,
		`constraint failed: UNIQUE constraint failed: users.name (2067)`:                            ``,
		`constraint failed: UNIQUE constraint failed: shows.network, media.live (2067)`:             ``,
		`constraint failed: FOREIGN KEY constraint failed (787)`:                                    ``,
		`SQL logic error: no such column: p.media (1)`:                                              ``,
		`sql: no rows in result set`:                                                                ``,
		`sql: Scan error on column index 3, name "title": converting NULL to string is unsupported`: ``,
		`unable to open database file: /data/watchmymedia.db (14)`:                                  `unable to open database file: watchmymedia.db (14)`,
		// ffmpeg.
		`[hls @ 0x600001] Opening 'https://203.0.113.9/live/a.m3u8?token=abc' for reading`:                            `[hls @ 0x600001] Opening 'a.m3u8' for reading`,
		`[in#0 @ 0x14e60] Error opening input: Connection refused`:                                                    ``,
		`Error opening input file http://127.0.0.1:5123/in/abc.mkv.`:                                                  `Error opening input file abc.mkv.`,
		`http://192.168.1.20:5004/auto/v5.1: Server returned 5XX Server Error reply`:                                  `v5.1: Server returned 5XX Server Error reply`,
		`[tcp @ 0x600002] Connection to tcp://nas.films.example:443 failed: Connection refused`:                       `[tcp @ 0x600002] Connection to … failed: Connection refused`,
		`[tcp @ 0x600002] Failed to resolve hostname nas.films.example: nodename nor servname provided, or not known`: `[tcp @ 0x600002] Failed to resolve hostname away: nodename nor servname provided, or not known`,
		`[vist#0:0/hevc @ 0x13] Error submitting packet to decoder: Invalid data found when processing input`:         ``,
		`[h264_videotoolbox @ 0x13] Error encoding frame: -12905`:                                                     ``,
		`frame= 240 fps= 48 q=28.0 size= 1024KiB time=00:00:08.00 bitrate=1048.6kbits/s speed=1.9x`:                   ``,
		`Stream #0:1(eng): Audio: eac3 (Dolby Digital Plus + Dolby Atmos), 48000 Hz, 5.1(side), fltp, 768 kb/s`:       ``,
		`[mp4 @ 0x1] Application provided invalid, non monotonically increasing dts to muxer in stream 0: 512 >= 512`: ``,
		`Conversion failed!`: ``,
		`x265 [info]: profile Main 10, Level-5.1 (Main tier), rate:48000 h264:1080 S01E02:1080`: ``,
		// Folders called as computers are.
		`open /srv/harbour.lights.uk/Harbour.Lights.S01E01.mkv: permission denied`: `open Harbour.Lights.S01E01.mkv: permission denied`,
	} {
		if want == "" {
			want = in
		}
		if got := Clean(in); got != want {
			t.Errorf("%q\n is kept as %q\n      want %q", in, got, want)
		}
	}
}

// Folders and titles are called as people like, which may be as computers are.
func TestCleanLeavesNames(t *testing.T) {
	t.Parallel()
	c := &taker{}
	log := wrapped(c)
	for _, key := range []string{"path", "folder", "file", "title", "item", "movie"} {
		for _, name := range []string{"harbour.lights.uk", "at.home.tv", "the.last.film", "nas-01:8989"} {
			v := name
			if key == "path" || key == "folder" {
				v = "/srv/films/" + name
			}
			c.lines = nil
			log.Info("read", key, v)
			if want := "read " + key + "=" + name; c.lines[0].Text != want {
				t.Errorf("%s=%s is kept as %q", key, v, c.lines[0].Text)
			}
		}
	}
}

// A secret goes by what it is called, however deep it is and however it is
// put.
func TestCleanNestedSecrets(t *testing.T) {
	t.Parallel()
	const s = "abc1secret"
	for in, want := range map[string]string{
		`{"error":{"api_key":"abc1secret","x":1}}`:                              `{"error":{"api_key":"…","x":1}}`,
		`{"data":[{"apiKey":"abc1secret"}]}`:                                    `{"data":[{"apiKey":"…"}]}`,
		`{"password" : "abc1secret"}`:                                           `{"password":"…"}`,
		`{"a":{"b":[{"c":{"Access-Token" :  "abc1secret","d":[1,2]}}]}}`:        ``,
		`{"token":{"value":"abc1secret","kind":"x"},"n":2}`:                     `{"token":"…","n":2}`,
		`{"token":["abc1secret","abc1secret"],"n":2}`:                           `{"token":"…","n":2}`,
		`{"token":12341234,"n":2}`:                                              `{"token":"…","n":2}`,
		`{"token":"abc1secret\"abc1secret","n":2}`:                              `{"token":"…","n":2}`,
		`{"body":"{\"api_key\":\"abc1secret\",\"n\":3}"}`:                       ``,
		`{"body":"{\"a\":\"{\\\"token\\\":\\\"abc1secret\\\"}\"}"}`:             ``,
		`{'token': 'abc1secret', 'n': 3}`:                                       ``,
		`{"name":"apiKey","value":"abc1secret"}`:                                ``,
		`{"value":"abc1secret","key":"api-key"}`:                                ``,
		`{"token":"abc1secret`:                                                  `{"token":"…"`,
		`{"token":["abc1secret`:                                                 `{"token":"…"`,
		`map[X-Plex-Token:[abc1secret] Accept:[text/html]]`:                     `map[X-Plex-Token:… Accept:[text/html]]`,
		`map[Authorization:[Basic abc1secret] Accept:[a b]]`:                    `map[Authorization:… Accept:[a b]]`,
		`map[a:map[password:abc1secret abc1secret b:2] c:3]`:                    `map[a:map[password:… b:2] c:3]`,
		`map[api_key:abc1secret n:3]`:                                           `map[api_key:… n:3]`,
		`{Name:x Token:abc1secret N:3}`:                                         `{Name:x Token:… N:3}`,
		`&{Name:x APIKey:abc1secret abc1secret N:3}`:                            ``,
		`{Name:"x", Token:"abc1secret", N:3}`:                                   ``,
		`main.Conf{Token:"abc1secret", N:3}`:                                    ``,
		`http.Header{"X-Plex-Token":[]string{"abc1secret"}, "N":[]string{"3"}}`: ``,
		`[123 34 116 111 107 101 110 34 58 34 97 98 99 34 125]`:                 `[…]`,
		`<error><token>abc1secret</token><n>3</n></error>`:                      ``,
		`token="abc1secret abc1secret" n=3`:                                     ``,
		`api_key: "abc1secret", n: 3`:                                           ``,
		`X-Api-Key:abc1secret n:3`:                                              ``,
		`password=abc1secret;n=3`:                                               ``,
		`GET /x?api%5Fkey=abc1secret`:                                           ``,
		`x%3Ftoken%3Dabc1secret and %7B%22token%22%3A%22abc1secret%22%7D`:       ``,
		`eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxIn0.abc1secret`:                       `…`,
	} {
		got := Clean(in)
		if strings.Contains(got, s) || strings.Contains(got, "12341234") || want != "" && got != want {
			t.Errorf("%s\n is kept as %s\n      want %s", in, got, want)
		}
		if strings.Contains(in, `"n":2`) && !strings.Contains(got, `"n":2`) || strings.Contains(in, "N:3") && !strings.Contains(got, "N:3") {
			t.Errorf("%s loses what is after the secret: %s", in, got)
		}
	}
	// Every casing and separator of what a secret is called.
	for _, name := range []string{"apiKey", "ApiKey", "APIKey", "APIKEY", "api_key", "API_KEY", "api-key", "Api-Key", "api key", "X-Api-Key", "plexToken", "access.token",
		"accessToken", "AccessToken", "access-token", "clientSecret", "client_secret", "Set-Cookie", "PassWord", "passwd", "Proxy-Authorization", "privateKey",
		"private_key", "secret_access_key", "refreshToken", "sessionToken", "credentials", "jwt", "pwd"} {
		for _, in := range []string{`{"` + name + `":"abc1secret"}`, `{"a":{"` + name + `" : "abc1secret"}}`, `map[` + name + `:[abc1secret]]`, `{\"` + name + `\":\"abc1secret\"}`} {
			if strings.Contains(name, " ") && strings.HasPrefix(in, "map") {
				continue // Go's own have none
			}
			if got := Clean(in); strings.Contains(got, s) {
				t.Errorf("%s is kept as %s", in, got)
			}
		}
	}
	// What is only called alike stays.
	for _, in := range []string{`{"keyframes":12,"title":"The Key","monkey":"x"}`, "map[keyframe_ms:12 monkeys:3]", "[1 2 3 4 5 6 7 8 9]", "the passport: no", `{"compass":"north"}`} {
		if got := Clean(in); got != in {
			t.Errorf("%s is kept as %s", in, got)
		}
	}
}

// Bytes are read as the text they are.
func TestCleanBytes(t *testing.T) {
	t.Parallel()
	c := &taker{}
	log := wrapped(c)
	body := []byte(`{"error":{"api_key":"abc1secret"}}`)
	for _, v := range []any{body, struct{ Body []byte }{body}, map[string]any{"token": "abc1secret", "n": 1}, map[string][]string{"X-Plex-Token": {"abc1secret"}}} {
		log.Info("said", "body", v)
		if got := c.lines[len(c.lines)-1].Text; strings.Contains(got, "abc1secret") || strings.Contains(got, "34 97 98 99") {
			t.Errorf("%T is kept as %s", v, got)
		}
	}
}

// Computers' names, people's own folders and network cards' addresses,
// wherever they are.
func TestCleanComputersAndCards(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"getaddrinfo ENOTFOUND rosalind-nas":                                  "getaddrinfo ENOTFOUND at home",
		"getaddrinfo EAI_AGAIN rosalind-nas:8989":                             "getaddrinfo EAI_AGAIN at home",
		"getaddrinfo ENOTFOUND nas.rosalind.example nas.rosalind.example:443": "getaddrinfo ENOTFOUND away away",
		"java.net.UnknownHostException: rosalind-nas":                         "java.net.UnknownHostException: at home",
		"curl: (6) Could not resolve host: rosalind-nas":                      "curl: (6) Could not resolve host: at home",
		"Failed to connect to rosalind-nas port 8989 after 3 ms":              "Failed to connect to at home port 8989 after 3 ms",
		"trying rosalind-nas:8989 again":                                      "trying at home again",
		"trying nas2:8989, nas:8989 and rosalind:32400 again":                 "trying at home, at home and at home again",
		"in /Users/rosalind it was":                                           "in someone it was",
		`open C:\Users\Rosalind: denied`:                                      "open someone: denied",
		"/home/rosalind/ and /Users/rosalind/films/a.mkv":                     "someone and a.mkv",
		"card aa:bb:cc:dd:ee:0f answered":                                     "card … answered",
		"card AA-BB-CC-DD-EE-0F, aabb.ccdd.ee0f":                              "card …, …",
		"mac=aa:bb:cc:dd:ee:0f)":                                              "mac=…)",
		"wake aa:bb:cc:dd:ee:0f/192.168.1.5":                                  "wake …/at home",
		"id 0c1d2e3f-4051-6273-8495-a6b7c8d9e0f1 at 10:20:30":                 "id 0c1d2e3f-4051-6273-8495-a6b7c8d9e0f1 at 10:20:30",
	} {
		if got := Clean(in); got != want {
			t.Errorf("%q is kept as %q, want %q", in, got, want)
		}
	}
	c := &taker{}
	wrapped(c).Info("read", "card", "AA-BB-CC-DD-EE-0F", "path", "/Users/rosalind", "data_dir", "/home/rosalind")
	if got, want := c.lines[0].Text, "read card=… path=someone data_dir=someone"; got != want {
		t.Errorf("kept %q, want %q", got, want)
	}
}

// Whatever is around a secret, and however often it is quoted.
func TestCleanSecretsAtAnyDepth(t *testing.T) {
	t.Parallel()
	const s = "abc1secret"
	r := rand.New(rand.NewPCG(1, 2)) //nolint:gosec // the same each time
	names := []string{"token", "apiKey", "X-Api-Key", "password", "client_secret", "Set-Cookie"}
	var made func(depth int) any
	made = func(depth int) any {
		switch n := r.IntN(6); {
		case depth > 3 || n == 0:
			return "plain"
		case n == 1:
			return r.IntN(99)
		case n == 2:
			return []any{made(depth + 1), made(depth + 1)}
		}
		m := map[string]any{}
		for i := range 3 {
			if r.IntN(3) > 0 {
				m[fmt.Sprint("k", i)] = made(depth + 1)
				continue
			}
			m[names[r.IntN(len(names))]] = []any{s, []any{s, map[string]any{"x": s}}, map[string]any{"v": s + "; " + s}, `q"` + s + ", " + s + `\ ` + s}[r.IntN(4)]
		}
		return m
	}
	for range 2000 {
		v := made(0)
		once, _ := json.Marshal(v)
		twice, _ := json.Marshal(map[string]any{"body": string(once)})
		spaced, _ := json.MarshalIndent(v, "", " ")
		for _, in := range []string{string(once), string(twice), string(twice[:len(twice)*3/4]), string(spaced), fmt.Sprint(v), fmt.Sprintf("%+v", v), fmt.Sprintf("%#v", v)} {
			if got := Clean("it said " + in); strings.Contains(got, s) {
				t.Fatalf("%s\n is kept as %s", in, got)
			}
		}
	}
}
