package worker

import (
	"bytes"
	"encoding/json"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

var robin = &Server{ID: "srv-1", Name: "Robin's server", Address: "http://192.0.2.10:27587", Version: "3.3.0"}

func running(s Status) View {
	if s.Server.ID == "" {
		s.Server = Server{ID: "srv-1", Name: "Robin's server", Address: "http://192.0.2.10:27587"}
	}
	return View{Phase: PhaseRunning, Have: true, Status: s}
}

func TestSetupGoesThroughItsThreeSteps(t *testing.T) {
	now := time.Date(2026, 12, 18, 20, 16, 0, 0, time.UTC)
	worker := Setup{Role: RoleWorker, Server: robin}
	cases := []struct {
		name string
		u    Setup
		v    View
		want Page
	}{
		{"first launch", Setup{}, View{}, Page{Step: StepRole}},
		{"back to the first question", Setup{Role: RoleWorker, Server: robin, At: StepRole}, running(Status{State: StateWaiting}), Page{Step: StepRole}},
		{"which server", Setup{Role: RoleWorker}, View{}, Page{Step: StepServer}},
		{"the program waits to be told one", Setup{Role: RoleWorker}, View{Phase: PhaseRunning, Have: true, Status: Status{State: StateFinding}}, Page{Step: StepServer}},
		{"the program follows one from before", Setup{Role: RoleWorker}, running(Status{State: StateWaiting, Code: "M3TA"}), Page{Step: StepApprove, Code: "M3TA"}},
		{"it looks for the one it follows", Setup{Role: RoleWorker}, running(Status{State: StateFinding}), Page{Step: StepServer}},
		{"change the server", Setup{Role: RoleWorker, Server: robin, At: StepServer}, running(Status{State: StateJoined}), Page{Step: StepServer}},
		{"none found on a public network", Setup{Role: RoleWorker, Public: true, Looked: true}, View{}, Page{Step: StepServer, Fault: FaultPublic}},
		{"still looking on a public network", Setup{Role: RoleWorker, Public: true}, View{}, Page{Step: StepServer}},
		{"found one on a public network", Setup{Role: RoleWorker, Public: true, Looked: true, Found: 1}, View{}, Page{Step: StepServer}},
		{"the program is starting", worker, View{Phase: PhaseStarting}, Page{Step: StepApprove, Asking: true}},
		{"the program keeps stopping", worker, View{Phase: PhaseFailed}, Page{Step: StepApprove, Asking: true, Fault: FaultStopped}},
		{"still about another server", worker, running(Status{State: StateWaiting, Code: "7KQ2", Server: Server{ID: "srv-2"}}), Page{Step: StepApprove, Asking: true}},
		{"asking", worker, running(Status{State: StateAsking}), Page{Step: StepApprove, Asking: true}},
		{"the code", worker, running(Status{State: StateWaiting, Code: "M3TA", ExpiresAt: now.Add(9 * time.Minute)}), Page{Step: StepApprove, Code: "M3TA"}},
		{"ten minutes passed", worker, running(Status{State: StateWaiting, Code: "M3TA", ExpiresAt: now}), Page{Step: StepApprove, Asking: true, Fault: FaultExpired}},
		{"nobody approved it", worker, running(Status{State: StateWaiting, Error: ErrExpired}), Page{Step: StepApprove, Asking: true, Fault: FaultExpired}},
		{"turned away", worker, running(Status{State: StateTurnedAway}), Page{Step: StepApprove, Asking: true, Fault: FaultTurned}},
		{"another machine uses its key", worker, running(Status{State: StateAsking, Error: ErrDuplicate}), Page{Step: StepApprove, Asking: true, Fault: FaultTwice}},
		{"the chosen server by address, the program's by id", Setup{Role: RoleWorker, Server: &Server{Address: "http://192.0.2.40:27587"}}, running(Status{State: StateWaiting, Code: "M3TA"}), Page{Step: StepApprove, Asking: true}},
		{"no answer", worker, running(Status{State: StateAsking, Error: ErrNoAnswer}), Page{Step: StepApprove, Asking: true, Fault: FaultNoAnswer}},
		{"not on its network", worker, running(Status{State: StateAsking, Error: ErrNotLocal}), Page{Step: StepApprove, Asking: true, Fault: FaultNotLocal}},
		{"five asking", worker, running(Status{State: StateAsking, Error: ErrBusy}), Page{Step: StepApprove, Asking: true, Fault: FaultBusy}},
		{"a server below the floor is never asked", Setup{Role: RoleWorker, Server: &Server{ID: "srv-1", Address: "http://192.0.2.10:27587", Version: "3.2.3"}}, View{}, Page{Step: StepApprove, Fault: FaultBehind}},
		{"the program says its server is below the floor", worker, running(Status{State: StateAsking, Error: ErrVersion, Server: Server{ID: robin.ID, Address: robin.Address, Version: "3.2.3"}}), Page{Step: StepApprove, Asking: true, Fault: FaultBehind}},
		{"its server runs a version that isn't a release", worker, running(Status{State: StateAsking, Error: ErrVersion}), Page{Step: StepApprove, Asking: true, Fault: FaultAhead}},
		{"a server at the floor, older than this PC, is followed down", worker, running(Status{State: StateAsking, Error: ErrVersion, Server: Server{ID: robin.ID, Address: robin.Address, Version: Floor}, Update: &Update{Version: Floor}}), Page{Step: StepApprove, Asking: true, Updating: true}},
		{"the server is ahead, and this PC installs its version", Setup{Role: RoleWorker, Server: robin, Install: Install{Running: "3.3.1-beta.1"}},
			running(Status{State: StateAsking, Error: ErrVersion, Update: &Update{Version: "3.3.1-beta.1"}}), Page{Step: StepApprove, Asking: true, Updating: true}},
		// Updating shows from the moment the update starts, before any
		// installer runs; each reason it can't is a card of its own.
		{"the server is ahead, and the update task gets its version", worker, running(Status{State: StateAsking, Error: ErrVersion, Update: &Update{Version: "3.3.1-beta.1"}}), Page{Step: StepApprove, Asking: true, Updating: true}},
		{"the server is ahead, with Update automatically off", worker, running(Status{State: StateAsking, Error: ErrVersion, Update: &Update{Version: "3.3.1"}, AutoUpdate: new(false)}), Page{Step: StepApprove, Asking: true, Fault: FaultAhead}},
		{"the server is ahead, on a release not out for Windows", Setup{Role: RoleWorker, Server: robin, Install: Install{Missing: "3.3.1"}},
			running(Status{State: StateAsking, Error: ErrVersion, Update: &Update{Version: "3.3.1"}}), Page{Step: StepApprove, Asking: true, Fault: FaultAhead}},
		{"the server is ahead, and the last try failed", Setup{Role: RoleWorker, Server: robin, Install: Install{Problem: "the installer stopped"}},
			running(Status{State: StateAsking, Error: ErrVersion, Update: &Update{Version: "3.3.1"}}), Page{Step: StepApprove, Asking: true, Fault: FaultAhead}},
		{"the server no longer knows it", worker, running(Status{State: StateRemoved, Error: ErrServerChanged}), Page{Step: StepApprove, Asking: true, Fault: FaultChanged}},
		{"through a proxy", worker, running(Status{State: StateUnreachable, Error: ErrProxied}), Page{Step: StepApprove, Asking: true, Fault: FaultProxied}},
		{"removed for a reason this app doesn't know", worker, running(Status{State: StateRemoved, Error: "something_new"}), Page{Step: StepApprove, Asking: true, Fault: FaultGone}},
		{"an error this app doesn't know, joined", worker, running(Status{State: StateJoined, Error: "something_new"}), Page{Step: StepReady}},
		{"left a server that wasn't told", Setup{Role: RoleWorker, Left: robin}, running(Status{State: StateFinding}), Page{Step: StepServer, Fault: FaultLeft}},
		{"unreachable before it joined", worker, running(Status{State: StateUnreachable}), Page{Step: StepApprove, Asking: true, Fault: FaultNoAnswer}},
		{"removed", worker, running(Status{State: StateRemoved}), Page{Step: StepApprove, Asking: true, Fault: FaultRemoved}},
		{"testing", worker, running(Status{State: StateTesting}), Page{Step: StepTesting}},
		{"ready", worker, running(Status{State: StateJoined, GPU: "NVIDIA GeForce RTX 4060"}), Page{Step: StepReady}},
		{"ready, paused on the server", worker, running(Status{State: StatePaused}), Page{Step: StepReady}},
		{"a card it can't use", worker, running(Status{State: StateJoined, Error: ErrNoGPU}), Page{Step: StepReady, Fault: FaultNoGPU}},
		{"continued with the processor", Setup{Role: RoleWorker, Server: robin, Processor: true}, running(Status{State: StateJoined, Error: ErrNoGPU}), Page{Step: StepReady}},
		{"an address with no id", Setup{Role: RoleWorker, Server: &Server{Address: "http://192.0.2.31:27587"}}, running(Status{State: StateWaiting, Code: "4F7K", Server: Server{ID: "srv-9", Address: "http://192.0.2.31:27587"}}), Page{Step: StepApprove, Code: "4F7K"}},
	}
	for _, c := range cases {
		if got := c.u.Page(c.v, now); got != c.want {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
	}
	reached := running(Status{State: StateUnreachable})
	reached.Reached = now.Add(-time.Minute)
	if p := worker.Page(reached, now); p.Step != StepReady || p.Fault != "" {
		t.Errorf("unreachable once it had joined: %+v", p)
	}
	for step, n := range map[Step]int{StepRole: 0, StepServer: 1, StepApprove: 2, StepTesting: 3, StepReady: 3} {
		if step.Number() != n {
			t.Errorf("step %d is numbered %d", step, step.Number())
		}
	}
}

func TestEveryNewInstallAsksWhatThePCDoes(t *testing.T) {
	cases := []struct {
		name string
		f    Facts
		want Mode
	}{
		{"a new install", Facts{}, ModeAsk},
		{"a server from before workers", Facts{ServerData: true}, ModeServer},
		{"chose the server", Facts{Saved: Saved{Role: RoleServer}}, ModeServer},
		{"chose to help", Facts{Saved: Saved{Role: RoleWorker}}, ModeWorker},
		{"a worker whose server data stays", Facts{ServerData: true, Saved: Saved{Role: RoleWorker}}, ModeWorker},
		{"a test's own data folder", Facts{DataDirGiven: true, Saved: Saved{Role: RoleWorker}}, ModeServer},
		{"a test environment", Facts{NoBrowser: true}, ModeServer},
		{"the server's service", Facts{ServerService: true}, ModeServerService},
		{"the server's service, and a server of this account's", Facts{ServerService: true, ServerData: true}, ModeServer},
		{"the worker's service", Facts{WorkerService: true}, ModeWorkerService},
		{"the worker's service, someone else's choice", Facts{WorkerService: true, Saved: Saved{Role: RoleWorker}}, ModeWorkerService},
		{"the worker's service, and this account's server", Facts{WorkerService: true, ServerData: true, Saved: Saved{Role: RoleServer}}, ModeServer},
	}
	for _, c := range cases {
		if got := Decide(c.f); got != c.want {
			t.Errorf("%s: mode %d, want %d", c.name, got, c.want)
		}
	}
	dir := t.TempDir()
	if s := LoadSaved(dir); s.Role != "" {
		t.Fatalf("a role with no file: %+v", s)
	}
	if err := (Saved{Role: RoleWorker, Done: true}).Save(dir); err != nil {
		t.Fatal(err)
	}
	if s := LoadSaved(dir); s.Role != RoleWorker || !s.Done {
		t.Errorf("saved %+v", s)
	}
}

func TestStartsHasTodaysThreeChoices(t *testing.T) {
	if got := strings.Join(StartsChoices("Jo"), " | "); got != "When Jo opens WatchMyMedia | When Jo signs in | Before anyone signs in" {
		t.Error(got)
	}
	cases := []struct {
		from, to Starts
		want     StartsChange
	}{
		{StartsAtSignIn, StartsAtSignIn, StartsChange{}},
		{StartsWhenOpened, StartsAtSignIn, StartsChange{SetLogin: true, Login: true}},
		{StartsAtSignIn, StartsWhenOpened, StartsChange{SetLogin: true}},
		{StartsAtSignIn, StartsAsService, StartsChange{SetLogin: true, Login: true, Install: true}},
		{StartsWhenOpened, StartsAsService, StartsChange{SetLogin: true, Login: true, Install: true}},
		{StartsAsService, StartsAtSignIn, StartsChange{SetLogin: true, Login: true, Remove: true}},
		{StartsAsService, StartsWhenOpened, StartsChange{SetLogin: true, Remove: true}},
	}
	for _, c := range cases {
		if got := ChangeStarts(c.from, c.to); got != c.want {
			t.Errorf("%d to %d: %+v, want %+v", c.from, c.to, got, c.want)
		}
	}
	// Only the changes an administrator makes ask, with the shield.
	if _, asks := StartsAsk(StartsWhenOpened, StartsAtSignIn, "Jo"); asks {
		t.Error("asked to start at sign-in")
	}
	a, asks := StartsAsk(StartsAtSignIn, StartsAsService, "Jo")
	if !asks || !a.Shield || a.Instruction != "Run it before anyone signs in?" || a.Button != "Run as a service" {
		t.Errorf("%+v", a)
	}
	a, asks = StartsAsk(StartsAsService, StartsWhenOpened, "Jo")
	if !asks || !a.Shield || a.Instruction != "Start it only when Jo opens WatchMyMedia?" || a.Button != "Start when Jo opens it" ||
		a.Content != "The WatchMyMedia worker service is removed, and this PC converts only while WatchMyMedia is open.\n\nWindows asks for an administrator once." {
		t.Errorf("%+v", a)
	}
	a, asks = StartsAsk(StartsAsService, StartsAtSignIn, "Jo")
	if !asks || !a.Shield || a.Instruction != "Start it when Jo signs in instead?" || a.Button != "Start when Jo signs in" ||
		a.Content != "The WatchMyMedia worker service is removed, and this PC converts only while Jo is signed in.\n\nWindows asks for an administrator once." {
		t.Errorf("%+v", a)
	}
}

// With no name for the account, the choices and questions say "you", in
// the words that go with it.
func TestWithNoNameTheChoicesSayYou(t *testing.T) {
	if got := StartsChoices(""); !slices.Equal(got, []string{"When you open WatchMyMedia", "When you sign in", "Before anyone signs in"}) {
		t.Errorf("%q", got)
	}
	a, _ := StartsAsk(StartsAsService, StartsAtSignIn, "")
	if a.Instruction != "Start it when you sign in instead?" || a.Button != "Start when you sign in" ||
		a.Content != "The WatchMyMedia worker service is removed, and this PC converts only while you're signed in.\n\nWindows asks for an administrator once." {
		t.Errorf("%+v", a)
	}
	a, _ = StartsAsk(StartsAsService, StartsWhenOpened, "")
	if a.Instruction != "Start it only when you open WatchMyMedia?" || a.Button != "Start when you open it" {
		t.Errorf("%+v", a)
	}
	if got := SwitchingTo(StartsAtSignIn, ""); got != "Switching to start when you sign in" {
		t.Error(got)
	}
}

// Moving out of the service, the window says how the worker starts next.
func TestSwitchingOutOfTheServiceSaysHowItStarts(t *testing.T) {
	for to, want := range map[Starts]string{
		StartsAtSignIn:   "Switching to start when Jo signs in",
		StartsWhenOpened: "Switching to start when Jo opens WatchMyMedia",
		StartsAsService:  "Switching to a service",
	} {
		if got := SwitchingTo(to, "Jo"); got != want {
			t.Errorf("%q, not %q", got, want)
		}
	}
}

// Let go for a reason this app doesn't know: the same words and fixes in
// setup and at the top of Settings.
func TestNoLongerLetInSaysItsKeyNoLongerWorks(t *testing.T) {
	v := running(Status{State: StateRemoved, Error: "revoked"})
	n, ok := (Setup{}).Notice(v, Details{})
	if !ok || n.Heading != "Robin's server no longer lets this PC in" || n.Body != "Its key no longer works there. Ask again to have an admin approve it." ||
		!slices.Equal(n.Acts, []Button{{Act: ActAskAgain, Text: "Ask again", Default: true}, {Act: ActChoose, Text: "Choose another server"}}) {
		t.Errorf("%+v", n)
	}
	u := Setup{Role: RoleWorker, Server: robin}
	if s := u.Screen(u.Page(v, time.Now()), v, Details{}); s.Heading != n.Heading || s.Body != n.Body || s.Mark != MarkWarning {
		t.Errorf("setup: %+v", s)
	}
	if head, sub := lines(Describe(v, Install{}, nil)); head != n.Heading || sub != "Ask again in Settings" {
		t.Errorf("menu: %q %q", head, sub)
	}
}

func TestQuitAsksOnlyWhilePlaysConvertHere(t *testing.T) {
	converting := running(Status{State: StateJoined, Plays: 2})
	if !QuitAsks(converting, false) {
		t.Error("quit while converting without asking")
	}
	if QuitAsks(converting, true) {
		t.Error("asked to close the icon of a service that goes on converting")
	}
	if QuitAsks(running(Status{State: StateJoined}), false) {
		t.Error("asked when idle")
	}
	if QuitAsks(View{Phase: PhaseFailed, Status: Status{Plays: 2}}, false) {
		t.Error("asked about the plays of a run that has stopped")
	}
	if a := QuitAsk(2); a.Instruction != "Quit while converting 2 plays?" || a.Button != "Quit" || !strings.Contains(a.Content, "move to another machine") {
		t.Errorf("%+v", a)
	}
	if a := QuitAsk(1); a.Instruction != "Quit while converting 1 play?" {
		t.Error(a.Instruction)
	}
}

func TestBothSwitchesSayWhatStopsAndWhatStays(t *testing.T) {
	a := ToWorkerAsk(1)
	if a.Instruction != "Make this PC a worker?" || a.Button != "Stop server and continue" || a.Shield ||
		!strings.HasPrefix(a.Content, "Its server stops, and 1 person watching from it now loses their place.") ||
		!strings.Contains(a.Content, "Its library and accounts stay on this PC") {
		t.Errorf("%+v", a)
	}
	if a := ToWorkerAsk(3); !strings.HasPrefix(a.Content, "Its server stops, and 3 people watching from it now lose their place.") {
		t.Error(a.Content)
	}
	if a := ToWorkerAsk(0); !strings.HasPrefix(a.Content, "Its server stops.\n") {
		t.Error(a.Content)
	}
	a = ToServerAsk("Robin's server", 2, false)
	if a.Instruction != "Use this PC as a server?" || a.Button != "Use as a server" || a.Shield ||
		!strings.HasPrefix(a.Content, "It stops helping Robin's server. Its 2 plays move to another machine.") ||
		!strings.HasSuffix(a.Content, "Then you set up the server in your browser.") {
		t.Errorf("%+v", a)
	}
	if a := ToServerAsk("Robin's server", 0, true); !a.Shield || !strings.HasPrefix(a.Content, "It stops helping Robin's server.\n") {
		t.Errorf("from the service: %+v", a)
	}
	if a := LeaveAsk("Robin's server", false); a.Instruction != "Leave Robin's server?" || !strings.Contains(a.Content, "Robin's server forgets it") {
		t.Errorf("%+v", a)
	}
	// A switch is a saved role and a launch in the other mode.
	dir := t.TempDir()
	if err := (Saved{Role: RoleWorker}).Save(dir); err != nil {
		t.Fatal(err)
	}
	if m := Decide(Facts{ServerData: true, Saved: LoadSaved(dir)}); m != ModeWorker {
		t.Errorf("a server made a worker starts as %d", m)
	}
	if err := (Saved{Role: RoleServer}).Save(dir); err != nil {
		t.Fatal(err)
	}
	if m := Decide(Facts{Saved: LoadSaved(dir)}); m != ModeServer {
		t.Errorf("a worker made a server starts as %d", m)
	}
}

func TestTheMenuInItsFourStates(t *testing.T) {
	texts := func(items []MenuItem) string {
		var out []string
		for _, it := range items {
			s := it.Text
			if it.Disabled {
				s += " (off)"
			}
			if it.Shield {
				s = "[shield] " + s
			}
			out = append(out, s)
		}
		return strings.Join(out, " | ")
	}
	converting := running(Status{State: StateJoined, Plays: 2, MeasuredPlays: 6})
	if got := texts(Menu(converting, Install{}, nil)); got != "Converting 2 plays | For Robin's server · up to 6 at once | Pause converting | Open Robin's server | Settings | Quit WatchMyMedia" {
		t.Error(got)
	}
	paused := running(Status{State: StatePaused, Paused: true, MeasuredPlays: 6})
	if got := texts(Menu(paused, Install{}, nil)); got != "Paused | Robin's server sends it no new plays | Resume converting | Open Robin's server | Settings | Quit WatchMyMedia" {
		t.Error(got)
	}
	// The menu's first two lines and what stands in Pause's place, in each
	// state, as the menu's design lists them.
	ahead := running(Status{State: StateNeedsUpdate, Error: ErrVersion, Update: &Update{Version: "3.3.1"}})
	manual := running(Status{State: StateNeedsUpdate, Error: ErrVersion, Update: &Update{Version: "3.3.1"}, AutoUpdate: new(false)})
	blocked := Install{Problem: "…, so WatchMyMedia won't keep its files there.", Blocked: `C:\ProgramData\WatchMyMedia Worker Update`}
	tail := " | Open Robin's server | Settings | Quit WatchMyMedia"
	for _, c := range []struct {
		name string
		v    View
		in   Install
		want string
	}{
		{"while its installer runs", converting, Install{Running: "3.3.1"}, "Installing 3.3.1 | Opens again by itself | Pause converting (off)" + tail},
		// Update automatically: the task gets it, with nobody asked.
		{"getting the server's release", ahead, Install{}, "Getting 3.3.1 | Robin's server runs 3.3.1 | Pause converting (off)" + tail},
		{"not out for Windows yet", ahead, Install{Missing: "3.3.1"}, "Robin's server is on 3.3.1 | 3.3.1 isn't out for Windows yet · looking again | Pause converting" + tail},
		// Only someone can install it: the item says which version, and
		// Windows asks for an administrator after the click.
		{"Update automatically off", manual, Install{}, "Robin's server is on 3.3.1 | Update automatically is off | [shield] Install WatchMyMedia 3.3.1…" + tail},
		{"the last try failed", ahead, Install{Problem: "the installer for WatchMyMedia 3.3.1 stopped with code 1"}, "Robin's server is on 3.3.1 | Couldn't install 3.3.1 · trying again | [shield] Install WatchMyMedia 3.3.1…" + tail},
		{"a download WatchMyMedia didn't sign", ahead, Install{Problem: "not signed", Unsigned: true}, "Robin's server is on 3.3.1 | The download didn't check out · trying again | [shield] Install WatchMyMedia 3.3.1…" + tail},
		{"no update task", ahead, Install{NoTask: true}, "Robin's server is on 3.3.1 | This PC can't get 3.3.1 by itself | [shield] Install WatchMyMedia 3.3.1…" + tail},
		{"left to an administrator", ahead, Install{ByHand: "it's older than 3.4.0, the version on this PC", Problem: "left to an administrator"}, "Robin's server is on 3.3.1 | Install 3.3.1 as an administrator | [shield] Install WatchMyMedia 3.3.1…" + tail},
		{"the update folder refused", ahead, blocked, `Robin's server is on 3.3.1 | Delete C:\ProgramData\WatchMyMedia Worker Update first | [shield] Install WatchMyMedia 3.3.1…` + tail},
		{"a server not on a release", running(Status{State: StateNeedsUpdate, Error: ErrVersion, Server: Server{ID: "srv-1", Name: "Robin's server", Address: "http://192.0.2.10:27587", Version: "dev"}}), Install{}, "Robin's server is on dev | This PC can't get it by itself | Pause converting" + tail},
		{"a server older than the floor", running(Status{State: StateNeedsUpdate, Error: ErrVersion, Server: Server{ID: "srv-1", Name: "Robin's server", Address: "http://192.0.2.10:27587", Version: "3.2.3"}}), Install{Installed: "3.3.0"}, "Robin's server needs an update first | It's on 3.2.3, this PC on 3.3.0 | Pause converting" + tail},
		{"waiting for an admin", running(Status{State: StateWaiting, Code: "M3TA"}), Install{}, "Waiting for an admin to approve it | Code M3TA | Continue setup…" + tail},
		{"asking", running(Status{State: StateAsking}), Install{}, "Asking Robin's server | Just a moment | Continue setup…" + tail},
		{"testing", running(Status{State: StateTesting}), Install{}, "Testing its graphics card | About a minute | Pause converting" + tail},
		{"turned away", running(Status{State: StateTurnedAway}), Install{}, "Robin's server turned this PC away | Set it up again to ask again | Continue setup…" + tail},
		{"starting", View{Phase: PhaseRunning}, Install{}, "Starting | For your server | Continue setup… | Open your server (off) | Settings | Quit WatchMyMedia"},
		{"not set up", View{Phase: PhaseIdle}, Install{}, "Not set up yet | Choose a server to help | Continue setup… | Open your server (off) | Settings | Quit WatchMyMedia"},
	} {
		if got := texts(Menu(c.v, c.in, nil)); got != c.want {
			t.Errorf("%s:\n got %s\nwant %s", c.name, got, c.want)
		}
	}
	if top, sub := lines(SettingsStatus(ahead, blocked, nil)); top != "Robin's server is on 3.3.1" || !strings.Contains(sub, "WatchMyMedia Worker Update") {
		t.Errorf("Settings says %q, %q", top, sub)
	}
	if got := texts(Menu(manual, Install{Missing: "3.3.1"}, nil)); strings.Contains(got, "Install WatchMyMedia") {
		t.Errorf("offered a version not out for Windows: %s", got)
	}
	away := running(Status{State: StateUnreachable})
	away.Reached = time.Date(2026, 12, 18, 20, 41, 0, 0, time.Local)
	if got := texts(Menu(away, Install{}, nil)); got != "Can't reach Robin's server | Trying again · last reached 20:41 | Try now | Open Robin's server (off) | Settings | Quit WatchMyMedia" {
		t.Error(got)
	}
	if got := texts(Menu(View{Phase: PhaseFailed, Error: "the worker service isn't answering"}, Install{}, nil)); got != "The worker stopped | Starting it again | Try now | Open your server (off) | Settings | Quit WatchMyMedia" {
		t.Error(got)
	}
	if m := Menu(running(Status{State: StateRemoved}), Install{}, nil); m[2].ID != MenuSetup || m[2].Text != "Set up again…" {
		t.Errorf("%+v", m[2])
	}
	if s := running(Status{State: StateJoined, MaxPlays: 3, MeasuredPlays: 6}); s.Status.Limit() != 3 {
		t.Error("a limit set on the server didn't win")
	}
}

func TestServersAreGatheredFromTheirAnnouncements(t *testing.T) {
	var f Found
	if f.Add([]Record{{Name: "_watchmymedia._tcp.local", Type: TypePTR, Target: `Robin\'s server._watchmymedia._tcp.local`}}); len(f.Servers()) != 0 {
		t.Fatal("listed a server before its address came")
	}
	if got := f.Unresolved(); len(got) != 1 {
		t.Fatalf("unresolved %v", got)
	}
	f.Add([]Record{
		{Name: `Robin\'s server._watchmymedia._tcp.local`, Type: TypeSRV, Target: "watchmymedia-ab12.local", Port: 27587},
		{Name: `Robin\'s server._watchmymedia._tcp.local`, Type: TypeTXT, Text: []string{"id=srv-1", "version=3.3.0", "api=48", "path=/"}},
		{Name: "watchmymedia-ab12.local", Type: TypeAAAA, Addr: netip.MustParseAddr("fe80::1")},
		{Name: "watchmymedia-ab12.local", Type: TypeA, Addr: netip.MustParseAddr("192.0.2.10")},
		{Name: "_watchmymedia._tcp.local.", Type: TypePTR, Target: `Jo\226\128\153s laptop._watchmymedia._tcp.local`},
		{Name: `Jo\226\128\153s laptop._watchmymedia._tcp.local`, Type: TypeSRV, Target: "watchmymedia-cd34.local", Port: 27600},
		{Name: `Jo\226\128\153s laptop._watchmymedia._tcp.local`, Type: TypeTXT, Text: []string{"id=srv-2", "version=3.2.3"}},
		{Name: "watchmymedia-cd34.local", Type: TypeA, Addr: netip.MustParseAddr("192.0.2.40")},
		// The same server again, on another interface.
		{Name: "_watchmymedia._tcp.local", Type: TypePTR, Target: `Robin\'s server (2)._watchmymedia._tcp.local`},
		{Name: `Robin\'s server (2)._watchmymedia._tcp.local`, Type: TypeSRV, Target: "watchmymedia-ab12.local", Port: 27587},
		{Name: `Robin\'s server (2)._watchmymedia._tcp.local`, Type: TypeTXT, Text: []string{"id=srv-1"}},
	})
	got := f.Servers()
	if len(got) != 2 {
		t.Fatalf("%+v", got)
	}
	// Another machine giving the same id, as a copy of a server's data
	// does: both are listed, to tell apart by their addresses.
	var twice Found
	twice.Add([]Record{
		{Name: "_watchmymedia._tcp.local", Type: TypePTR, Target: `Robin\'s server._watchmymedia._tcp.local`},
		{Name: `Robin\'s server._watchmymedia._tcp.local`, Type: TypeSRV, Target: "watchmymedia-ab12.local", Port: 27587},
		{Name: `Robin\'s server._watchmymedia._tcp.local`, Type: TypeTXT, Text: []string{"id=srv-1"}},
		{Name: "watchmymedia-ab12.local", Type: TypeA, Addr: netip.MustParseAddr("192.0.2.10")},
		{Name: "_watchmymedia._tcp.local", Type: TypePTR, Target: `Robin\'s server (2)._watchmymedia._tcp.local`},
		{Name: `Robin\'s server (2)._watchmymedia._tcp.local`, Type: TypeSRV, Target: "watchmymedia-ef56.local", Port: 27587},
		{Name: `Robin\'s server (2)._watchmymedia._tcp.local`, Type: TypeTXT, Text: []string{"id=srv-1"}},
		{Name: "watchmymedia-ef56.local", Type: TypeA, Addr: netip.MustParseAddr("192.0.2.11")},
	})
	if both := twice.Servers(); len(both) != 2 || both[0].Address == both[1].Address {
		t.Errorf("one id at two addresses: %+v", both)
	}
	if got[0] != (Server{ID: "srv-1", Name: "Robin's server", Address: "http://192.0.2.10:27587", Version: "3.3.0"}) {
		t.Errorf("%+v", got[0])
	}
	if got[1].Name != "Jo’s laptop" || got[1].Address != "http://192.0.2.40:27600" || got[1].Host() != "192.0.2.40:27600" || got[0].Host() != "192.0.2.10" {
		t.Errorf("%+v", got[1])
	}
	if !got[1].Behind() || got[0].Behind() {
		t.Error("which server needs an update first")
	}
	if len(f.Unresolved()) != 0 {
		t.Errorf("unresolved %v", f.Unresolved())
	}
}

// The floor is the server's: the file its tests read holds the same, in
// the server's form, one line ending in LF on Windows checkouts too.
func TestTheFloorIsTheServers(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "..", "server", "internal", "workers", "testdata", "worker-floor.txt"))
	if err != nil {
		t.Fatalf("the server's floor: %v", err)
	}
	if string(b) != Floor+"\n" {
		t.Errorf("the server's floor is %q and this app's %q", b, Floor+"\n")
	}
	if !(Server{Version: "3.2.3"}).Behind() || (Server{Version: Floor}).Behind() || (Server{Version: "development"}).Behind() || (Server{}).Behind() {
		t.Error("which servers are below the floor")
	}
}

