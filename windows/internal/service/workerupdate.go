package service

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf16"

	"watchmymedia/windows/internal/release"
	"watchmymedia/windows/internal/worker"
)

// A worker updates with no one there. Its program writes update.json,
// {"version": "3.3.1"}, in its folder when its server runs another
// release, as a worker converts only on its server's exact version: the
// service's program in the service's folder, a signed-in worker's in that
// person's. A scheduled task installs it as SYSTEM (-service
// worker-update), as the installer needs an administrator: the service, or
// the signed-in tray, writes an event when the program asks, which starts
// the task, and the task also looks once a day. Someone may also install
// it from the tray, after Windows asks for an administrator. Both go
// through Updater.Install, and Decide is the one guard on trying again.
//
// What SYSTEM installs is only as trusted as who could write the ask. The
// service's folder is SYSTEM's, Administrators' and the service's alone,
// checked before it is read: the task follows its version exactly, older
// or a beta too, as the worker runs its server's release. A signed-in
// person's file is theirs to write, so from it the task installs only a
// newer release of the kind installed (a beta only over a beta), and
// leaves anything else to an administrator, from the tray.
const (
	UpdateFile   = "update.json"
	UpdateTask   = `\WatchMyMedia\Worker update`
	UpdateSource = "WatchMyMedia worker"
	UpdateEvent  = 100
	// runLimit is how long a try may install before another may start: the
	// task's own limit.
	runLimit = 2 * time.Hour
	// maxAsked caps what is read of an update.json.
	maxAsked = 4 << 10
)

// Asker is who asked for a version.
type Asker int

const (
	// ByWorker: a worker signed in as a person, from a file they may
	// write.
	ByWorker Asker = iota
	// ByService: the service's worker, from its own folder, checked.
	ByService
	// ByAdmin: someone at the tray, after Windows asked for an
	// administrator.
	ByAdmin
)

// UpdateArgs follow the tray app's path in the task's command line.
var UpdateArgs = []string{"-no-browser", "-service", "worker-update"}

// An Attempt is the last try at installing a version, kept where the PC's
// users may read it (UpdateKey), for the tray to say how it went.
type Attempt struct {
	Version string    `json:"version"`
	At      time.Time `json:"at"`
	// Service and Worker are the service's asks' failures in a row and
	// signed-in workers', kept apart: a person may write their own ask,
	// and nothing they ask makes the service's wait. Each wait is for any
	// version, so that asking for one and another in turn doesn't skip
	// it. Someone at the tray waits for neither and adds to neither.
	Service Waits `json:"service,omitzero"`
	Worker  Waits `json:"worker,omitzero"`
	// Code is the installer's exit code the last time, -1 when it didn't
	// run.
	Code int `json:"code,omitempty"`
	// Running: installing now.
	Running bool `json:"running,omitempty"`
	// Problem says why the last try failed or was refused, for people;
	// NotReleased, that the version isn't out for Windows yet.
	Problem     string `json:"problem,omitempty"`
	NotReleased bool   `json:"notReleased,omitempty"`
	// Blocked is the folder it updates from when someone else made it
	// first: no try succeeds until an administrator deletes it. Refused
	// says why, and the fix, in words.
	Blocked string `json:"blocked,omitempty"`
	Refused string `json:"refused,omitempty"`
	// Unsigned: what it downloaded wasn't signed by WatchMyMedia.
	Unsigned bool `json:"unsigned,omitempty"`
	// Installing: the installer runs, got and checked. Running without
	// it, the task is getting it.
	Installing bool `json:"installing,omitempty"`
	// ByHand is why the task leaves Version to an administrator, who
	// installs it from the tray: a signed-in worker asked for an older
	// release, or a beta over a release.
	ByHand string `json:"byHand,omitempty"`
	// Said is the refusals logged since the last install, each once,
	// whichever ask comes between: the task looks at every ask each
	// time. NotOut is when each version asked for was last found not out
	// for Windows: it is looked for again after an hour, and said once.
	Said   []string             `json:"said,omitempty"`
	NotOut map[string]time.Time `json:"notOut,omitempty"`
}

