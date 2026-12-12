package matching

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"watchmymedia/server/internal/ai"
	"watchmymedia/server/internal/auth"
	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/library"
	"watchmymedia/server/internal/metadata"
)

// Find matches. A run works through a library's files group by group in
// the background: for each it gathers the evidence, sends it to a model
// with the candidates' episode lists, and turns the model's answer into a
// proposal the server checks itself. The model picks among targets the
// server supplied and says why; what the server's checks decide, and the
// proposal's headline, come from the server alone, so a crafted file or
// folder name can change a proposal's reason, never its checks. Nothing
// changes until an admin applies a proposal.

// The scopes of a run.
const (
	ScopeUnmatched = "unmatched"
	ScopeChecks    = "checks"
)

// The states of a run.
const (
	RunRunning  = "running"
	RunStopping = "stopping"
	RunStopped  = "stopped"
	RunDone     = "done"
	RunFailed   = "failed"
)

// The verdicts and states of a proposal.
const (
	Ready  = "ready"
	Look   = "look"
	Unsure = "unsure"

	StateOpen      = "open"
	StateApplied   = "applied"
	StateDismissed = "dismissed"
)

// The kinds of a proposal.
const (
	ProposeSeason   = "season"
	ProposeEpisodes = "episodes"
	ProposeSpecial  = "special"
	ProposeShow     = "show"
	ProposeMovie    = "movie"
	ProposeNone     = "none"
)

// The results of a ProposalCheck.
const (
	Pass = "pass"
	Fail = "fail"
	None = "none"
)

// ProposalCheck is one of the server's own checks of a proposal. Its
// fields are the API's ProposalCheck's.
type ProposalCheck struct {
	Check  string `json:"check"`
	Result string `json:"result"`
	Passed int64  `json:"passed,omitempty"`
	Of     int64  `json:"of,omitempty"`
	Words  string `json:"words"`
}

// Proposal is a proposed match for a group of files.
type Proposal struct {
	ID       int64
	RunID    int64
	Verdict  string
	State    string
	Kind     string
	Headline string
	Folder   string
	FileIDs  []int64
	Files    int64
	From     Target
	FromNote string
	To       *Target
	Reason   string
	Checks   []ProposalCheck
	Leaves   string
	Remember bool
	ChangeID int64
}

// RunCounts counts a run's proposals. Its fields are the API's
// MatchRunCounts'.
type RunCounts struct {
	Ready       int64
	ReadyFiles  int64
	Look        int64
	LookFiles   int64
	Unsure      int64
	UnsureFiles int64
	Applied     int64
	Dismissed   int64
}

// Failure is why a run failed. Its fields are the API's AIFailure's.
type Failure struct {
	Reason       string     `json:"reason"`
	Whose        string     `json:"whose,omitempty"`
	Provider     string     `json:"provider,omitempty"`
	ProviderName string     `json:"providerName,omitempty"`
	Until        *time.Time `json:"until,omitempty"`
	Detail       string     `json:"detail,omitempty"`
}

// Run is a Find matches run and its proposals.
type Run struct {
	ID         int64
	LibraryID  int64
	Scope      string
	State      string
	StartedAt  time.Time
	FinishedAt *time.Time
	By         string
	Key        *ai.StatusKey
	Files      int64
	Groups     int64
	GroupsDone int64
	Current    string
	Tokens     int64
	CostUSD    *float64
	Counts     RunCounts
	Proposals  []Proposal
	Failure    *Failure
	Discarded  bool
}

// Estimate is what a run would send and about what it would cost.
type Estimate struct {
	Files       int64
	Groups      int64
	TokensLow   int64
	TokensHigh  int64
	CostLowUSD  *float64
	CostHighUSD *float64
	Key         *ai.StatusKey
	Sends       string
	NotSent     string
	// Held is the unmatched files left out because an admin's own choice
	// holds them (scope unmatched only).
	Held    int64
	Failure *Failure
}

// Applied is what applying proposals did.
type Applied struct {
	RunID          int64
	Proposals      int64
	Files          int64
	MarksPeople    int64
	MarksFiles     int64
	Remembered     []string
	StillUnmatched int64
	Failed         []string
	Run            Run
}

