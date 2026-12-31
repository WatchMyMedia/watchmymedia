// Command subsyncmeasure runs subsync over real tracks and prints how often
// each kind of damage is put right. It ships nowhere.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"maps"
	"math"
	"math/rand/v2"
	"os"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"watchmymedia/server/internal/subsync"
)

type track struct {
	Index  int     `json:"index"`
	Lang   string  `json:"lang"`
	Title  string  `json:"title"`
	Starts []int64 `json:"starts"`
}

type file struct {
	ID     int     `json:"id"`
	Lib    int     `json:"lib"`
	Path   string  `json:"path"`
	Dur    int64   `json:"dur"`
	Ch     int     `json:"ch"`
	Alang  string  `json:"alang"`
	Tracks []track `json:"tracks"`
	// Events by detector, for speech runs.
	Events map[string][]int64 `json:"events"`
	// A subtitle as it was found, with where each of its lines belongs
	// (-1: not known) and what it can be compared with, for -found.
	Sub   []int64            `json:"sub"`
	Truth []int64            `json:"truth"`
	Refs  map[string][]int64 `json:"refs"`
}

// found checks subtitles as they were found, one line each.
func found(files []file, bias int64) {
	for _, f := range files {
		for _, name := range slices.Sorted(maps.Keys(f.Refs)) {
			k := subsync.Lines
			if strings.HasPrefix(name, "speech") {
				k = subsync.Speech
				k.Bias = bias
			}
			r := subsync.Check(context.Background(), f.Sub, f.Refs[name], []subsync.Span{{From: 0, To: f.Dur}}, k)
			t := try{sub: f.Sub, truth: f.Truth}
			med, p95, before, worse := judge(t, r)
			fmt.Printf("%d %-16s %-12s before %8.0f after %8.0f p95 %8.0f worse %-5v parts %d/%d stretches %d speed %.4f\n", f.ID, name, r.Answer, before, med, p95, worse, r.Good, r.Judged, len(r.Stretches), r.Speed)
		}
	}
}

// try is a damaged subtitle and where each of its lines belongs (-1: nowhere).
type try struct {
	class  string
	name   string
	sub    []int64
	truth  []int64
	cuts   []int64 // in the file's time
	belong bool
}

func damage(b []int64, dur int64, others [][]int64, r *rand.Rand) []try {
	var out []try
	move := func(class, name string, speed float64, by int64) {
		s := make([]int64, 0, len(b))
		tr := make([]int64, 0, len(b))
		for _, t := range b {
			if v := int64(math.Round(float64(t)/speed)) + by; v >= 0 {
				s, tr = append(s, v), append(tr, t)
			}
		}
		out = append(out, try{class: class, name: name, sub: s, truth: tr, belong: true})
	}
	move("in step", "in step", 1, 0)
	for _, by := range []int64{500, 2000, 7000, 30000} {
		name := "shift"
		if by == 500 {
			name = "shift 0.5 s"
		}
		move(name, fmt.Sprintf("+%d", by), 1, by)
		move(name, fmt.Sprintf("-%d", by), 1, -by)
	}
	for i, sp := range []float64{25 / 23.976, 23.976 / 25, 25.0 / 24, 24.0 / 25, 24 / 23.976, 23.976 / 24} {
		class := "speed 25"
		if i >= 4 {
			class = "speed 24/23.976"
		}
		move(class, fmt.Sprintf("x%.4f", sp), sp, 0)
		move(class, fmt.Sprintf("x%.4f+3300", sp), sp, 3300)
	}
	for n := 1; n <= 3; n++ {
		for range 2 {
			var at []int64
			for tries := 0; len(at) < n && tries < 200; tries++ {
				c := dur/12 + r.Int64N(dur*10/12)
				if !slices.ContainsFunc(at, func(o int64) bool { return max(o-c, c-o) < max(dur/12, 200_000) }) {
					at = append(at, c)
				}
			}
			slices.Sort(at)
			if len(at) < n {
				continue
			}
			t := try{class: fmt.Sprintf("%d cut", n), belong: true, cuts: at}
			var by int64
			i := 0
			other := others[0]
			var name strings.Builder
			for _, c := range at {
				for ; i < len(b) && b[i] < c; i++ {
					t.sub, t.truth = append(t.sub, b[i]+by), append(t.truth, b[i])
				}
				l := 30_000 + r.Int64N(150_000)
				if r.IntN(2) == 0 { // the subtitle's cut has no such scene
					fmt.Fprintf(&name, " -%ds@%d", l/1000, c/1000)
					t.cuts = append(t.cuts, c+l)
					for ; i < len(b) && b[i] < c+l; i++ {
					}
					by -= l
				} else { // the subtitle's cut has a scene the file lacks
					fmt.Fprintf(&name, " +%ds@%d", l/1000, c/1000)
					from := r.IntN(max(len(other)/2, 1))
					for _, o := range other[from:] {
						if o-other[from] >= l {
							break
						}
						t.sub, t.truth = append(t.sub, c+by+o-other[from]), append(t.truth, -1)
					}
					by += l
				}
			}
			for ; i < len(b); i++ {
				t.sub, t.truth = append(t.sub, b[i]+by), append(t.truth, b[i])
			}
			t.name = name.String()
			out = append(out, t)
		}
	}
	for i, o := range others {
		out = append(out, try{class: "wrong title", name: fmt.Sprint("other", i), sub: o, belong: false})
	}
	return out
}