// Kept for a while, then said again: how many refusals, and how long a
// version not out for Windows.
const (
	keptSaid   = 8
	keptNotOut = 7 * 24 * time.Hour
)

// Waits are one asker's tries in a row that failed, the last at FailedAt.
type Waits struct {
	Failures int       `json:"failures,omitempty"`
	FailedAt time.Time `json:"failedAt,omitzero"`
}

// waits are by's, nil for someone at the tray.
func (a *Attempt) waits(by Asker) *Waits {
	switch by {
	case ByService:
		return &a.Service
	case ByWorker:
		return &a.Worker
	}
	return nil
}

// tally is a new record of v that keeps each asker's failures so far,
// what was said, and the versions not out for Windows a while ago.
func (a Attempt) tally(v string, at time.Time) Attempt {
	t := Attempt{Version: v, At: at, Service: a.Service, Worker: a.Worker, Said: slices.Clone(a.Said)}
	for version, looked := range a.NotOut {
		if at.Before(looked.Add(keptNotOut)) {
			if t.NotOut == nil {
				t.NotOut = map[string]time.Time{}
			}
			t.NotOut[version] = looked
		}
	}
	return t
}

// Failed: the last try of v didn't install it.
func (a Attempt) Failed(v string) bool {
	return a.Version == release.Bare(v) && !a.Running && a.Problem != ""
}

// Install is what the tray says of updating to version, the server's,
// from this record of the last try: installed is the tray's own version,
// and noTask that it found no update task to ask.
func (a Attempt) Install(version, installed string, noTask bool) worker.Install {
	in := worker.Install{Installed: installed, NoTask: noTask}
	switch {
	case a.Version != release.Bare(version):
	case a.Running && a.Installing:
		in.Running = a.Version
	case a.Running:
		in.Getting = a.Version
	case a.NotReleased:
		in.Missing = a.Version
	case a.ByHand != "":
		in.ByHand = a.ByHand
	case a.Failed(version):
		in.Problem, in.Unsigned, in.Blocked, in.Refused = a.Problem, a.Unsigned, a.Blocked, a.Refused
	}
	return in
}

// wanted is the version to ask the update task for: the one the worker's
// server runs, when it isn't the one installed here or just asked for.
func wanted(v worker.View, installed, asked string) string {
	if !v.Have || v.Status.Update == nil {
		return ""
	}
	want := release.Bare(v.Status.Update.Version)
	if want == "" || want == asked || want == release.Bare(installed) {
		return ""
	}
	return want
}

// Retry is how long the task waits after n of an asker's tries in a row
// failed, before it tries any version that asker asks for: an hour, then
// twice as long each time, a day at most.
func Retry(n int) time.Duration {
	d := time.Hour
	for i := 1; i < n && d < 24*time.Hour; i++ {
		d *= 2
	}
	return min(d, 24*time.Hour)
}

// Decide says whether to try installing v over installed now, after last,
// as by asks; why is the reason it won't, "" when it simply needn't or
// must wait, and byHand, when an administrator may still install it from
// the tray, why the task doesn't. by waits only after its own failures;
// someone at the tray skips the wait, nothing else.
func Decide(v, installed string, last Attempt, now time.Time, by Asker) (try bool, why, byHand string) {
	v = release.Bare(v)
	switch {
	case !release.Valid(v):
		return false, fmt.Sprintf("The worker asked for %q, which isn't a version.", v), ""
	case worker.Older(v, worker.Floor):
		return false, "WatchMyMedia " + v + " is older than " + worker.Floor + ", the first release with a worker, so it is never installed.", ""
	case v == release.Bare(installed):
		return false, "", ""
	case last.Running && now.Sub(last.At) < runLimit:
		return false, "", "" // another try is installing, of whichever version
	case by == ByWorker:
		if byHand = notByItself(v, installed); byHand != "" {
			return false, "WatchMyMedia " + v + ", which a worker signed in on this PC asked for, is left to an administrator: " + byHand + ".", byHand
		}
	}
	if w := last.waits(by); w != nil && w.Failures > 0 && now.Before(w.FailedAt.Add(Retry(w.Failures))) {
		return false, "", ""
	}
	return true, "", ""
}

