package api

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"strconv"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"watchmymedia/server/internal/ai"
	"watchmymedia/server/internal/events"
	"watchmymedia/server/internal/matching"
	"watchmymedia/server/internal/metadata"
	"watchmymedia/server/internal/playlog"
	"watchmymedia/server/internal/scanner"
)

// Matching, for admins: the record of every match change with undo, the
// server's own checks of matched files, the evidence a match is judged on,
// and Find matches, which asks a model for proposals that the server
// checks and an admin applies. With ai_playlog.go this is the
// matching-and-play-log area's part of the API.
//
// The record, undo, the checks and the evidence use no AI and work with it
// off. A model only proposes: every proposal's target is one the server
// supplied, the server runs its own checks on it, and nothing changes
// until an admin applies it. An applied proposal is a match change like
// any other, with the same undo.

// AIMatchingDeps are the services behind matching and a play's log.
type AIMatchingDeps struct {
	// Matching keeps the record of match changes, runs the checks and
	// Find matches; cmd/server gives it to the matcher. Without it the
	// matching routes answer 503.
	Matching *matching.Service
	// PlayLog keeps each play's lines and explains a play. Without it a
	// play has no lines.
	PlayLog *playlog.Keeper
}

// MatchRunChangedEvent is the match.run.changed event.
const MatchRunChangedEvent = "match.run.changed"

// MatchRunChanged is sent to admins when a Find matches run moves on: a
// group done, the run stopped or finished, a proposal applied or
// dismissed. Read getFindMatches again.
type MatchRunChanged struct {
	LibraryID int64 `json:"libraryId"`
	RunID     int64 `json:"runId"`
}

// MatchTarget is what a file or a group of files is, was or would be
// matched to.
type MatchTarget struct {
	Kind         string `json:"kind" doc:"unmatched (no match), movie, episodes (one or more episodes of a show) or season (a season's files lined up with a season of a show, from firstEpisode on). A plain string."`
	Words        string `json:"words" example:"Harbor Lights: Low Tide, Season 1" doc:"The target in words, as a list shows it."`
	TMDBID       int64  `json:"tmdbId,omitempty" required:"false" doc:"The movie's or show's TMDB id."`
	Title        string `json:"title,omitempty" required:"false" doc:"The movie's or show's title."`
	Year         int64  `json:"year,omitempty" required:"false"`
	MovieID      int64  `json:"movieId,omitempty" required:"false" doc:"The library's movie, when it has it."`
	ShowID       int64  `json:"showId,omitempty" required:"false" doc:"The library's show, when it has it."`
	Season       *int64 `json:"season,omitempty" required:"false" doc:"episodes and season: the season; 0 is specials."`
	FirstEpisode int64  `json:"firstEpisode,omitempty" required:"false" doc:"episodes: the first episode; season: the episode the first file goes to."`
	LastEpisode  int64  `json:"lastEpisode,omitempty" required:"false" doc:"episodes: the last, when more than one."`
	EpisodeTitle string `json:"episodeTitle,omitempty" required:"false" doc:"A single episode's title."`
	EpisodeCount int64  `json:"episodeCount,omitempty" required:"false" doc:"season: how many episodes TMDB lists in it."`
	AiredFrom    string `json:"airedFrom,omitempty" required:"false" doc:"When the episode, or the first of them, aired: YYYY-MM-DD."`
	AiredTo      string `json:"airedTo,omitempty" required:"false" doc:"When the last of them aired."`
	RuntimeMin   int64  `json:"runtimeMin,omitempty" required:"false" doc:"A single episode's or the movie's running time on TMDB."`
}

// MatchChangeBy is who or what made a match change.
type MatchChangeBy struct {
	Kind   string `json:"kind" doc:"hand (a person matched it by hand), proposal (a person applied a proposal made by AI), scan (the server, matching after a scan), rule (the server, by a line-up or a show remembered for the folder) or undo (a person undid an earlier change). A plain string."`
	UserID int64  `json:"userId,omitempty" required:"false" doc:"The person, for hand, proposal and undo."`
	Name   string `json:"name,omitempty" required:"false" doc:"The person's name as it was."`
	Whose  string `json:"whose,omitempty" required:"false" enum:"own,server" doc:"proposal: whose key the proposal was made on."`
}

// MatchChange is one change to what files are matched to: a file, or the
// files one decision moved together.
type MatchChange struct {
	ID          int64         `json:"id"`
	LibraryID   int64         `json:"libraryId"`
	At          time.Time     `json:"at"`
	By          MatchChangeBy `json:"by"`
	RunID       int64         `json:"runId,omitempty" required:"false" doc:"The Find matches run whose proposal this applied; undoMatchRun undoes all of a run's changes."`
	Subject     string        `json:"subject" example:"Harbor Lights, Season 4" doc:"What changed, in words: the file's name, or the folder as its files name it."`
	Files       int64         `json:"files" doc:"How many files the change moved."`
	FileIDs     []int64       `json:"fileIds" nullable:"false" doc:"The files, at most the first 100."`
	Before      MatchTarget   `json:"before" doc:"What they were matched to."`
	After       MatchTarget   `json:"after" doc:"What they are matched to since."`
	MarksMoved  int64         `json:"marksMoved" doc:"Watched marks that moved with the files to their new episodes: a person's mark made from a file follows it, unless they already have one there. Undo moves them back."`
	UndoneAt    *time.Time    `json:"undoneAt,omitempty" required:"false" doc:"When it was undone."`
	UndoneBy    string        `json:"undoneBy,omitempty" required:"false" doc:"Who undid it."`
	CanUndo     bool          `json:"canUndo" doc:"Undo is offered: it isn't undone, and nothing since stands in its way."`
	UndoBlocked string        `json:"undoBlocked,omitempty" required:"false" example:"Episode 5 has a newer file now" doc:"Why it can't be undone as things are, in words."`
}