func TestAddressesAndVersions(t *testing.T) {
	for in, want := range map[string]string{"192.0.2.10": "http://192.0.2.10:27587", "nas-box:27600": "http://nas-box:27600",
		" http://192.0.2.10:27587/ ": "http://192.0.2.10:27587", "https://media.example.com": "https://media.example.com:443", "[2001:db8::1]": "http://[2001:db8::1]:27587"} {
		if got, ok := ParseAddress(in); !ok || got != want {
			t.Errorf("%q: %q %v", in, got, ok)
		}
	}
	for _, bad := range []string{"", "ftp://192.0.2.10", "http://192.0.2.10/web", "http://u:p@192.0.2.10", "http://192.0.2.10?x=1"} {
		if got, ok := ParseAddress(bad); ok {
			t.Errorf("took %q as %q", bad, got)
		}
	}
	for _, c := range [][2]string{{"3.2.3", "3.3.0"}, {"v3.3.0-rc.1", "3.3.0"}, {"3.3.0-alpha.2", "3.3.0-beta.1"}, {"3.9.9", "3.10.0"}} {
		if !Older(c[0], c[1]) || Older(c[1], c[0]) {
			t.Errorf("%s before %s", c[0], c[1])
		}
	}
	if Older("development", "3.3.0") || Older("3.3.0", "3.3.0") {
		t.Error("an unknown or equal version came first")
	}
	// Parts are digits alone, as versions are written.
	for _, v := range []string{"+3.3.0", "3.+3.0", "3.3.-0", "3.3.0-beta.+1", "3. 3.0"} {
		if Older(v, "9.9.9") || Older("0.0.0", v) {
			t.Errorf("took %q for a version", v)
		}
	}
}

