package logline

import (
	"log/slog"
	"strings"
	"testing"
)

// A token as a sign-in, a workers key or the log's own has: long, letters
// and digits.
const aToken = "3f9c0a7be1d24c5a8b6f0e9d7c3a5b1f2e4d6c8a0b9f7e5d3c1a2b4d6f8e0a9c"

func TestClean(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"segment served to 192.168.1.20:51234":                      "segment served to at home",
		"client [2001:db8::1]:443 asked":                            "client away asked",
		"from 203.0.113.9":                                          "from away",
		"dial tcp 10.0.0.4:445: connect: refused":                   "dial tcp at home: connect: refused",
		"reached movie-box.local:8096, then left":                   "reached at home, then left",
		"through box.tail1234.ts.net":                               "through away",
		"GET /api/files/3/hls/seg-4.m4s?access_token=abc123 done":   "GET seg-4.m4s done",
		"path=/srv/media/Movies/Lantern Bay.mkv":                    "path=Lantern Bay.mkv",
		"open /srv/My Films/Lantern Bay (2019)/Lantern Bay.mkv: no": "open Lantern Bay.mkv: no",
		"token=abc123 apikey=xyz kept=yes":                          "token=… apikey=… kept=yes",
		"url=https://example.invalid/x?y=1":                         "url=…",
		`input C:\Media\Lantern.mkv opened`:                         "input Lantern.mkv opened",
		`share \\nas\films\Lantern.mkv gone`:                        "share Lantern.mkv gone",
		"opening '/srv/media/Movies/Lantern Bay (2019).mkv' failed": "opening 'Lantern Bay (2019).mkv' failed",
		"GET 'https://tmdb.invalid/3/movie/7?api_key=abc' failed":   "GET '7' failed",
		"opening '/api/files/3/stream?profile=a b' failed":          "opening 'stream' failed",
		"frame=  240 fps= 48 q=28.0 speed=1.9x":                     "frame= 240 fps= 48 q=28.0 speed=1.9x",
		"Authorization: Bearer abc.def-123 refused":                 "Authorization: Bearer … refused",
		"it sent " + aToken + " twice":                              "it sent … twice",
		"asked https://tmdb.invalid/3/movie/7?api_key=" + aToken:    "asked 7",
		"session 0c1d2e3f405162738495a6b7c8d9e0f1 began":            "session 0c1d2e3f405162738495a6b7c8d9e0f1 began",
		// An address wherever in a word it is, with what belongs to it.
		`Get "queue": read tcp 192.168.1.5:52345->192.168.1.9:8989: read: connection reset by peer`: `Get "queue": read tcp at home->at home: read: connection reset by peer`,
		"dial tcp [2001:db8::7]:443: connect: refused":                                              "dial tcp away: connect: refused",
		"[203.0.113.5/32 127.0.0.0/8]":                                                              "[away at home]",
		"[2001:db8::/32 fe80::1%en0]":                                                               "[away at home]",
		"1.2.3.4,5.6.7.8 1.2.3.4.5 v1.2.3.4":                                                        "away,away 1.2.3.4.5 v1.2.3.4",
		"for=192.168.1.5;proto=http":                                                                "for=at home;proto=http",
		"at 1:02:03 of 2:10:00":                                                                     "at 1:02:03 of 2:10:00",
		// A computer's name where an error says one, with a port, or as
		// names on the internet are made.
		"dial tcp: lookup nas.films.example on 192.168.1.1:53: no such host":                 "dial tcp: lookup away on at home: no such host",
		"dial tcp: lookup nas on 127.0.0.11:53: no such host":                                "dial tcp: lookup at home on at home: no such host",
		"x509: certificate is valid for nas.films.example, notes.films.example, not nas":     "x509: certificate is valid for away, away, not at home",
		"x509: certificate is not valid for any names, but wanted to match nas":              "x509: certificate is not valid for any names, but wanted to match at home",
		"films.synology.me:5001 or nas.films.example at my-nas:445, frame:1280 in vod.go:83": "away or away at at home, frame:1280 in vod.go:83",
		`\\nas or \\192.168.1.5 or //nas, nas.films.example:/volume1/films`:                  "at home or at home or at home, away:films",
		// Whoever it is of.
		"robin@films.example, <jo@films.example> and jo@nas": "someone, <someone> and someone",
		"modernc.org/sqlite@v1.39.1 at 1080p@60":             "modernc.org/sqlite@v1.39.1 at 1080p@60",
		// A secret by what it is called.
		`X-Plex-Token: abc1, x-api-key:abc1 token: Abc1 a=1;token=abc1`: "X-Plex-Token: … token: … a=1;token=…",
		`{"token":"abc1","n":3} {\"api_key\": \"abc1\"}`:                `{"token":"…","n":3} {"api_key":"…"}`,
		"Authorization: Basic YWJjMTpk refused":                         "Authorization: Basic … refused",
		"Cookie: a=abc1; b=c refused":                                   "Cookie: … refused",
		"could not read the token: unexpected end":                      "could not read the token: unexpected end",
		"": "",
	} {
		if got := Clean(in); got != want {
			t.Errorf("Clean(%q) = %q, want %q", in, got, want)
		}
	}
}