// MatchRunSummary is a Find matches run as the list of changes shows it.
type MatchRunSummary struct {
	ID         int64      `json:"id"`
	AppliedAt  time.Time  `json:"appliedAt" doc:"When its proposals were last applied."`
	By         string     `json:"by" doc:"Who applied them."`
	Whose      string     `json:"whose" enum:"own,server" doc:"Whose key the proposals were made on."`
	Proposals  int64      `json:"proposals" doc:"Proposals applied."`
	Files      int64      `json:"files" doc:"Files they moved."`
	MarksFiles int64      `json:"marksFiles" doc:"Files a watched mark moved with."`
	UndoneAt   *time.Time `json:"undoneAt,omitempty" required:"false" doc:"When the whole run was undone."`
	CanUndo    bool       `json:"canUndo" doc:"Undo the whole run is offered: some of its changes can still be undone."`
}

type MatchChangeList struct {
	Items      []MatchChange     `json:"items" nullable:"false" doc:"Newest first. A run's changes carry its runId and come together."`
	Runs       []MatchRunSummary `json:"runs" nullable:"false" doc:"The runs the items belong to."`
	NextCursor string            `json:"nextCursor,omitempty" required:"false" doc:"Pass back as cursor for the next page; absent on the last."`
	Total      int64             `json:"total" doc:"Changes kept for the library."`
}

type MatchChangesInput struct {
	ID     int64  `path:"id" doc:"Library ID."`
	Cursor string `query:"cursor" required:"false"`
	Limit  int64  `query:"limit" default:"50" minimum:"1" maximum:"200"`
}

type MatchChangesOutput struct{ Body MatchChangeList }

// MatchUndo is what an undo put back.
type MatchUndo struct {
	Changes    []MatchChange `json:"changes" nullable:"false" doc:"The changes undone, as they are now."`
	Files      int64         `json:"files" doc:"Files put back as they were."`
	MarksMoved int64         `json:"marksMoved" doc:"Watched marks moved back with them."`
	Skipped    []MatchChange `json:"skipped" nullable:"false" doc:"A run's changes that couldn't be undone, each with undoBlocked. Empty for one change, which is refused with 409 instead."`
}

type MatchUndoOutput struct{ Body MatchUndo }

type MatchChangeIDInput struct {
	ID int64 `path:"id" doc:"The change."`
}

type MatchRunIDInput struct {
	ID int64 `path:"id" doc:"The run."`
}

// MatchCheckFailure is one of the server's checks a matched file fails.
type MatchCheckFailure struct {
	Check string `json:"check" doc:"title (the episode title in the file's name is another episode's), date (the file is older than the episode's air date) or length (the file's length is far from TMDB's running time). A plain string."`
	Words string `json:"words" example:"The name says \"Relay\", which is Episode 7's title." doc:"What the check found, in words."`
}

// MatchCheckFile is a matched file that fails one of the server's checks.
type MatchCheckFile struct {
	FileID       int64               `json:"fileId"`
	RelativePath string              `json:"relativePath" doc:"From the library folder the file is in."`
	Matched      MatchTarget         `json:"matched" doc:"What it is matched to."`
	Failures     []MatchCheckFailure `json:"failures" nullable:"false" doc:"The checks it fails, at least one."`
	DurationMs   int64               `json:"durationMs,omitempty" required:"false"`
	FileDate     *time.Time          `json:"fileDate,omitempty" required:"false" doc:"The file's own date."`
}

type MatchCheckList struct {
	Items     []MatchCheckFile `json:"items" nullable:"false"`
	Total     int64            `json:"total" doc:"Matched files that fail a check, for the tab's count."`
	CheckedAt *time.Time       `json:"checkedAt,omitempty" required:"false" doc:"When the checks last ran over the library. Absent before the first run."`
	Running   bool             `json:"running" doc:"The checks are running now; the list is the last run's until they finish."`
}

type MatchChecksInput struct {
	ID     int64 `path:"id" doc:"Library ID."`
	Limit  int64 `query:"limit" default:"100" minimum:"1" maximum:"500"`
	Offset int64 `query:"offset" default:"0" minimum:"0"`
}

type MatchChecksOutput struct{ Body MatchCheckList }

// EvidenceParsed is what the server read from a file's name.
type EvidenceParsed struct {
	Title        string `json:"title,omitempty" required:"false" doc:"The show's or movie's title, from the folder or the name."`
	Year         int    `json:"year,omitempty" required:"false"`
	Season       *int   `json:"season,omitempty" required:"false"`
	Episodes     []int  `json:"episodes,omitempty" required:"false" nullable:"false"`
	EpisodeTitle string `json:"episodeTitle,omitempty" required:"false" doc:"The episode title in the name, when it carries one."`
	AirDate      string `json:"airDate,omitempty" required:"false" doc:"For files named by air date, YYYY-MM-DD."`
}

// EvidenceFile is one file as a match is judged on.
type EvidenceFile struct {
	ID           int64          `json:"id"`
	RelativePath string         `json:"relativePath" doc:"From the library folder the file is in."`
	Name         string         `json:"name" doc:"The file's name."`
	FileDate     *time.Time     `json:"fileDate,omitempty" required:"false" doc:"The file's own date, which a match's air date should not be after."`
	AddedAt      time.Time      `json:"addedAt" doc:"When the server first saw it."`
	DurationMs   int64          `json:"durationMs,omitempty" required:"false"`
	Size         int64          `json:"size"`
	Parsed       EvidenceParsed `json:"parsed"`
	MatchStatus  string         `json:"matchStatus" doc:"As MediaFile.matchStatus."`
	Locked       bool           `json:"locked" doc:"A person matched it; the server's checks and Find matches leave it alone."`
	Matched      *MatchTarget   `json:"matched,omitempty" required:"false" doc:"What it is matched to now, when it is."`
}