// Sends is what a run sends, in words to follow "It sends", and NotSent
// what it never sends, to follow "It never sends": phrases, so a page puts
// them in its own sentences.
const (
	Sends   = "each group's file names, folder names, dates and lengths, what the files beside them are matched to, the server's own suggestions, and TMDB's candidates with their episode lists"
	NotSent = "who watched what"
)

// runRegistry keeps one run a library from starting twice at once.
type runRegistry struct {
	mu sync.Mutex
}

func (r *runRegistry) init() {}

// StatusKey is a key as people may see it.
func StatusKey(k ai.Key) *ai.StatusKey {
	if k.Provider == "" {
		return nil
	}
	return &ai.StatusKey{Whose: string(k.Whose), Provider: string(k.Provider), ProviderName: k.Provider.Name(), Model: k.Model, ModelName: k.ModelName, Pictures: k.Pictures}
}

// FailureOf sorts a Gateway error: a call that failed is a Failure; a
// feature the person can't use at all, or another error, is returned as
// it is.
func FailureOf(err error) (*Failure, error) {
	e, ok := errors.AsType[*ai.Error](err)
	if !ok || e.Reason.Unavailable() {
		return nil, err
	}
	return failureFrom(e), nil
}

func failureFrom(e *ai.Error) *Failure {
	f := &Failure{Reason: string(e.Reason), Detail: ai.Sentence(e.Detail)}
	if e.Key != nil {
		f.Whose, f.Provider, f.ProviderName = string(e.Key.Whose), string(e.Key.Provider), e.Key.Provider.Name()
	}
	if !e.Until.IsZero() {
		u := e.Until.UTC()
		f.Until = &u
	}
	return f
}

// group is files a run asks about together: one folder's season.
type group struct {
	folder string
	words  string
	files  []db.MediaFile
}

// maxGroupFiles is the most files one call asks about.
const maxGroupFiles = 60

// groupFiles splits files into groups by folder and the season their
// names give.
func groupFiles(lib db.Library, roots []string, files []db.MediaFile) []group {
	type key struct {
		dir    string
		season int
	}
	var order []key
	by := map[key][]db.MediaFile{}
	for _, f := range files {
		g := guessOf(f)
		k := key{filepath.Dir(f.Path), -1}
		if g.Season != nil {
			k.season = *g.Season
		}
		if _, ok := by[k]; !ok {
			order = append(order, k)
		}
		by[k] = append(by[k], f)
	}
	var out []group
	for _, k := range order {
		fs := by[k]
		for part := range slices.Chunk(fs, maxGroupFiles) {
			g := group{files: part}
			rel := filepath.ToSlash(filepath.Dir(relativePath(roots, part[0].Path)))
			if len(part) == 1 {
				g.folder = filepath.ToSlash(relativePath(roots, part[0].Path))
			} else if rel == "." {
				g.folder = ""
			} else {
				g.folder = rel + "/"
			}
			guess := guessOf(part[0])
			name := guess.Title
			if name == "" {
				name = filepath.Base(k.dir)
			}
			g.words = name
			if lib.Type == library.TypeTV && k.season >= 0 {
				g.words += ", " + SeasonWords(k.season)
			}
			out = append(out, g)
		}
	}
	return out
}

// scopeFiles are the files a run in scope works through.
func (s *Service) scopeFiles(ctx context.Context, lib db.Library, scope string, only []int64) ([]db.MediaFile, error) {
	var files []db.MediaFile
	switch scope {
	case ScopeUnmatched:
		rows, err := s.q.ListFindMatchFiles(ctx, lib.ID)
		if err != nil {
			return nil, err
		}
		files = rows
	case ScopeChecks:
		rows, err := s.q.ListFailingMatchChecks(ctx, lib.ID)
		if err != nil {
			return nil, err
		}
		ids := make([]int64, len(rows))
		for i, r := range rows {
			ids[i] = r.ID
		}
		for part := range slices.Chunk(ids, 500) {
			got, err := s.q.ListMediaFilesByIDs(ctx, part)
			if err != nil {
				return nil, err
			}
			files = append(files, got...)
		}
		slices.SortFunc(files, func(a, b db.MediaFile) int { return strings.Compare(a.Path, b.Path) })
	default:
		return nil, conflict("Unknown scope " + scope)
	}
	if len(only) > 0 {
		files = slices.DeleteFunc(files, func(f db.MediaFile) bool { return !slices.Contains(only, f.ID) })
	}
	return files, nil
}

