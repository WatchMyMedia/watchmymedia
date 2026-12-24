package logline

import (
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"
)

// special are the characters the cleaner looks for, each as in says it.
func special(in ...string) []string {
	var units []string
	for c := range strings.SplitSeq(`, ; . : / \ @ [ ] ( ) { } < > " ' “ = & ? % | - _ #`, " ") {
		for _, in := range in {
			units = append(units, fmt.Sprintf(in, c))
		}
	}
	return append(units, "eyJ", `{"a":`, `{"token":`, `["`, "map[a:", "123 ", "/a b", "at ", "token: ", "%2525", `{"name":"key","value":`)
}

func long(unit string, n int) string { return strings.Repeat(unit, n/len(unit)+1)[:n] }

// quickest is how long fn takes, the least of a few times: a busy machine
// makes it longer and nothing makes it shorter.
func quickest(fn func()) time.Duration {
	least := time.Hour
	for range 3 {
		start := time.Now()
		fn()
		least = min(least, time.Since(start))
		if least < 20*time.Millisecond {
			break
		}
	}
	return least
}

// Anybody can have a text of any length logged, with a web address as long as
// that. Keeping it takes no longer for it.
func TestLongTextsAreCheap(t *testing.T) {
	if raceEnabled {
		t.Skip("the race detector makes timings meaningless")
	}
	t.Parallel()
	const most = 250 * time.Millisecond
	kept := &taker{}
	log := slog.New(Wrap(slog.DiscardHandler, kept))
	for _, size := range []int{100_000, 1_000_000} {
		for _, unit := range special("%s", "a%s", "a.b%s", "%sa", "1%s", "a=b%s", `"a"%s`, `\"a%s`, "token%s", "a%s ", "%s ", "aa:bb%s", "http:%s") {
			text := long(unit, size)
			if took := quickest(func() { Clean(text) }); took > most {
				t.Fatalf("cleaning %d KB of %q took %v", size/1000, unit, took)
			}
			for _, key := range []string{"err", "path", "server", "channel", "worker", "session", "req_id", "stderr", unit} {
				kept.lines = nil
				if took := quickest(func() { log.Info("logged", key, text) }); took > most {
					t.Fatalf("a line with %d KB of %q as %s took %v", size/1000, unit, key, took)
				}
				for _, l := range kept.lines {
					if n := len(l.Text) + len(l.Session) + len(l.Channel) + len(l.Machine); n > 3*maxText {
						t.Fatalf("a line with %q as %s has %d bytes", unit, key, n)
					}
				}
			}
		}
	}
}

// Nor does the cleaning itself look through what is left of a text again for
// each piece of it: twice the text takes twice as long.
func TestCleaningIsLinear(t *testing.T) {
	if raceEnabled {
		t.Skip("the race detector makes timings meaningless")
	}
	t.Parallel()
	const most = 2 * time.Second
	for _, unit := range special("%s", "a.b%s", `"a"%s`) {
		text := long(unit, 100_000)
		if took := quickest(func() { cleanText(text, inText) }); took > most {
			t.Errorf("100 KB of %q took %v", unit, took)
		}
	}
}

// BenchmarkClean is what a long line costs, and one longer than is kept.
func BenchmarkClean(b *testing.B) {
	for _, c := range []struct{ name, unit string }{{"commas", "a.b,"}, {"paths", "/srv/films/Lantern Bay.mkv, "}, {"json", `{"a":"b","c":["d"]},`}} {
		for _, n := range []int{2000, 1_000_000} {
			text := long(c.unit, n)
			b.Run(fmt.Sprintf("%s/%d", c.name, n), func(b *testing.B) {
				b.ReportAllocs()
				for b.Loop() {
					Clean(text)
				}
			})
		}
	}
}