// notByItself is why the update task won't install v over installed for a
// signed-in worker, whose ask its person could write: "" when v is a newer
// release of the kind installed, a beta only over a beta.
func notByItself(v, installed string) string {
	installed = release.Bare(installed)
	switch {
	case worker.Older(v, installed):
		return "it's older than " + installed + ", the version on this PC"
	case !worker.Older(installed, v):
		return "this PC can't tell it's newer than its own " + cmp.Or(installed, "version")
	case strings.Contains(v, "-") && !strings.Contains(installed, "-"):
		return "it's a beta, and this PC runs releases"
	}
	return ""
}

// Records keeps the last Attempt.
type Records interface {
	Load() Attempt
	Save(Attempt) error
}

// An Updater installs a version a worker's server runs: for the update
// task, as SYSTEM, and for the tray, as the administrator Windows asked
// for.
type Updater struct {
	// Installed is the version installed here.
	Installed string
	// Work is a folder only SYSTEM and Administrators may write, which
	// Ready makes: the installer waits there, checked, until it runs.
	Work  string
	Ready func() error
	// Get puts the installer of exactly a version in a folder, checked
	// (release.Fetcher.Get).
	Get func(ctx context.Context, version, dir string) (release.Release, string, error)
	// Run runs the installer and waits for it, for its exit code.
	Run     func(file, args string) (int, error)
	Records Records
	Now     func() time.Time
	Log     func(line string)
}

// An Ask is a version a worker on this PC asks for, and who asks.
type Ask struct {
	Version string
	By      Asker
}

// whoseAsks are the asks the task tries (Updater.First), from the worker
// this PC runs: it runs one (worker.Decide). While the worker service is
// installed, it converts for everyone who signs in, and a tray that
// starts watches it rather than running its own, so the task reads the
// service's ask alone. A signed-in person's update.json is then one their
// own worker wrote before it stopped, or one beside the service's until
// their tray next starts, and following both would install the one and
// then the other whenever their servers are on different releases. While
// it isn't installed, the task reads signed-in people's, and not the
// service's folder, which goes with the service. When Windows can't say
// which, nothing is tried this time.
func whoseAsks(installed func() (bool, error), service, people func() []Ask, log func(string)) []Ask {
	on, err := installed()
	switch {
	case err != nil:
		log("Windows didn't say whether the worker service is installed, so no worker's ask was read: " + err.Error())
		return nil
	case on:
		return service()
	}
	return people()
}

// First installs the first of asks that is worth a try: one refused
// before any install (never installed, left to an administrator, not out
// for Windows yet), or that needn't or must wait, gives way to the next,
// so that one person's ask can't hold back another's.
func (u Updater) First(ctx context.Context, asks []Ask) error {
	for _, a := range asks {
		if tried, err := u.try(ctx, a.Version, a.By); tried {
			return err
		}
	}
	return nil
}

// Install installs v, when Decide says to try, as by asked. Each try's
// outcome is kept in Records; a refusal is logged once, not at every look.
func (u Updater) Install(ctx context.Context, v string, by Asker) error {
	_, err := u.try(ctx, v, by)
	return err
}