func (s *Service) libraryAndRoots(ctx context.Context, libraryID int64) (db.Library, []string, error) {
	lib, err := s.q.GetLibrary(ctx, libraryID)
	if errors.Is(err, sql.ErrNoRows) {
		return lib, nil, ErrNotFound
	}
	if err != nil {
		return lib, nil, err
	}
	roots, err := library.Roots(ctx, s.q, lib)
	return lib, roots, err
}

// Rough sizes of a call, for estimates: the instructions, the candidates'
// episode lists and the answer, and each file's lines.
const (
	groupTokensLow  = 25000
	groupTokensHigh = 45000
	fileTokensLow   = 150
	fileTokensHigh  = 300
)

// EstimateRun says what a run would send and about what it would cost.
func (s *Service) EstimateRun(ctx context.Context, libraryID int64, scope string, only []int64, p ai.Person) (Estimate, error) {
	est := Estimate{Sends: Sends, NotSent: NotSent}
	lib, roots, err := s.libraryAndRoots(ctx, libraryID)
	if err != nil {
		return est, err
	}
	key, err := s.o.Gateway.Ready(ctx, p, ai.Match)
	if err != nil {
		f, err := FailureOf(err)
		if err != nil {
			return est, err
		}
		est.Failure = f
	} else {
		est.Key = StatusKey(key)
	}
	files, err := s.scopeFiles(ctx, lib, scope, only)
	if err != nil {
		return est, err
	}
	groups := groupFiles(lib, roots, files)
	est.Files, est.Groups = int64(len(files)), int64(len(groups))
	if scope == ScopeUnmatched {
		// An undone match leaves its files unmatched and locked, and a run
		// leaves them be, so the admin's undo stands; a page says how many,
		// beside an Unmatched list that still shows them.
		held, err := s.q.ListFindMatchHeldIDs(ctx, lib.ID)
		if err != nil {
			return est, err
		}
		if len(only) > 0 {
			held = slices.DeleteFunc(held, func(id int64) bool { return !slices.Contains(only, id) })
		}
		est.Held = int64(len(held))
	}
	est.TokensLow = est.Groups*groupTokensLow + est.Files*fileTokensLow
	est.TokensHigh = est.Groups*groupTokensHigh + est.Files*fileTokensHigh
	if key.Price != nil && est.Groups > 0 {
		// Most of a call is what is sent; a tenth is the answer.
		cost := func(tokens int64) *float64 {
			c := key.Price.Cost(ai.Usage{InputTokens: tokens * 9 / 10, OutputTokens: tokens / 10})
			return &c
		}
		est.CostLowUSD, est.CostHighUSD = cost(est.TokensLow), cost(est.TokensHigh)
	}
	return est, nil
}

// StartRun starts a run over a library's files in scope, on the key p's
// calls use, and discards the open proposals of the run before.
func (s *Service) StartRun(ctx context.Context, libraryID int64, scope string, only []int64, who auth.User, p ai.Person) (Run, error) {
	lib, roots, err := s.libraryAndRoots(ctx, libraryID)
	if err != nil {
		return Run{}, err
	}
	key, err := s.o.Gateway.Ready(ctx, p, ai.Match)
	if err != nil {
		f, err := FailureOf(err)
		if err != nil {
			return Run{}, err
		}
		return Run{}, conflict(failureWords(f))
	}
	s.runs.mu.Lock()
	defer s.runs.mu.Unlock()
	if prev, err := s.q.LatestMatchRun(ctx, libraryID); err == nil {
		if prev.State == RunRunning || prev.State == RunStopping {
			return Run{}, conflict("A Find matches run is running for this library: wait for it or stop it")
		}
	} else if !errors.Is(err, sql.ErrNoRows) {
		return Run{}, err
	}
	files, err := s.scopeFiles(ctx, lib, scope, only)
	if err != nil {
		return Run{}, err
	}
	if len(files) == 0 {
		return Run{}, conflict("There are no files to work through")
	}
	groups := groupFiles(lib, roots, files)
	keyJSON, err := json.Marshal(StatusKey(key))
	if err != nil {
		return Run{}, err
	}
	kj := string(keyJSON)
	var run db.MatchRun
	err = s.tx(ctx, func(q *db.Queries) error {
		prev, err := q.ListMatchRunsForLibrary(ctx, libraryID)
		if err != nil {
			return err
		}
		for _, r := range prev {
			if err := q.DismissOpenProposals(ctx, r.ID); err != nil {
				return err
			}
			if r.Discarded == 0 {
				if err := q.DiscardMatchRun(ctx, r.ID); err != nil {
					return err
				}
			}
		}
		run, err = q.InsertMatchRun(ctx, db.InsertMatchRunParams{
			LibraryID: libraryID, Scope: scope, StartedAt: s.stamp(), UserID: &who.ID, UserName: who.Name,
			KeyJson: &kj, Files: int64(len(files)), GroupCount: int64(len(groups)),
		})
		return err
	})
	if err != nil {
		return Run{}, err
	}
	s.goBackground(func(ctx context.Context) { s.work(ctx, run, lib, roots, scope, groups, p, key) })
	s.runChanged(libraryID, run.ID)
	return s.runView(ctx, run)
}

