package serverlog

import (
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"watchmymedia/server/internal/logline"
)

const (
	// fewKept is how many lines that say the same are kept in a minute.
	fewKept = 3
	// fewKinds is how many kinds of them are told apart in a minute; more
	// count together, so whoever asks for a new address each time gets no
	// more lines out of it.
	fewKinds = 50
)

// few counts the lines of which a few in a minute say it all, as they are
// logged: requests that were refused, and whatever else somebody who never
// signed in can have logged as often as they like.
type few struct {
	mu    sync.Mutex
	kinds map[string]*alike
	// Of the lines strangers cause detailed logging takes limit a minute;
	// taken is how many it did, and left those it had no room for.
	limit, taken int64
	left         map[logline.Part]int64
}

// most sets how many of strangers' lines detailed logging takes a minute.
func (f *few) most(n int64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.limit = n
}

// room takes one of them, and reports whether there was room for it.
func (f *few) room() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.limit > 0 && f.taken >= f.limit {
		return false
	}
	f.taken++
	return true
}

// leave counts a line there was no room for.
func (f *few) leave(line *logline.Line) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.left == nil {
		f.left = map[logline.Part]int64{}
	}
	f.left[line.Part]++
}

type alike struct {
	what  string
	times int
	// Of the first of them.
	level   slog.Level
	part    logline.Part
	area    string
	outside bool
}

// first counts line, and reports whether it is one of the few to keep.
func (f *few) first(line *logline.Line) bool {
	what := sayOf(line)
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.kinds == nil {
		f.kinds = map[string]*alike{}
	}
	key := string(line.Part) + " " + what
	a := f.kinds[key]
	if a == nil && len(f.kinds) >= fewKinds {
		// Counted with a stranger's own when it is one, or what they do
		// would hide what others see fail.
		if key, what = "other", "of other kinds"; line.Outside {
			key = "others from outside"
		}
		a = f.kinds[key]
	}
	if a == nil {
		a = &alike{what: what, level: line.Level, part: line.Part, area: line.Area, outside: line.Outside}
		f.kinds[key] = a
	}
	a.times++
	return a.times <= fewKept
}

// turn begins another minute, and returns a line for each kind there were
// more of than were kept.
func (f *few) turn(now time.Time) []*logline.Line {
	f.mu.Lock()
	defer f.mu.Unlock()
	var more []*logline.Line
	for _, a := range f.kinds {
		if a.times <= fewKept {
			continue
		}
		more = append(more, logline.Line{At: now, Level: a.level, Part: a.part, Area: a.area, Source: logline.SourceServer, Outside: a.outside}.
			Saying(fmt.Sprintf("%s: %s times=%d", moreAlike, a.what, a.times-fewKept)))
	}
	for part, n := range f.left {
		more = append(more, logline.Line{At: now, Part: part, Area: logline.AreaServer, Source: logline.SourceServer, Outside: true}.
			Saying(fmt.Sprintf("%s lines=%d", noRoomOutside, n)))
	}
	f.kinds, f.left, f.taken = nil, nil, 0
	return more
}

// What the log says of lines it only counted.
const (
	moreAlike     = "and more like the last ones within a minute"
	noRoomOutside = "and more from somebody who isn't signed in than there is room for within a minute"
)

// sayOf is what a line says whichever title, play or person it is about: a
// request's page and what became of it, and any other's message.
func sayOf(k *logline.Line) string {
	if status := k.Attr("status"); status != "" {
		return strings.TrimSpace(k.Msg + " " + page(k) + " " + status)
	}
	return k.Msg
}