// EvidenceNeighbour is what the files beside the asked-for ones are
// matched to.
type EvidenceNeighbour struct {
	Folder  string      `json:"folder" doc:"The folder, from the library folder."`
	Files   int64       `json:"files" doc:"Files in it matched to this."`
	Matched MatchTarget `json:"matched"`
}

// EvidenceSuggestion is one of the server's own suggestions for the files.
type EvidenceSuggestion struct {
	Source string      `json:"source" doc:"Where it came from: lineup (suggestSeasonLineUps), remembered (a show or line-up remembered for the folder), integration (Radarr or Sonarr knows the file), name (the name's own numbers) or search (TMDB's best result). A plain string."`
	Words  string      `json:"words" doc:"The suggestion in words."`
	Target MatchTarget `json:"target"`
}

// MatchEvidence is what a match for a group of files is judged on.
type MatchEvidence struct {
	Files       []EvidenceFile       `json:"files" nullable:"false"`
	Neighbours  []EvidenceNeighbour  `json:"neighbours" nullable:"false"`
	Suggestions []EvidenceSuggestion `json:"suggestions" nullable:"false"`
	Candidates  []metadata.Candidate `json:"candidates" nullable:"false" doc:"TMDB's candidates for the files' title, as listUnmatchedGroups gives them."`
}

type MatchEvidenceInput struct {
	ID      int64   `path:"id" doc:"Library ID."`
	FileIDs []int64 `query:"fileId" required:"false" doc:"The files, comma separated, 500 at most."`
	Folder  string  `query:"folder" required:"false" doc:"Or every file under this folder, from the library folder it is in."`
}

type MatchEvidenceOutput struct{ Body MatchEvidence }

// TMDBEpisode is an episode as TMDB lists it.
type TMDBEpisode struct {
	Number     int64  `json:"number"`
	Title      string `json:"title"`
	AirDate    string `json:"airDate,omitempty" required:"false" doc:"YYYY-MM-DD."`
	RuntimeMin int64  `json:"runtimeMin,omitempty" required:"false"`
}

// TMDBSeason is a season as TMDB lists it.
type TMDBSeason struct {
	Number   int64         `json:"number" doc:"0 is specials."`
	Name     string        `json:"name"`
	AirDate  string        `json:"airDate,omitempty" required:"false"`
	Episodes []TMDBEpisode `json:"episodes" nullable:"false"`
}

// TMDBShowEpisodes is a TMDB show's whole episode list, specials included.
type TMDBShowEpisodes struct {
	TMDBID  int64        `json:"tmdbId"`
	Title   string       `json:"title"`
	Year    int64        `json:"year,omitempty" required:"false"`
	Seasons []TMDBSeason `json:"seasons" nullable:"false" doc:"In order, specials (season 0) first when the show has them."`
}

type TMDBShowEpisodesInput struct {
	TMDBID int64 `path:"tmdbId" minimum:"1" doc:"TMDB show ID."`
}

type TMDBShowEpisodesOutput struct{ Body TMDBShowEpisodes }

// FindMatchesScope names the files a run works through.
type FindMatchesScope struct {
	Scope   string  `json:"scope" enum:"unmatched,checks" doc:"unmatched: the library's unmatched files; checks: the matched files that fail the server's checks (listMatchChecks)."`
	FileIDs []int64 `json:"fileIds,omitempty" required:"false" nullable:"false" maxItems:"5000" doc:"Only these of them. Absent: all."`
}

// FindMatchesEstimate is what a run would send and about what it would
// cost, before it starts.
type FindMatchesEstimate struct {
	Files       int64         `json:"files" doc:"Files the run would work through."`
	Groups      int64         `json:"groups" doc:"The groups they fall into: one call a group, and at most one more."`
	TokensLow   int64         `json:"tokensLow" doc:"Roughly the fewest tokens the run would use."`
	TokensHigh  int64         `json:"tokensHigh" doc:"Roughly the most."`
	CostLowUSD  *float64      `json:"costLowUsd,omitempty" required:"false" doc:"About what tokensLow costs in US dollars, from the provider's listed prices. Absent when the model's price isn't known."`
	CostHighUSD *float64      `json:"costHighUsd,omitempty" required:"false"`
	Key         *ai.StatusKey `json:"key,omitempty" required:"false" doc:"The key the run would use: the admin's own if they have one, else the server's. Absent when there is none, and then failure or a 403 says why."`
	Sends       string        `json:"sends" doc:"What the run sends, in English, to follow \"It sends\": a phrase, with no full stop."`
	NotSent     string        `json:"notSent,omitempty" required:"false" example:"who watched what" doc:"What the run never sends, in English, to follow \"It never sends\": a phrase, with no full stop."`
	Failure     *AIFailure    `json:"failure,omitempty" required:"false" doc:"Why a run couldn't start now though the feature is on: the limit is reached, or the key refused."`
	Held        int64         `json:"held,omitempty" required:"false" doc:"For the scope unmatched: unmatched files the run leaves out, and files doesn't count, because an admin's own choice holds them, as when a match was undone. They stay unmatched until someone matches them by hand. Absent when there are none."`
}

type FindMatchesEstimateInput struct {
	ID   int64 `path:"id" doc:"Library ID."`
	Body FindMatchesScope
}

type FindMatchesEstimateOutput struct{ Body FindMatchesEstimate }