// tx runs f in one transaction.
func (s *Service) tx(ctx context.Context, f func(q *db.Queries) error) error {
	tx, err := s.o.Conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := f(s.q.WithTx(tx)); err != nil {
		return err
	}
	return tx.Commit()
}

func failureWords(f *Failure) string {
	switch f.Reason {
	case string(ai.ReasonLimit):
		if f.Until != nil {
			return "The AI limit is reached until " + f.Until.Format("2 January") + "."
		}
		return "The AI limit is reached."
	case string(ai.ReasonKeyRefused):
		return ai.Sentence(f.ProviderName + " refused the key.")
	}
	if f.Detail != "" {
		return ai.Sentence(f.Detail)
	}
	return "The AI provider can't be asked now."
}

// work runs a run's groups, one call each and at most one more, until
// they are done, the run is stopped or a call fails.
func (s *Service) work(ctx context.Context, run db.MatchRun, lib db.Library, roots []string, scope string, groups []group, p ai.Person, key ai.Key) {
	var tokens int64
	var cost *float64
	if key.Price != nil {
		cost = new(float64)
	}
	finish := func(state string, failure *Failure) {
		wctx := context.WithoutCancel(ctx)
		var fj *string
		if failure != nil {
			b, _ := json.Marshal(failure)
			fj = new(string(b))
		}
		now := s.stamp()
		err := db.RetryBusy(wctx, time.Minute, func() error {
			if err := s.q.SetMatchRunProgress(wctx, db.SetMatchRunProgressParams{GroupsDone: run.GroupsDone, Tokens: tokens, CostUsd: cost, ID: run.ID}); err != nil {
				return err
			}
			return s.q.FinishMatchRun(wctx, db.FinishMatchRunParams{State: state, FinishedAt: &now, Failure: fj, ID: run.ID})
		})
		if err != nil {
			s.log.Warn("finishing a Find matches run", "run", run.ID, "err", err)
		}
		s.runChanged(run.LibraryID, run.ID)
	}
	for i, g := range groups {
		if ctx.Err() != nil {
			finish(RunStopped, nil)
			return
		}
		cur, err := s.q.GetMatchRun(ctx, run.ID)
		if err != nil {
			finish(RunStopped, nil)
			return
		}
		if cur.State == RunStopping {
			finish(RunStopped, nil)
			return
		}
		words := g.words
		if err := db.RetryBusy(ctx, time.Minute, func() error {
			return s.q.SetMatchRunProgress(ctx, db.SetMatchRunProgressParams{GroupsDone: int64(i), CurrentGroup: &words, Tokens: tokens, CostUsd: cost, ID: run.ID})
		}); err != nil {
			finish(RunStopped, nil)
			return
		}
		run.GroupsDone = int64(i)
		s.runChanged(run.LibraryID, run.ID)
		prop, used, err := s.propose(ctx, run, lib, roots, scope, g, p)
		for _, u := range used {
			tokens += u.Usage.Tokens()
			if cost != nil && u.Key.Price != nil {
				*cost += u.Key.Price.Cost(u.Usage)
			}
		}
		if err != nil {
			if ctx.Err() != nil {
				finish(RunStopped, nil)
				return
			}
			if e, ok := errors.AsType[*ai.Error](err); ok {
				finish(RunFailed, failureFrom(e))
				return
			}
			s.log.Warn("Find matches run failed", "run", run.ID, "err", err)
			finish(RunFailed, &Failure{Reason: string(ai.ReasonProvider), Detail: ai.Sentence("The server couldn't work through the files: " + err.Error())})
			return
		}
		body, err := json.Marshal(prop)
		if err == nil {
			err = db.RetryBusy(ctx, time.Minute, func() error {
				_, err := s.q.InsertMatchProposal(ctx, db.InsertMatchProposalParams{RunID: run.ID, Position: int64(i), Verdict: prop.Verdict, Body: string(body)})
				return err
			})
		}
		if err != nil {
			finish(RunFailed, &Failure{Reason: string(ai.ReasonProvider), Detail: "The server couldn't keep a proposal."})
			return
		}
		run.GroupsDone = int64(i + 1)
	}
	finish(RunDone, nil)
}