func TestTheServerChosenIsOnlyToldOnceByItsIDAndAddress(t *testing.T) {
	robin := Server{ID: "srv-1", Address: "http://192.0.2.10:27587"}
	for _, c := range []struct {
		choice Choice
		want   bool
	}{
		{Choice{ID: "srv-1", Address: "http://192.0.2.10:27587"}, true},
		{Choice{ID: "srv-1", Address: "HTTP://192.0.2.10:27587/"}, true},
		{Choice{ID: "srv-1"}, true},
		// The same id at another address: a second machine announcing it,
		// which the program follows only once told.
		{Choice{ID: "srv-1", Address: "http://192.0.2.11:27587"}, false},
		{Choice{ID: "srv-2", Address: "http://192.0.2.10:27587"}, false},
		{Choice{Address: "http://192.0.2.10:27587"}, false}, // by its address, it may be another server
		{Choice{Address: "http://192.0.2.40:27587"}, false},
		{Choice{}, false},
	} {
		if got := Follows(robin, c.choice); got != c.want {
			t.Errorf("%+v: %v", c.choice, got)
		}
	}
}

func TestSetupListsWhatItFoundAndWhatTheProgramFound(t *testing.T) {
	browsed := []Server{{ID: "srv-1", Name: "Robin's server", Address: "http://192.0.2.10:27587"}}
	program := []Server{
		{ID: "srv-1", Address: "http://192.0.2.10:27587", Version: "3.3.1"},
		{ID: "srv-1", Name: "Robin's server", Address: "http://192.0.2.11:27587"}, // one id announced twice
		{ID: "srv-2", Name: "Cellar", Address: "http://192.0.2.40:27587"},
	}
	got := Merge(browsed, program)
	if len(got) != 3 || got[0] != (Server{ID: "srv-1", Name: "Robin's server", Address: "http://192.0.2.10:27587", Version: "3.3.1"}) ||
		got[1].Address != "http://192.0.2.11:27587" || got[2].Name != "Cellar" {
		t.Errorf("%+v", got)
	}
	if Merge(nil, nil) != nil {
		t.Error("something from nothing")
	}
}