// ProposalCheck is one of the server's own checks of a proposal.
type ProposalCheck struct {
	Check  string `json:"check" doc:"candidate (the target is one the server supplied), free (no target episode already has another file), title (episode titles in the names agree with the target's), date (the target aired on or before the files' dates), length (within 15% or five minutes of TMDB's running time) or count (a line-up's files number the season's episodes, or its first part). A plain string."`
	Result string `json:"result" enum:"pass,fail,none" doc:"none: there was nothing to check it on, such as no title in the names."`
	Passed int64  `json:"passed,omitempty" required:"false" doc:"Files that pass, where the check is made file by file."`
	Of     int64  `json:"of,omitempty" required:"false" doc:"Files checked."`
	Words  string `json:"words" example:"Titles agree · 8 of 8" doc:"The result in words."`
}

// MatchProposal is a proposed match for a group of files: a model's
// choice among the server's candidates, its reason, and the server's
// checks of it.
type MatchProposal struct {
	ID       int64           `json:"id"`
	RunID    int64           `json:"runId"`
	Verdict  string          `json:"verdict" enum:"ready,look,unsure" doc:"ready: candidate and free pass, none of the other checks fails and at least two pass. look: it needs a look, and applying takes anyway. unsure: the model said it can't tell, and there is no target: match by hand."`
	State    string          `json:"state" enum:"open,applied,dismissed" doc:"open until an admin applies or dismisses it."`
	Kind     string          `json:"kind" doc:"season (line a season's files up with a season of a show), episodes (match files to episodes), special (match a file to a special), show (the files are this show, each by its own numbers), movie or none (unsure). A plain string."`
	Headline string          `json:"headline" example:"Line up Season 4 with another show's season 1" doc:"The proposal in a line."`
	Folder   string          `json:"folder" example:"TV/Harbor Lights/Season 04/" doc:"The folder, or the file when there is one, from the library folder."`
	FileIDs  []int64         `json:"fileIds" nullable:"false"`
	Files    int64           `json:"files"`
	From     MatchTarget     `json:"from" doc:"What the files are now: unmatched, or for a file the checks found, what it is on."`
	FromNote string          `json:"fromNote,omitempty" required:"false" example:"8 files, E01 to E08, added 14 November" doc:"The files in a line."`
	To       *MatchTarget    `json:"to,omitempty" required:"false" doc:"The proposed match. Absent when unsure."`
	Reason   string          `json:"reason" doc:"The model's reason, a sentence or two, as plain text. Made by AI."`
	Checks   []ProposalCheck `json:"checks" nullable:"false" doc:"The server's own checks, in order. Empty when unsure."`
	Leaves   string          `json:"leaves,omitempty" required:"false" example:"Applying would leave episodes 5 and 10 without a file." doc:"What applying would leave undone, when it needs a look."`
	Remember bool            `json:"remember" doc:"Applying also remembers the match for the folder, so new files there follow it: a line-up that runs consecutively, or a show for a folder."`
	ChangeID int64           `json:"changeId,omitempty" required:"false" doc:"applied: the match change it made, for undoMatchChange."`
}

// MatchRunCounts counts a run's proposals.
type MatchRunCounts struct {
	Ready       int64 `json:"ready" doc:"Open proposals that are ready."`
	ReadyFiles  int64 `json:"readyFiles" doc:"Files they would match."`
	Look        int64 `json:"look"`
	LookFiles   int64 `json:"lookFiles"`
	Unsure      int64 `json:"unsure"`
	UnsureFiles int64 `json:"unsureFiles"`
	Applied     int64 `json:"applied"`
	Dismissed   int64 `json:"dismissed"`
}

// MatchRun is a Find matches run and its proposals.
type MatchRun struct {
	ID         int64           `json:"id"`
	LibraryID  int64           `json:"libraryId"`
	Scope      string          `json:"scope" enum:"unmatched,checks"`
	State      string          `json:"state" enum:"running,stopping,stopped,done,failed" doc:"stopping: Stop after this group was pressed, and the group in hand is finishing. stopped and done have proposals to apply; failed has those made before it failed, and failure says why."`
	StartedAt  time.Time       `json:"startedAt"`
	FinishedAt *time.Time      `json:"finishedAt,omitempty" required:"false"`
	By         string          `json:"by" doc:"The admin who started it."`
	Key        *ai.StatusKey   `json:"key,omitempty" required:"false" doc:"The key the run uses: that admin's own, else the server's."`
	Files      int64           `json:"files" doc:"Files the run works through."`
	Groups     int64           `json:"groups"`
	GroupsDone int64           `json:"groupsDone"`
	Current    string          `json:"current,omitempty" required:"false" example:"Copperline, Season 3" doc:"running: the group in hand."`
	Tokens     int64           `json:"tokens" doc:"Tokens the run has used."`
	CostUSD    *float64        `json:"costUsd,omitempty" required:"false" doc:"About what they cost. An estimate."`
	Counts     MatchRunCounts  `json:"counts"`
	Proposals  []MatchProposal `json:"proposals" nullable:"false" doc:"Ready first, then those that need a look, then unsure; applied and dismissed ones last."`
	Failure    *AIFailure      `json:"failure,omitempty" required:"false" doc:"failed: why."`
	Discarded  bool            `json:"discarded" doc:"Its open proposals were discarded."`
}

// FindMatchesState is a library's Find matches as its Unmatched page
// shows it.
type FindMatchesState struct {
	Run *MatchRun `json:"run,omitempty" required:"false" doc:"The library's newest run, while it runs or has proposals open or applied. Absent before the first, and once its proposals are discarded."`
}

type FindMatchesOutput struct{ Body FindMatchesState }

type MatchRunOutput struct{ Body MatchRun }

type StartFindMatchesInput struct {
	ID   int64 `path:"id" doc:"Library ID."`
	Body FindMatchesScope
}

type MatchProposalIDInput struct {
	ID int64 `path:"id" doc:"The proposal."`
}

type ApplyMatchProposalInput struct {
	ID   int64 `path:"id" doc:"The proposal."`
	Body struct {
		Anyway bool `json:"anyway,omitempty" required:"false" doc:"Apply a proposal that needs a look. Without it only a ready one is applied."`
	}
}