// Stop has a run stop after the group in hand.
func (s *Service) Stop(ctx context.Context, runID int64) (Run, error) {
	run, err := s.q.GetMatchRun(ctx, runID)
	if errors.Is(err, sql.ErrNoRows) {
		return Run{}, ErrNotFound
	}
	if err != nil {
		return Run{}, err
	}
	n, err := s.q.StopMatchRun(ctx, runID)
	if err != nil {
		return Run{}, err
	}
	if n == 0 {
		return Run{}, conflict("The run isn't running")
	}
	s.runChanged(run.LibraryID, runID)
	return s.RunByID(ctx, runID)
}

// StopLeft marks runs a stopped server left running as stopped.
func (s *Service) StopLeft(ctx context.Context) error {
	now := s.stamp()
	_, err := s.q.StopLeftMatchRuns(ctx, &now)
	return err
}

// Latest is a library's newest run, unless its proposals were discarded.
func (s *Service) Latest(ctx context.Context, libraryID int64) (*Run, error) {
	if _, err := s.q.GetLibrary(ctx, libraryID); errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	} else if err != nil {
		return nil, err
	}
	run, err := s.q.LatestMatchRun(ctx, libraryID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if run.Discarded != 0 {
		return nil, nil
	}
	v, err := s.runView(ctx, run)
	return &v, err
}

// RunByID is a run as it is now.
func (s *Service) RunByID(ctx context.Context, runID int64) (Run, error) {
	run, err := s.q.GetMatchRun(ctx, runID)
	if errors.Is(err, sql.ErrNoRows) {
		return Run{}, ErrNotFound
	}
	if err != nil {
		return Run{}, err
	}
	return s.runView(ctx, run)
}

// proposalBody is a proposal as kept: as shown, and what applying it
// does.
type proposalBody struct {
	Kind     string          `json:"kind"`
	Headline string          `json:"headline"`
	Folder   string          `json:"folder"`
	FileIDs  []int64         `json:"fileIds"`
	From     Target          `json:"from"`
	FromNote string          `json:"fromNote,omitempty"`
	To       *Target         `json:"to,omitempty"`
	Reason   string          `json:"reason"`
	Checks   []ProposalCheck `json:"checks"`
	Leaves   string          `json:"leaves,omitempty"`
	Remember bool            `json:"remember,omitempty"`
	Verdict  string          `json:"verdict"`

	// TMDBID is the movie or show applied; Rule a season's line-up;
	// Placed each file's episodes.
	TMDBID int                  `json:"tmdbId,omitempty"`
	Rule   *metadata.SeasonRule `json:"rule,omitempty"`
	Placed []placed             `json:"placed,omitempty"`
	// Was is each file's match when proposed, which applying checks.
	Was map[string]string `json:"was"`
	// RememberWords is what applying remembers, in a line.
	RememberWords string `json:"rememberWords,omitempty"`
}

type placed struct {
	FileID   int64 `json:"fileId"`
	Season   int   `json:"season"`
	Episodes []int `json:"episodes"`
}

