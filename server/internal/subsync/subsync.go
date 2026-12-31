// Package subsync works out how a subtitle's times differ from the file it is
// played with. It compares the times lines start with times something is known
// to start in the file: the lines of a track already in step, or speech heard
// in the sound. It knows nothing of files, ffmpeg or HTTP.
package subsync

import (
	"context"
	"math"
	"slices"
	"sort"
)

// Span is a stretch of the file, in milliseconds.
type Span struct{ From, To int64 }

func (s Span) len() int64 { return s.To - s.From }

// Kind is what a reference's events are, which decides how closely and how
// often a line in step falls on one.
type Kind struct {
	// Near is how far from an event a line's start still counts as on it, ms.
	Near int64
	// Hit is the share of lines expected on an event when in step.
	Hit float64
	// Bias is how much later than a line's start its event usually is, ms.
	Bias int64
	// Part is about how much of the file is judged at once, ms.
	Part int64
	// Same is how far apart two shifts may be and still count as one, and how
	// far out of step a file may be and still be left alone, in ms.
	Same int64
	// Jump is the evidence a change of shift must bring, in nats.
	Jump float64
	// Drop lets lines of a scene the file doesn't have be left out.
	Drop bool
}

// The two kinds of reference.
var (
	Lines  = Kind{Near: 250, Hit: 0.35, Part: 90_000, Same: 350, Jump: 25, Drop: true}
	Speech = Kind{Near: 250, Hit: 0.35, Part: 120_000, Same: 500, Jump: 20}
)

// Answer is what a check concludes.
type Answer string

// The four answers. Only Corrected changes how a subtitle is served.
const (
	InStep    Answer = "in step"
	Corrected Answer = "corrected"
	NotSure   Answer = "not sure"
	NotThis   Answer = "doesn't belong"
)

// Stretch is a run of lines that share one shift: those from line First on.
type Stretch struct {
	First int
	Shift float64 // ms, added after the speed
}

// Result is a check's answer and, when it is Corrected, the correction.
type Result struct {
	Answer    Answer
	Speed     float64
	Stretches []Stretch
	// Dropped are lines of scenes the file doesn't have, as [from, to).
	Dropped [][2]int
	// Good and Judged count the parts of the file that agreed, and that had
	// enough in them to judge. Read is how much of the file was looked at.
	Good, Judged int
	Read         int64
	Score        float64 // how much better in step explains the file than chance, in nats
	Fit          float64 // share of lines on an event, after the correction
}

// At is line i's corrected start, and whether the line is kept.
func (r Result) At(i int, start int64) (int64, bool) {
	for _, d := range r.Dropped {
		if i >= d[0] && i < d[1] {
			return 0, false
		}
	}
	if r.Answer != Corrected {
		return start, true
	}
	k := sort.Search(len(r.Stretches), func(k int) bool { return r.Stretches[k].First > i }) - 1
	return int64(math.Round(float64(start)*r.Speed + r.Stretches[max(k, 0)].Shift)), true
}

const (
	reach     = 600_000 // the furthest a line is looked for from its place, ms
	bin       = 40      // ms
	bins      = 2*reach/bin + 1
	floor     = -4.0 // the most one part can speak against a shift
	goodBlock = 7.0  // evidence that makes a part agree
	perBlock  = 6    // shifts each part puts forward
	// together is how far apart two starts must be to count as two, ms:
	// closer than twice Near, one line would be on both.
	together = 500
	// precise is how well the lines must say what the speed is before a
	// correction is believed, as a share of it. The rates of film differ by
	// a thousandth, and at a fifth of that the nearer one is the right one
	// but for a chance in a hundred.
	precise = 0.0002
	// mostLines and mostParts bound the work, which grows with the square of
	// both: twice the lines of a long film, and eight hours of it. A track
	// past them says nothing, rather than keep a small server busy for
	// minutes.
	mostLines = 6_000
	mostParts = 320
)

// speeds are the ratios of two of 23.976, 24 and 25 frames a second.
var speeds = []float64{1, 25 / 23.976, 23.976 / 25, 25.0 / 24, 24.0 / 25, 24 / 23.976, 23.976 / 24}