func TestThePCStaysAwakeWhileItConvertsOrWaitsOnPower(t *testing.T) {
	idle, converting := running(Status{State: StateJoined}), running(Status{State: StateJoined, Plays: 1})
	for _, c := range []struct {
		v                View
		onPower, setting bool
		want             bool
	}{
		{converting, false, false, true}, // on battery, with Keep awake off
		{idle, true, true, true},
		{idle, true, false, false},
		{idle, false, true, false},
		{View{Phase: PhaseFailed}, true, true, false},
	} {
		if got := KeepAwake(c.v, c.onPower, c.setting); got != c.want {
			t.Errorf("plays %d, on power %v, Keep awake %v: %v", c.v.Status.Plays, c.onPower, c.setting, got)
		}
	}
}

func TestSetupSaysWhatToDoAtEachStep(t *testing.T) {
	robin := &Server{ID: "srv-1", Name: "Robin's server", Address: "http://192.0.2.10:27587"}
	d := Details{Person: "Jo", Starts: StartsAtSignIn, AppVersion: "3.3.0"}
	joined := running(Status{State: StateJoined, Name: "Jo's PC", GPU: "NVIDIA GeForce RTX 4060", MeasuredPlays: 6,
		Server: Server{ID: "srv-1", Name: "Robin's server", Address: robin.Address}})
	worker := Setup{Role: RoleWorker, Server: robin}
	for _, c := range []struct {
		name  string
		setup Setup
		v     View
		check func(Screen) bool
	}{
		{"the first question", Setup{}, View{}, func(s Screen) bool { return len(s.Options) == 2 && s.Step == 0 && s.Primary.Act == ActRole }},
		{"looking", Setup{Role: RoleWorker}, View{}, func(s Screen) bool { return s.List && s.Busy && s.Step == 1 }},
		{"none found", Setup{Role: RoleWorker, Looked: true}, View{}, func(s Screen) bool { return !s.Busy && strings.Contains(s.Body, "enter its address") }},
		{"typing an address on a public network", Setup{Role: RoleWorker, Looked: true, Public: true, Typing: true}, View{}, func(s Screen) bool {
			return s.List && s.Under.Act == ActNone && s.Heading == "Which server will this PC help?"
		}},
		{"asking", worker, View{Phase: PhaseStarting}, func(s Screen) bool {
			return s.Busy && s.Heading == "Asking Robin's server" && s.Body == "This PC asks to help. In a moment it shows a code for an admin to approve."
		}},
		{"keeps stopping", worker, View{Phase: PhaseFailed, Error: "the worker stopped: exit status 1"}, func(s Screen) bool {
			return slices.Equal(s.Acts, []Button{{Act: ActShowLogs, Text: "Show logs"}, {Act: ActTryAgain, Text: "Try again"}}) &&
				s.Primary.Act == ActNone && strings.HasPrefix(s.Body, "the worker stopped")
		}},
		{"a limit chosen", worker, running(Status{State: StateJoined, Name: "Jo's PC", MaxPlays: 3, MeasuredPlays: 6, Server: joined.Status.Server}), func(s Screen) bool {
			return s.Rows[2] == [2]string{"Plays at once", "Up to 3"} && s.Rows[1] == [2]string{"Converts with", "The processor"}
		}},
		{"Update automatically off", worker, running(Status{State: StateJoined, Name: "Jo's PC", AutoUpdate: new(false), Server: joined.Status.Server}), func(s Screen) bool {
			return s.Rows[4] == [2]string{"Updates", "Off"}
		}},
	} {
		s := c.setup.Screen(c.setup.Page(c.v, time.Now()), c.v, d)
		if !c.check(s) {
			t.Errorf("%s: %+v", c.name, s)
		}
	}
	opened := d
	opened.Starts = StartsWhenOpened
	if s := worker.Screen(worker.Page(joined, time.Now()), joined, opened); s.Body != "Robin's server sends it plays to convert by itself while WatchMyMedia is open." {
		t.Errorf("ready, starting only when opened: %q", s.Body)
	}
}