// runView reads a run with its proposals.
func (s *Service) runView(ctx context.Context, run db.MatchRun) (Run, error) {
	v := Run{
		ID: run.ID, LibraryID: run.LibraryID, Scope: run.Scope, State: run.State, StartedAt: db.ParseTime(run.StartedAt),
		FinishedAt: db.ParseTimePtr(run.FinishedAt), By: run.UserName, Files: run.Files, Groups: run.GroupCount,
		GroupsDone: run.GroupsDone, Tokens: run.Tokens, CostUSD: run.CostUsd, Discarded: run.Discarded != 0, Proposals: []Proposal{},
	}
	if run.State == RunRunning || run.State == RunStopping {
		v.Current = derefS(run.CurrentGroup)
	}
	if run.KeyJson != nil {
		var k ai.StatusKey
		if json.Unmarshal([]byte(*run.KeyJson), &k) == nil && k.Provider != "" {
			v.Key = &k
		}
	}
	if run.Failure != nil {
		var f Failure
		if json.Unmarshal([]byte(*run.Failure), &f) == nil {
			v.Failure = &f
		}
	}
	rows, err := s.q.ListMatchProposals(ctx, run.ID)
	if err != nil {
		return v, err
	}
	for _, r := range rows {
		p, err := proposalView(r)
		if err != nil {
			return v, err
		}
		switch {
		case p.State == StateApplied:
			v.Counts.Applied++
		case p.State == StateDismissed:
			v.Counts.Dismissed++
		case p.Verdict == Ready:
			v.Counts.Ready++
			v.Counts.ReadyFiles += p.Files
		case p.Verdict == Look:
			v.Counts.Look++
			v.Counts.LookFiles += p.Files
		default:
			v.Counts.Unsure++
			v.Counts.UnsureFiles += p.Files
		}
		v.Proposals = append(v.Proposals, p)
	}
	rank := func(p Proposal) int {
		switch {
		case p.State == StateApplied:
			return 3
		case p.State == StateDismissed:
			return 4
		case p.Verdict == Ready:
			return 0
		case p.Verdict == Look:
			return 1
		}
		return 2
	}
	slices.SortStableFunc(v.Proposals, func(a, b Proposal) int { return cmp.Compare(rank(a), rank(b)) })
	return v, nil
}

func proposalView(r db.MatchProposal) (Proposal, error) {
	var b proposalBody
	if err := json.Unmarshal([]byte(r.Body), &b); err != nil {
		return Proposal{}, err
	}
	p := Proposal{
		ID: r.ID, RunID: r.RunID, Verdict: r.Verdict, State: r.State, Kind: b.Kind, Headline: b.Headline, Folder: b.Folder,
		FileIDs: b.FileIDs, Files: int64(len(b.FileIDs)), From: b.From, FromNote: b.FromNote, To: b.To, Reason: b.Reason,
		Checks: b.Checks, Leaves: b.Leaves, Remember: b.Remember, ChangeID: deref(r.ChangeID),
	}
	if p.FileIDs == nil {
		p.FileIDs = []int64{}
	}
	if p.Checks == nil {
		p.Checks = []ProposalCheck{}
	}
	return p, nil
}

// Dismiss leaves a proposal's files as they are.
func (s *Service) Dismiss(ctx context.Context, id int64) (Run, error) {
	r, err := s.q.GetMatchProposal(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return Run{}, ErrNotFound
	}
	if err != nil {
		return Run{}, err
	}
	if r.State == StateApplied {
		return Run{}, conflict("It was applied: undo it in the list of changes instead")
	}
	if r.State == StateOpen {
		if err := s.q.SetMatchProposalState(ctx, db.SetMatchProposalStateParams{State: StateDismissed, ID: id}); err != nil {
			return Run{}, err
		}
	}
	run, err := s.RunByID(ctx, r.RunID)
	if err == nil {
		s.runChanged(run.LibraryID, run.ID)
	}
	return run, err
}

// Discard dismisses a run's open proposals.
func (s *Service) Discard(ctx context.Context, runID int64) (Run, error) {
	run, err := s.q.GetMatchRun(ctx, runID)
	if errors.Is(err, sql.ErrNoRows) {
		return Run{}, ErrNotFound
	}
	if err != nil {
		return Run{}, err
	}
	if run.State == RunRunning || run.State == RunStopping {
		return Run{}, conflict("The run is still running: stop it first")
	}
	err = s.tx(ctx, func(q *db.Queries) error {
		if err := q.DismissOpenProposals(ctx, runID); err != nil {
			return err
		}
		return q.DiscardMatchRun(ctx, runID)
	})
	if err != nil {
		return Run{}, err
	}
	s.runChanged(run.LibraryID, runID)
	return s.RunByID(ctx, runID)
}

// identityKey is a file's match as a proposal remembers it.
func (s *Service) identityKey(ctx context.Context, fileID int64) (string, error) {
	st, err := s.currentState(ctx, s.q, fileID)
	if err != nil {
		return "", err
	}
	return st.Status + "|" + st.identity(), nil
}

