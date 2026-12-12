package api

import (
	"cmp"
	"context"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/language"

	"watchmymedia/server/internal/access"
	"watchmymedia/server/internal/ai"
	"watchmymedia/server/internal/auth"
	"watchmymedia/server/internal/events"
	"watchmymedia/server/internal/integrations"
	"watchmymedia/server/internal/memo"
	"watchmymedia/server/internal/tmdb"
)

// What viewers see of AI: Recap (ai_recap.go), Ask the library (ai_ask.go)
// and the library filters it reads with (library_filters.go), Tonight
// (ai_tonight.go) and questions while watching (ai_scene.go). Together
// they are the viewers' area's part of the API; this file holds what the
// five share.
//
// Every one of them is built as the person who asks, from what they can
// see: a title outside someone's limits is refused before any call, and is
// never in a list, a shortlist or an answer. What comes back from a model
// is a form the server checks against what it sent, or text shown as plain
// text. Each answer says it was made by AI and what from.

// AIViewingDeps are the services behind Recap, Ask, Tonight and questions
// while watching. The zero value works: background work then runs until
// the server's context ends, and nothing waits for it at shutdown.
type AIViewingDeps struct {
	state *viewingState
}

// NewAIViewing makes the viewers' services. Background work (a recap the
// person left the page for, a day's Tonight picks) runs under ctx; the
// channel closes once ctx has ended and that work has.
//
// ffmpeg is the ffmpeg questions while watching take frames with; empty is
// the one on the PATH.
func NewAIViewing(ctx context.Context, ffmpeg string) (AIViewingDeps, <-chan struct{}) {
	s := newViewingState(ctx)
	s.ffmpeg = ffmpeg
	done := make(chan struct{})
	go func() {
		<-ctx.Done()
		s.wg.Wait()
		close(done)
	}()
	return AIViewingDeps{state: s}, done
}

func (d *AIViewingDeps) defaults() {
	if d.state == nil {
		d.state = newViewingState(context.Background())
	}
}

// viewingState is what the viewers' features keep in memory between
// requests: recaps being made and the last failures, the frames answers
// were about, and Tonight's runs.
type viewingState struct {
	// ctx ends background work at shutdown, and wg counts it.
	ctx context.Context
	wg  sync.WaitGroup

	mu sync.Mutex
	// recaps are being made, by show, place and language.
	recaps map[recapKey]*recapRun
	// recapFailed are the last tries that failed, kept a while for
	// getShowRecap to say so.
	recapFailed map[recapKey]recapFailure
	// tonight are the people whose picks are being made now.
	tonight map[int64]bool
	// listMu keeps two requests from making a person's Tonight list
	// twice.
	listMu sync.Mutex

	// joined, when set, is told when someone joins a recap being made:
	// tests wait on it.
	joined func()

	// frames are the pictures answers were about, for the frame route,
	// kept a few minutes: a frame is sent and not kept.
	frames *memo.Map[frameKey, []byte]
	// ffmpeg takes them; empty is the one on the PATH.
	ffmpeg string
}

func (s *viewingState) ffmpegPath() string { return cmp.Or(s.ffmpeg, "ffmpeg") }

func newViewingState(ctx context.Context) *viewingState {
	return &viewingState{ctx: ctx, recaps: map[recapKey]*recapRun{}, recapFailed: map[recapKey]recapFailure{}, tonight: map[int64]bool{},
		frames: memo.NewMap[frameKey, []byte](15*time.Minute, 64)}
}

// background runs fn under the server's context, counted so shutdown waits
// for it. It returns false when the server is stopping.
func (s *viewingState) background(fn func(ctx context.Context)) bool {
	if s.ctx.Err() != nil {
		return false
	}
	s.wg.Go(func() { fn(s.ctx) })
	return true
}

// aiReady refuses a feature the person can't use at all, as a 403 of
// type ai-unavailable. A call that would fail for another reason (the
// limit, a key the provider refused) is left to the call, whose failure
// the page shows in place.
func aiReady(ctx context.Context, deps Deps, p ai.Person, f ai.Feature) error {
	if _, err := deps.AI.Gateway.Ready(ctx, p, f); err != nil {
		if _, err := aiOutcome(err); err != nil {
			return err
		}
	}
	return nil
}

// recapsKept counts the recaps kept on this server, for what turning AI off
// leaves stored (ServerAI.kept).
func recapsKept(ctx context.Context, deps Deps) (int64, error) {
	if deps.Queries == nil {
		return 0, nil
	}
	return deps.Queries.CountRecaps(ctx)
}

// publishToPerson sends an event to one person's own devices.
func publishToPerson(deps Deps, userID int64, typ string, data any) {
	if deps.Bus != nil {
		deps.Bus.Publish(events.Event{Type: typ, Data: data, To: &events.Audience{UserID: userID, Private: true}})
	}
}

// answerLanguage is the language an answer is asked for and kept in: the
// app's (BCP 47), cut to the language and, where it changes the words,
// the script or region; English when it is absent or can't be read.
func answerLanguage(tag string) string {
	t, err := language.Parse(strings.TrimSpace(tag))
	if err != nil || t == language.Und {
		return "en"
	}
	base, _ := t.Base()
	switch base.String() {
	case "zh":
		script, _ := t.Script()
		return "zh-" + script.String()
	case "pt":
		if region, _ := t.Region(); region.String() == "BR" {
			return "pt-BR"
		}
		return "pt-PT"
	}
	return base.String()
}