// Each page of setup says what was approved for it, word for word.
func TestSetupsPagesSayWhatWasApproved(t *testing.T) {
	now := time.Date(2026, 12, 18, 20, 16, 0, 0, time.UTC)
	d := Details{Person: "Jo", Starts: StartsAtSignIn, AppVersion: "3.3.0", Now: now}
	robin := &Server{ID: "srv-1", Name: "Robin's server", Address: "http://192.0.2.10:27587", Version: "3.3.0"}
	worker := Setup{Role: RoleWorker, Server: robin}
	page := func(u Setup, v View) Screen { return u.Screen(u.Page(v, now), v, d) }
	type b = Button

	// The first question.
	s := page(Setup{First: true, Near: "Robin's server"}, View{})
	if s.Heading != "What will this PC do?" || s.Body != "You can change this later in Settings." || s.Hint != "Robin's server is on this network." ||
		s.Other != (b{Act: ActQuit, Text: "Quit"}) || s.Back || s.Primary != (b{Act: ActRole, Text: "Continue", Default: true}) {
		t.Errorf("the first question: %+v", s)
	}
	want := []Option{
		{Act: ActServer, Title: "Be my media server", Note: "Keep your movies, shows and Live TV here, and play them on your TVs, phones and computers."},
		{Act: ActWorker, Title: "Help my server convert video", On: true, Note: "Take on the work of converting files a TV or phone can't play as they are, with this PC's graphics card. Nothing else is set up on this PC."},
	}
	if !slices.Equal(s.Options, want) {
		t.Errorf("the two choices: %+v", s.Options)
	}
	if s := page(Setup{Role: RoleWorker, At: StepRole}, View{}); s.Other.Act != ActNone || s.Hint != "" {
		t.Errorf("the first question again, with a choice made: %+v", s)
	}

	// Which server.
	s = page(Setup{Role: RoleWorker, Looked: true, Found: 2}, View{})
	if s.Step != 1 || s.Heading != "Which server will this PC help?" || s.Body != "These are the WatchMyMedia servers on your network." ||
		s.Under != (b{Act: ActAddress, Text: "Enter an address…"}) || s.UnderNote != "For one on another part of your network." ||
		!s.Back || s.Primary != (b{Act: ActContinue, Text: "Continue", Default: true}) || !s.List {
		t.Errorf("which server: %+v", s)
	}
	for _, c := range []struct {
		server               Server
		name, detail, reason string
	}{
		{Server{Name: "Robin's server", Model: "Mac Studio", Address: "http://192.0.2.10:27587", Version: "3.3.0"}, "Robin's server", "Mac Studio · 192.0.2.10", ""},
		{Server{Name: "Jo's laptop", Model: "MacBook Air", Address: "http://192.0.2.40:27587", Version: "3.2.3"}, "Jo's laptop", "MacBook Air · 192.0.2.40", "Needs an update first"},
		{Server{Name: "Cellar", Address: "http://192.0.2.41:27600", Version: "3.3.1"}, "Cellar", "192.0.2.41:27600", ""},
	} {
		if name, detail, reason := c.server.Entry(); name != c.name || detail != c.detail || reason != c.reason {
			t.Errorf("the list's row: %q %q %q", name, detail, reason)
		}
	}

	// Windows treats the network as public: in place of the step.
	s = page(Setup{Role: RoleWorker, Looked: true, Public: true}, View{})
	if s.Heading != "Windows treats this network as public" ||
		s.Body != "So WatchMyMedia can't look for servers on it. Make it a private network in Settings › Network & internet, or enter the server's address." ||
		!slices.Equal(s.Acts, []b{{Act: ActNetwork, Text: "Open network settings"}, {Act: ActAddress, Text: "Enter an address…"}}) || s.Primary.Act != ActNone || s.List {
		t.Errorf("public network: %+v", s)
	}

	// Approve.
	s = page(worker, running(Status{State: StateWaiting, Code: "M3TA", Request: testRequest, Server: Server{ID: "srv-1", Name: "Robin's server"}}))
	if s.Step != 2 || s.Heading != "Approve this PC" ||
		s.Body != "Robin's server lets a machine in once an admin approves it. Sign in to approve it in your browser, or approve this code on Robin's server from any device." ||
		s.Code != "M3TA" || s.Note != "Waiting for an admin to approve it" || !s.Spin || !s.Back || s.Primary != (b{Act: ActApprove, Text: "Sign in and approve", Default: true}) {
		t.Errorf("approve: %+v", s)
	}
	// A program that doesn't name its request: the code to type, and no link.
	s = page(worker, running(Status{State: StateWaiting, Code: "M3TA", Server: Server{ID: "srv-1", Name: "Robin's server"}}))
	if s.Heading != "Approve this PC" || s.Body != "Robin's server lets a machine in once an admin approves it. Approve this code on Robin's server from any device." ||
		s.Code != "M3TA" || !s.Spin || s.Primary != (b{}) {
		t.Errorf("approve, no request named: %+v", s)
	}

	// When setup can't go on: what it says, and its fixes.
	for _, c := range []struct {
		name          string
		u             Setup
		st            Status
		heading, body string
		acts          []Button // left to right, as the card draws them
	}{
		{"no answer", worker, Status{State: StateFinding, Error: ErrNoAnswer},
			"Robin's server didn't answer", "Check that it's on and that this PC is on the same network. This PC keeps trying.",
			[]b{{Act: ActAskAgain, Text: "Try again"}, {Act: ActChoose, Text: "Choose another server"}}},
		{"not on its network", worker, Status{State: StateAsking, Error: ErrNotLocal},
			"Robin's server only lets in machines on its own network", "This PC reaches it from outside, such as through a VPN. Join the network the server is on, then try again.",
			[]b{{Act: ActAskAgain, Text: "Try again"}}},
		{"nobody approved it", worker, Status{State: StateWaiting, Error: ErrExpired},
			"Nobody approved this PC in time", "The code ran out after 10 minutes. Ask again for a new one, and approve it on Robin's server.",
			[]b{{Act: ActAskAgain, Text: "Ask again", Default: true}}},
		{"its code ran out", worker, Status{State: StateWaiting, Code: "M3TA", ExpiresAt: now.Add(-time.Second), Server: Server{ID: "srv-1", Name: "Robin's server"}},
			"Nobody approved this PC in time", "Code M3TA ran out after 10 minutes. Ask again for a new one, and approve it on Robin's server.",
			[]b{{Act: ActAskAgain, Text: "Ask again", Default: true}}},
		{"the server needs an update", Setup{Role: RoleWorker, Server: &Server{ID: "srv-1", Name: "Robin's server", Address: "http://192.0.2.10:27587", Version: "3.2.3"}}, Status{},
			"Robin's server needs an update first", "It's on 3.2.3 and this PC on 3.3.0. Update Robin's server, and this PC joins by itself.",
			[]b{{Act: ActOpenServer, Text: "Open Robin's server"}}},
		{"the program says the server needs an update", worker, Status{State: StateAsking, Error: ErrVersion, Server: Server{ID: "srv-1", Name: "Robin's server", Address: robin.Address, Version: "3.2.3"}},
			"Robin's server needs an update first", "It's on 3.2.3 and this PC on 3.3.0. Update Robin's server, and this PC joins by itself.",
			[]b{{Act: ActOpenServer, Text: "Open Robin's server"}}},
	} {
		v := running(c.st)
		if c.st.State == "" {
			v = View{}
		}
		s := page(c.u, v)
		if s.Heading != c.heading || s.Body != c.body || !slices.Equal(s.Acts, c.acts) || s.Primary.Act != ActNone || s.Other.Act != ActNone || !s.Back {
			t.Errorf("%s: %+v", c.name, s)
		}
	}

	// From the floor up the PC moves to its server's version by itself, up
	// or down, and never says the server needs an update.
	for _, ver := range []string{"3.3.0", "v3.3.0", "3.3.1", "v3.4.0-beta.1", "development"} {
		st := Status{State: StateAsking, Error: ErrVersion, Server: Server{ID: "srv-1", Name: "Robin's server", Address: robin.Address, Version: ver}}
		if s := page(worker, running(st)); strings.Contains(s.Heading, "needs an update first") || slices.ContainsFunc(s.Acts, func(a Button) bool { return a.Act == ActOpenServer }) {
			t.Errorf("a server on %s: %+v", ver, s)
		}
	}

	// Ready: testing first, then the five rows.
	testing := running(Status{State: StateTesting, Server: Server{ID: "srv-1", Name: "Robin's server", Address: robin.Address}})
	s = page(worker, testing)
	if s.Step != 3 || s.Heading != "Setting up this PC" ||
		s.Body != "Testing its graphics card, to know what it can convert and how many plays it can take. About a minute." ||
		!s.Filling || s.Busy || s.Check || s.Primary != (b{Act: ActDone, Text: "Done", Disabled: true}) {
		t.Errorf("testing: %+v", s)
	}
	joined := running(Status{State: StateJoined, Name: "Jo's PC", GPU: "NVIDIA GeForce RTX 4060", MeasuredPlays: 6,
		Server: Server{ID: "srv-1", Name: "Robin's server", Address: robin.Address}})
	s = page(worker, joined)
	rows := [][2]string{{"Name on Robin's server", "Jo's PC"}, {"Converts with", "NVIDIA GeForce RTX 4060"}, {"Plays at once", "Up to 6, as tested"},
		{"Starts", "When Jo signs in"}, {"Updates", "Automatic, with Robin's server"}}
	if s.Step != 3 || !s.Check || s.Heading != "This PC now helps Robin's server" ||
		s.Body != "Robin's server sends it plays to convert by itself. WatchMyMedia stays in the notification area and starts when you sign in." ||
		!slices.Equal(s.Rows, rows) || s.Hint != "Change any of these in Settings, now or later." ||
		s.Other != (b{Act: ActSettings, Text: "Open Settings"}) || s.Primary != (b{Act: ActDone, Text: "Done", Default: true}) {
		t.Errorf("ready: %+v", s)
	}
	noGPU := running(Status{State: StateJoined, Error: ErrNoGPU, Name: "Jo's PC", MeasuredPlays: 2, Server: joined.Status.Server})
	s = page(worker, noGPU)
	if s.Heading != "The graphics card couldn't be used" ||
		s.Body != "Its driver is older than WatchMyMedia needs, so this PC converts with its processor: up to 2 plays at once. Update the driver, then test again." ||
		!slices.Equal(s.Acts, []b{{Act: ActTestAgain, Text: "Test again"}, {Act: ActProcessor, Text: "Continue with the processor"}}) || s.Primary.Act != ActNone {
		t.Errorf("no graphics card: %+v", s)
	}
}

