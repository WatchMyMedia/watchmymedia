package subsync

import (
	"context"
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
	t.Parallel()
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
				r := Check(t.Context(), tt.sub, ref.events, whole(film), ref.kind)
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
	t.Parallel()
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
			r := Check(t.Context(), tt.sub, ref, whole(film), Lines)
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

// Tracks that start many times over in one place: a sign drawn frame by
// frame, a line put up again as it grows, a line that comes word by word and
// a picture that fades in.
type runs struct {
	name  string
	apart func(*rand.Rand) int64 // between the starts of one run
	n     int                    // starts in a run, at most
	signs int                    // runs of their own beside the talk; 0 makes one of every line
}

func between(from, to int64) func(*rand.Rand) int64 {
	return func(r *rand.Rand) int64 { return from + r.Int64N(to-from) }
}

var runKinds = []runs{
	{"three signs", between(41, 43), 20, 3},
	{"fifteen signs", between(41, 43), 20, 15},
	{"lines that grow", between(200, 201), 3, 0},
	{"words", between(180, 450), 8, 0},
	{"slow words", between(400, 900), 8, 0},
	{"fades", between(41, 43), 8, 0},
}

// signs are where a film of this length has some, and how long each is.
func (k runs) places(r *rand.Rand, length int64) (at []int64, n []int) {
	for range k.signs {
		at, n = append(at, r.Int64N(length-10_000)), append(n, 2+r.IntN(k.n-1))
	}
	return at, n
}

func (k runs) of(r *rand.Rand, talk, at []int64, n []int) []int64 {
	out := slices.Clone(talk)
	if k.signs == 0 {
		at = talk
	}
	for i, t := range at {
		starts, end := k.n, int64(math.MaxInt64)
		if k.signs > 0 {
			starts = n[i]
		} else if i+1 < len(at) {
			end = at[i+1]
		}
		for range starts - 1 {
			if t += k.apart(r); t >= end {
				break
			}
			out = append(out, t)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func TestFirsts(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct{ in, want []int64 }{
		{nil, nil},
		{[]int64{100}, []int64{100}},
		{[]int64{0, 499, 998, 1498}, []int64{0, 1498}}, // one run, however long it gets
		{[]int64{1000, 1500, 2000}, []int64{1000, 1500, 2000}},
		{[]int64{7000, 7042, 7083, 9000, 9100}, []int64{7000, 9000}},
	} {
		if got := Firsts(tt.in); !slices.Equal(got, tt.want) {
			t.Errorf("Firsts(%v) = %v, want %v", tt.in, got, tt.want)
		}
	}
}

// Two films that have nothing to do with each other, with such runs in both:
// brought onto each other they are dozens of lines that agree, and prove
// nothing.
func TestRunsAreNoProof(t *testing.T) {
	t.Parallel()
	seeds := uint64(60)
	if testing.Short() {
		seeds = 12
	}
	for _, k := range runKinds {
		for _, minutes := range []int64{5, 10} {
			length, wrong := minutes*60_000, 0
			for seed := range seeds {
				r := rand.New(rand.NewPCG(seed, 77))
				track := func(talk uint64) []int64 {
					at, n := k.places(r, length)
					return k.of(r, lines(talk, length+100_000), at, n)
				}
				if a := Check(t.Context(), track(2*seed+1000), track(2*seed+1001), whole(length), Lines); a.Answer == Corrected || a.Answer == InStep {
					wrong++
				}
			}
			if wrong > 0 {
				t.Errorf("%s, %d minutes: %d of %d subtitles of another film were taken for this one's", k.name, minutes, wrong, seeds)
			}
		}
	}
}

// And a subtitle that is 3 s late, with such runs in both or in the track it
// is compared with, is one that is 3 s late.
func TestRunsHideNothing(t *testing.T) {
	t.Parallel()
	for _, k := range runKinds {
		if k.name == "slow words" {
			continue // most of what starts in the film is then no line of the subtitle
		}
		const length, seeds = 22 * 60_000, 12
		right := 0
		for seed := range uint64(seeds) {
			r := rand.New(rand.NewPCG(seed, 78))
			talk := lines(seed+1, length+100_000)
			at, n := k.places(r, length)
			ref := k.of(r, noisy(talk, seed, 0.95, 0.05, 40), at, n)
			sub := talk
			if k.signs > 0 {
				sub = k.of(r, talk, at, n)
			}
			late := make([]int64, len(sub))
			for i, s := range sub {
				late[i] = s + 3000
			}
			a := Check(t.Context(), late, ref, whole(length), Lines)
			if a.Answer == Corrected && a.Speed == 1 && len(a.Stretches) == 1 && len(a.Dropped) == 0 && math.Abs(a.Stretches[0].Shift+3000) < 100 {
				right++
			}
		}
		if right < seeds {
			t.Errorf("%s: %d of %d put right", k.name, right, seeds)
		}
	}
}

// In a few minutes of film the lines don't say which of two speeds a
// thousandth apart is theirs, unless they are timed very well: the wrong one
// put the ends of a few in a hundred up to 0.4 s out. Then it isn't sure.
func TestShortFilms(t *testing.T) {
	t.Parallel()
	for _, off := range []float64{40, 120} {
		sure := 0
		for seed := range uint64(100) {
			const length = 6 * 60_000
			talk := lines(seed+1, length+100_000)
			late := make([]int64, len(talk))
			for i, s := range talk {
				late[i] = s + 3000
			}
			a := Check(t.Context(), late, noisy(talk, seed, 0.75, 0.3, off), whole(length), Lines)
			if a.Answer != Corrected || len(a.Stretches) != 1 {
				continue
			}
			sure++
			for _, at := range []float64{3000, length} {
				if out := math.Abs(at*a.Speed + a.Stretches[0].Shift - (at - 3000)); out > 200 {
					t.Errorf("lines %.0f ms loose, film %d: %.0f ms out at %.0f s, at speed %.4f", off, seed, out, at/1000, a.Speed)
				}
			}
		}
		if off == 40 && sure < 90 {
			t.Errorf("sure of only %d of 100 short films with well-timed lines", sure)
		}
	}
}

// The answer speaks of the lines as they were given, runs and all.
func TestCutWithRuns(t *testing.T) {
	t.Parallel()
	truth := lines(5, film)
	ref := noisy(truth, 6, 0.9, 0.1, 60)
	var sub, want []int64
	for _, s := range truth {
		by := int64(0)
		if s >= 2_000_000 {
			by = 90_000
		}
		if s >= 2_000_000 && s < 2_090_000 {
			continue
		}
		for i := range int64(3) {
			sub, want = append(sub, s-by+i*150), append(want, s+i*150)
		}
	}
	r := Check(t.Context(), sub, ref, whole(film), Lines)
	if r.Answer != Corrected || len(r.Stretches) != 2 {
		t.Fatalf("answer %q with %d stretches", r.Answer, len(r.Stretches))
	}
	if w := worst(t, r, sub, want); w > 150 {
		t.Errorf("lines are up to %.0f ms out", w)
	}
}

// ending is a context that ends after it was looked at so many times.
type ending struct {
	context.Context
	looks, after int
}

func (c *ending) Err() error {
	if c.looks++; c.looks > c.after {
		return context.Canceled
	}
	return nil
}

// A server that shuts down doesn't wait for a check, wherever it is.
func TestCheckStops(t *testing.T) {
	t.Parallel()
	truth := lines(1, film)
	all := &ending{Context: t.Context(), after: math.MaxInt}
	if r := Check(all, truth, truth, whole(film), Lines); r.Answer != InStep || all.looks < 100 {
		t.Fatalf("answer %q after %d looks at the context", r.Answer, all.looks)
	}
	for _, after := range []int{0, 1, all.looks / 2, all.looks - 1} {
		ctx := &ending{Context: t.Context(), after: after}
		if r := Check(ctx, truth, truth, whole(film), Lines); r.Answer != NotSure {
			t.Errorf("answer %q though it was stopped at %d of %d", r.Answer, after, all.looks)
		}
		// Each speed left finds out for itself.
		if more := ctx.looks - after; more > 2*len(speeds) {
			t.Errorf("stopped at %d of %d, it went on for %d more", after, all.looks, more)
		}
	}
}

// The work grows with the square of the lines, so there is a most.
func TestTooMuchToCheck(t *testing.T) {
	t.Parallel()
	long := lines(1, 2*mostParts*Lines.Part)
	upTo := func(n int) ([]int64, []Span) { return long[:n], whole(long[n-1] + 1) }
	some, length := upTo(mostLines / 5)
	if r := Check(t.Context(), some, some, length, Lines); r.Answer != InStep {
		t.Fatalf("%d lines: %q", len(some), r.Answer)
	}
	many, _ := upTo(mostLines + 1)
	var sparse []int64 // six to a part
	for i := range int64(6 * (mostParts + 1)) {
		sparse = append(sparse, i*Lines.Part/6)
	}
	for _, c := range []struct {
		name        string
		sub, events []int64
		known       []Span
	}{
		{"lines", many, some, length},
		{"events", some, many, length},
		{"hours", sparse, sparse, whole((mostParts + 1) * Lines.Part)},
	} {
		ctx := &ending{Context: t.Context(), after: math.MaxInt}
		if r := Check(ctx, c.sub, c.events, c.known, Lines); r.Answer != NotSure || ctx.looks > 0 {
			t.Errorf("too many %s: %q, after %d looks at the context", c.name, r.Answer, ctx.looks)
		}
	}
}

func TestCheckSampledReadsLittle(t *testing.T) {
	t.Parallel()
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
	r := CheckSampled(t.Context(), late, film, Sampling{Window: 240_000, Most: 0.34}, Speech, read)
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
				Check(b.Context(), c.sub, ref, whole(film), Lines)
			}
			b.ReportMetric(float64(len(c.sub)), "lines")
		})
	}
	// The most it takes on.
	long := lines(1, mostParts*Lines.Part)
	long = long[:min(len(long), mostLines)]
	b.Run("the most there may be", func(b *testing.B) {
		for b.Loop() {
			Check(b.Context(), long, long, whole(long[len(long)-1]+1), Lines)
		}
		b.ReportMetric(float64(len(long)), "lines")
	})
}