// block is one part of the file with the events in it.
type block struct {
	span   Span
	events []int64
	// near[b] is how many lines are on an event at shift b, for one speed.
	near []uint16
}

// Firsts are the starts that count, of a track's or a detector's in order:
// the first of each run of close ones. A sign drawn frame by frame, a line
// that builds up word by word and a picture that fades in start many times
// over in one place. That is one thing said once. Counted one by one, any
// shift that brings one such run onto another has dozens of lines in its
// favor, and two films that have nothing to do with each other look alike.
func Firsts(starts []int64) []int64 {
	out, _ := firsts(starts)
	return out
}

// firsts is Firsts, and where in starts each of them is.
func firsts(starts []int64) (out []int64, at []int) {
	for i, t := range starts {
		if i == 0 || t-starts[i-1] >= together {
			out, at = append(out, t), append(at, i)
		}
	}
	return out, at
}

// Check compares lines' starts (sorted, ms) with the events of the parts of
// the file in known (sorted, not overlapping). It ends early, not sure, when
// ctx does.
func Check(ctx context.Context, starts, events []int64, known []Span, k Kind) Result {
	lines, at := firsts(starts)
	res := check(ctx, lines, Firsts(events), known, k)
	// The lines as the caller has them: the rest of a run goes with its first.
	line := func(i int) int {
		if i < len(at) {
			return at[i]
		}
		return len(starts)
	}
	for i := range res.Stretches {
		res.Stretches[i].First = line(res.Stretches[i].First)
	}
	for i, d := range res.Dropped {
		res.Dropped[i] = [2]int{line(d[0]), line(d[1])}
	}
	return res
}

func check(ctx context.Context, starts, events []int64, known []Span, k Kind) Result {
	var read int64
	var blocks []*block
	for _, s := range known {
		read += s.len()
		n := max(1, int((s.len()+k.Part/2)/k.Part))
		for i := range n {
			b := &block{span: Span{s.From + s.len()*int64(i)/int64(n), s.From + s.len()*int64(i+1)/int64(n)}}
			lo, _ := slices.BinarySearch(events, b.span.From)
			hi, _ := slices.BinarySearch(events, b.span.To)
			b.events = events[lo:hi]
			if len(b.events) >= 6 {
				blocks = append(blocks, b)
			}
		}
	}
	res := Result{Answer: NotSure, Speed: 1, Judged: len(blocks), Read: read}
	if len(starts) < 20 || len(blocks) == 0 || max(len(starts), len(events)) > mostLines || len(blocks) > mostParts {
		return res
	}
	best := path{score: math.Inf(-1)}
	for _, speed := range speeds {
		if p := follow(ctx, scale(starts, speed), blocks, k); p.score > best.score+1 {
			p.speed = speed
			best = p
		}
	}
	// The two rates of film differ by a thousandth, which the lines' own
	// distances from their events show far better than whole parts do.
	speed, told := finer(starts, events, best, blocks, k)
	if told && speed != best.speed {
		if p := follow(ctx, scale(starts, speed), blocks, k); p.score > best.score-k.Jump || p.changes() < best.changes() {
			p.speed = speed
			best = p
		}
	}
	// A shift that only a part or two speaks for is more likely chance than a
	// cut: ask more of every change until none is left.
	for ask := k; !best.firm(k.Jump) && best.changes() > 0 && ask.Jump < 16*k.Jump; {
		ask.Jump *= 2
		p := follow(ctx, scale(starts, best.speed), blocks, ask)
		p.speed = best.speed
		best = p
	}
	if ctx.Err() != nil {
		return res
	}
	for _, g := range best.gain {
		if g >= goodBlock {
			res.Good++
		}
	}
	res.Speed, res.Score = best.speed, best.score
	share, each := float64(res.Good)/float64(len(blocks)), best.score/float64(len(blocks))
	switch {
	case len(blocks) >= 4 && share < 0.1 && each < 1:
		res.Answer = NotThis
		return res
	case share < 0.35 || each < 2 || best.score < 20 || !best.firm(k.Jump):
		return res
	}
	at := scale(starts, best.speed)
	res.Stretches, res.Dropped = stretches(at, events, best, blocks, k)
	res.Answer = Corrected
	if len(res.Stretches) == 1 {
		switch {
		case best.speed == 1 && math.Abs(res.Stretches[0].Shift) <= float64(k.Same):
			res.Answer = InStep
		case !told:
			// A few minutes of loosely timed lines fit two of the speeds about
			// as well, and the wrong one leaves a film's ends a third of a
			// second out.
			res.Answer = NotSure
		}
	}
	res.Fit = fit(res, starts, events, known, k)
	return res
}