// Settings says what was approved for it, word for word.
func TestSettingsSaysWhatWasApproved(t *testing.T) {
	server := Server{ID: "srv-1", Name: "Robin's server", Address: "http://192.0.2.10:27587", Version: "3.3.0"}
	w := SettingsWords(Status{State: StateJoined, Server: server})
	want := SettingsText{
		Title: "Settings", Open: "Open server",
		Converting: "Converting", ThisPC: "This PC",
		Take: "Take new plays", TakeHelp: "Turn off to pause. Plays already here finish first.",
		Plays: "Plays at once", PlaysHelp: "Automatic is what this PC measured.",
		Server: "Server", ServerHelp: "Robin's server · 192.0.2.10", Change: "Change",
		Name: "Name", NameHelp: "How Robin's server lists it.",
		Starts: "Starts", StartsHelp: "Before anyone signs in runs it as a Windows service, for a PC nobody signs in to.",
		StartsAdmin: "Windows asks for an administrator once.",
		Awake:       "Keep this PC awake while plugged in", AwakeHelp: "The display still turns off.",
		Update: "Update automatically", UpdateHelp: "Keeps it on Robin's server's version, 3.3.0 now.",
		Logs: "Show logs", UseServer: "Use as a server…", Leave: "Leave Robin's server…",
	}
	if w != want {
		t.Errorf("Settings' words:\n%+v\nwant\n%+v", w, want)
	}
	if OnOff(true) != "On" || OnOff(false) != "Off" {
		t.Error("a switch's state")
	}
	going := running(Status{State: StateJoined, Plays: 2, MeasuredPlays: 6, GPU: "NVIDIA GeForce RTX 4060", Server: server})
	if head, sub := lines(SettingsStatus(going, Install{}, nil)); head != "Converting 2 plays for Robin's server" || sub != "Ready for up to 6 at once, with NVIDIA GeForce RTX 4060" {
		t.Errorf("converting: %q %q", head, sub)
	}
	paused := running(Status{State: StatePaused, Paused: true, MeasuredPlays: 6, Server: server})
	// With a graphics card it couldn't use, it converts on the processor.
	noGPU := running(Status{State: StateJoined, Error: ErrNoGPU, MeasuredPlays: 2, GPU: "Intel UHD Graphics 620", Server: server})
	if head, sub := lines(SettingsStatus(noGPU, Install{}, nil)); head != "Ready to convert for Robin's server" || sub != "Ready for up to 2 at once, with the processor" {
		t.Errorf("on the processor: %q / %q", head, sub)
	}
	if head, sub := lines(SettingsStatus(paused, Install{}, nil)); head != "Paused" || sub != "Robin's server sends it no new plays until Take new plays is on again" {
		t.Errorf("paused: %q %q", head, sub)
	}
	if head, _ := lines(SettingsStatus(going, Install{Running: "3.3.1"}, nil)); head != "Installing 3.3.1" {
		t.Errorf("updating: %q", head)
	}
	if h, _ := lines(SettingsStatus(running(Status{State: StateUnreachable, Server: server}), Install{}, nil)); h != "Can't reach Robin's server" {
		t.Errorf("unreachable: %q", h)
	}
}

// The server's page opens in the browser only from a web address.
func TestOnlyAWebAddressOpensInTheBrowser(t *testing.T) {
	for in, want := range map[string]string{"http://192.0.2.10:27587": "http://192.0.2.10:27587", " https://media.example.com/ ": "https://media.example.com/",
		"file:///C:/Windows/System32/calc.exe": "", `\\192.0.2.10\share`: "", "ms-settings:network": "", "javascript:alert(1)": "",
		"http://user:pass@192.0.2.10": "", "": "", "C:\\Program Files": ""} {
		got, ok := WebAddress(in)
		if got != want || ok != (want != "") {
			t.Errorf("%q: %q %v", in, got, ok)
		}
	}
}

func TestEachRefusalSaysWhenAndOffersAnotherServer(t *testing.T) {
	now := time.Date(2026, 12, 18, 21, 0, 0, 0, time.Local)
	d := Details{Now: now, AppVersion: "3.3.0"}
	worker := Setup{Role: RoleWorker, Server: robin}
	screen := func(s Status) Screen {
		v := running(s)
		return worker.Screen(worker.Page(v, now), v, d)
	}
	// Turned away: when it may ask, and it never asks by itself.
	s := screen(Status{State: StateTurnedAway, RetryAt: now.Add(24*time.Hour + 40*time.Minute)})
	if s.Heading != "Robin's server turned this PC away" || s.Body != "An admin chose Turn Away. This PC can ask again after 21:40 tomorrow; it won't ask by itself." ||
		!slices.Equal(s.Acts, []Button{{Act: ActChoose, Text: "Choose another server"}}) {
		t.Errorf("turned away: %+v", s)
	}
	if s := screen(Status{State: StateTurnedAway, RetryAt: now.Add(-time.Minute)}); !slices.Equal(s.Acts, []Button{{Act: ActAskAgain, Text: "Ask again", Default: true}, {Act: ActChoose, Text: "Choose another server"}}) {
		t.Errorf("turned away, and may ask now: %+v", s)
	}
	// Busy: it asks by itself, at the time the server gave.
	s = screen(Status{State: StateAsking, Error: ErrBusy, RetryAt: now.Add(90 * time.Second)})
	if s.Heading != "Five machines are already waiting at Robin's server" ||
		s.Body != "An admin has to approve or turn some away first. This PC asks again by itself in 2 minutes." || !slices.Equal(s.Acts, []Button{{Act: ActChoose, Text: "Choose another server"}}) {
		t.Errorf("busy: %+v", s)
	}
	if s := screen(Status{State: StateAsking, Error: ErrBusy}); !strings.HasSuffix(s.Body, "in a few minutes.") {
		t.Errorf("busy, saying nothing of when: %q", s.Body)
	}
	// Proxied: the server's own address, as the program found it.
	s = screen(Status{State: StateUnreachable, Error: ErrProxied, Server: Server{ID: "srv-1", Name: "Robin's server", Address: "https://media.example.com"},
		Servers: []Server{{ID: "srv-1", Address: "http://192.0.2.10:27587"}}})
	if s.Heading != "Robin's server is reached through a proxy" || !strings.HasSuffix(s.Body, "such as 192.0.2.10:27587.") ||
		!slices.Equal(s.Acts, []Button{{Act: ActAddress, Text: "Enter an address…"}, {Act: ActChoose, Text: "Choose another server"}}) {
		t.Errorf("proxied: %+v", s)
	}
	// Left without telling it: a notice of its own above Which server,
	// which goes on as it would, and no button.
	left := Setup{Role: RoleWorker, Left: robin, Looked: true, Found: 1}
	s = left.Screen(left.Page(running(Status{State: StateFinding}), now), running(Status{State: StateFinding}), d)
	if s.Above == nil || s.Above.Mark != MarkWarning || s.Above.Heading != "Left Robin's server" || len(s.Above.Acts) != 0 ||
		s.Above.Body != "Robin's server didn't answer, so it still lists this PC. Remove it on the server's Transcoding page when it's back." ||
		s.Heading != "Which server will this PC help?" || s.Body != "These are the WatchMyMedia servers on your network." || s.Mark != MarkNone ||
		!s.List || len(s.Acts) != 0 || s.Primary.Act != ActContinue {
		t.Errorf("left: %+v %+v", s, s.Above)
	}
	// The PC's own clock says when it may ask again.
	twelve := func(t time.Time) string { return t.Format("3:04 PM") }
	if s := worker.Screen(worker.Page(running(Status{State: StateTurnedAway, RetryAt: now.Add(40 * time.Minute)}), now),
		running(Status{State: StateTurnedAway, RetryAt: now.Add(40 * time.Minute)}), Details{Now: now, Clock: twelve}); !strings.Contains(s.Body, "after 9:40 PM;") {
		t.Errorf("turned away, on a 12-hour clock: %q", s.Body)
	}
}