// try is Install, and says whether it tried: whether it went as far as
// fetching v, other than to learn v isn't out for Windows yet.
func (u Updater) try(ctx context.Context, v string, by Asker) (bool, error) {
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	last, now := u.Records.Load(), u.Now()
	try, why, byHand := Decide(v, u.Installed, last, now, by)
	if !try {
		if why == "" {
			return false, nil
		}
		if said := fmt.Sprintf("%d %s: %s", by, v, why); !slices.Contains(last.Said, said) {
			u.Log(why)
			a := last.tally(v, now)
			a.Problem, a.ByHand = why, byHand
			a.Said = append(a.Said[max(0, len(a.Said)-keptSaid+1):], said)
			_ = u.Records.Save(a)
		}
		if by == ByAdmin {
			return false, errors.New(why)
		}
		return false, nil
	}
	if looked, ok := last.NotOut[v]; ok && now.Before(looked.Add(time.Hour)) && by != ByAdmin {
		return false, nil // not out for Windows an hour ago
	}
	running := last.tally(v, now)
	running.Running = true
	_ = u.Records.Save(running)
	fail := func(code int, err error) (bool, error) {
		a := last.tally(v, u.Now())
		a.Code, a.Problem = code, err.Error()
		a.NotReleased, a.Unsigned = errors.Is(err, release.ErrNotReleased), errors.Is(err, release.ErrUnsigned)
		if no := (*NotOursError)(nil); errors.As(err, &no) {
			a.Blocked, a.Refused = no.Dir, no.Error()
		}
		// A version not out for Windows yet was refused before any
		// install: no failure, and the next ask is tried.
		if a.NotReleased {
			if _, said := a.NotOut[v]; !said {
				u.Log(err.Error())
			}
			if a.NotOut == nil {
				a.NotOut = map[string]time.Time{}
			}
			a.NotOut[v] = a.At
			_ = u.Records.Save(a)
			return false, err
		}
		u.Log(err.Error())
		if w := a.waits(by); w != nil {
			w.Failures++
			w.FailedAt = a.At
		}
		_ = u.Records.Save(a)
		return true, err
	}
	if u.Ready != nil {
		if err := u.Ready(); err != nil {
			return fail(-1, fmt.Errorf("WatchMyMedia couldn't use the folder it updates from: %w", err))
		}
	}
	// Installers of other versions, from earlier tries.
	if old, _ := filepath.Glob(filepath.Join(u.Work, "WatchMyMedia-*-x64-setup.exe")); len(old) > 0 {
		for _, f := range old {
			if filepath.Base(f) != "WatchMyMedia-"+v+"-x64-setup.exe" {
				_ = os.Remove(f)
			}
		}
	}
	r, file, err := u.Get(ctx, v, u.Work)
	if err != nil {
		return fail(-1, fmt.Errorf("WatchMyMedia %s, which the worker's server runs, isn't installed: %w", v, err))
	}
	u.Log("Installing WatchMyMedia " + v + ", which the worker's server runs, in place of " + cmp.Or(u.Installed, "this version"))
	installing := last.tally(v, u.Now())
	installing.Running, installing.Installing = true, true
	_ = u.Records.Save(installing)
	// A silent installer says why it stopped only in this file.
	said := filepath.Join(u.Work, InstallerSaid)
	_ = os.Remove(said)
	code, err := u.Run(file, r.Arguments+" /START /REASON="+said)
	// Why it stopped, or, once it has installed, what it left, such as an
	// old folder it kept aside.
	note := readSaid(said)
	if err == nil && code != 0 {
		err = fmt.Errorf("the installer for WatchMyMedia %s stopped with code %d, and changed nothing", v, code)
		if note != "" {
			err = fmt.Errorf("%w: %s", err, note)
		}
	}
	_ = os.Remove(said)
	if err != nil {
		return fail(code, err)
	}
	_ = os.Remove(file)
	done := last.tally(v, u.Now())
	if w := done.waits(by); w != nil {
		*w = Waits{}
	}
	done.Said = nil // installed: what is refused now may be new
	delete(done.NotOut, v)
	_ = u.Records.Save(done)
	u.Log("Installed WatchMyMedia " + v)
	if note != "" {
		u.Log("The installer for WatchMyMedia " + v + " said: " + note)
	}
	return true, nil
}

// InstallerSaid is the file, in the folder the update task works in, where
// the installer it runs writes why it stopped (installer.nsi's Stop), or
// what an install that finished left (its Said).
const InstallerSaid = "installer-said.txt"

// readSaid is what the installer wrote: UTF-16 with its byte order mark,
// one message, read no further than a message's worth.
func readSaid(file string) string {
	f, err := os.Open(file)
	if err != nil {
		return ""
	}
	defer f.Close()
	b, _ := io.ReadAll(io.LimitReader(f, 4<<10))
	if len(b) < 2 || b[0] != 0xff || b[1] != 0xfe {
		return ""
	}
	u := make([]uint16, (len(b)-2)/2)
	for i := range u {
		u[i] = uint16(b[2+2*i]) | uint16(b[3+2*i])<<8
	}
	return strings.Join(strings.Fields(string(utf16.Decode(u))), " ")
}