type outcome struct {
	key    string
	class  string
	file   int
	name   string
	answer subsync.Answer
	med    float64
	p95    float64
	before float64 // the median before
	worse  bool
	took   time.Duration
	read   float64
	good   string
	fit    float64
	score  float64
	parts  int
	agree  int
}

func judge(t try, r subsync.Result) (med, p95, before float64, worse bool) {
	var ds, bs []float64
	worseN := 0
	for i, s := range t.sub {
		if t.truth == nil || t.truth[i] < 0 {
			continue
		}
		if slices.ContainsFunc(t.cuts, func(c int64) bool { return max(c-t.truth[i], t.truth[i]-c) < 10_000 }) {
			continue
		}
		b := math.Abs(float64(s - t.truth[i]))
		at, ok := r.At(i, s)
		d := math.Abs(float64(at - t.truth[i]))
		if !ok {
			d = 99_999
		}
		ds, bs = append(ds, d), append(bs, b)
		if d > b+300 {
			worseN++
		}
	}
	if len(ds) == 0 {
		return
	}
	n := len(ds)
	slices.Sort(ds)
	slices.Sort(bs)
	return ds[n/2], ds[n*95/100], bs[n/2], worseN*20 > n
}

func main() {
	in := flag.String("in", "", "manifest")
	speech := flag.String("speech", "", "comma-separated detectors; empty compares with text tracks")
	sampled := flag.Bool("sampled", false, "read three stretches first")
	window := flag.Int64("window", 240, "seconds in a stretch")
	most := flag.Float64("most", 0.34, "largest share read")
	bad := flag.Int("bad", 25, "print this many bad ones")
	near := flag.Int64("near", 0, "override Near")
	hit := flag.Float64("hit", 0, "override Hit")
	jump := flag.Float64("jump", 0, "override Jump")
	bias := flag.Int64("bias", 0, "speech bias")
	part := flag.Int64("part", 0, "override Part, seconds")
	quick := flag.Bool("quick", false, "a fifth of the tries")
	asFound := flag.Bool("found", false, "check subtitles as they were found")
	flag.Parse()
	data, err := os.ReadFile(*in)
	if err != nil {
		panic(err)
	}
	var files []file
	if err := json.Unmarshal(data, &files); err != nil {
		panic(err)
	}
	if *asFound {
		found(files, *bias)
		return
	}
	var mu sync.Mutex
	var all []outcome
	var wg sync.WaitGroup
	sem := make(chan struct{}, max(runtime.NumCPU()-3, 1))
	for fi, f := range files {
		wg.Go(func() {
			sem <- struct{}{}
			defer func() { <-sem }()
			rnd := rand.New(rand.NewPCG(uint64(f.ID), 5)) //nolint:gosec // The same damage on every run.
			next, far := files[(fi+1)%len(files)], files[(fi+len(files)/2)%len(files)]
			others := [][]int64{next.Tracks[0].Starts, far.Tracks[0].Starts}
			type ref struct {
				key    string
				events []int64
				sub    track
				kind   subsync.Kind
			}
			var refs []ref
			if *speech == "" {
				a := f.Tracks[0]
				for _, b := range f.Tracks[1:] {
					same := 0
					for _, s := range b.Starts {
						if _, ok := slices.BinarySearch(a.Starts, s); ok {
							same++
						}
					}
					k := "own timing"
					if same*2 > len(b.Starts) {
						k = "copied timing"
					}
					// One track of each sort for a file.
					if !slices.ContainsFunc(refs, func(r ref) bool { return r.key == k }) {
						refs = append(refs, ref{k, a.Starts, b, subsync.Lines})
					}
				}
			} else {
				b := f.Tracks[0]
				for _, t := range f.Tracks {
					if t.Lang == f.Alang {
						b = t
						break
					}
				}
				for d := range strings.SplitSeq(*speech, ",") {
					if ev := f.Events[d]; ev != nil {
						k := subsync.Speech
						k.Bias = *bias
						refs = append(refs, ref{d, ev, b, k})
					}
				}
			}
			for _, rf := range refs {
				if *near > 0 {
					rf.kind.Near = *near
				}
				if *part > 0 {
					rf.kind.Part = *part * 1000
				}
				if *jump > 0 {
					rf.kind.Jump = *jump
				}
				if *hit > 0 {
					rf.kind.Hit = *hit
				}
				rn := rand.New(rand.NewPCG(rnd.Uint64(), 1)) //nolint:gosec // The same damage on every run.
				for _, t := range damage(rf.sub.Starts, f.Dur, others, rn) {
					if *quick && !slices.Contains([]string{"in step", "+7000", "-2000", "x1.0010+3300", "x0.9590", "other0", "other1"}, t.name) && !strings.HasPrefix(t.class, "2") {
						continue
					}
					began := time.Now()
					var r subsync.Result
					if *sampled {
						r = subsync.CheckSampled(context.Background(), t.sub, f.Dur, subsync.Sampling{Window: *window * 1000, Most: *most}, rf.kind, func(s subsync.Span) []int64 {
							lo, _ := slices.BinarySearch(rf.events, s.From)
							hi, _ := slices.BinarySearch(rf.events, s.To)
							return rf.events[lo:hi]
						})
					} else {
						r = subsync.Check(context.Background(), t.sub, rf.events, []subsync.Span{{From: 0, To: f.Dur}}, rf.kind)
					}
					o := outcome{key: rf.key, class: t.class, file: f.ID, name: t.name, answer: r.Answer, took: time.Since(began), read: float64(r.Read) / float64(f.Dur), good: fmt.Sprintf("%d/%d %dst x%.4f", r.Good, r.Judged, len(r.Stretches), r.Speed), fit: r.Fit, score: r.Score, parts: r.Judged, agree: r.Good}
					o.med, o.p95, o.before, o.worse = judge(t, r)
					for _, st := range r.Stretches {
						i := min(st.First, len(t.sub)-1)
						o.good += fmt.Sprintf(" %.0f@%d", st.Shift/1000, t.sub[i]/1000)
					}
					for _, d := range r.Dropped {
						o.good += fmt.Sprintf(" drop %d-%d", t.sub[min(d[0], len(t.sub)-1)]/1000, t.sub[min(d[1], len(t.sub)-1)]/1000)
					}
					mu.Lock()
					all = append(all, o)
					mu.Unlock()
				}
			}
		})
	}
	wg.Wait()
	report(all, *bad)
}

