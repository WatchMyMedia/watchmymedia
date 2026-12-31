package subsync

import (
	"math"
	"math/rand/v2"
	"slices"
	"testing"
)

// lines makes the starts of a film's lines: talk in scenes, with pauses.
func lines(seed uint64, length int64) []int64 {
	r := rand.New(rand.NewPCG(seed, 1))
	var out []int64
	for t := int64(40_000); t < length-120_000; {
		out = append(out, t)
		t += 1200 + int64(r.ExpFloat64()*2200)
		if r.Float64() < 0.02 {
			t += int64(r.Float64() * 60_000)
		}
	}
	return out
}

// noisy is the same talk as another track or detector has it: most lines, a
// little off, and some of its own.
func noisy(in []int64, seed uint64, keep, extra, off float64) []int64 {
	r := rand.New(rand.NewPCG(seed, 2))
	var out []int64
	for _, t := range in {
		if r.Float64() < keep {
			out = append(out, t+int64(r.NormFloat64()*off))
		}
		if r.Float64() < extra {
			out = append(out, t+int64(r.Float64()*8000))
		}
	}
	slices.Sort(out)
	return out
}

const film = 6_600_000

func whole(n int64) []Span { return []Span{{0, n}} }

// worst is the 95th-percentile distance of the corrected lines from the truth.
func worst(t *testing.T, r Result, sub, truth []int64) float64 {
	t.Helper()
	var ds []float64
	for i, s := range sub {
		if truth[i] < 0 {
			continue
		}
		if at, ok := r.At(i, s); ok {
			ds = append(ds, math.Abs(float64(at-truth[i])))
		}
	}
	slices.Sort(ds)
	return ds[len(ds)*95/100]
}

func TestCheck(t *testing.T) {
	truth := lines(1, film)
	shift := func(by int64) []int64 {
		out := make([]int64, len(truth))
		for i, s := range truth {
			out[i] = s + by
		}
		return out
	}
	at := func(speed float64, by int64) []int64 {
		out := make([]int64, len(truth))
		for i, s := range truth {
			out[i] = int64(float64(s)*speed) + by
		}
		return out
	}
	tests := []struct {
		name    string
		sub     []int64
		want    Answer
		speed   float64
		stretch int
	}{
		{"as it is", truth, InStep, 1, 1},
		{"late", shift(2000), Corrected, 1, 1},
		{"early by a lot", shift(-30_000), Corrected, 1, 1},
		{"25 frames a second", at(23.976/25, 0), Corrected, 25 / 23.976, 1},
		{"25 frames and late", at(24.0/25, 7000), Corrected, 25.0 / 24, 1},
		{"24 for 23.976", at(23.976/24, 0), Corrected, 24 / 23.976, 1},
		{"another film", lines(9, film), NotThis, 1, 0},
		{"a few lines", truth[:15], NotSure, 1, 0},
	}
	for _, ref := range []struct {
		name   string
		events []int64
		kind   Kind
	}{
		{"lines", noisy(truth, 3, 0.9, 0.1, 60), Lines},
		{"speech", noisy(truth, 4, 0.6, 0.5, 120), Speech},
	} {
		for _, tt := range tests {
			t.Run(ref.name+"/"+tt.name, func(t *testing.T) {
				r := Check(tt.sub, ref.events, whole(film), ref.kind)
				if r.Answer != tt.want {
					t.Fatalf("answer %q (%d of %d parts), want %q", r.Answer, r.Good, r.Judged, tt.want)
				}
				if tt.want != InStep && tt.want != Corrected {
					return
				}
				if math.Abs(r.Speed-tt.speed) > 1e-6 || len(r.Stretches) != tt.stretch {
					t.Errorf("speed %.5f, %d stretches; want %.5f, %d", r.Speed, len(r.Stretches), tt.speed, tt.stretch)
				}
				if w := worst(t, r, tt.sub, truth); w > 150 {
					t.Errorf("lines are up to %.0f ms out", w)
				}
			})
		}
	}
}

// A subtitle made for a cut without one scene, and for one with a scene more.
func TestCheckCuts(t *testing.T) {
	truth := lines(5, film)
	ref := noisy(truth, 6, 0.9, 0.1, 60)
	var without, withoutTruth []int64
	for _, s := range truth {
		switch {
		case s < 2_000_000:
			without, withoutTruth = append(without, s), append(withoutTruth, s)
		case s >= 2_090_000:
			without, withoutTruth = append(without, s-90_000), append(withoutTruth, s)
		}
	}
	var with, withTruth []int64
	for _, s := range truth {
		if s >= 3_000_000 {
			break
		}
		with, withTruth = append(with, s), append(withTruth, s)
	}
	for _, s := range lines(8, 300_000) {
		if s < 40_000+90_000 {
			with, withTruth = append(with, 3_000_000+s-40_000), append(withTruth, -1)
		}
	}
	for _, s := range truth {
		if s >= 3_000_000 {
			with, withTruth = append(with, s+90_000), append(withTruth, s)
		}
	}
	for _, tt := range []struct {
		name       string
		sub, truth []int64
		drops      bool
	}{{"a scene the subtitle lacks", without, withoutTruth, false}, {"a scene the file lacks", with, withTruth, true}} {
		t.Run(tt.name, func(t *testing.T) {
			r := Check(tt.sub, ref, whole(film), Lines)
			if r.Answer != Corrected || len(r.Stretches) != 2 {
				t.Fatalf("answer %q with %d stretches", r.Answer, len(r.Stretches))
			}
			if w := worst(t, r, tt.sub, tt.truth); w > 150 {
				t.Errorf("lines are up to %.0f ms out", w)
			}
			if got := len(r.Dropped) > 0; got != tt.drops {
				t.Errorf("dropped %v", r.Dropped)
			}
		})
	}
}

func TestCheckSampledReadsLittle(t *testing.T) {
	truth := lines(12, film)
	ref := noisy(truth, 13, 0.6, 0.5, 120)
	read := func(s Span) []int64 {
		lo, _ := slices.BinarySearch(ref, s.From)
		hi, _ := slices.BinarySearch(ref, s.To)
		return ref[lo:hi]
	}
	late := make([]int64, len(truth))
	for i, s := range truth {
		late[i] = s + 7000
	}
	r := CheckSampled(late, film, Sampling{Window: 240_000, Most: 0.34}, Speech, read)
	if r.Answer != Corrected || len(r.Stretches) != 1 || r.Read != 3*240_000 {
		t.Fatalf("answer %q, %d stretches, %d s read", r.Answer, len(r.Stretches), r.Read/1000)
	}
	if w := worst(t, r, late, truth); w > 150 {
		t.Errorf("lines are up to %.0f ms out", w)
	}
}

// BenchmarkCheck times a check of a feature film's subtitle, about 1,600
// lines, which runs while the film is starting.
func BenchmarkCheck(b *testing.B) {
	truth := lines(1, film)
	ref := noisy(truth, 3, 0.9, 0.1, 60)
	slow := make([]int64, len(truth))
	for i, s := range truth {
		slow[i] = int64(float64(s) * 23.976 / 25)
	}
	for _, c := range []struct {
		name string
		sub  []int64
	}{{"in step", truth}, {"another frame rate", slow}, {"another film", lines(9, film)}} {
		b.Run(c.name, func(b *testing.B) {
			for b.Loop() {
				Check(c.sub, ref, whole(film), Lines)
			}
			b.ReportMetric(float64(len(c.sub)), "lines")
		})
	}
}