func scale(starts []int64, speed float64) []int64 {
	out := make([]int64, len(starts))
	for i, s := range starts {
		out[i] = int64(math.Round(float64(s) * speed))
	}
	return out
}

// path is the best way through the parts at one speed: a shift for each.
type path struct {
	speed float64
	score float64
	shift []int64
	gain  []float64
}

// changes is how many times the shift moves on the way.
func (p path) changes() int {
	n := 0
	for i := 1; i < len(p.shift); i++ {
		if p.shift[i] != p.shift[i-1] {
			n++
		}
	}
	return n
}

// firm says every shift the path uses is borne out by more than a chance
// agreement in a single part.
func (p path) firm(least float64) bool {
	for i := 0; i < len(p.shift); {
		j, sum := i, 0.0
		for ; j < len(p.shift) && p.shift[j] == p.shift[i]; j++ {
			sum += max(p.gain[j], 0)
		}
		if sum < least {
			return false
		}
		i = j
	}
	return true
}

// follow finds the shifts that explain the most parts with the fewest
// changes: none when ctx ends first.
func follow(ctx context.Context, at []int64, blocks []*block, k Kind) path {
	none := path{shift: make([]int64, len(blocks)), gain: make([]float64, len(blocks))}
	var shifts []int64
	for _, b := range blocks {
		if ctx.Err() != nil {
			return none
		}
		b.count(at, k)
		shifts = append(shifts, b.peaks(at, k)...)
	}
	slices.Sort(shifts)
	shifts = slices.CompactFunc(shifts, func(a, b int64) bool { return max(a-b, b-a) < bin })
	if len(shifts) == 0 {
		return none
	}
	score := make([]float64, len(shifts))
	from := make([][]int, len(blocks))
	gains := make([][]float64, len(blocks))
	for n, b := range blocks {
		if ctx.Err() != nil {
			return none
		}
		top := 0
		for s := range score {
			if score[s] > score[top] {
				top = s
			}
		}
		next := make([]float64, len(shifts))
		from[n], gains[n] = make([]int, len(shifts)), make([]float64, len(shifts))
		for s, d := range shifts {
			from[n][s], next[s] = s, score[s]
			if n > 0 && score[top]-k.Jump > score[s] {
				from[n][s], next[s] = top, score[top]-k.Jump
			}
			gains[n][s] = b.evidence(at, d, k)
			next[s] += max(gains[n][s], floor)
		}
		score = next
	}
	p, s := none, 0
	for i := range score {
		if score[i] > score[s] {
			s = i
		}
	}
	p.score = score[s]
	for n := len(blocks) - 1; n >= 0; n-- {
		p.shift[n], p.gain[n] = shifts[s], gains[n][s]
		s = from[n][s]
	}
	return p
}

// count fills near for lines at these times.
func (b *block) count(at []int64, k Kind) {
	hist := make([]uint16, bins)
	for _, e := range b.events {
		lo, _ := slices.BinarySearch(at, e-reach)
		hi, _ := slices.BinarySearch(at, e+reach+1)
		for _, a := range at[lo:hi] {
			hist[(e-a+reach)/bin]++
		}
	}
	b.near = make([]uint16, bins)
	w := int(k.Near / bin)
	sum := 0
	for i := -w; i < bins; i++ {
		if i+w < bins {
			sum += int(hist[i+w])
		}
		if i-w-1 >= 0 {
			sum -= int(hist[i-w-1])
		}
		if i >= 0 {
			b.near[i] = uint16(sum)
		}
	}
}

