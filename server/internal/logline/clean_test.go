package logline

import (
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
		"": "",
	} {
		if got := Clean(in); got != want {
			t.Errorf("Clean(%q) = %q, want %q", in, got, want)
		}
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
				got := l.Nameless([]string{"Rosalind"})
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
	names := []string{"Robin", "play", "Jo Ann", "Z"}
	for _, c := range []struct{ msg, rest, want string }{
		{"play started", " by Robin", "play started by someone"},
		{"could not read", " file=Robin's list.mkv", "could not read file=someone's list.mkv"},
		{"could not read", " err=ROBIN said no", "could not read err=someone said no"},
		{"could not read", " file=Robinson.mkv", "could not read file=Robinson.mkv"},
		{"told", " who=jo ann, Z", "told who=someone, Z"},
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
