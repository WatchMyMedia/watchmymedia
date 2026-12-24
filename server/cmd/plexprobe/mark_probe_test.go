package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"watchmymedia/server/internal/plex"
)

// markFixture is a fictional Plex: an owner (701), an unprotected Home
// profile (801) and an invited account (901), each with a server credential
// of their own and a view count per item.
type markFixture struct {
	clients, accounts, pms *httptest.Server
	mu                     sync.Mutex
	counts                 map[string]int64 // credential + item
	marks                  []string         // credential + method, in order
	unmarks                []string         // credential + method, in order
	unmarked               map[string]bool  // credential + item
	history                map[int64][]int  // history account -> rating keys
	calls                  int
	profileAccountID       int64  // what the profile's sign-in says it is
	sharedToken            string // the invited account's server credential
	hiddenFromShared       string // an item the invited account can't read
	markAddsHistory        bool
	startedKey             string // an item every person is part way through
	watchedKey             string // an item every person has watched
	oddKey                 string // last viewed, but with no view count
}

const (
	markOwnerServer   = "synthetic-owner-server-secret"
	markProfileCloud  = "synthetic-profile-cloud-secret"
	markProfileServer = "synthetic-profile-server-secret"
	markSharedServer  = "synthetic-shared-server-secret"
	markClock         = 1800000000
)