// A line has nothing in it that can't be seen, in which more could be said to
// whoever reads it by machine than to the admin who gave it to them; nor does
// such a character keep an address or a name from being found.
func TestCleanLeavesNothingUnseen(t *testing.T) {
	t.Parallel()
	unseen := []rune{0xad, 0x34f, 0x61c, 0x115f, 0x1160, 0x17b4, 0x17b5, 0x180b, 0x180e, 0x200b, 0x200d, 0x200f, 0x202e, 0x2060, 0x2065, 0x206f, 0x2800, 0x3164, 0xfeff, 0xffa0, 0xfff0, 0xe0001, 0xe0041, 0xe0fff}
	for r := rune(0xfe00); r <= 0xfe0f; r++ {
		unseen = append(unseen, r)
	}
	for r := rune(0xe0100); r <= 0xe01ef; r++ {
		unseen = append(unseen, r)
	}
	names := NamesOf([]string{"Rosalind"}, nil, nil)
	for _, r := range unseen {
		c := &taker{}
		slog.New(Wrap(slog.DiscardHandler, c)).Info("x", "said", Brief("a"+string(r)+"b 192.168"+string(r)+".7.31 Rosa"+string(r)+"lind"))
		if got, want := c.lines[0].Nameless(names), `x said="ab at home someone"`; got != want {
			t.Errorf("with %U: %q, want %q", r, got, want)
		}
	}
	if s := "für 日本 Ő ا 👍 — “x”"; Clean(s) != s {
		t.Errorf("%q becomes %q", s, Clean(s))
	}
}

// secrets are what no kept line may hold, each written the ways a line
// can hold it: in an attribute's name, in its value, in quoted text and in
// an address.
var secrets = map[string][]string{
	"address": {"192.168.7.31", "203.0.113.77", "2001:db8::77"},
	"path":    {"/srv/private-films/", `D:\private-films\`},
	"query":   {"?profile=private-query", "&access_token=private-query"},
	"token":   {aToken, "wmm_log_" + aToken},
	"name":    {"Rosalind"},
}

func TestCleanLeavesNothingSecret(t *testing.T) {
	t.Parallel()
	l := Line{Msg: "the server said"}
	for kind, values := range secrets {
		for _, v := range values {
			for _, in := range []string{
				"value " + v + " end", "value=" + v + " end", `said "` + v + `" end`, "said '" + v + "' end", "(" + v + ")", v + ",", v + ": refused",
				"https://box.invalid/api/files/3/stream?access_token=" + v, "https://box.invalid:8443/a?b=" + v + "&c=1", "GET /api/x?y=" + v,
			} {
				if kind == "path" && strings.Contains(in, "?") || kind == "query" && !strings.Contains(in, "/") {
					continue // a path in a query goes with it; a query needs an address
				}
				if kind == "query" {
					in = strings.Replace(in, v, "", 1) // built below
					in = "GET /api/files/3/stream" + v + " " + in
				}
				l.Text = l.Msg + " " + Clean(in)
				got := l.Nameless(NamesOf([]string{"Rosalind"}, nil, nil))
				for _, bad := range []string{"192.168.7.31", "203.0.113.77", "db8::77", "private-films/", `private-films\`, "private-query", aToken[:20], "Rosalind"} {
					if strings.Contains(got, bad) {
						t.Errorf("%s: %q is kept as %q", kind, in, got)
					}
				}
			}
		}
	}
}

func TestNameless(t *testing.T) {
	t.Parallel()
	names := NamesOf([]string{"Robin", "play", "Jo", "Jo Ann", "Z", "some"}, nil, nil)
	for _, c := range []struct{ msg, rest, want string }{
		{"play started", " by Robin", "play started by someone"},
		{"could not read", " file=Robin's list.mkv", "could not read file=someone's list.mkv"},
		{"could not read", " err=ROBIN said no", "could not read err=someone said no"},
		{"could not read", " file=Robinson.mkv", "could not read file=Robinson.mkv"},
		{"told", " who=jo ann, Z", "told who=someone, Z"},
		// The longest name first, and what stands in for one is no name.
		{"told", " who=Jo Ann and Jo, not Jo-Ann's, Joan or Banjo", "told who=someone and someone, not someone-Ann's, Joan or Banjo"},
		{"told", " who=some", "told who=someone"},
	} {
		l := Line{Msg: c.msg, Text: c.msg + c.rest}
		if got := l.Nameless(names); got != c.want {
			t.Errorf("%q = %q, want %q", l.Text, got, c.want)
		}
	}
}

func TestClip(t *testing.T) {
	t.Parallel()
	if got := Clip("short", 10); got != "short" {
		t.Error(got)
	}
	if got := Clip("ééééé", 8); got != "éé…" || len(got) > 8 {
		t.Errorf("%q", got)
	}
}