func TestAFaultAfterJoiningIsShownWithItsFixInSettings(t *testing.T) {
	d := Details{Service: true}
	notice := func(s Status) Notice {
		n, ok := Setup{}.Notice(running(s), d)
		if !ok {
			t.Fatalf("no notice for %+v", s)
		}
		return n
	}
	n := notice(Status{State: StateRemoved})
	if n.Heading != "Robin's server removed this PC" || n.Mark != MarkWarning ||
		!slices.Equal(n.Acts, []Button{{Act: ActAskAgain, Text: "Ask again", Shield: true, Default: true}, {Act: ActChoose, Text: "Choose another server"}}) {
		t.Errorf("removed: %+v", n)
	}
	n = notice(Status{State: StateRemoved, Error: ErrServerChanged})
	if n.Heading != "Robin's server doesn't know this PC any more" || !strings.HasPrefix(n.Body, "Something at 192.0.2.10 answers as Robin's server") ||
		!slices.Equal(n.Acts, []Button{{Act: ActAskAgain, Text: "Ask again", Shield: true}}) {
		t.Errorf("server changed: %+v", n)
	}
	n = notice(Status{State: StateRemoved, Error: ErrDuplicate, DuplicateFrom: "http://192.0.2.40:27588"})
	if n.Heading != "This PC's approval is in use on another machine" || !strings.HasPrefix(n.Body, "Robin's server also sees it from 192.0.2.40, and lets in only one.") ||
		!slices.Equal(n.Acts, []Button{{Act: ActJoinNew, Text: "Join as a new machine", Shield: true, Default: true}}) {
		t.Errorf("duplicate: %+v", n)
	}
	if n := notice(Status{State: StateJoined, Error: ErrDuplicate}); !strings.Contains(n.Body, "also sees it from another machine,") {
		t.Errorf("duplicate, from nowhere it says: %q", n.Body)
	}
	for _, v := range []View{running(Status{State: StateJoined}), running(Status{State: StateTurnedAway}), {}} {
		if n, ok := (Setup{}).Notice(v, d); ok {
			t.Errorf("a notice for %+v: %+v", v.Status, n)
		}
	}
	// The menu's first line says the same.
	if head, _ := lines(Describe(running(Status{State: StateRemoved, Error: ErrDuplicate}), Install{}, nil)); head != "This PC's approval is in use on another machine" {
		t.Error(head)
	}
}