func newMarkFixture(t *testing.T) *markFixture {
	t.Helper()
	f := &markFixture{counts: map[string]int64{}, unmarked: map[string]bool{}, history: map[int64][]int{}, profileAccountID: 801, sharedToken: markSharedServer, startedKey: "1003", watchedKey: "1004", oddKey: "1005"}
	count := func() { f.mu.Lock(); f.calls++; f.mu.Unlock() }
	f.clients = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		count()
		w.Header().Set("Content-Type", "application/json")
		switch r.Method + " " + r.URL.Path {
		case "POST /api/v2/pins":
			_, _ = io.WriteString(w, `{"id":420,"code":"synthetic-transient-link-code","expiresIn":300}`)
		case "GET /api/v2/pins/420":
			_, _ = io.WriteString(w, `{"id":420,"authToken":"synthetic-pin-secret"}`)
		case "GET /api/v2/auth/nonce":
			_, _ = io.WriteString(w, `{"nonce":"synthetic-nonce"}`)
		case "POST /api/v2/auth/token":
			_, _ = io.WriteString(w, `{"auth_token":"synthetic-renewed-secret"}`)
		case "GET /api/v2/resources":
			owned, token := true, markOwnerServer
			if r.Header.Get("X-Plex-Token") == markProfileCloud {
				owned, token = false, markProfileServer
			} else if r.Header.Get("X-Plex-Token") != "synthetic-renewed-secret" {
				t.Error("resources read with an unexpected credential")
			}
			_ = json.NewEncoder(w).Encode([]any{map[string]any{"clientIdentifier": "synthetic-machine-private", "provides": "server", "owned": owned, "accessToken": token}})
		default:
			t.Errorf("unexpected clients endpoint %s %s", r.Method, r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	f.accounts = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		count()
		switch r.Method + " " + r.URL.Path {
		case "GET /api/v2/user":
			id := int64(701)
			switch r.Header.Get("X-Plex-Token") {
			case "synthetic-pin-secret", "synthetic-renewed-secret":
			case markProfileCloud:
				id = f.profileAccountID
			default:
				t.Error("account check used an unexpected credential")
			}
			_, _ = fmt.Fprintf(w, `{"id":%d,"restricted":false,"username":"Synthetic private name"}`, id)
		case "POST /api/home/users/801/switch":
			if r.Header.Get("X-Plex-Token") != "synthetic-renewed-secret" || r.URL.Query().Has("pin") {
				t.Error("Home switch lacked the owner's grant or sent a PIN")
			}
			_, _ = io.WriteString(w, `<user id="801" authenticationToken="`+markProfileCloud+`"/>`)
		case "GET /api/servers/synthetic-machine-private/shared_servers":
			_, _ = io.WriteString(w, `<MediaContainer><SharedServer userID="901" accessToken="`+f.sharedToken+`"/></MediaContainer>`)
		default:
			t.Errorf("unexpected account endpoint %s %s", r.Method, r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	historyAccount := map[string]int64{markOwnerServer: 1, markProfileServer: 801, markSharedServer: 901}
	f.pms = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		count()
		token := r.Header.Get("X-Plex-Token")
		f.mu.Lock()
		defer f.mu.Unlock()
		switch {
		case r.URL.Path == "/identity":
			_, _ = io.WriteString(w, `{"MediaContainer":{"machineIdentifier":"synthetic-machine-private","version":"1.43.6-fixture","claimed":true}}`)
		case r.URL.Path == "/library/sections" && token == markOwnerServer:
			_, _ = io.WriteString(w, `{"MediaContainer":{"size":1,"Directory":[{"key":"9","type":"movie","title":"Synthetic private library"}]}}`)
		case r.URL.Path == "/accounts" && token == markOwnerServer:
			_, _ = io.WriteString(w, `<MediaContainer size="4"><Account id="0" key="/accounts/0"/><Account id="1" key="/accounts/1"/><Account id="801" key="/accounts/801"/><Account id="901" key="/accounts/901"/></MediaContainer>`)
		case strings.HasPrefix(r.URL.Path, "/library/metadata/") && r.Method == http.MethodGet:
			key := strings.TrimPrefix(r.URL.Path, "/library/metadata/")
			if _, ok := historyAccount[token]; !ok || (token == markSharedServer && key == f.hiddenFromShared) {
				w.WriteHeader(404)
				return
			}
			if key == f.watchedKey && f.counts[token+key] == 0 {
				f.counts[token+key] = 1
			}
			n := f.counts[token+key]
			if key == f.oddKey {
				_, _ = fmt.Fprintf(w, `{"MediaContainer":{"size":1,"librarySectionID":9,"Metadata":[{"ratingKey":%q,"type":"movie","title":"Synthetic private film","lastViewedAt":%d}]}}`, key, markClock-100)
				return
			}
			offset := 0
			if n == 0 && key == f.startedKey && !f.unmarked[token+key] {
				offset = 61000
			}
			last := ""
			if n > 0 {
				last = fmt.Sprintf(`,"lastViewedAt":%d`, markClock+1)
			}
			// Like Plex, an item nobody viewed has no view count at all.
			count := ""
			if n > 0 {
				count = fmt.Sprintf(`,"viewCount":%d`, n)
			}
			_, _ = fmt.Fprintf(w, `{"MediaContainer":{"size":1,"librarySectionID":9,"Metadata":[{"ratingKey":%q,"type":"movie","title":"Synthetic private film","viewOffset":%d%s%s}]}}`, key, offset, count, last)
		case r.URL.Path == "/:/scrobble":
			q := r.URL.Query()
			if len(q) != 2 || q.Get("identifier") != "com.plexapp.plugins.library" {
				t.Error("mark carried unexpected parameters")
			}
			f.marks = append(f.marks, token+" "+r.Method)
			f.counts[token+q.Get("key")]++
			if f.markAddsHistory {
				var key int
				_, _ = fmt.Sscan(q.Get("key"), &key)
				f.history[historyAccount[token]] = append(f.history[historyAccount[token]], key)
			}
		case r.URL.Path == "/:/unscrobble":
			q := r.URL.Query()
			if len(q) != 2 || q.Get("identifier") != "com.plexapp.plugins.library" || r.Header.Get("X-Plex-Client-Identifier") == "" {
				t.Error("unmark carried unexpected parameters")
			}
			if _, ok := historyAccount[token]; !ok {
				w.WriteHeader(401)
				return
			}
			f.unmarks = append(f.unmarks, token+" "+r.Method)
			f.counts[token+q.Get("key")] = 0
			f.unmarked[token+q.Get("key")] = true
		case r.URL.Path == "/status/sessions/history/all" && token == markOwnerServer:
			var account int64
			_, _ = fmt.Sscan(r.URL.Query().Get("accountID"), &account)
			rows := []string{}
			for i, key := range f.history[account] {
				rows = append(rows, fmt.Sprintf(`{"historyKey":"/status/sessions/history/%d","ratingKey":"%d","accountID":%d,"type":"movie","librarySectionID":"9","viewedAt":%d}`, 100+i, key, account, markClock+1))
			}
			_, _ = fmt.Fprintf(w, `{"MediaContainer":{"size":%d,"totalSize":%d,"offset":0,"Metadata":[%s]}}`, len(rows), len(rows), strings.Join(rows, ","))
		default:
			t.Errorf("unexpected PMS request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(f.clients.Close)
	t.Cleanup(f.accounts.Close)
	t.Cleanup(f.pms.Close)
	return f
}

func (f *markFixture) run(t *testing.T, overrides map[string]string) (int, markReport, string) {
	t.Helper()
	values := map[string]string{
		"WMM_PLEX_PROBE_URL": f.pms.URL, "WMM_PLEX_PROBE_MACHINE_ID": "synthetic-machine-private",
		"WMM_PLEX_PROBE_CLOUD_ACCOUNT_ID": "701", "WMM_PLEX_PROBE_MARKS": "owner=1001",
	}
	maps.Copy(values, overrides)
	deps := authProbeDeps{clientsOrigin: f.clients.URL, accountOrigin: f.accounts.URL,
		wait: func(ctx context.Context, _ time.Duration) error { return ctx.Err() },
		now:  func() time.Time { return time.Unix(markClock, 0) },
	}
	var stdout, stderr bytes.Buffer
	code := runAuthMode(t.Context(), func(name string) string { return values[name] }, &stdout, &stderr, deps, true)
	var report markReport
	if stdout.Len() > 0 {
		if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
			t.Fatalf("report is not JSON: %v", err)
		}
	}
	// The probe names itself to Plex by 32 random hex digits, in the sign-in
	// link it prints, which hold a given three-digit ID in one run of 140.
	return code, report, probeID.ReplaceAllString(stdout.String()+stderr.String(), "wmm-plex-auth-probe-id")
}

var probeID = regexp.MustCompile(`wmm-plex-auth-probe-[0-9a-f]{32}`)

type markReport struct {
	MarkMethod string       `json:"markMethod"`
	Marks      []markResult `json:"marks"`
	PMS        any          `json:"pms"`
}

func TestMarkProbeMarksEachPersonWithTheirOwnCredential(t *testing.T) {
	f := newMarkFixture(t)
	code, report, output := f.run(t, map[string]string{"WMM_PLEX_PROBE_MARKS": "owner=1001,home:801=1001,shared:901=1002", "WMM_PLEX_PROBE_MARK_TWICE": "1"})
	if code != 0 || report.MarkMethod != http.MethodPut || len(report.Marks) != 3 || report.PMS != nil {
		t.Fatalf("code=%d report=%+v", code, report)
	}
	for i, as := range []string{"owner", "home", "shared"} {
		m := report.Marks[i]
		if m.As != as || m.Credential.Status != "derived" || m.Mark.Status != "accepted" || m.SecondMark == nil || m.SecondMark.Status != "accepted" {
			t.Fatalf("%s: %+v", as, m)
		}
		if m.Before.ViewCount != nil || m.Before.HasPosition || m.Before.SecondsAfterMark != nil {
			t.Errorf("%s before: %+v", as, m.Before)
		}
		if *m.After.ViewCount != 2 || m.After.HasPosition || m.After.SecondsAfterMark == nil || *m.After.SecondsAfterMark != 1 {
			t.Errorf("%s after: %+v", as, m.After)
		}
		if m.History.Status != "read_complete" || m.HistoryEntries == nil || *m.HistoryEntries != 0 {
			t.Errorf("%s history: %+v", as, m.History)
		}
		if (as == "owner") != (m.OwnerStateUnchanged == nil) || (m.OwnerStateUnchanged != nil && !*m.OwnerStateUnchanged) {
			t.Errorf("%s: owner state check %v", as, m.OwnerStateUnchanged)
		}
	}
	want := []string{markOwnerServer + " PUT", markOwnerServer + " PUT", markProfileServer + " PUT", markProfileServer + " PUT", markSharedServer + " PUT", markSharedServer + " PUT"}
	if strings.Join(f.marks, "|") != strings.Join(want, "|") || len(f.unmarks) != 0 {
		t.Fatalf("marks = %v, unmarks = %v", f.marks, f.unmarks)
	}
	for _, private := range []string{"secret", "synthetic-machine-private", "Synthetic private", "701", "801", "901", "1001", "1002", f.pms.URL} {
		if strings.Contains(output, private) {
			t.Errorf("output names %q", private)
		}
	}
}

func TestMarkProbeCountsHistoryAndUsesTheChosenMethod(t *testing.T) {
	f := newMarkFixture(t)
	f.markAddsHistory = true
	code, report, _ := f.run(t, map[string]string{"WMM_PLEX_PROBE_MARK_METHOD": "GET"})
	if code != 0 || report.MarkMethod != http.MethodGet || len(f.marks) != 1 || f.marks[0] != markOwnerServer+" GET" {
		t.Fatalf("code=%d marks=%v", code, f.marks)
	}
	if n := report.Marks[0].HistoryEntries; n == nil || *n != 1 {
		t.Fatalf("history entries = %v", n)
	}
}

func TestMarkProbeValidationPrecedesRequests(t *testing.T) {
	for name, overrides := range map[string]map[string]string{
		"no marks":       {"WMM_PLEX_PROBE_MARKS": ""},
		"too many":       {"WMM_PLEX_PROBE_MARKS": "owner=1,home:2=1,home:3=1,shared:4=1,shared:5=1,shared:6=1"},
		"zero key":       {"WMM_PLEX_PROBE_MARKS": "owner=0"},
		"repeated":       {"WMM_PLEX_PROBE_MARKS": "owner=1,owner=2"},
		"unknown person": {"WMM_PLEX_PROBE_MARKS": "friend:5=1"},
		"path as key":    {"WMM_PLEX_PROBE_MARKS": "owner=1/../identity"},
		"method":         {"WMM_PLEX_PROBE_MARK_METHOD": "POST"},
		"twice":          {"WMM_PLEX_PROBE_MARK_TWICE": "yes"},
		"watched":        {"WMM_PLEX_PROBE_MARK_WATCHED": "true"},
		"undo":           {"WMM_PLEX_PROBE_MARK_UNDO": "yes"},
		"history":        {"WMM_PLEX_PROBE_ACCOUNT_ID": "1"},
		"bad section":    {"WMM_PLEX_PROBE_SECTION_ID": "nine"},
	} {
		t.Run(name, func(t *testing.T) {
			f := newMarkFixture(t)
			code, _, output := f.run(t, overrides)
			if code != 2 || f.calls != 0 || strings.Contains(output, "secret") {
				t.Fatalf("code=%d calls=%d output=%q", code, f.calls, output)
			}
		})
	}
}

func TestMarkFlagNeedsSignIn(t *testing.T) {
	var stdout, stderr bytes.Buffer
	read := false
	code := run(t.Context(), []string{"-live", "-mark"}, func(string) string { read = true; return "" }, &stdout, &stderr)
	if code != 2 || read || stdout.Len() != 0 {
		t.Fatalf("code=%d read=%v", code, read)
	}
}

func TestMarkProbeRefusesAProfileThatIsNotTheOneAsked(t *testing.T) {
	f := newMarkFixture(t)
	f.profileAccountID = 802
	code, report, _ := f.run(t, map[string]string{"WMM_PLEX_PROBE_MARKS": "home:801=1001"})
	if code != 1 || report.Marks[0].Credential.Reason != "identity_mismatch" || len(f.marks) != 0 {
		t.Fatalf("code=%d report=%+v marks=%v", code, report.Marks, f.marks)
	}
}

func TestMarkProbeNeverUsesTheOwnersCredentialForSomeoneElse(t *testing.T) {
	f := newMarkFixture(t)
	f.sharedToken = markOwnerServer
	code, report, _ := f.run(t, map[string]string{"WMM_PLEX_PROBE_MARKS": "shared:901=1001"})
	if code != 1 || report.Marks[0].Credential.Reason != "identity_mismatch" || len(f.marks) != 0 {
		t.Fatalf("code=%d report=%+v marks=%v", code, report.Marks, f.marks)
	}
}

func TestMarkProbeNeverMarksAnItemThePersonCantRead(t *testing.T) {
	f := newMarkFixture(t)
	f.hiddenFromShared = "1002"
	code, report, _ := f.run(t, map[string]string{"WMM_PLEX_PROBE_MARKS": "shared:901=1002"})
	if code != 1 || report.Marks[0].Mark.Status != "not_run" || report.Marks[0].Mark.Reason != "item_unavailable" || len(f.marks) != 0 {
		t.Fatalf("code=%d report=%+v marks=%v", code, report.Marks, f.marks)
	}
}

func TestMarkProbeSkipsWhatThePersonWatchedOrStarted(t *testing.T) {
	f := newMarkFixture(t)
	code, report, _ := f.run(t, map[string]string{"WMM_PLEX_PROBE_MARKS": "owner=1003,home:801=1004,shared:901=1005"})
	if code != 1 || len(f.marks) != 0 || report.Marks[0].Mark.Reason != "in_progress" || report.Marks[1].Mark.Reason != "already_watched" || report.Marks[2].Mark.Reason != "state_unknown" {
		t.Fatalf("code=%d report=%+v marks=%v", code, report.Marks, f.marks)
	}
}

func TestMarkProbeMarksAStartedItemWhenAsked(t *testing.T) {
	f := newMarkFixture(t)
	code, report, _ := f.run(t, map[string]string{"WMM_PLEX_PROBE_MARKS": "owner=1003", "WMM_PLEX_PROBE_MARK_WATCHED": "1"})
	m := report.Marks[0]
	if code != 0 || len(f.marks) != 1 || !m.Before.HasPosition || m.After.HasPosition || *m.After.ViewCount != 1 {
		t.Fatalf("code=%d mark=%+v", code, m)
	}
}

func TestMarkProbeUndoesEachMarkWithTheSamePersonsCredential(t *testing.T) {
	f := newMarkFixture(t)
	code, report, output := f.run(t, map[string]string{"WMM_PLEX_PROBE_MARKS": "owner=1001,home:801=1003,shared:901=1002", "WMM_PLEX_PROBE_MARK_UNDO": "1", "WMM_PLEX_PROBE_MARK_WATCHED": "1"})
	if code != 0 || len(report.Marks) != 3 {
		t.Fatalf("code=%d report=%+v", code, report.Marks)
	}
	for _, m := range report.Marks {
		if m.Undo == nil || m.Undo.Status != "accepted" || m.AfterUndo == nil || m.AfterUndo.ViewCount != nil || m.AfterUndo.HasPosition || m.AfterUndo.SecondsAfterMark != nil {
			t.Errorf("%s: undo %+v after %+v", m.As, m.Undo, m.AfterUndo)
		}
	}
	if p := report.Marks[1].Before.PositionSeconds; p == nil || *p != 61 {
		t.Errorf("position before = %v", p)
	}
	want := []string{markOwnerServer + " PUT", markProfileServer + " PUT", markSharedServer + " PUT"}
	if strings.Join(f.unmarks, "|") != strings.Join(want, "|") || strings.Join(f.marks, "|") != strings.Join(want, "|") {
		t.Fatalf("marks = %v, unmarks = %v", f.marks, f.unmarks)
	}
	if strings.Contains(output, "secret") || strings.Contains(output, "1003") {
		t.Errorf("output names a credential or an item: %q", output)
	}
}

func TestMarkProbeUndoesNothingItDidntMark(t *testing.T) {
	f := newMarkFixture(t)
	code, report, _ := f.run(t, map[string]string{"WMM_PLEX_PROBE_MARKS": "owner=1003,home:801=1004", "WMM_PLEX_PROBE_MARK_UNDO": "1"})
	if code != 1 || len(f.marks) != 0 || len(f.unmarks) != 0 || report.Marks[0].Undo != nil || report.Marks[1].Undo != nil {
		t.Fatalf("code=%d marks=%v unmarks=%v", code, f.marks, f.unmarks)
	}
}

func TestUnmarkRefusesWhatItCantSendSafely(t *testing.T) {
	for name, args := range map[string][3]string{
		"no credential": {"http://127.0.0.1:1", "", "1"},
		"path as key":   {"http://127.0.0.1:1", "synthetic-secret", "1/../identity"},
		"zero key":      {"http://127.0.0.1:1", "synthetic-secret", "0"},
	} {
		t.Run(name, func(t *testing.T) {
			err := unmarkPlayed(t.Context(), args[0], args[1], plex.Options{ClientIdentifier: "synthetic-client"}, args[2])
			if pe, ok := errors.AsType[*plex.Error](err); !ok || pe.Kind != "invalid_input" {
				t.Fatalf("err = %v", err)
			}
		})
	}
}