// Apply applies one proposal, after checking its files are as they were.
func (s *Service) Apply(ctx context.Context, id int64, anyway bool, who auth.User) (Applied, error) {
	r, err := s.q.GetMatchProposal(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return Applied{}, ErrNotFound
	}
	if err != nil {
		return Applied{}, err
	}
	res := Applied{RunID: r.RunID, Remembered: []string{}, Failed: []string{}}
	var batches []string
	lib, err := s.applyOne(ctx, r, anyway, who, &res, &batches)
	if err != nil {
		return res, err
	}
	return s.applied(ctx, lib, res, batches)
}

// ApplyReady applies every open proposal of a run that is ready.
func (s *Service) ApplyReady(ctx context.Context, runID int64, who auth.User) (Applied, error) {
	run, err := s.q.GetMatchRun(ctx, runID)
	if errors.Is(err, sql.ErrNoRows) {
		return Applied{}, ErrNotFound
	}
	if err != nil {
		return Applied{}, err
	}
	res := Applied{RunID: runID, Remembered: []string{}, Failed: []string{}}
	rows, err := s.q.ListMatchProposals(ctx, runID)
	if err != nil {
		return res, err
	}
	var batches []string
	for _, r := range rows {
		if r.State != StateOpen || r.Verdict != Ready {
			continue
		}
		_, err := s.applyOne(ctx, r, false, who, &res, &batches)
		if err == nil {
			continue
		}
		if ctx.Err() != nil {
			return res, err
		}
		var head string
		if p, perr := proposalView(r); perr == nil {
			head = p.Headline
		}
		if cf, ok := errors.AsType[*Conflict](err); ok {
			res.Failed = append(res.Failed, head+": "+cf.Words)
			continue
		}
		s.log.Warn("applying a proposal", "proposal", r.ID, "err", err)
		res.Failed = append(res.Failed, head+": it couldn't be applied")
	}
	return s.applied(ctx, run.LibraryID, res, batches)
}

// applied fills in what applying left and moved.
func (s *Service) applied(ctx context.Context, libraryID int64, res Applied, batches []string) (Applied, error) {
	if len(batches) > 0 {
		m, err := s.q.CountMarksInBatches(ctx, batches)
		if err != nil {
			return res, err
		}
		res.MarksPeople, res.MarksFiles = m.People, m.Files
		s.libraryChanged(libraryID)
	}
	n, err := s.q.CountLibraryUnmatched(ctx, libraryID)
	if err != nil {
		return res, err
	}
	res.StillUnmatched = n
	if res.Run, err = s.RunByID(ctx, res.RunID); err != nil {
		return res, err
	}
	s.runChanged(libraryID, res.RunID)
	return res, nil
}

