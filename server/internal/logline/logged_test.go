package logline_test

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"watchmymedia/server/internal/logline"
	"watchmymedia/server/internal/logline/linetest"
)

// A real value of each kind the server logs that could hold an address, a
// computer's name, a path, a token, an e-mail address or a person's name.
// Whoever logs another adds one here: its key, what the code would log, and
// what a line may keep of it.
func TestCleanWhatIsLogged(t *testing.T) {
	t.Parallel()
	log, kept := linetest.New()
	const token = "3f9c0a7be1d24c5a8b6f0e9d7c3a5b1f2e4d6c8a0b9f7e5d3c1a2b4d6f8e0a9c"
	for _, c := range []struct {
		key   string
		value any
		want  string
	}{
		// What the server starts with.
		{"addr", "0.0.0.0:27587", ""},
		{"admin_networks", []netip.Prefix{netip.MustParsePrefix("203.0.113.5/32"), netip.MustParsePrefix("127.0.0.0/8")}, "[away at home]"},
		{"trusted_proxies", []string{"172.19.0.1/32", "2001:db8::/64"}, "[at home away]"},
		{"receiver_origins", []string{"https://cast.rosalind.example"}, "[…]"},
		{"data_dir", "/Users/rosalind/wmm data", "wmm data"},
		{"proxy", "http://rosalind:hunter2@proxy.rosalind.example:3128", "…"},
		{"url", "https://media.rosalind.example/cast", ""},
		{"host", "downloads.rosalind.example", ""},
		{"origin", "https://media.rosalind.example", ""},
		{"exe", `C:\Users\Rosalind\WatchMyMedia\watchmymedia.exe`, "watchmymedia.exe"},
		{"args", `-nostdin -headers X-Token: abc1 -i "http://127.0.0.1:5123/in/abc.mkv?key=1" -i /srv/Rosalind's Films/Lantern Bay (2019)/Lantern Bay.mkv -map 0:0 -f hls /var/lib/wmm/transcode/r1.m3u8`,
			`-nostdin -headers X-Token: … -i "abc.mkv" -i Lantern Bay.mkv -map 0:0 -f hls r1.m3u8`},
		{"service", "Rosalind's Home._watchmymedia._tcp.local.", ""},
		{"msg", "[ERR] mdns: Failed to handle query: write udp 192.168.1.5:5353: sendto: no route to host", "[ERR] mdns: Failed to handle query: write udp at home: sendto: no route to host"},

		// Folders, shares and files.
		{"path", "/volume1/Rosalind/Films", "Films"},
		{"folder", `\\nas\films\Lantern Bay (2019)`, "Lantern Bay (2019)"},
		{"share", `\\ROSALIND-NAS`, "at home"},
		{"share", `\\192.168.1.5`, "at home"},
		{"share", `\\nas.rosalind.example`, "away"},
		{"drive", `Z:\`, "Z:"},
		{"remote", `\\nas\films`, ""},
		{"file", "/srv/media/TV/Harbour Lights/Season 01/Harbour Lights - S01E02.mkv", "Harbour Lights - S01E02.mkv"},
		{"reason", `open \\ROSALIND-NAS\films\x: The network path was not found.`, "open x: The network path was not found."},
		{"err", errors.New(`\\ROSALIND-NAS didn't answer`), "at home didn't answer"},
		{"err", errors.New("mount rosalind@nas:/volume1/films: permission denied"), "mount someone:films: permission denied"},

		// Other machines and the apps the server works with.
		{"from", "192.168.1.7", "at home"},
		{"from", "[2001:db8::7]:5010", "away"},
		{"joined_from", "192.168.1.8", "at home"},
		{"server", "http://192.168.1.10:27587", "…"},
		{"server", "nas:27587", "at home"},
		{"back_to", "http://nas.rosalind.example:27587", "…"},
		{"addresses", "192.168.1.10:27587, 192.168.1.11:27587", ""},
		{"push_service", "updates.push.services.mozilla.com", "away"},
		{"push_service", "push.rosalind.nyc", "away"},
		{"site", "films.rosalind.nyc", "away"},
		{"site", "localhost", "at home"},
		{"server", "rosalind-nas", "at home"},
		{"passkey", "Rosalind's phone", ""},
		{"from", "1080p", "1080p"},
		{"to", "3.4.1", "3.4.1"},
		{"worker", "loft.local", "loft.local"},
		{"new_worker", "192.168.1.5", "at home"},
		{"channel", "5.1 KXYZ", "5.1 KXYZ"},
		{"recording", "at.home.with.rosalind", "at.home.with.rosalind"},
		{"line", "want 3.2.1 https://downloads.rosalind.example/x.zip", "want 3.2.1 x.zip"},
		{"detail", "another copy of this machine is joined as attic from 192.168.1.8: remove one of them on the server", "another copy of this machine is joined as attic from at home: remove one of them on the server"},
		{"why", "the server at nas.rosalind.example:27587 says no", "the server at away says no"},
		{"err", errors.New("push to push.rosalind.example: context deadline exceeded"), "push to away: context deadline exceeded"},
		{"err", errors.New("the release list couldn't be reached at downloads.rosalind.example (HTTP 503)"), "the release list couldn't be reached at away (HTTP 503)"},
		{"err", errors.New("the app redirected to another address (nas:7878); enter that address instead"), "the app redirected to another address (at home); enter that address instead"},
		{"err", errors.New("the app redirected to another address (films.rosalind.example); enter that address instead"), "the app redirected to another address (away); enter that address instead"},
		{"err", errors.New("listen tcp 192.168.1.10:27587: bind: address already in use"), "listen tcp at home: bind: address already in use"},
		{"err", errors.New("http: TLS handshake error from 203.0.113.9:51234: EOF"), "http: TLS handshake error from away: EOF"},
		{"err", errors.New(`x509: “Rosalind Home CA” certificate is not trusted`), "x509: “…” certificate is not trusted"},
		{"err", errors.New(`x509: certificate signed by unknown authority (possibly because of "x509: invalid signature" while trying to verify candidate authority certificate "Rosalind Home CA")`),
			`x509: certificate signed by unknown authority (possibly because of "x509: invalid signature" while trying to verify candidate authority certificate “…”)`},
		{"err", errors.New("dial unix /run/user/1000/wmm.sock: connect: no such file or directory"), "dial unix wmm.sock: connect: no such file or directory"},
		{"stack", "main.(*x).run()\n\t/Users/rosalind/src/server/main.go:12 +0x1c", "main.(*x).run() main.go:12 +0x1c"},

		// What somebody else's reply says.
		{"err", errors.New(`the app said: {"message":"no","apiKey":"abc123","user":"Rosalind","path":"/films/x.mkv"}`), `the app said: {"message":"no","apiKey":"…","user":"…","path":"x.mkv"}`},
		{"err", errors.New(`refused {\"token\":\"abc123\"}`), `refused {"token":"…"}`},
		{"err", errors.New("401 for X-Plex-Token: abc123"), "401 for X-Plex-Token: …"},
		{"err", errors.New("sent Authorization: Basic cm9zYWxpbmQ6aHVudGVyMg== twice"), "sent Authorization: Basic … twice"},
		{"err", errors.New("sent Cookie: wmm_session=abc123; theme=dark; and more"), "sent Cookie: … more"},
		{"err", errors.New("no account rosalind@films.example here"), "no account someone here"},
		{"err", errors.New("Forwarded: for=192.168.1.5;proto=https;host=films.rosalind.example"), "Forwarded: for=at home;proto=https;host=…"},
		{"err", errors.New("X-Forwarded-For 203.0.113.5,192.168.1.5"), "X-Forwarded-For away,at home"},
		{"err", errors.New("token " + token + " is no use"), "token … is no use"},
		{"subscription", "0c1d2e3f405162738495a6b7c8d9e0f1", "0c1d2e3f405162738495a6b7c8d9e0f1"},

		// What an app's player says.
		{"error", logline.Brief("bufferAppendError"), `"bufferAppendError"`},
		{"said", logline.Brief("Media failed to load: https://films.rosalind.example:27587/api/files/7/hls/s1.m4s?token=abc123 (192.168.1.5): PIPELINE_ERROR_DECODE: 0x80004005"), `"Media failed to load: s1.m4s (at home): PIPELINE_ERROR_DECODE: 0x80004005"`},
		{"said", logline.Brief("no room " + strings.Repeat("é", 192)), `"no room ` + strings.Repeat("é", 192) + `"`},
		{"said", logline.Brief("no room " + strings.Repeat("é", 193)), `"no room ` + strings.Repeat("é", 191) + `…"`},

		// What must be left as it is.
		{"err", errors.New("could not read the token: unexpected EOF"), "could not read the token: unexpected EOF"},
		{"err", errors.New("the TMDB lookup failed: timeout"), "the TMDB lookup failed: timeout"},
		{"err", errors.New("Stream #0:0: Video: hevc (Main 10), 3840x2160, 23.98 fps, srate:48000 at 1:02:03.40"), "Stream #0:0: Video: hevc (Main 10), 3840x2160, 23.98 fps, srate:48000 at 1:02:03.40"},
		{"version", "3.4.0-beta.1", "3.4.0-beta.1"},
		{"title", "Mr. & Mrs. Vale: 2.0 (S01E02, 1080p.x264)", "Mr. & Mrs. Vale: 2.0 (S01E02, 1080p.x264)"},
	} {
		log.Info("logged", c.key, c.value)
		texts := kept.Texts()
		want := "logged"
		if c.want != "" {
			want += " " + c.key + "=" + c.want
		}
		if got := texts[len(texts)-1]; got != want {
			t.Errorf("%s=%v\n is kept as %s\n       want %s", c.key, c.value, got, want)
		}
	}
}

// The server's own words, in what it logs and in the errors it makes, go
// through the same cleaning, and stay.
func TestCleanLeavesTheServersWords(t *testing.T) {
	t.Parallel()
	for what, said := range map[string]map[string]string{"messages": linetest.Messages(t), "errors": linetest.Errors(t)} {
		if len(said) < 400 {
			t.Fatalf("found %d %s", len(said), what)
		}
		for msg, at := range said {
			// An example of an address or a folder is cleaned as one.
			if strings.Contains(msg, "such as") || strings.Contains(msg, "try one like") || strings.Contains(msg, `\\`) || !strings.HasPrefix(at, "internal/") || strings.Contains(at, "test/") {
				continue
			}
			if got, want := logline.Clean(msg), strings.Join(strings.Fields(msg), " "); got != want && got != msg {
				t.Errorf("%s: %q is kept as %q", at, msg, got)
			}
		}
	}
}

// Errors as Go makes them when a connection really fails, which name both
// ends of it, the computer asked for and the server that was asked where it
// is.
func TestCleanRealNetworkErrors(t *testing.T) {
	t.Parallel()
	const nas = "nas.rosalind-films.example"
	listen := func() net.Listener {
		t.Helper()
		l, err := new(net.ListenConfig).Listen(t.Context(), "tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = l.Close() })
		return l
	}
	get := func(c *http.Client, url string) error {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
		defer cancel()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			t.Fatal(err)
		}
		res, err := c.Do(req)
		if err == nil {
			_, err = io.Copy(io.Discard, res.Body)
			_ = res.Body.Close()
		}
		if err == nil {
			t.Fatalf("%s answered", url)
		}
		return err
	}
	fails := map[string]error{}

	closed := listen()
	_ = closed.Close()
	fails["a closed port"] = get(&http.Client{}, "http://"+closed.Addr().String()+"/api/v3/queue?apikey=abc123")

	resets := listen()
	go func() {
		for {
			c, err := resets.Accept()
			if err != nil {
				return
			}
			_, _ = c.Read(make([]byte, 1))
			_ = c.(*net.TCPConn).SetLinger(0) // closing it now resets it
			_ = c.Close()
		}
	}()
	fails["a connection reset"] = get(&http.Client{}, "http://"+resets.Addr().String()+"/queue")

	// A resolver at an address of its own that knows no name.
	udp, err := new(net.ListenConfig).ListenPacket(t.Context(), "udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = udp.Close() })
	go func() {
		b := make([]byte, 1500)
		for {
			n, from, err := udp.ReadFrom(b)
			if err != nil {
				return
			}
			b[2], b[3] = b[2]|0x80, b[3]&0xf0|3 // a reply: no such name
			_, _ = udp.WriteTo(b[:n], from)
		}
	}()
	resolver := &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return new(net.Dialer).DialContext(ctx, "udp", udp.LocalAddr().String())
	}}
	dial := (&net.Dialer{Resolver: resolver}).DialContext
	unknown := &http.Client{Transport: &http.Transport{DialContext: dial}}
	fails["a name nobody knows"] = get(unknown, "http://"+nas+":8989/api/v3/queue")
	_, fails["a name of the home's nobody knows"] = dial(t.Context(), "tcp", "rosalind-nas:8989")
	if _, err := resolver.LookupHost(t.Context(), nas); err != nil {
		fails["a lookup alone"] = err
	}

	other := httptest.NewUnstartedServer(http.NotFoundHandler())
	other.Config.ErrorLog = slog.NewLogLogger(slog.DiscardHandler, slog.LevelInfo)
	other.StartTLS()
	t.Cleanup(other.Close)
	trusting := other.Client()
	trusting.Transport.(*http.Transport).DialContext = func(ctx context.Context, _, _ string) (net.Conn, error) {
		return new(net.Dialer).DialContext(ctx, "tcp", other.Listener.Addr().String())
	}
	fails["another computer's certificate"] = get(trusting, "https://"+nas+"/queue")
	_, fails["another computer's certificate, asked for by address"] = (&tls.Dialer{Config: &tls.Config{ServerName: "192.0.2.7", RootCAs: trusting.Transport.(*http.Transport).TLSClientConfig.RootCAs, MinVersion: tls.VersionTLS12}}).
		DialContext(t.Context(), "tcp", other.Listener.Addr().String())

	log, kept := linetest.New()
	for what, err := range fails {
		if err == nil {
			t.Errorf("%s: no error", what)
			continue
		}
		said := err.Error()
		if !strings.Contains(said, "127.0.0.1") && !strings.Contains(said, "rosalind") && !strings.Contains(said, "192.0.2.7") {
			t.Errorf("%s: %q names nothing, so it tests nothing", what, said)
		}
		log.Warn("could not reach it", "err", fmt.Errorf("asking: %w", err))
		texts := kept.Texts()
		text := texts[len(texts)-1]
		for _, bad := range []string{"127.0.0.1", "192.0.2.7", "::1", "rosalind", "example", "abc123", "api/v3"} {
			if strings.Contains(text, bad) {
				t.Errorf("%s: %q is kept as %q", what, said, text)
			}
		}
		if !strings.Contains(text, "at home") && !strings.Contains(text, "away") {
			t.Errorf("%s: nothing says where in %q", what, text)
		}
	}
}