// evidence is how much better "in step at this shift" explains the part than
// chance does, in nats.
func (b *block) evidence(at []int64, shift int64, k Kind) float64 {
	i := (shift + reach) / bin
	if i < 0 || i >= bins {
		return floor
	}
	lo, _ := slices.BinarySearch(at, b.span.From-shift)
	hi, _ := slices.BinarySearch(at, b.span.To-shift)
	n := float64(hi - lo)
	if n < 4 {
		return 0
	}
	hits := min(float64(b.near[i]), n)
	chance := 1 - math.Exp(-float64(len(b.events))*float64(2*k.Near)/float64(b.span.len()))
	hit := k.Hit
	if usual := k.Hit * 0.8; chance > usual {
		// Events so dense that most shifts put this many lines on one. In
		// step must then mean more than that, or lines of any film would be
		// taken for this one's.
		hit = chance + (1-chance)*(k.Hit-usual)/(1-usual)
	}
	return hits*math.Log(hit/chance) + (n-hits)*math.Log((1-hit)/(1-chance))
}

// peaks are the shifts that explain the part best, a second or more apart.
func (b *block) peaks(at []int64, k Kind) []int64 {
	type peak struct {
		shift int64
		gain  float64
	}
	var found []peak
	for i := 1; i < bins-1; i++ {
		if b.near[i] < 4 || b.near[i] < b.near[i-1] || b.near[i] <= b.near[i+1] {
			continue
		}
		// The middle of a flat top is nearer the true shift than its end.
		j := i
		for j > 0 && b.near[j-1] == b.near[i] {
			j--
		}
		shift := int64((i+j)/2)*bin - reach
		if g := b.evidence(at, shift, k); g > 3 {
			found = append(found, peak{shift, g})
		}
	}
	slices.SortFunc(found, func(a, b peak) int { return int(math.Copysign(1, b.gain-a.gain)) })
	var out []int64
	for _, p := range found {
		if len(out) == perBlock {
			break
		}
		if !slices.ContainsFunc(out, func(o int64) bool { return max(o-p.shift, p.shift-o) < 1000 }) {
			out = append(out, b.center(at, p.shift, k))
		}
	}
	return out
}

// center moves a shift to the middle of the lines it brings onto events: any
// shift within Near of the true one brings on as many.
func (b *block) center(at []int64, shift int64, k Kind) int64 {
	for range 2 {
		lo, _ := slices.BinarySearch(at, b.span.From-shift)
		hi, _ := slices.BinarySearch(at, b.span.To-shift)
		var ds []float64
		for _, a := range at[lo:hi] {
			if d := nearest(b.events, a+shift); max(d, -d) <= k.Near+100 {
				ds = append(ds, float64(d))
			}
		}
		shift += int64(median(ds))
	}
	return shift
}

// nearest is the distance from t to its nearest event.
func nearest(events []int64, t int64) int64 {
	i, _ := slices.BinarySearch(events, t)
	d := int64(math.MaxInt64)
	if i < len(events) {
		d = events[i] - t
	}
	if i > 0 && t-events[i-1] < max(d, -d) {
		d = events[i-1] - t
	}
	return d
}