// MatchApplied is what applying proposals did.
type MatchApplied struct {
	RunID          int64    `json:"runId"`
	Proposals      int64    `json:"proposals" doc:"Proposals applied by this request."`
	Files          int64    `json:"files" doc:"Files matched."`
	MarksPeople    int64    `json:"marksPeople" doc:"People whose watched marks moved with a file."`
	MarksFiles     int64    `json:"marksFiles" doc:"Files a watched mark moved with."`
	Remembered     []string `json:"remembered" nullable:"false" example:"New Season 4 files in Harbor Lights will go to Low Tide too." doc:"What was remembered for new files, a line each."`
	StillUnmatched int64    `json:"stillUnmatched" doc:"Files of the library still unmatched."`
	Failed         []string `json:"failed" nullable:"false" doc:"Proposals that couldn't be applied, a line each, such as one whose files changed since it was made."`
	Run            MatchRun `json:"run" doc:"The run as it is now."`
}

type MatchAppliedOutput struct{ Body MatchApplied }

func registerMatching(h huma.API, deps Deps) {
	admin := func(id, method, path, summary, description string) huma.Operation {
		return adminOp(h, huma.Operation{OperationID: id, Method: method, Path: Prefix + path, Summary: summary + " (admin)", Description: description + " From API level 44.", Tags: []string{matchingTag}})
	}
	m := deps.AI.Matching.Matching
	running := func() error {
		if m == nil {
			return huma.Error503ServiceUnavailable("matching is not running on this server")
		}
		return nil
	}

	huma.Register(h, admin("listMatchChanges", http.MethodGet, "/libraries/{id}/match-changes", "Every change to what a library's files are matched to",
		"Whoever made it: a person by hand, a person applying an AI proposal, or the server after a scan or by a remembered rule. Newest first. Uses no AI."),
		func(ctx context.Context, in *MatchChangesInput) (*MatchChangesOutput, error) {
			if err := running(); err != nil {
				return nil, err
			}
			var offset int64
			if in.Cursor != "" {
				n, err := strconv.ParseInt(in.Cursor, 10, 64)
				if err != nil || n < 0 {
					return nil, huma.Error422UnprocessableEntity("cursor is not one this list gave")
				}
				offset = n
			}
			if _, err := deps.Queries.GetLibrary(ctx, in.ID); err != nil {
				return nil, libraryErr(err)
			}
			page, err := m.Changes(ctx, in.ID, offset, in.Limit)
			if err != nil {
				return nil, matchingErr(err)
			}
			out := MatchChangeList{Items: matchChanges(page.Items), Runs: []MatchRunSummary{}, Total: page.Total}
			for _, r := range page.Runs {
				out.Runs = append(out.Runs, MatchRunSummary(r))
			}
			if page.Next > 0 {
				out.NextCursor = strconv.FormatInt(page.Next, 10)
			}
			return &MatchChangesOutput{Body: out}, nil
		})

	huma.Register(h, admin("undoMatchChange", http.MethodPost, "/match-changes/{id}/undo", "Undo one match change",
		"Puts the files, and the watched marks that moved with them, back as they were, through the matcher's own paths; the undo is a change of its own in the record. 409, with the reason in its words and nothing changed, when something since stands in the way, such as an episode given a newer file; 404 for no such change."),
		func(ctx context.Context, in *MatchChangeIDInput) (*MatchUndoOutput, error) {
			if err := running(); err != nil {
				return nil, err
			}
			u, err := currentUser(ctx)
			if err != nil {
				return nil, err
			}
			res, err := m.UndoChange(ctx, in.ID, u)
			if err != nil {
				return nil, matchingErr(err)
			}
			return &MatchUndoOutput{Body: matchUndo(res)}, nil
		})

	huma.Register(h, admin("undoMatchRun", http.MethodPost, "/match-runs/{id}/undo", "Undo every change a Find matches run made",
		"Each of the run's changes that can be undone is; the others come back in skipped with the reason. 404 for no such run."),
		func(ctx context.Context, in *MatchRunIDInput) (*MatchUndoOutput, error) {
			if err := running(); err != nil {
				return nil, err
			}
			u, err := currentUser(ctx)
			if err != nil {
				return nil, err
			}
			res, err := m.UndoRun(ctx, in.ID, u)
			if err != nil {
				return nil, matchingErr(err)
			}
			return &MatchUndoOutput{Body: matchUndo(res)}, nil
		})

	huma.Register(h, admin("listMatchChecks", http.MethodGet, "/libraries/{id}/match-checks", "Matched files that fail the server's own checks",
		"The server compares each matched file that no person matched or accepted with what it is matched to: the episode title in its name, its date against the air date, its length against TMDB's running time. Those that fail one are listed with the reason. Uses no AI."),
		func(ctx context.Context, in *MatchChecksInput) (*MatchChecksOutput, error) {
			if err := running(); err != nil {
				return nil, err
			}
			list, err := m.Checks(ctx, in.ID, in.Offset, in.Limit)
			if err != nil {
				return nil, matchingErr(err)
			}
			return &MatchChecksOutput{Body: matchCheckList(list)}, nil
		})

	huma.Register(h, admin("runMatchChecks", http.MethodPost, "/libraries/{id}/match-checks", "Run the server's checks over a library's matched files again",
		"They also run after a scan that changed something. Replies at once with running true; library.changed follows when the list has changed."),
		func(ctx context.Context, in *struct {
			ID int64 `path:"id" doc:"Library ID."`
		}) (*MatchChecksOutput, error) {
			if err := running(); err != nil {
				return nil, err
			}
			if _, err := deps.Queries.GetLibrary(ctx, in.ID); err != nil {
				return nil, libraryErr(err)
			}
			m.RunChecks(in.ID)
			list, err := m.Checks(ctx, in.ID, 0, 100)
			if err != nil {
				return nil, matchingErr(err)
			}
			out := matchCheckList(list)
			out.Running = true
			return &MatchChecksOutput{Body: out}, nil
		})

	huma.Register(h, admin("acceptFileMatch", http.MethodPost, "/files/{id}/match/accept", "Say a matched file's match is right",
		"Keeps the match and stops the checks listing the file, until it is matched again. 404 for no such file; 409 for one that isn't matched."),
		func(ctx context.Context, in *FileIDInput) (*struct{}, error) {
			if err := running(); err != nil {
				return nil, err
			}
			lib, err := m.Accept(ctx, in.ID)
			if err != nil {
				return nil, matchingErr(err)
			}
			if deps.Bus != nil {
				deps.Bus.Publish(events.Event{Type: "library.changed", Data: scanner.LibraryChanged{LibraryID: lib}})
			}
			return nil, nil
		})

	huma.Register(h, admin("getMatchEvidence", http.MethodGet, "/libraries/{id}/evidence", "What a match for a file or a folder is judged on",
		"For the files asked for: each one's name, dates, length and what the server read from its name; what the files beside them are matched to; the server's own suggestions with where each came from; and TMDB's candidates. Give fileId or folder. Uses no AI: it is what Find matches sends, and what a person matching by hand wants to see."),
		func(ctx context.Context, in *MatchEvidenceInput) (*MatchEvidenceOutput, error) {
			if err := running(); err != nil {
				return nil, err
			}
			if len(in.FileIDs) == 0 && in.Folder == "" {
				return nil, huma.Error422UnprocessableEntity("give fileId or folder")
			}
			if len(in.FileIDs) > matching.MaxEvidenceFiles {
				return nil, huma.Error422UnprocessableEntity(fmt.Sprintf("at most %d files at once", matching.MaxEvidenceFiles))
			}
			if _, err := deps.Queries.GetLibrary(ctx, in.ID); err != nil {
				return nil, libraryErr(err)
			}
			ev, err := m.EvidenceFor(ctx, in.ID, in.FileIDs, in.Folder)
			if err != nil {
				return nil, matchingErr(err)
			}
			return &MatchEvidenceOutput{Body: matchEvidence(ev)}, nil
		})

	huma.Register(h, admin("getTMDBShowEpisodes", http.MethodGet, "/tmdb/shows/{tmdbId}/episodes", "A TMDB show's seasons and episodes, specials included",
		"Every episode's title, air date and running time, for a show whether or not the library has it. 404 when TMDB has no such show; 502 when TMDB can't be asked."),
		func(ctx context.Context, in *TMDBShowEpisodesInput) (*TMDBShowEpisodesOutput, error) {
			if err := running(); err != nil {
				return nil, err
			}
			if err := tmdbReady(deps); err != nil {
				return nil, err
			}
			show, err := m.TMDBShowEpisodes(ctx, int(in.TMDBID))
			if errors.Is(err, matching.ErrNotFound) {
				return nil, huma.Error404NotFound("TMDB has no such show")
			}
			if err != nil {
				return nil, otherService("TMDB", huma.Error502BadGateway("TMDB could not be asked: "+err.Error()))
			}
			return &TMDBShowEpisodesOutput{Body: tmdbShowEpisodes(show)}, nil
		})

	huma.Register(h, admin("estimateFindMatches", http.MethodPost, "/libraries/{id}/find-matches/estimate", "What a Find matches run would send and about what it would cost",
		"Sends nothing. 403 ai-unavailable while the acting admin has no Fix matches."),
		func(ctx context.Context, in *FindMatchesEstimateInput) (*FindMatchesEstimateOutput, error) {
			if err := running(); err != nil {
				return nil, err
			}
			p, err := aiPerson(ctx)
			if err != nil {
				return nil, err
			}
			est, err := m.EstimateRun(ctx, in.ID, in.Body.Scope, in.Body.FileIDs, p)
			if err != nil {
				if _, err := aiOutcome(err); err != nil {
					return nil, matchingErr(err)
				}
				return nil, err
			}
			out := FindMatchesEstimate{Files: est.Files, Groups: est.Groups, TokensLow: est.TokensLow, TokensHigh: est.TokensHigh,
				CostLowUSD: est.CostLowUSD, CostHighUSD: est.CostHighUSD, Key: est.Key, Sends: est.Sends, NotSent: est.NotSent, Held: est.Held}
			if est.Failure != nil {
				f := AIFailure(*est.Failure)
				f.Detail = ai.Sentence(f.Detail)
				out.Failure = &f
			}
			return &FindMatchesEstimateOutput{Body: out}, nil
		})

	huma.Register(h, admin("startFindMatches", http.MethodPost, "/libraries/{id}/find-matches", "Start a Find matches run",
		"Works through the files group by group in the background, on the acting admin's own key if they have one, else the server's, and proposes a match for each with its reason. Nothing in the library changes while it runs or when it ends. One run a library at a time: 409 while one runs. Starting a new run discards the open proposals of the one before. 403 ai-unavailable while the acting admin has no Fix matches. Sends match.run.changed to admins as it moves on."),
		func(ctx context.Context, in *StartFindMatchesInput) (*MatchRunOutput, error) {
			if err := running(); err != nil {
				return nil, err
			}
			u, err := currentUser(ctx)
			if err != nil {
				return nil, err
			}
			p, err := aiPerson(ctx)
			if err != nil {
				return nil, err
			}
			run, err := m.StartRun(ctx, in.ID, in.Body.Scope, in.Body.FileIDs, u, p)
			if err != nil {
				if _, err := aiOutcome(err); err != nil {
					return nil, matchingErr(err)
				}
				return nil, err
			}
			return &MatchRunOutput{Body: matchRun(run)}, nil
		})

	huma.Register(h, admin("getFindMatches", http.MethodGet, "/libraries/{id}/find-matches", "A library's Find matches run and its proposals",
		"The newest run: its progress while it runs, and its proposals with the server's checks of each. Works with AI off, when it shows what an earlier run left."),
		func(ctx context.Context, in *struct {
			ID int64 `path:"id" doc:"Library ID."`
		}) (*FindMatchesOutput, error) {
			if err := running(); err != nil {
				return nil, err
			}
			if _, err := deps.Queries.GetLibrary(ctx, in.ID); err != nil {
				return nil, libraryErr(err)
			}
			run, err := m.Latest(ctx, in.ID)
			if err != nil {
				return nil, matchingErr(err)
			}
			out := FindMatchesState{}
			if run != nil {
				r := matchRun(*run)
				out.Run = &r
			}
			return &FindMatchesOutput{Body: out}, nil
		})

	huma.Register(h, admin("stopFindMatches", http.MethodPost, "/match-runs/{id}/stop", "Stop a Find matches run after the group in hand",
		"The group being worked on finishes, so what was paid for isn't lost; the proposals made so far stay. 409 for a run that isn't running."),
		func(ctx context.Context, in *MatchRunIDInput) (*MatchRunOutput, error) {
			if err := running(); err != nil {
				return nil, err
			}
			run, err := m.Stop(ctx, in.ID)
			if err != nil {
				return nil, matchingErr(err)
			}
			return &MatchRunOutput{Body: matchRun(run)}, nil
		})

	huma.Register(h, admin("applyMatchProposal", http.MethodPost, "/match-proposals/{id}/apply", "Apply one proposal",
		"The server checks the proposal again against the files as they are now, then matches them through the matcher's own paths, as a match change that can be undone. A proposal that needs a look is applied only with anyway. 409 for one already applied or dismissed, for one that needs a look without anyway, and for one whose files changed since it was made."),
		func(ctx context.Context, in *ApplyMatchProposalInput) (*MatchAppliedOutput, error) {
			if err := running(); err != nil {
				return nil, err
			}
			u, err := currentUser(ctx)
			if err != nil {
				return nil, err
			}
			res, err := m.Apply(ctx, in.ID, in.Body.Anyway, u)
			if err != nil {
				return nil, matchingErr(err)
			}
			return &MatchAppliedOutput{Body: matchApplied(res)}, nil
		})

	huma.Register(h, admin("applyReadyMatchProposals", http.MethodPost, "/match-runs/{id}/apply-ready", "Apply every proposal of a run that is ready",
		"Each as applyMatchProposal does; those that need a look and those the model couldn't tell are left. One that can't be applied any more is listed in failed and doesn't stop the rest."),
		func(ctx context.Context, in *MatchRunIDInput) (*MatchAppliedOutput, error) {
			if err := running(); err != nil {
				return nil, err
			}
			u, err := currentUser(ctx)
			if err != nil {
				return nil, err
			}
			res, err := m.ApplyReady(ctx, in.ID, u)
			if err != nil {
				return nil, matchingErr(err)
			}
			return &MatchAppliedOutput{Body: matchApplied(res)}, nil
		})

	huma.Register(h, admin("dismissMatchProposal", http.MethodPost, "/match-proposals/{id}/dismiss", "Dismiss one proposal",
		"Its files stay as they are, on the Unmatched page. 409 for one already applied."),
		func(ctx context.Context, in *MatchProposalIDInput) (*MatchRunOutput, error) {
			if err := running(); err != nil {
				return nil, err
			}
			run, err := m.Dismiss(ctx, in.ID)
			if err != nil {
				return nil, matchingErr(err)
			}
			return &MatchRunOutput{Body: matchRun(run)}, nil
		})

	huma.Register(h, admin("discardMatchProposals", http.MethodPost, "/match-runs/{id}/discard", "Discard a run's open proposals",
		"Applied ones stay applied, and in the record. 409 while the run still runs: stop it first."),
		func(ctx context.Context, in *MatchRunIDInput) (*MatchRunOutput, error) {
			if err := running(); err != nil {
				return nil, err
			}
			run, err := m.Discard(ctx, in.ID)
			if err != nil {
				return nil, matchingErr(err)
			}
			return &MatchRunOutput{Body: matchRun(run)}, nil
		})
}