func report(all []outcome, bad int) {
	keys := map[string]bool{}
	for _, o := range all {
		keys[o.key] = true
	}
	order := []string{"in step", "shift 0.5 s", "shift", "speed 25", "speed 24/23.976", "1 cut", "2 cut", "3 cut", "wrong title"}
	var ks []string
	for k := range keys {
		ks = append(ks, k)
	}
	slices.Sort(ks)
	for _, k := range ks {
		fmt.Printf("\n%-16s %-16s %6s %7s %8s %8s %8s %8s %8s %7s %6s\n", k, "", "tries", "right", "p95<.3", "unsure", "none", "wrong>.5", "worse", "ms", "read")
		for _, c := range order {
			var n, right, tight, unsure, none, wrong, worse int
			var took, read float64
			for _, o := range all {
				if o.key != k || o.class != c {
					continue
				}
				n++
				took += float64(o.took.Microseconds()) / 1000
				read += o.read
				switch o.answer {
				case subsync.NotSure:
					unsure++
				case subsync.NotThis:
					none++
				}
				ok := o.answer == subsync.Corrected || o.answer == subsync.InStep
				switch c {
				case "wrong title":
					if ok {
						wrong++
					} else {
						right++
					}
				case "in step":
					if o.med < 100 {
						right++
					}
					if o.p95 < 100 {
						tight++
					}
				default:
					if ok && o.med <= 300 {
						right++
					}
					if ok && o.p95 <= 300 {
						tight++
					}
				}
				if c != "wrong title" && o.answer == subsync.Corrected && o.med > 500 {
					wrong++
				}
				if c != "wrong title" && o.worse {
					worse++
				}
			}
			if n == 0 {
				continue
			}
			pc := func(x int) string { return fmt.Sprintf("%.1f%%", 100*float64(x)/float64(n)) }
			fmt.Printf("%-16s %-16s %6d %7s %8s %8s %8s %8d %8d %7.0f %5.0f%%\n", "", c, n, pc(right), pc(tight), pc(unsure), pc(none), wrong, worse, took/float64(n), 100*read/float64(n))
		}
	}
	for _, k := range ks {
		var wrong, right, wa, ra []float64
		for _, o := range all {
			if o.key == k && o.parts > 0 {
				if o.class == "wrong title" {
					wrong, wa = append(wrong, o.score/float64(o.parts)), append(wa, float64(o.agree)/float64(o.parts))
				} else {
					right, ra = append(right, o.score/float64(o.parts)), append(ra, float64(o.agree)/float64(o.parts))
				}
			}
		}
		for _, v := range [][]float64{wrong, right, wa, ra} {
			slices.Sort(v)
			if n := len(v); n > 0 {
				fmt.Printf("%s spread: min %.2f p1 %.2f p5 %.2f p50 %.2f p95 %.2f p99 %.2f max %.2f\n", k, v[0], v[n/100], v[n*5/100], v[n/2], v[n*95/100], v[n*99/100], v[n-1])
			}
		}
	}
	for _, o := range all {
		isBad := (o.class == "wrong title" && (o.answer == subsync.Corrected || o.answer == subsync.InStep)) || (o.class != "wrong title" && (o.worse || o.answer == subsync.Corrected && o.med > 300 || o.class == "in step" && (o.med >= 100 || o.answer != subsync.InStep)))
		if isBad && bad > 0 {
			bad--
			fmt.Printf("BAD %s file=%d %s [%s] %s med=%.0f p95=%.0f before=%.0f %s fit=%.2f\n", o.key, o.file, o.class, o.name, o.answer, o.med, o.p95, o.before, o.good, o.fit)
		}
	}
}