// finer reads a small difference in speed from how the lines' distances from
// their events change along the longest stretch, and names the known speed. It
// is false when they don't say which it is, for being too few, too short a
// time or too loosely timed.
func finer(starts, events []int64, p path, blocks []*block, k Kind) (float64, bool) {
	var xs, ys []float64
	at := scale(starts, p.speed)
	from := 0
	longest := [2]int{0, 0}
	for i := 1; i <= len(p.shift); i++ {
		// A drift shows as many small steps the same way: those are one stretch.
		if i == len(p.shift) || max(p.shift[i]-p.shift[i-1], p.shift[i-1]-p.shift[i]) > 1000 {
			if blocks[i-1].span.To-blocks[from].span.From > blocks[longest[1]].span.To-blocks[longest[0]].span.From || i-1 == 0 {
				longest = [2]int{from, i - 1}
			}
			from = i
		}
	}
	for n := longest[0]; n <= longest[1]; n++ {
		b := blocks[n]
		if p.gain[n] < goodBlock {
			continue
		}
		lo, _ := slices.BinarySearch(at, b.span.From-p.shift[n])
		hi, _ := slices.BinarySearch(at, b.span.To-p.shift[n])
		for _, a := range at[lo:hi] {
			if d := nearest(events, a+p.shift[n]); max(d, -d) <= 2*k.Near {
				xs = append(xs, float64(a))
				ys = append(ys, float64(d+p.shift[n]))
			}
		}
	}
	if len(xs) < 20 {
		return 0, false
	}
	slope, off := medianSlope(xs, ys)
	if off > precise {
		return 0, false
	}
	want := p.speed * (1 + slope)
	best := p.speed
	for _, s := range speeds {
		if math.Abs(s-want) < math.Abs(best-want) {
			best = s
		}
	}
	return best, math.Abs(best-want) < 0.0004
}

// medianSlope is the median slope between points far apart, which a few wrong
// points can't pull, and about how far off it can be: its standard error, from
// how the slopes spread around it.
func medianSlope(xs, ys []float64) (slope, off float64) {
	half := len(xs) / 2
	var slopes []float64
	for i := 0; i+half < len(xs); i++ {
		if dx := xs[i+half] - xs[i]; dx > 0 {
			slopes = append(slopes, (ys[i+half]-ys[i])/dx)
		}
	}
	slope = median(slopes)
	for i, s := range slopes {
		slopes[i] = math.Abs(s - slope)
	}
	// 1.4826 makes a median distance a standard deviation, and 1.2533 one of
	// those the median's own.
	return slope, 1.4826 * 1.2533 * median(slopes) / math.Sqrt(float64(max(len(slopes), 1)))
}

func median(v []float64) float64 {
	if len(v) == 0 {
		return 0
	}
	slices.Sort(v)
	return (v[(len(v)-1)/2] + v[len(v)/2]) / 2
}

// stretches turns the parts' shifts into runs of lines, each with the shift
// its own lines give, and finds the lines between two that belong to neither.
func stretches(at, events []int64, p path, blocks []*block, k Kind) ([]Stretch, [][2]int) {
	type run struct {
		shift    int64
		from, to int // blocks
	}
	var runs []run
	for n := range blocks {
		if len(runs) > 0 && max(runs[len(runs)-1].shift-p.shift[n], p.shift[n]-runs[len(runs)-1].shift) <= k.Same {
			runs[len(runs)-1].to = n
			continue
		}
		runs = append(runs, run{p.shift[n], n, n})
	}
	out := []Stretch{}
	var dropped [][2]int
	first := 0
	for i, r := range runs {
		if i > 0 {
			prev := runs[i-1]
			// A part with a change inside may have gone to either side, so look
			// a part further each way, but not past the line before's change.
			lo, _ := slices.BinarySearch(at, blocks[max(prev.to-1, prev.from)].span.From-prev.shift)
			hi, _ := slices.BinarySearch(at, blocks[min(r.from+1, r.to)].span.To-r.shift)
			lo = max(lo, first)
			cut, next := split(at, events, prev.shift, r.shift, min(lo, hi), max(lo, hi), k)
			first = next
			if k.Drop && next > cut {
				dropped = append(dropped, [2]int{cut, next})
			} else {
				first = cut
			}
		}
		out = append(out, Stretch{First: first, Shift: float64(r.shift)})
	}
	for i := range out {
		end := len(at)
		if i+1 < len(out) {
			end = out[i+1].First
		}
		for range 2 {
			var ds []float64
			for _, a := range at[min(out[i].First, end):end] {
				if d := nearest(events, a+int64(out[i].Shift)); max(d, -d) <= k.Near+100 {
					ds = append(ds, float64(d))
				}
			}
			if len(ds) >= 8 {
				out[i].Shift += median(ds)
			}
		}
		out[i].Shift -= float64(k.Bias)
	}
	return out, dropped
}

func middle(s Span) int64 { return (s.From + s.To) / 2 }