// MatchRunPublisher tells admins a Find matches run moved on, with the
// event's own type, so the event stream names it match.run.changed.
func MatchRunPublisher(bus *events.Bus) func(libraryID, runID int64) {
	return func(libraryID, runID int64) {
		if bus != nil {
			bus.Publish(events.Event{Type: MatchRunChangedEvent, Data: MatchRunChanged{LibraryID: libraryID, RunID: runID}})
		}
	}
}

// matchingErr words the matching service's refusals.
func matchingErr(err error) error {
	if errors.Is(err, matching.ErrNotFound) {
		return huma.Error404NotFound("not found")
	}
	if c, ok := errors.AsType[*matching.Conflict](err); ok {
		return huma.Error409Conflict(c.Words)
	}
	return err
}

// libraryErr is a library that couldn't be read: 404 for none.
func libraryErr(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return huma.Error404NotFound("library not found")
	}
	return err
}

func matchChanges(cs []matching.Change) []MatchChange {
	out := make([]MatchChange, 0, len(cs))
	for _, c := range cs {
		ids := c.FileIDs
		if ids == nil {
			ids = []int64{}
		}
		out = append(out, MatchChange{ID: c.ID, LibraryID: c.LibraryID, At: c.At,
			By:    MatchChangeBy{Kind: c.By.Kind, UserID: c.By.UserID, Name: c.By.Name, Whose: c.By.Whose},
			RunID: c.RunID, Subject: c.Subject, Files: c.Files, FileIDs: ids, Before: MatchTarget(c.Before), After: MatchTarget(c.After),
			MarksMoved: c.MarksMoved, UndoneAt: c.UndoneAt, UndoneBy: c.UndoneBy, CanUndo: c.CanUndo, UndoBlocked: c.UndoBlocked})
	}
	return out
}