// Plays at once offers what every app offers, as the server lists it:
// "Automatic (N)", N the plays this PC measured, then 1 to 16; before it
// has measured, Automatic alone, unless a number is already set.
func TestPlaysAtOnce(t *testing.T) {
	b, err := os.ReadFile("../../../server/internal/workers/testdata/plays-choices.json")
	if err != nil {
		t.Fatalf("the choices every app offers: %v", err)
	}
	var all struct {
		Most  int `json:"most"`
		Cases []struct {
			What              string `json:"what"`
			Measured, Current int
			Choices           []struct {
				Value int    `json:"value"`
				Label string `json:"label"`
			} `json:"choices"`
		} `json:"cases"`
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if err := d.Decode(&all); err != nil || all.Most != MostPlays || len(all.Cases) == 0 {
		t.Fatalf("%v, most %d", err, all.Most)
	}
	for _, c := range all.Cases {
		got := PlaysChoices(c.Measured, c.Current)
		if len(got) != len(c.Choices) {
			t.Errorf("%s: %q", c.What, got)
			continue
		}
		for i, want := range c.Choices {
			if got[i] != want.Label || PlaysAt(i) != want.Value {
				t.Errorf("%s: choice %d is %q (%d), not %q (%d)", c.What, i, got[i], PlaysAt(i), want.Label, want.Value)
			}
		}
		if i := PlaysIndex(c.Current); i >= len(got) || PlaysAt(i) != c.Current {
			t.Errorf("%s: %d isn't chosen", c.What, c.Current)
		}
	}
	for _, n := range []int{0, 1, 4, MostPlays} {
		if PlaysAt(PlaysIndex(n)) != n {
			t.Errorf("%d", n)
		}
	}
	if PlaysIndex(40) != MostPlays || PlaysAt(-1) != 0 {
		t.Error("out of range")
	}
}

// Updating shows from the moment the update starts, with a second page
// while its installer runs, and each reason it can't update is a card of
// its own under the server's version, with its mark and its fix.
func TestEachReasonItCantUpdateIsACardOfItsOwn(t *testing.T) {
	now := time.Date(2026, 12, 18, 21, 0, 0, 0, time.Local)
	twelve := func(t time.Time) string { return t.Format("3:04 PM") }
	install := Button{Act: ActInstall, Text: "Install WatchMyMedia 3.3.1…", Shield: true}
	ahead := Status{State: StateNeedsUpdate, Error: ErrVersion, Update: &Update{Version: "3.3.1"}}
	off := ahead
	off.AutoUpdate = new(false)
	folder := `C:\ProgramData\WatchMyMedia Worker Update`
	refused := folder + " was made by another account, which could still change who may open it, so WatchMyMedia won't keep its files there. As an administrator, make Administrators its owner in its Properties › Security › Advanced, or delete it, then try again."
	for _, c := range []struct {
		name           string
		in             Install
		s              Status
		clock          func(time.Time) string
		mark           Mark
		heading, body  string
		acts           []Button
		updating, busy bool
	}{
		{name: "getting it", s: ahead, updating: true, busy: true, heading: "Updating this PC",
			body: "Robin's server runs 3.3.1. This PC installs it, opens again and asks to join by itself."},
		{name: "while its installer runs", in: Install{Running: "3.3.1"}, s: ahead, updating: true, busy: true, heading: "Updating this PC",
			body: "Installing 3.3.1. WatchMyMedia opens again by itself in a moment."},
		{name: "Update automatically off", s: off, mark: MarkWarning, heading: "Robin's server is on 3.3.1",
			body: "Update automatically is off, so this PC doesn't install 3.3.1 by itself. Turn it on, or install 3.3.1 on this PC yourself, and it joins.",
			acts: []Button{{Act: ActAutoUpdate, Text: "Turn on Update automatically", Default: true}, install}},
		{name: "not out for Windows yet", in: Install{Missing: "3.3.1"}, s: ahead, mark: MarkInfo, heading: "Robin's server is on 3.3.1",
			body: "3.3.1 isn't out for Windows yet. This PC looks for it again by itself between 03:00 and 04:00, installs it, and joins."},
		{name: "not out, on a 12-hour clock", in: Install{Missing: "3.3.1"}, s: ahead, clock: twelve, mark: MarkInfo, heading: "Robin's server is on 3.3.1",
			body: "3.3.1 isn't out for Windows yet. This PC looks for it again by itself between 3:00 AM and 4:00 AM, installs it, and joins."},
		{name: "the last try failed", in: Install{Problem: "the installer stopped with code 1"}, s: ahead, mark: MarkError, heading: "Robin's server is on 3.3.1",
			body: "This PC couldn't install 3.3.1. It tries again by itself between 03:00 and 04:00, or install 3.3.1 on this PC yourself, and it joins.",
			acts: []Button{install}},
		{name: "a download WatchMyMedia didn't sign", in: Install{Problem: "not signed", Unsigned: true}, s: ahead, mark: MarkError, heading: "Robin's server is on 3.3.1",
			body: "The copy of 3.3.1 this PC downloaded wasn't signed by WatchMyMedia, so it wasn't installed. It tries again by itself between 03:00 and 04:00."},
		{name: "no update task", in: Install{NoTask: true}, s: ahead, mark: MarkWarning, heading: "Robin's server is on 3.3.1",
			body: "This copy of WatchMyMedia can't update itself. Install 3.3.1 on this PC, and it joins by itself.",
			acts: []Button{install}},
		{name: "left to an administrator", in: Install{ByHand: "it's older than 3.4.0, the version on this PC", Problem: "left to an administrator"}, s: ahead, mark: MarkWarning, heading: "Robin's server is on 3.3.1",
			body: "This PC doesn't move to 3.3.1 by itself: it's older than 3.4.0, the version on this PC. Install 3.3.1 on this PC yourself, and it joins.",
			acts: []Button{install}},
		{name: "the update folder refused", in: Install{Problem: "…", Blocked: folder, Refused: refused}, s: ahead, mark: MarkError, heading: "Robin's server is on 3.3.1",
			body: "This PC can't install 3.3.1: " + refused,
			acts: []Button{{Act: ActInstall, Text: "Try again", Shield: true}}},
		{name: "a server not on a release", s: Status{State: StateNeedsUpdate, Error: ErrVersion, Server: Server{ID: "srv-1", Name: "Robin's server", Address: "http://192.0.2.10:27587", Version: "dev"}},
			mark: MarkWarning, heading: "Robin's server is on dev",
			body: "That isn't a release, so this PC can't get it by itself. Install the same build of WatchMyMedia on this PC, and it joins.",
			acts: []Button{{Act: ActAskAgain, Text: "Try again"}}},
	} {
		u := Setup{Role: RoleWorker, Server: robin, Install: c.in}
		v := running(c.s)
		p := u.Page(v, now)
		s := u.Screen(p, v, Details{Now: now, AppVersion: "3.3.0", Clock: c.clock})
		if p.Updating != c.updating || s.Mark != c.mark || s.Heading != c.heading || s.Body != c.body || s.Busy != c.busy ||
			!slices.Equal(s.Acts, c.acts) || s.Primary.Act != ActNone || s.Other.Act != ActNone || s.Step != 2 || !s.Back {
			t.Errorf("%s:\n got %+v\nwant %v %q %q %+v", c.name, s, c.mark, c.heading, c.body, c.acts)
		}
	}
}

// Each fault has the mark its card is drawn with: an error, or a warning.
func TestEachFaultHasItsMark(t *testing.T) {
	for f, want := range map[Fault]Mark{FaultNoAnswer: MarkError, FaultNotLocal: MarkError, FaultTwins: MarkError, FaultStopped: MarkError,
		FaultExpired: MarkWarning, FaultBehind: MarkWarning, FaultGone: MarkWarning, FaultTurned: MarkWarning, FaultBusy: MarkWarning} {
		if got := (Setup{Role: RoleWorker, Server: robin}).Screen(Page{Step: StepApprove, Fault: f}, running(Status{}), Details{}).Mark; got != want {
			t.Errorf("%s: mark %d, not %d", f, got, want)
		}
	}
	if m := (Setup{Role: RoleWorker, Server: robin}).Screen(Page{Step: StepApprove, Code: "M3TA", Request: "4be0a3c19d2f7e65"}, running(Status{State: StateWaiting}), Details{}).Mark; m != MarkNone {
		t.Errorf("the code has a mark: %d", m)
	}
}

// A PC that never ran a server uninstalls without a word of a library, and
// says what goes and which server it stops converting for.
func TestUninstallingAPCThatNeverRanAServer(t *testing.T) {
	for _, c := range []struct {
		service bool
		server  string
		want    string
	}{
		{true, "Robin's server", "The app, the WatchMyMedia worker service, its shortcuts, its update task and the firewall rule will be removed. This PC stops converting for Robin's server, which forgets it."},
		{false, "Robin's server", "The app, its shortcuts, its update task and the firewall rule will be removed. This PC stops converting for Robin's server, which forgets it."},
		{false, "", "The app, its shortcuts, its update task and the firewall rule will be removed."},
	} {
		if got := UninstallWords(c.service, c.server); got != c.want || strings.Contains(got, "library") {
			t.Errorf("%q", got)
		}
	}
	dir := t.TempDir()
	if s := Followed(dir); s != (Server{}) {
		t.Errorf("followed %+v with no file", s)
	}
	_ = os.WriteFile(filepath.Join(dir, FollowedFile), []byte(`{"id":"srv-1","name":"Robin's server","address":"http://192.0.2.10:27587"}`), 0o600)
	if s := Followed(dir); s.Name != "Robin's server" || FollowedID(dir) != "srv-1" {
		t.Errorf("%+v", s)
	}
}

// A server names itself, in its announcement and its status: what
// WatchMyMedia shows of the name is only what prints, so no direction
// mark turns the sentence it is in around, and a long name is cut short.
func TestAServersNameIsShownAsItPrints(t *testing.T) {
	for _, c := range []struct{ name, shown string }{
		{"Robin's server", "Robin's server"},
		{"Robin\u202e's revres", "Robin's revres"},
		{"\u2067Robin\u2069 \u200e\u200fserver", "Robin server"},
		{"Robin's\tserver\r\n\u00a0 two", "Robin's server two"},
		{"Robin's\x00 server\x1b[2J", "Robin's server[2J"},
		{"   ", ""},
		{"The very long name of a server in the house upstairs", "The very long name of a server…"},
		{strings.Repeat("é", 40), strings.Repeat("é", 31) + "…"},
	} {
		if got := Shown(c.name); got != c.shown {
			t.Errorf("%q is shown %q, not %q", c.name, got, c.shown)
		}
	}
	s := Status{Server: Server{Name: "\u202eRobin's server", Model: "Mac\u202e mini", Address: "http://192.0.2.10:27587"}}
	if s.ServerName() != "Robin's server" || s.Server.Label() != "Robin's server" || s.Server.Detail() != "Mac mini · 192.0.2.10" {
		t.Errorf("%q %q %q", s.ServerName(), s.Server.Label(), s.Server.Detail())
	}
	if (Status{Server: Server{Name: "\u202e"}}).ServerName() != "your server" || (Server{Name: "\u200f", Address: "http://192.0.2.10:27587"}).Label() != "192.0.2.10" {
		t.Error("a name with nothing that prints wasn't taken for none")
	}
}

// lines is Describe's two lines, without the dot.
func lines(l Lines) (string, string) { return l.Head, l.Sub }

// The dot before the menu's first line, and Settings' top, is the colour
// each state has: a fault red, a wait or a fix amber, working green, and
// nothing yet grey.
func TestEachStateHasTheDotItsDrawnWith(t *testing.T) {
	ahead := Status{State: StateNeedsUpdate, Error: ErrVersion, Update: &Update{Version: "3.3.1"}}
	off := ahead
	off.AutoUpdate = new(false)
	finding := View{Phase: PhaseRunning, Have: true, Status: Status{State: StateFinding}}
	for _, c := range []struct {
		name string
		v    View
		in   Install
		want Tone
	}{
		{"not set up", View{Phase: PhaseIdle}, Install{}, ToneDim},
		{"not set up, the program running", finding, Install{}, ToneDim},
		{"starting", View{Phase: PhaseRunning}, Install{}, ToneDim},
		{"looking", running(Status{State: StateFinding}), Install{}, ToneWarn},
		{"asking", running(Status{State: StateAsking}), Install{}, ToneWarn},
		{"waiting", running(Status{State: StateWaiting, Code: "M3TA"}), Install{}, ToneWarn},
		{"testing", running(Status{State: StateTesting}), Install{}, ToneWarn},
		{"ready", running(Status{State: StateJoined}), Install{}, ToneOK},
		{"converting", running(Status{State: StateJoined, Plays: 2}), Install{}, ToneOK},
		{"paused", running(Status{State: StatePaused, Paused: true}), Install{}, ToneDim},
		{"stopping", running(Status{State: StateStopping}), Install{}, ToneDim},
		{"unreachable", running(Status{State: StateUnreachable}), Install{}, ToneErr},
		{"the worker stopped", View{Phase: PhaseFailed}, Install{}, ToneErr},
		{"twins", running(Status{State: StateFinding, Servers: []Server{{ID: "srv-1", Address: "http://192.0.2.10:27587"}, {ID: "srv-1", Address: "http://192.0.2.11:27587"}}}), Install{}, ToneErr},
		{"getting", running(ahead), Install{}, ToneWarn},
		{"installing", running(ahead), Install{Running: "3.3.1"}, ToneWarn},
		{"behind", running(Status{State: StateNeedsUpdate, Error: ErrVersion, Server: Server{ID: "srv-1", Name: "Robin's server", Version: "3.2.3"}}), Install{Installed: "3.3.0"}, ToneWarn},
		{"Update automatically off", running(off), Install{}, ToneWarn},
		{"not out for Windows", running(ahead), Install{Missing: "3.3.1"}, ToneWarn},
		{"the last try failed", running(ahead), Install{Problem: "stopped with code 1"}, ToneErr},
		{"unsigned", running(ahead), Install{Problem: "not signed", Unsigned: true}, ToneErr},
		{"no task", running(ahead), Install{NoTask: true}, ToneWarn},
		{"the folder refused", running(ahead), Install{Problem: "…", Blocked: `C:\ProgramData\WatchMyMedia Worker Update`}, ToneErr},
		{"not a release", running(Status{State: StateNeedsUpdate, Error: ErrVersion, Server: Server{ID: "srv-1", Name: "Robin's server", Version: "dev"}}), Install{}, ToneWarn},
		{"turned away", running(Status{State: StateTurnedAway}), Install{}, ToneWarn},
		{"busy", running(Status{State: StateAsking, Error: ErrBusy}), Install{}, ToneWarn},
		{"proxied", running(Status{State: StateUnreachable, Error: ErrProxied}), Install{}, ToneErr},
		{"removed", running(Status{State: StateRemoved}), Install{}, ToneWarn},
		{"no longer let in", running(Status{State: StateRemoved, Error: "revoked"}), Install{}, ToneErr},
		{"server changed", running(Status{State: StateRemoved, Error: ErrServerChanged}), Install{}, ToneErr},
		{"duplicate", running(Status{State: StateRemoved, Error: ErrDuplicate}), Install{}, ToneErr},
	} {
		if got := Describe(c.v, c.in, nil).Tone; got != c.want {
			t.Errorf("%s: dot %d, not %d", c.name, got, c.want)
		}
		if m := Menu(c.v, c.in, nil); m[0].Tone != c.want || m[1].Tone != ToneDim {
			t.Errorf("%s: the menu's dots %d %d", c.name, m[0].Tone, m[1].Tone)
		}
	}
	if l := SettingsStatus(running(Status{State: StateJoined, Plays: 2}), Install{}, nil); l.Tone != ToneOK {
		t.Errorf("Settings, converting: %+v", l)
	}
	if l := SettingsStatus(running(Status{State: StatePaused, Paused: true}), Install{}, nil); l.Tone != ToneDim {
		t.Errorf("Settings, paused: %+v", l)
	}
	// Not set up, in the board's words, whether or not the program runs.
	if l := Describe(finding, Install{}, nil); l.Head != "Not set up yet" || l.Sub != "Choose a server to help" {
		t.Errorf("not set up: %+v", l)
	}
	// When it last reached its server, in the PC's own format.
	away := running(Status{State: StateUnreachable})
	away.Reached = time.Date(2026, 12, 18, 20, 41, 0, 0, time.Local)
	if l := Describe(away, Install{}, func(t time.Time) string { return t.Format("3:04 PM") }); l.Sub != "Trying again · last reached 8:41 PM" {
		t.Errorf("unreachable, on a 12-hour clock: %q", l.Sub)
	}
}