// controlChars are the characters plain text from a model loses: controls
// other than a line break, and marks that change the direction text runs.
var controlChars = regexp.MustCompile(`[\x00-\x09\x0B-\x1F\x7F\x{200E}\x{200F}\x{202A}-\x{202E}\x{2066}-\x{2069}]`)

// plainText is a model's words as the API sends them: plain text, its
// controls taken out, spaces folded, at most max runes, cut at a word.
func plainText(s string, max int) string {
	s = controlChars.ReplaceAllString(s, " ")
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = strings.Join(strings.Fields(l), " ")
	}
	s = strings.TrimSpace(strings.Join(slicesCompactEmpty(lines), "\n"))
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	r := []rune(s)[:max]
	cut := strings.LastIndexFunc(string(r), unicode.IsSpace)
	if cut > len(string(r))/2 {
		return strings.TrimRightFunc(string(r)[:cut], func(c rune) bool { return unicode.IsSpace(c) || unicode.IsPunct(c) }) + "…"
	}
	return string(r) + "…"
}

// slicesCompactEmpty drops empty lines, keeping at most one between
// paragraphs.
func slicesCompactEmpty(lines []string) []string {
	out := lines[:0]
	for i, l := range lines {
		if l == "" && (i == 0 || lines[i-1] == "") {
			continue
		}
		out = append(out, l)
	}
	return out
}

// firstWords is s cut to at most n words, as a reason on a card.
func firstWords(s string, n int) string {
	w := strings.Fields(plainText(s, 400))
	if len(w) <= n {
		return strings.Join(w, " ")
	}
	return strings.TrimRight(strings.Join(w[:n], " "), ",;:") + "…"
}

// aiPersonFor is the person a background call is made for.
func aiPersonFor(userID int64, admin bool) ai.Person { return ai.Person{ID: userID, Admin: admin} }

// requestsFor is whether the person may be offered titles the library
// lacks, and of which kinds, with the service and the person to ask for
// their state. Never for someone with a rating limit: TMDB's results carry
// no rating to judge them by. Nothing without TMDB to look titles up on.
func requestsFor(ctx context.Context, deps Deps) (s *integrations.Service, p integrations.Person, movies, shows bool) {
	u, ok := auth.UserFrom(ctx)
	if !ok || deps.Integrations == nil || noOutsideTitles(access.From(ctx)) || deps.TMDB == nil || !deps.TMDB.Configured() {
		return nil, integrations.Person{}, false, false
	}
	s, p = deps.Integrations, person(ctx, u)
	if s.Seerr() {
		a := s.SeerrAccess(ctx, p)
		movies, shows = a.Movies, a.Shows
	} else {
		movies, shows = s.Requests()
	}
	return s, p, movies, shows
}

// lookUpTitle finds a title a model named on TMDB, by its name and year:
// the result whose name is the same, else TMDB's first. kind is movie, show
// or "" for either. nil when TMDB has none, or the person may not be
// offered it.
func lookUpTitle(ctx context.Context, deps Deps, s *integrations.Service, p integrations.Person, kind, title string, year int, movies, shows bool) (*Requestable, error) {
	title = plainText(title, 200)
	if title == "" {
		return nil, nil
	}
	type hit struct {
		r     Requestable
		exact bool
		pop   float64
	}
	var hits []hit
	same := func(a, b string) bool { return searchFold(a, false) == searchFold(b, false) }
	if movies && (kind == "" || kind == "movie") {
		rs, err := deps.TMDB.SearchMovies(ctx, title, year)
		if err != nil {
			return nil, err
		}
		for i, m := range rs[:min(len(rs), 5)] {
			hits = append(hits, hit{Requestable{MediaType: "movie", TMDBID: int64(m.ID), Title: m.Title, Year: int64(tmdb.Year(m.ReleaseDate)), Overview: m.Overview, PosterPath: m.PosterPath},
				same(m.Title, title) || same(m.OriginalTitle, title), m.Popularity + float64(5-i)})
		}
	}
	if shows && (kind == "" || kind == "show") {
		rs, err := deps.TMDB.SearchTV(ctx, title, year)
		if err != nil {
			return nil, err
		}
		for i, t := range rs[:min(len(rs), 5)] {
			hits = append(hits, hit{Requestable{MediaType: "tv", TMDBID: int64(t.ID), Title: t.Name, Year: int64(tmdb.Year(t.FirstAirDate)), Overview: t.Overview, PosterPath: t.PosterPath},
				same(t.Name, title) || same(t.OriginalName, title), t.Popularity + float64(5-i)})
		}
	}
	if len(hits) == 0 {
		return nil, nil
	}
	best := slices.MaxFunc(hits, func(a, b hit) int {
		if a.exact != b.exact {
			if a.exact {
				return 1
			}
			return -1
		}
		return cmp.Compare(a.pop, b.pop)
	})
	r := requestableState(ctx, deps, s, p, best.r)
	kept, err := requestablesForViewer(ctx, deps, []Requestable{r})
	if err != nil || len(kept) == 0 {
		return nil, err
	}
	return &kept[0], nil
}