// split finds where lines stop fitting one shift and start fitting the next:
// lines before cut have the first, lines from next on the second. When the
// file is shorter there, the lines between are a scene it doesn't have.
func split(at, events []int64, before, after int64, lo, hi int, k Kind) (cut, next int) {
	if hi <= lo {
		return lo, lo
	}
	near := func(i int, shift int64) float64 {
		if d := nearest(events, at[i]+shift); max(d, -d) <= k.Near {
			return 1
		}
		return 0
	}
	n := hi - lo
	left, right := make([]float64, n+1), make([]float64, n+1)
	for i := range n {
		left[i+1] = left[i] + near(lo+i, before)
	}
	for i := n - 1; i >= 0; i-- {
		right[i] = right[i+1] + near(lo+i, after)
	}
	missing := before - after // how much longer the subtitle runs here
	best := math.Inf(-1)
	for i := 0; i <= n; i++ {
		j := i
		if missing > 0 && i < n {
			// The second stretch starts once its lines no longer fall before the first's.
			for j < n && at[lo+j]-at[lo+i] < missing {
				j++
			}
		}
		pause := 0.0
		if lo+i > 0 && lo+i < len(at) {
			pause = min(float64(at[lo+i]-at[lo+i-1])/60_000, 0.9)
		}
		if s := left[i] + right[j] + pause; s > best {
			best, cut, next = s, lo+i, lo+j
		}
	}
	return cut, next
}

func fit(r Result, starts, events []int64, known []Span, k Kind) float64 {
	n, on := 0, 0
	for i, s := range starts {
		t, keep := r.At(i, s)
		if !keep || !slices.ContainsFunc(known, func(s Span) bool { return t >= s.From && t < s.To }) {
			continue
		}
		n++
		if d := nearest(events, t+k.Bias); max(d, -d) <= k.Near {
			on++
		}
	}
	return float64(on) / float64(max(n, 1))
}

// Sampling is how much of a file CheckSampled reads.
type Sampling struct {
	Window int64   // how long each stretch read is, ms
	Most   float64 // the largest share of the file it may read
}

// CheckSampled is Check for a reference that costs something to read: three
// stretches first, and more only between two that disagree.
func CheckSampled(ctx context.Context, starts []int64, length int64, s Sampling, k Kind, read func(Span) []int64) Result {
	w := min(s.Window, length/4)
	var known []Span
	events := map[Span][]int64{}
	add := func(center int64) {
		from := min(max(center-w/2, 0), length-w)
		sp := Span{from, from + w}
		known = append(known, sp)
		events[sp] = read(sp)
	}
	for _, at := range []float64{0.14, 0.5, 0.84} {
		add(int64(float64(length) * at))
	}
	for {
		slices.SortFunc(known, func(a, b Span) int { return int(a.From - b.From) })
		var all []int64
		for _, sp := range known {
			all = append(all, events[sp]...)
		}
		r := Check(ctx, starts, all, known, k)
		gap, ok := widestChange(r, starts, known)
		if !ok || ctx.Err() != nil || float64(r.Read+w) > s.Most*float64(length) {
			if ok && gap.len() > w {
				r.Answer = NotSure // a change is still somewhere in a long unread gap
			}
			return r
		}
		add(middle(gap))
	}
}

// widestChange is the longest unread gap that a change of shift lies in, or,
// when the parts don't agree at all yet, the longest gap.
func widestChange(r Result, starts []int64, known []Span) (Span, bool) {
	var best Span
	for i := 1; i < len(known); i++ {
		gap := Span{known[i-1].To, known[i].From}
		if gap.len() < known[0].len()/2 {
			continue
		}
		changed := r.Answer == NotSure
		if r.Answer == Corrected {
			for _, s := range r.Stretches[1:] {
				t := int64(float64(starts[min(s.First, len(starts)-1)])*r.Speed + s.Shift)
				if t > known[i-1].From && t < known[i].To {
					changed = true
				}
			}
		}
		if changed && gap.len() > best.len() {
			best = gap
		}
	}
	return best, best.len() > 0
}
