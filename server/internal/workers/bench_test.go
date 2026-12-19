package workers

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"watchmymedia/server/internal/db/dbtest"
	"watchmymedia/server/internal/playback"
	"watchmymedia/server/internal/probe"
)

// What workers cost a server's requests and plays. Without a key, a
// request outside the workers' routes and a play's placement read one flag
// in memory; with workers, a play's placement ranks each kind of worker
// once and reads nothing from the database.
//
//	go test ./internal/workers -run '^$' -bench . -benchmem

// keyless is a server with no workers key, as most are.
func keyless(b *testing.B) *Server {
	b.Helper()
	_, q := dbtest.Open(b)
	keys, err := NewKeyring(context.Background(), q, "")
	if err != nil {
		b.Fatal(err)
	}
	s, err := NewServer(context.Background(), Options{Keys: keys, Queries: q})
	if err != nil {
		b.Fatal(err)
	}
	return s
}

func BenchmarkFront(b *testing.B) {
	rest := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	req := httptest.NewRequest(http.MethodGet, "/api/items/1/playback", nil)
	b.Run("router alone", func(b *testing.B) {
		for b.Loop() {
			rest.ServeHTTP(httptest.NewRecorder(), req)
		}
	})
	s := keyless(b)
	front := Front(rest, s, s.keys.Any)
	b.Run("behind Front, no key", func(b *testing.B) {
		for b.Loop() {
			front.ServeHTTP(httptest.NewRecorder(), req)
		}
	})
}

func BenchmarkPlace(b *testing.B) {
	info := &probe.MediaInfo{Container: "matroska", DurationMs: 7_200_000,
		Video: []probe.VideoStream{{Index: 0, Codec: "hevc", Width: 3840, Height: 2160, FrameRate: 23.976, BitDepth: 10, HDR: "hdr10"}},
		Audio: []probe.AudioStream{{Index: 1, Codec: "eac3", Channels: 6}}}
	req := playback.Request{Profile: convertTo}
	decides := 0
	rank := func(c playback.Capabilities) int {
		decides++
		return playback.Fidelity(playback.Decide(info, ".mkv", req, nil, c))
	}
	play := playback.Play{Rank: rank, Here: func() bool { return true }}
	b.Run("no key", func(b *testing.B) {
		s := keyless(b)
		for b.Loop() {
			if place, _ := s.Place(context.Background(), play); place != nil {
				b.Fatal("placed")
			}
		}
	})
	for _, n := range []int{1, 4, 16} {
		b.Run(fmt.Sprintf("%d workers of 2 kinds", n), func(b *testing.B) {
			_, q := dbtest.Open(b)
			keys, err := NewKeyring(context.Background(), q, testKey)
			if err != nil {
				b.Fatal(err)
			}
			s, err := NewServer(context.Background(), Options{Keys: keys, Queries: q, Version: "test"})
			if err != nil {
				b.Fatal(err)
			}
			cpu := playback.Capabilities{Encoder: "libx264", HEVCEncoder: "libx265", HWAccel: "software", LibASS: true}
			for i := range n {
				caps := nvenc
				if i%2 == 1 {
					caps = cpu
				}
				token := newToken()
				wk := &worker{s: s, token: token, version: "test", caps: caps, limit: 4,
					settings: workerSettings{allowSoftware: true}, reads: map[string]FolderRead{}}
				name := fmt.Sprint("w", i)
				wk.name.Store(&name)
				s.workers[token] = wk
			}
			decides = 0
			for b.Loop() {
				place, err := s.Place(context.Background(), play)
				if err != nil || place == nil {
					b.Fatal("not placed", err)
				}
				place.Release()
			}
			b.ReportMetric(float64(decides)/float64(b.N), "decides/op")
		})
	}
}