// ReadAsked reads the version in an update.json, refusing more than a
// version's worth.
func ReadAsked(r io.Reader) (string, error) {
	b, err := io.ReadAll(io.LimitReader(r, maxAsked+1))
	if err != nil {
		return "", err
	}
	if len(b) > maxAsked {
		return "", errors.New("update.json is larger than a version")
	}
	var asked struct {
		Version string `json:"version"`
	}
	if err = json.Unmarshal(b, &asked); err != nil {
		return "", fmt.Errorf("update.json: %w", err)
	}
	return asked.Version, nil
}

// UpdateTaskXML is the scheduled task that runs exe -service worker-update
// as SYSTEM, when a worker writes its event and once a day, on battery
// too, as Task Scheduler reads it: UTF-16 with a byte order mark.
func UpdateTaskXML(exe string) []byte {
	type task struct {
		XMLName      xml.Name `xml:"http://schemas.microsoft.com/windows/2004/02/mit/task Task"`
		Version      string   `xml:"version,attr"`
		Registration struct {
			Author      string
			Description string
			URI         string
		} `xml:"RegistrationInfo"`
		Triggers struct {
			Event struct {
				Enabled      bool
				Subscription string
			} `xml:"EventTrigger"`
			Daily struct {
				StartBoundary string
				RandomDelay   string
				Enabled       bool
				Days          int `xml:"ScheduleByDay>DaysInterval"`
			} `xml:"CalendarTrigger"`
		}
		Principal struct {
			ID       string `xml:"id,attr"`
			UserID   string `xml:"UserId"`
			RunLevel string
		} `xml:"Principals>Principal"`
		Settings struct {
			MultipleInstancesPolicy    string
			DisallowStartIfOnBatteries bool
			StopIfGoingOnBatteries     bool
			StartWhenAvailable         bool
			AllowStartOnDemand         bool
			Enabled                    bool
			ExecutionTimeLimit         string
		}
		Actions struct {
			Context string `xml:",attr"`
			Exec    struct {
				Command   string
				Arguments string
			}
		}
	}
	var t task
	t.Version = "1.4"
	t.Registration.Author = "WatchMyMedia"
	t.Registration.Description = "Installs the version of WatchMyMedia that the worker's server runs, when the worker asks for it."
	t.Registration.URI = UpdateTask
	t.Triggers.Event.Enabled = true
	t.Triggers.Event.Subscription = fmt.Sprintf(`<QueryList><Query Id="0" Path="Application"><Select Path="Application">*[System[Provider[@Name='%s'] and EventID=%d]]</Select></Query></QueryList>`, UpdateSource, UpdateEvent)
	// The hours setup names: it looks again between them.
	t.Triggers.Daily.StartBoundary = fmt.Sprintf("2026-01-01T%02d:00:00", worker.UpdateHour)
	t.Triggers.Daily.RandomDelay = fmt.Sprintf("PT%dH", int(worker.UpdateWithin/time.Hour))
	t.Triggers.Daily.Enabled = true
	t.Triggers.Daily.Days = 1
	t.Principal.ID, t.Principal.UserID, t.Principal.RunLevel = "System", "S-1-5-18", "HighestAvailable"
	t.Settings.MultipleInstancesPolicy = "IgnoreNew"
	t.Settings.StartWhenAvailable, t.Settings.AllowStartOnDemand, t.Settings.Enabled = true, true, true
	t.Settings.ExecutionTimeLimit = "PT2H"
	t.Actions.Context = "System"
	t.Actions.Exec.Command = exe
	t.Actions.Exec.Arguments = strings.Join(UpdateArgs, " ")
	b, err := xml.MarshalIndent(t, "", "  ")
	if err != nil {
		panic(err) // the types above always marshal
	}
	text := []rune(`<?xml version="1.0" encoding="UTF-16"?>` + "\n" + string(b) + "\n")
	var out bytes.Buffer
	out.Write([]byte{0xff, 0xfe})
	for _, c := range utf16.Encode(text) {
		out.Write([]byte{byte(c), byte(c >> 8)})
	}
	return out.Bytes()
}