func matchUndo(u matching.Undo) MatchUndo {
	return MatchUndo{Changes: matchChanges(u.Changes), Files: u.Files, MarksMoved: u.MarksMoved, Skipped: matchChanges(u.Skipped)}
}

func matchCheckList(l matching.CheckList) MatchCheckList {
	out := MatchCheckList{Items: make([]MatchCheckFile, 0, len(l.Items)), Total: l.Total, CheckedAt: l.CheckedAt, Running: l.Running}
	for _, f := range l.Items {
		fails := make([]MatchCheckFailure, 0, len(f.Failures))
		for _, x := range f.Failures {
			fails = append(fails, MatchCheckFailure(x))
		}
		out.Items = append(out.Items, MatchCheckFile{FileID: f.FileID, RelativePath: filepath.ToSlash(f.RelativePath), Matched: MatchTarget(f.Matched), Failures: fails, DurationMs: f.DurationMs, FileDate: f.FileDate})
	}
	return out
}

func matchEvidence(ev matching.Evidence) MatchEvidence {
	out := MatchEvidence{Files: []EvidenceFile{}, Neighbours: []EvidenceNeighbour{}, Suggestions: []EvidenceSuggestion{}, Candidates: ev.Candidates}
	if out.Candidates == nil {
		out.Candidates = []metadata.Candidate{}
	}
	for _, f := range ev.Files {
		e := EvidenceFile{ID: f.ID, RelativePath: filepath.ToSlash(f.RelativePath), Name: f.Name, FileDate: f.FileDate, AddedAt: f.AddedAt, DurationMs: f.DurationMs, Size: f.Size,
			Parsed:      EvidenceParsed(f.Parsed),
			MatchStatus: f.MatchStatus, Locked: f.Locked}
		if f.Matched != nil {
			t := MatchTarget(*f.Matched)
			e.Matched = &t
		}
		out.Files = append(out.Files, e)
	}
	for _, n := range ev.Neighbours {
		out.Neighbours = append(out.Neighbours, EvidenceNeighbour{Folder: n.Folder, Files: n.Files, Matched: MatchTarget(n.Matched)})
	}
	for _, s := range ev.Suggestions {
		out.Suggestions = append(out.Suggestions, EvidenceSuggestion{Source: s.Source, Words: s.Words, Target: MatchTarget(s.Target)})
	}
	return out
}