// applyOne applies one proposal through the matcher's own paths, as a
// change by who of the proposal's run.
func (s *Service) applyOne(ctx context.Context, r db.MatchProposal, anyway bool, who auth.User, res *Applied, batches *[]string) (int64, error) {
	var b proposalBody
	if err := json.Unmarshal([]byte(r.Body), &b); err != nil {
		return 0, err
	}
	switch {
	case r.State == StateApplied:
		return 0, conflict("It was applied already")
	case r.State == StateDismissed:
		return 0, conflict("It was dismissed")
	case r.Verdict == Unsure || b.To == nil:
		return 0, conflict("There's nothing to apply: match the files by hand")
	case r.Verdict == Look && !anyway:
		return 0, conflict("It needs a look: apply it anyway to go ahead")
	}
	run, err := s.q.GetMatchRun(ctx, r.RunID)
	if err != nil {
		return 0, err
	}
	files := make([]db.MediaFile, 0, len(b.FileIDs))
	for part := range slices.Chunk(b.FileIDs, 500) {
		got, err := s.q.ListMediaFilesByIDs(ctx, part)
		if err != nil {
			return 0, err
		}
		files = append(files, got...)
	}
	if len(files) != len(b.FileIDs) {
		return 0, conflict("Some of its files are gone")
	}
	for _, f := range files {
		if f.Status != "present" {
			return 0, conflict(filepath.Base(f.Path) + " is missing now")
		}
		// A folder moved to another library since: the run's library
		// would be the wrong one to match it in.
		if f.LibraryID != run.LibraryID {
			return 0, conflict("Its files changed since it was made")
		}
		now, err := s.identityKey(ctx, f.ID)
		if err != nil {
			return 0, err
		}
		if was, ok := b.Was[strconv.FormatInt(f.ID, 10)]; !ok || was != now {
			return 0, conflict("Its files changed since it was made")
		}
	}
	lib, err := s.q.GetLibrary(ctx, run.LibraryID)
	if err != nil {
		return 0, err
	}
	whose := "server"
	if run.KeyJson != nil {
		var k ai.StatusKey
		if json.Unmarshal([]byte(*run.KeyJson), &k) == nil && k.Whose != "" {
			whose = k.Whose
		}
	}
	batch := newBatch()
	actx := context.WithValue(ctx, batchKey{}, batch)
	actx = With(actx, By{Kind: ByProposal, UserID: who.ID, Name: who.Name, Whose: whose, RunID: run.ID})
	byID := map[int64]db.MediaFile{}
	for _, f := range files {
		byID[f.ID] = f
	}
	var matched int
	switch b.Kind {
	case ProposeSeason:
		if b.Rule == nil {
			return 0, conflict("It has no line-up to apply")
		}
		got, err := s.o.Matcher.ApplySeasons(actx, lib, []metadata.SeasonApply{{Rule: *b.Rule, Files: files}}, b.Remember)
		if err != nil {
			return 0, err
		}
		matched = got.Matched
	case ProposeShow:
		got, err := s.o.Matcher.ApplyGroup(actx, lib, files, b.TMDBID, b.Remember)
		if err != nil {
			return 0, err
		}
		matched = got.Matched
	case ProposeMovie:
		for _, f := range files {
			if err := s.o.Matcher.Put(actx, lib, f, metadata.Target{Movie: b.TMDBID}, metadata.StatusMatched, ""); err != nil {
				return 0, err
			}
			matched++
		}
	default:
		for _, pl := range b.Placed {
			f, ok := byID[pl.FileID]
			if !ok {
				continue
			}
			t := metadata.Target{Show: b.TMDBID}
			for _, e := range pl.Episodes {
				t.Episodes = append(t.Episodes, metadata.EpisodeNumber{Season: pl.Season, Number: e})
			}
			if err := s.o.Matcher.Put(actx, lib, f, t, metadata.StatusMatched, ""); err != nil {
				return 0, err
			}
			matched++
		}
	}
	changes, err := s.q.ListBatchMatchChanges(ctx, batch)
	if err != nil {
		return 0, err
	}
	var changeID *int64
	if len(changes) > 0 {
		changeID = &changes[0].ID
	}
	now := s.stamp()
	name := who.Name
	err = s.tx(ctx, func(q *db.Queries) error {
		if err := q.SetMatchProposalState(ctx, db.SetMatchProposalStateParams{State: StateApplied, ChangeID: changeID, ID: r.ID}); err != nil {
			return err
		}
		return q.SetMatchRunApplied(ctx, db.SetMatchRunAppliedParams{AppliedAt: &now, AppliedBy: &name, ID: run.ID})
	})
	if err != nil {
		return 0, err
	}
	res.Proposals++
	res.Files += int64(matched)
	if b.Remember && b.RememberWords != "" {
		res.Remembered = append(res.Remembered, b.RememberWords)
	}
	*batches = append(*batches, batch)
	return lib.ID, nil
}

// fromNote sums files up in a line: "8 files, E01 to E08, added 14
// November".
func fromNote(files []db.MediaFile) string {
	n := len(files)
	words := "1 file"
	if n != 1 {
		words = fmt.Sprintf("%d files", n)
	}
	var eps []int
	var earliest time.Time
	for _, f := range files {
		g := guessOf(f)
		eps = append(eps, g.Episodes...)
		if t := db.ParseTime(f.AddedAt); !t.IsZero() && (earliest.IsZero() || t.Before(earliest)) {
			earliest = t
		}
	}
	if len(eps) > 0 {
		slices.Sort(eps)
		if eps[0] == eps[len(eps)-1] {
			words += fmt.Sprintf(", E%02d", eps[0])
		} else {
			words += fmt.Sprintf(", E%02d to E%02d", eps[0], eps[len(eps)-1])
		}
	}
	if !earliest.IsZero() {
		words += ", added " + earliest.UTC().Format("2 January")
	}
	return words
}