func tmdbShowEpisodes(s matching.ShowEpisodes) TMDBShowEpisodes {
	out := TMDBShowEpisodes{TMDBID: s.TMDBID, Title: s.Title, Year: s.Year, Seasons: []TMDBSeason{}}
	for _, season := range s.Seasons {
		ts := TMDBSeason{Number: int64(season.SeasonNumber), Name: season.Name, AirDate: season.AirDate, Episodes: []TMDBEpisode{}}
		for _, e := range season.Episodes {
			ts.Episodes = append(ts.Episodes, TMDBEpisode{Number: int64(e.EpisodeNumber), Title: e.Name, AirDate: e.AirDate, RuntimeMin: int64(e.Runtime)})
		}
		out.Seasons = append(out.Seasons, ts)
	}
	return out
}

func matchRun(r matching.Run) MatchRun {
	out := MatchRun{ID: r.ID, LibraryID: r.LibraryID, Scope: r.Scope, State: r.State, StartedAt: r.StartedAt, FinishedAt: r.FinishedAt, By: r.By, Key: r.Key,
		Files: r.Files, Groups: r.Groups, GroupsDone: r.GroupsDone, Current: r.Current, Tokens: r.Tokens, CostUSD: r.CostUSD,
		Counts: MatchRunCounts(r.Counts), Proposals: make([]MatchProposal, 0, len(r.Proposals)), Discarded: r.Discarded}
	if r.Failure != nil {
		// A run's failure is kept with it, so one kept before details
		// were whole sentences is made one here.
		f := AIFailure(*r.Failure)
		f.Detail = ai.Sentence(f.Detail)
		out.Failure = &f
	}
	for _, p := range r.Proposals {
		checks := make([]ProposalCheck, 0, len(p.Checks))
		for _, c := range p.Checks {
			checks = append(checks, ProposalCheck(c))
		}
		ids := p.FileIDs
		if ids == nil {
			ids = []int64{}
		}
		mp := MatchProposal{ID: p.ID, RunID: p.RunID, Verdict: p.Verdict, State: p.State, Kind: p.Kind, Headline: p.Headline, Folder: p.Folder,
			FileIDs: ids, Files: p.Files, From: MatchTarget(p.From), FromNote: p.FromNote, Reason: p.Reason, Checks: checks, Leaves: p.Leaves,
			Remember: p.Remember, ChangeID: p.ChangeID}
		if p.To != nil {
			t := MatchTarget(*p.To)
			mp.To = &t
		}
		out.Proposals = append(out.Proposals, mp)
	}
	return out
}

func matchApplied(a matching.Applied) MatchApplied {
	out := MatchApplied{RunID: a.RunID, Proposals: a.Proposals, Files: a.Files, MarksPeople: a.MarksPeople, MarksFiles: a.MarksFiles,
		Remembered: a.Remembered, StillUnmatched: a.StillUnmatched, Failed: a.Failed, Run: matchRun(a.Run)}
	if out.Remembered == nil {
		out.Remembered = []string{}
	}
	if out.Failed == nil {
		out.Failed = []string{}
	}
	return out
}
