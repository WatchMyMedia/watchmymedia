package geoip

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"watchmymedia/server/internal/db/dbtest"
	"watchmymedia/server/internal/geoip/geoiptest"
	"watchmymedia/server/internal/settings"
)

// bench is a service over a fresh database and folder, with stand-ins for
// both sources and a clock of its own. Its checks run when a test says.
type bench struct {
	*Service
	t      *testing.T
	conn   *sql.DB
	store  *settings.Store
	mirror *geoiptest.Mirror
	mm     *geoiptest.MaxMind
	dir    string
	clock  time.Time
	logged bytes.Buffer
	free   uint64
}

func newBench(t *testing.T) *bench {
	t.Helper()
	conn, q := dbtest.Open(t)
	b := &bench{t: t, conn: conn, store: settings.New(q), mirror: geoiptest.NewMirror(t), mm: geoiptest.NewMaxMind(t), dir: filepath.Join(t.TempDir(), "geoip"),
		clock: time.Date(2026, 1, 10, 12, 0, 0, 0, time.UTC), free: 100 << 30}
	b.restart()
	return b
}

// restart is the server stopping and starting again.
func (b *bench) restart() {
	b.t.Helper()
	if b.Service != nil {
		b.Close()
	}
	b.Service = New(Options{Settings: b.store, Dir: b.dir, URL: b.mirror.URL, MaxMindURL: b.mm.URL, Version: "1.2.3",
		Free: func(string) (uint64, error) { return b.free, nil }, Now: func() time.Time { return b.clock },
		Log: slog.New(slog.NewTextHandler(&b.logged, nil))})
	if err := b.Load(b.t.Context()); err != nil {
		b.t.Fatal(err)
	}
	b.t.Cleanup(b.Close)
}

// tick is the job looking whether there is anything to do.
func (b *bench) tick() {
	if b.due() {
		b.check(b.t.Context())
	}
}

func (b *bench) turn(on bool) {
	b.t.Helper()
	if err := b.SetEnabled(b.t.Context(), on); err != nil {
		b.t.Fatal(err)
	}
}

// publish puts a month's databases on the mirror.
func (b *bench) publish(month time.Month, change func(*geoiptest.List)) geoiptest.List {
	at := time.Date(2026, month, 1, 2, 0, 0, 0, time.UTC)
	return b.mirror.Publish(at.Format("2006-01"), geoiptest.DBIPTown(at), geoiptest.DBIPProvider(at), change)
}

// ready has the lookup on with January's databases from DB-IP.
func (b *bench) ready() {
	b.t.Helper()
	b.publish(time.January, nil)
	b.turn(true)
	b.tick()
	b.want(Ready, "")
}

// want holds the state and the error's words.
func (b *bench) want(state State, words string) {
	b.t.Helper()
	st := b.Status()
	if st.State != state || st.Error != words {
		b.t.Fatalf("it is %s with %q; want %s with %q\n%s", st.State, st.Error, state, words, b.logged.String())
	}
}

// files is how many files the folder has, by their beginnings.
func (b *bench) files() map[string]int {
	b.t.Helper()
	entries, err := os.ReadDir(b.dir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		b.t.Fatal(err)
	}
	n := map[string]int{}
	for _, e := range entries {
		source, rest, _ := strings.Cut(e.Name(), "-")
		kind, _, _ := strings.Cut(rest, "-")
		n[source+" "+kind]++
	}
	return n
}

func (b *bench) wantFiles(want ...string) {
	b.t.Helper()
	got := b.files()
	ok := len(got) == len(want)
	for _, w := range want {
		ok = ok && got[w] == 1
	}
	if !ok {
		b.t.Fatalf("the folder has %v; want one each of %v", got, want)
	}
}

var (
	town     = netip.MustParseAddr(geoiptest.InTown)
	wantTown = Place{Town: geoiptest.Town, Region: geoiptest.Region, Country: geoiptest.Country, CountryCode: geoiptest.CountryCode, Provider: geoiptest.ProviderName}
)

// wantPlace holds what the lookup says of an address and whose it says it is.
func (b *bench) wantPlace(source string, want Place) {
	b.t.Helper()
	found := b.Find(town)
	if found.State != Ready || found.Source != source || found.Place == nil || *found.Place != want {
		b.t.Fatalf("found %+v (%+v), want %+v from %s", found, found.Place, want, source)
	}
}

func TestOffUntilTurnedOn(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	b.publish(time.January, nil)
	b.tick()
	b.want(Off, "")
	if found := b.Find(town); found != (Found{State: Off}) {
		t.Errorf("found %+v while off", found)
	}
	if err := b.FetchNow(); !errors.Is(err, ErrOff) {
		t.Errorf("a fetch while off: %v", err)
	}
	if n := len(b.mirror.Seen()) + len(b.mm.Seen()); n != 0 {
		t.Errorf("%d requests while off", n)
	}
	b.wantFiles()

	b.turn(true)
	b.want(Fetching, "")
	if found := b.Find(town); found != (Found{State: Fetching}) || b.Near(town) != "" {
		t.Errorf("found %+v with nothing fetched yet", found)
	}
	b.tick()
	b.want(Ready, "")
	b.wantPlace(SourceDBIP, wantTown)
	b.wantFiles("dbip city", "dbip asn")
	st := b.Status()
	if !st.Enabled || !st.Available || st.Source != SourceDBIP || !st.CheckedAt.Equal(b.clock) || !st.DatabaseDate.Equal(time.Date(2026, 1, 1, 2, 0, 0, 0, time.UTC)) {
		t.Errorf("status %+v", st)
	}
	var size int64
	for _, f := range b.Files {
		info, err := os.Stat(filepath.Join(b.dir, f.Name))
		if err != nil {
			t.Fatal(err)
		}
		size += info.Size()
	}
	if st.SizeBytes != size || size == 0 {
		t.Errorf("it says %d bytes on disk; there are %d", st.SizeBytes, size)
	}
}

func TestTurningOffDeletesTheDatabases(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	b.ready()
	if b.Near(town) != geoiptest.Town {
		t.Fatalf("near %q", b.Near(town))
	}
	b.turn(false)
	b.want(Off, "")
	if _, err := os.Stat(b.dir); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the folder is still there: %v", b.files())
	}
	if st := b.Status(); st.SizeBytes != 0 || !st.CheckedAt.IsZero() || !st.DatabaseDate.IsZero() {
		t.Errorf("status %+v", st)
	}
	if b.Near(town) != "" || b.Find(town).Place != nil {
		t.Error("an address is still found")
	}
	b.restart()
	b.want(Off, "")
}

func TestTheDatabasesLastThroughARestart(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	b.ready()
	b.mirror.Forget()
	b.clock = b.clock.Add(23 * time.Hour)
	b.restart()
	b.tick()
	b.wantPlace(SourceDBIP, wantTown)
	if seen := b.mirror.Seen(); len(seen) != 0 {
		t.Errorf("asked %v within the day", seen)
	}

	// What a stopped server left half done goes, and so does a file whose
	// record is lost.
	for _, name := range []string{"123.tmp", "dbip-city-of-another-time.mmdb"} {
		if err := os.WriteFile(filepath.Join(b.dir, name), []byte("half"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	b.restart()
	b.wantFiles("dbip city", "dbip asn")

	// A file that is gone, or no longer what it was, is fetched again.
	for _, f := range b.Files {
		path := filepath.Join(b.dir, f.Name)
		b.Close()
		if err := os.WriteFile(path, []byte("not a database any more"), 0o600); err != nil {
			t.Fatal(err)
		}
		b.restart()
		b.tick()
		b.want(Ready, "")
		b.wantPlace(SourceDBIP, wantTown)
	}
	b.Close()
	if err := os.RemoveAll(b.dir); err != nil {
		t.Fatal(err)
	}
	b.restart()
	b.want(Fetching, "")
	b.tick()
	b.wantPlace(SourceDBIP, wantTown)
}

func TestAsksOnceADayAndFetchesOnlyWhatIsNew(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	b.ready()
	if got, want := fmt.Sprint(b.mirror.Seen()), "[GET /geo/index.json GET /geo/dbip-asn-lite-2026-01.mmdb.gz GET /geo/dbip-city-lite-2026-01.mmdb.gz]"; got != want {
		t.Errorf("first asked %s, want %s", got, want)
	}
	b.mirror.Forget()
	for range 23 {
		b.clock = b.clock.Add(time.Hour)
		b.tick()
	}
	if seen := b.mirror.Seen(); len(seen) != 0 {
		t.Errorf("asked %v within the day", seen)
	}
	b.clock = b.clock.Add(time.Hour)
	b.tick()
	if got := fmt.Sprint(b.mirror.Seen()); got != "[GET /geo/index.json]" {
		t.Errorf("a day on it asked %s", got)
	}
	if st := b.Status(); !st.CheckedAt.Equal(b.clock) {
		t.Errorf("checked at %v, want %v", st.CheckedAt, b.clock)
	}

	// A new month, asked for now rather than tomorrow. The provider's file
	// is the same one under a new name, as in a month with no change.
	b.mirror.Forget()
	b.mirror.Publish("2026-02", geoiptest.DBIPTown(b.clock), geoiptest.DBIPProvider(time.Date(2026, 1, 1, 2, 0, 0, 0, time.UTC)), nil)
	if err := b.FetchNow(); err != nil {
		t.Fatal(err)
	}
	b.tick()
	if got := fmt.Sprint(b.mirror.Seen()); got != "[GET /geo/index.json GET /geo/dbip-city-lite-2026-02.mmdb.gz]" {
		t.Errorf("in a new month it asked %s", got)
	}
	if st := b.Status(); !st.DatabaseDate.Equal(b.clock.Truncate(time.Second)) {
		t.Errorf("the database is still %v's", st.DatabaseDate)
	}
	b.wantFiles("dbip city", "dbip asn")

	// A clock set back doesn't put the next check off for years.
	b.clock = b.clock.AddDate(-1, 0, 0)
	if !b.due() {
		t.Error("nothing is due after the clock was set back")
	}
}

// Whatever a newer database's fetch comes to, the one in place stays, and
// Settings says why in words.
func TestAFailedFetchLeavesTheLastGoodDatabase(t *testing.T) {
	t.Parallel()
	const host = "HOST"
	february := "dbip-city-lite-2026-02.mmdb.gz"
	list := func(change func(*geoiptest.List)) func(*bench) {
		return func(b *bench) { b.publish(time.February, change) }
	}
	town := func(change func(*geoiptest.File)) func(*bench) {
		return list(func(l *geoiptest.List) { change(&l.Files[0]) })
	}
	answer := func(name string, h func([]byte) http.HandlerFunc) func(*bench) {
		return func(b *bench) {
			b.publish(time.February, nil)
			b.mirror.Answer("/geo/"+name, h(b.mirror.File(name)))
		}
	}
	const unreadable = "the list of databases at HOST could not be read"
	for name, c := range map[string]struct {
		wrong func(*bench)
		words string
	}{
		"no list":                   {answer("index.json", func([]byte) http.HandlerFunc { return http.NotFound }), "HOST answered 404 Not Found"},
		"a list that is a web page": {answer("index.json", func([]byte) http.HandlerFunc { return geoiptest.Bytes([]byte("<html>")) }), unreadable},
		"a list with no version":    {list(func(l *geoiptest.List) { l.Version = 0 }), unreadable},
		"a list of a newer kind": {list(func(l *geoiptest.List) { l.Version = 2 }),
			"the list of databases at HOST is a newer kind than this server can read: update the server"},
		"a newer list with other fields": {answer("index.json", func([]byte) http.HandlerFunc { return geoiptest.Bytes([]byte(`{"version":3,"files":{"city":"x"}}`)) }),
			"the list of databases at HOST is a newer kind than this server can read: update the server"},
		"a list without the towns":   {list(func(l *geoiptest.List) { l.Files = l.Files[1:] }), unreadable},
		"a name with a slash":        {town(func(f *geoiptest.File) { f.Name = "old/" + f.Name }), unreadable},
		"a name with a backslash":    {town(func(f *geoiptest.File) { f.Name = `old\` + f.Name }), unreadable},
		"a name that leads out":      {town(func(f *geoiptest.File) { f.Name = ".." }), unreadable},
		"a name with dots in it":     {town(func(f *geoiptest.File) { f.Name = "a..b" }), unreadable},
		"a name with a query":        {town(func(f *geoiptest.File) { f.Name += "?x=1" }), unreadable},
		"no name":                    {town(func(f *geoiptest.File) { f.Name = "" }), unreadable},
		"no checksum":                {town(func(f *geoiptest.File) { f.SHA256 = "" }), unreadable},
		"a size below zero":          {town(func(f *geoiptest.File) { f.Size = -1 }), unreadable},
		"a size past any database's": {town(func(f *geoiptest.File) { f.UnpackedSize = 1 << 40 }), unreadable},
		"a file that isn't there":    {answer(february, func([]byte) http.HandlerFunc { return http.NotFound }), "HOST answered 404 Not Found"},
		"a server that is down":      {answer(february, func([]byte) http.HandlerFunc { return geoiptest.Status(503) }), "HOST answered 503 Service Unavailable"},
		"a wrong checksum": {town(func(f *geoiptest.File) { f.SHA256 = geoiptest.Sum([]byte("another")) }),
			"the download from HOST is not the file it should be: its checksum is wrong"},
		"a wrong checksum inside": {town(func(f *geoiptest.File) { f.UnpackedSHA256 = geoiptest.Sum([]byte("another")) }),
			"the download from HOST is not the file it should be: its checksum is wrong"},
		"another file in its place": {answer(february, func([]byte) http.HandlerFunc { return geoiptest.Bytes([]byte("<html>")) }),
			"the download from HOST is not the file it should be: its checksum is wrong"},
		"a download cut short": {answer(february, geoiptest.CutShort), "the download from HOST was cut short"},
		"a file larger than listed": {town(func(f *geoiptest.File) { f.Size-- }),
			"the download from HOST is larger than it should be"},
		"a database larger than listed": {town(func(f *geoiptest.File) { f.UnpackedSize-- }),
			"the download from HOST is larger than it should be"},
		"a file that isn't packed": {func(b *bench) {
			plain := []byte("plain words")
			b.publish(time.February, func(l *geoiptest.List) { l.Files[0].Size, l.Files[0].SHA256 = len(plain), geoiptest.Sum(plain) })
			b.mirror.Answer("/geo/"+february, geoiptest.Bytes(plain))
		}, "the download from HOST is not a database this server can read"},
		"a file of something else": {func(b *bench) {
			b.mirror.Publish("2026-02", geoiptest.DBIPProvider(b.clock), geoiptest.DBIPProvider(b.clock), nil)
		}, "the download from HOST is not a database this server can read"},
		"a disk too full": {func(b *bench) { b.publish(time.February, nil); b.free = 100 << 20 },
			"not enough free space where the server keeps its data: 501 MB needed, 104 MB free"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			b := newBench(t)
			b.ready()
			c.wrong(b)
			b.clock = b.clock.Add(25 * time.Hour)
			b.tick()
			words := strings.ReplaceAll(c.words, host, strings.TrimSuffix(strings.TrimPrefix(b.mirror.URL, "http://"), "/geo"))
			b.want(Ready, words)
			b.wantPlace(SourceDBIP, wantTown)
			if st := b.Status(); st.DatabaseDate.Month() != time.January || !st.CheckedAt.Equal(b.clock) {
				t.Errorf("the database is %v's, checked %v", st.DatabaseDate, st.CheckedAt)
			}
			b.wantFiles("dbip city", "dbip asn")
			b.restart()
			b.want(Ready, words)
			b.wantPlace(SourceDBIP, wantTown)

			// With nothing in place yet, the same is a failure to say so,
			// and to try again when asked.
			b.turn(false)
			b.turn(true)
			b.want(Fetching, "")
			b.tick()
			b.want(Failed, words)
			if found := b.Find(netip.MustParseAddr(geoiptest.InTown)); found != (Found{State: Failed}) {
				t.Errorf("found %+v", found)
			}
			if b.due() {
				t.Error("it asks again at once")
			}
			if err := b.FetchNow(); err != nil || !b.due() {
				t.Errorf("asked to fetch again: %v, due %v", err, b.due())
			}
			b.want(Fetching, words)
		})
	}
}

func TestAnUnreachableMirrorAndASilentOne(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	b.ready()
	b.publish(time.February, nil)
	b.silence = 50 * time.Millisecond
	held := make(chan struct{})
	t.Cleanup(func() { close(held) })
	b.mirror.Answer("/geo/dbip-city-lite-2026-02.mmdb.gz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Length", "1000")
		_, _ = w.Write([]byte("a little"))
		_ = http.NewResponseController(w).Flush()
		<-held
	})
	b.clock = b.clock.Add(25 * time.Hour)
	b.tick()
	where := strings.TrimSuffix(strings.TrimPrefix(b.mirror.URL, "http://"), "/geo")
	b.want(Ready, "the download from "+where+" was cut short")

	// Silent from the start, with not even a first answer. One comes in the
	// end, so that a server that waits for it fails here and doesn't hang.
	b.mirror.Answer("/geo/dbip-city-lite-2026-02.mmdb.gz", func(w http.ResponseWriter, _ *http.Request) {
		select {
		case <-held:
		case <-time.After(10 * time.Second):
		}
		w.WriteHeader(http.StatusServiceUnavailable)
	})
	b.clock = b.clock.Add(25 * time.Hour)
	b.tick()
	b.want(Ready, "could not reach "+where)

	b.opts.URL = "http://127.0.0.1:1/geo"
	b.clock = b.clock.Add(25 * time.Hour)
	b.tick()
	b.want(Ready, "could not reach 127.0.0.1:1")
	b.wantPlace(SourceDBIP, wantTown)
}

// A download that keeps sending, but would never be done, is given up on.
func TestADownloadThatNeverEndsIsGivenUpOn(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	b.ready()
	b.publish(time.February, nil)
	b.silence, b.least = time.Hour, 300*time.Millisecond
	b.mirror.Answer("/geo/dbip-city-lite-2026-02.mmdb.gz", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "1000")
		for range 1000 { // 10 seconds of it, for a server that would wait
			_, _ = w.Write([]byte{0x1f})
			_ = http.NewResponseController(w).Flush()
			select {
			case <-r.Context().Done():
				return
			case <-time.After(10 * time.Millisecond):
			}
		}
	})
	b.clock = b.clock.Add(25 * time.Hour)
	b.tick()
	b.want(Ready, "the download from "+strings.TrimSuffix(strings.TrimPrefix(b.mirror.URL, "http://"), "/geo")+" took too long")
	b.wantPlace(SourceDBIP, wantTown)
	b.wantFiles("dbip city", "dbip asn")

	// What it may take goes by its size: an hour and more for the towns, and
	// under a day for the largest there may be.
	s := New(Options{})
	if small, towns, largest := s.within(1), s.within(60_000_000), s.within(databaseMost); small != 15*time.Minute || towns < time.Hour || towns > 2*time.Hour || largest > 24*time.Hour {
		t.Errorf("a download may take %v, %v and %v", small, towns, largest)
	}
}

// The database is on the disk before it has the name it is known by.
func TestADatabaseIsWrittenOutBeforeItIsNamed(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	b.ready()
	b.publish(time.February, nil)
	var flushed []string
	b.flush = func(f *os.File) error {
		flushed = append(flushed, filepath.Ext(f.Name()))
		b.wantFiles("dbip city", "dbip asn", filepath.Base(f.Name())+" ") // under its first name only
		return &os.PathError{Op: "sync", Path: f.Name(), Err: errors.New("input/output error")}
	}
	b.clock = b.clock.Add(25 * time.Hour)
	b.tick()
	if len(flushed) != 1 || flushed[0] != ".tmp" {
		t.Errorf("written out: %q", flushed)
	}
	b.want(Ready, "the database could not be saved: input/output error")
	b.wantPlace(SourceDBIP, wantTown)
	b.wantFiles("dbip city", "dbip asn")
}

// refuse has the database turn down what the lookup writes of its files.
func (b *bench) refuse() (undo func()) {
	b.t.Helper()
	exec := func(q string) {
		if _, err := b.conn.ExecContext(b.t.Context(), q); err != nil {
			b.t.Fatal(err)
		}
	}
	exec(`CREATE TRIGGER refuse_set BEFORE INSERT ON settings WHEN NEW.key = '` + settings.KeyPlacesDatabases + `' BEGIN SELECT RAISE(ABORT, 'the disk is full'); END`)
	exec(`CREATE TRIGGER refuse_delete BEFORE DELETE ON settings WHEN OLD.key = '` + settings.KeyPlacesDatabases + `' BEGIN SELECT RAISE(ABORT, 'the disk is full'); END`)
	return func() { exec(`DROP TRIGGER refuse_set`); exec(`DROP TRIGGER refuse_delete`) }
}

// A restart opens the files the settings name. Those stay until the settings
// name others, and what the settings may not name goes all the same.
func TestTheDatabasesTheSettingsNameStay(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	b.ready()
	b.publish(time.February, nil)
	undo := b.refuse()
	b.clock = b.clock.Add(25 * time.Hour)
	b.tick()
	if st := b.Status(); st.State != Ready || !strings.HasPrefix(st.Error, "the database could not be saved: ") {
		t.Errorf("status %+v", st)
	}
	b.wantPlace(SourceDBIP, wantTown)
	b.Close()
	undo()
	b.restart()
	b.wantPlace(SourceDBIP, wantTown)
	b.wantFiles("dbip city", "dbip asn")
	if at := b.Status().DatabaseDate; at.Month() != time.January {
		t.Errorf("it opened %v's", at)
	}
	b.tick()
	b.want(Ready, "")
	b.wantPlace(SourceDBIP, wantTown)
	b.wantFiles("dbip city", "dbip asn")
	if at := b.Status().DatabaseDate; at.Month() != time.February {
		t.Errorf("it fetched %v's", at)
	}

	// The server stopping between the download and what it stores of it:
	// what came in whole is kept.
	march := b.publish(time.March, nil)
	ctx, stop := context.WithCancel(t.Context())
	b.flush = func(*os.File) error { stop(); return nil }
	b.clock = b.clock.Add(25 * time.Hour)
	b.check(ctx)
	if ctx.Err() == nil {
		t.Fatal("nothing was fetched")
	}
	b.restart()
	b.wantPlace(SourceDBIP, wantTown)
	b.wantFiles("dbip city", "dbip asn")
	if got := b.find(SourceDBIP, kindProvider).Packed; got != march.Files[1].SHA256 {
		t.Error("the database that came in as the server stopped is lost")
	}

	// Taking MaxMind's key away, and turning the lookup off, delete theirs
	// whether or not it can be stored that they are gone.
	b.mm.Publish(b.clock, geoiptest.GeoLiteTown(b.clock), geoiptest.GeoLiteProvider(b.clock))
	if err := b.SetMaxMind(t.Context(), geoiptest.AccountID, geoiptest.LicenseKey); err != nil {
		t.Fatal(err)
	}
	b.tick()
	b.wantFiles("maxmind city", "maxmind asn")
	undo = b.refuse()
	if err := b.SetMaxMind(t.Context(), "", ""); err == nil {
		t.Error("what couldn't be stored went unsaid")
	}
	b.wantFiles()
	undo()
	b.tick()
	b.wantFiles("dbip city", "dbip asn")
	undo = b.refuse()
	if err := b.SetEnabled(t.Context(), false); err == nil {
		t.Error("what couldn't be stored went unsaid")
	}
	b.wantFiles()
	undo()
	b.restart()
	b.want(Off, "")
}

// Closing waits for whatever is putting the files in order, which would
// otherwise go on to use the ones that were closed.
func TestClosingWaitsForWorkUnderWay(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	b.ready()
	b.work.Lock()
	closed := make(chan struct{})
	go func() { defer close(closed); b.Close() }()
	select {
	case <-closed:
		t.Error("it closed the databases under a check")
	case <-time.After(50 * time.Millisecond):
	}
	b.wantPlace(SourceDBIP, wantTown)
	b.work.Unlock()
	<-closed
	if found := b.Find(town); found.State == Ready {
		t.Errorf("closed, it still finds %+v", found)
	}

	// Whichever comes first, what is said to be ready can be read.
	readable := func() {
		t.Helper()
		if found := b.Find(town); found.State == Ready && found.Place == nil {
			t.Fatal("it answers from a file that is closed")
		}
	}
	for range 50 {
		done := make(chan struct{})
		go func() { defer close(done); b.check(t.Context()) }()
		b.Close()
		readable()
		<-done
		readable()
	}
}

func TestADownloadStaysOnTheAddressConfigured(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	other := geoiptest.NewMirror(t)
	b.publish(time.January, nil)
	b.mirror.Answer("/geo/index.json", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+"/index.json", http.StatusFound)
	})
	b.turn(true)
	b.tick()
	if st := b.Status(); st.State != Failed || !strings.HasPrefix(st.Error, "could not reach ") {
		t.Errorf("status %+v", st)
	}
	if seen := other.Seen(); len(seen) != 0 {
		t.Errorf("it followed the mirror elsewhere: %v", seen)
	}
}

// A lookup sends nothing, and what a fetch sends names no one.
func TestNoAddressLeavesTheServer(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	b.ready()
	asked := len(b.mirror.Seen())
	addrs := []string{geoiptest.InTown, geoiptest.InRegion, geoiptest.InCountry, geoiptest.InTown6, geoiptest.Unknown}
	for _, a := range addrs {
		b.Find(netip.MustParseAddr(a))
		b.Near(netip.MustParseAddr(a))
	}
	if n := len(b.mirror.Seen()); n != asked {
		t.Errorf("looking up made %d requests", n-asked)
	}
	b.mm.Publish(b.clock, geoiptest.GeoLiteTown(b.clock), geoiptest.GeoLiteProvider(b.clock))
	if err := b.SetMaxMind(t.Context(), geoiptest.AccountID, geoiptest.LicenseKey); err != nil {
		t.Fatal(err)
	}
	b.tick()
	b.wantPlace(SourceMaxMind, b.maxMindPlace())
	hosts := map[string]bool{strings.TrimSuffix(strings.TrimPrefix(b.mirror.URL, "http://"), "/geo"): true,
		strings.TrimPrefix(b.mm.URL, "http://"): true, strings.TrimPrefix(b.mm.Store, "http://"): true}
	for _, r := range append(b.mirror.Seen(), b.mm.Seen()...) {
		if !hosts[r.Host] {
			t.Errorf("a request to %s", r.Host)
		}
		if ua := r.Header.Get("User-Agent"); ua != "WatchMyMedia/1.2.3" {
			t.Errorf("%s says it is %q", r, ua)
		}
		for _, a := range addrs {
			if strings.Contains(fmt.Sprint(r.Path, r.Query, r.Header), a) {
				t.Errorf("%s carries a viewer's address", r)
			}
		}
	}
	for _, a := range addrs {
		if strings.Contains(b.logged.String(), a) {
			t.Errorf("the log has a viewer's address:\n%s", b.logged.String())
		}
	}
}

func (b *bench) maxMindPlace() Place {
	p := wantTown
	p.WithinKm, p.TimeZone = geoiptest.WithinKm, geoiptest.TimeZone
	return p
}

// maxMind has the lookup on with MaxMind's databases.
func (b *bench) maxMind() {
	b.t.Helper()
	b.ready()
	b.mm.Publish(b.clock, geoiptest.GeoLiteTown(b.clock), geoiptest.GeoLiteProvider(b.clock))
	if err := b.SetMaxMind(b.t.Context(), " "+geoiptest.AccountID, geoiptest.LicenseKey+"\n"); err != nil {
		b.t.Fatal(err)
	}
	b.wantPlace(SourceDBIP, wantTown) // until MaxMind's are in
	b.tick()
	b.want(Ready, "")
	b.wantPlace(SourceMaxMind, b.maxMindPlace())
}

func TestMaxMindTakesOverAndGivesBack(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	b.maxMind()
	b.wantFiles("maxmind city", "maxmind asn")
	st := b.Status()
	if st.Source != SourceMaxMind || st.AccountID != geoiptest.AccountID || !st.KeySet {
		t.Errorf("status %+v", st)
	}
	b.restart()
	b.wantPlace(SourceMaxMind, b.maxMindPlace())

	if err := b.SetMaxMind(t.Context(), "", ""); err != nil {
		t.Fatal(err)
	}
	b.wantFiles()
	b.want(Fetching, "")
	for _, key := range []string{settings.KeyPlacesMaxMindAccount, settings.KeyPlacesMaxMindKey} {
		if b.store.IsSet(t.Context(), key) {
			t.Errorf("%s is still set", key)
		}
	}
	if st := b.Status(); st.Source != SourceDBIP || st.AccountID != "" || st.KeySet {
		t.Errorf("status %+v", st)
	}
	b.tick()
	b.wantPlace(SourceDBIP, wantTown)
	b.wantFiles("dbip city", "dbip asn")
}

// DB-IP's answer until a whole set of MaxMind's is in. However long that
// takes, they are asked for anew each day as they are without a key.
func TestDBIPIsKeptNewUntilMaxMindTakesOver(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	b.ready()
	b.mm.Publish(b.clock, geoiptest.GeoLiteTown(b.clock), geoiptest.GeoLiteProvider(b.clock))
	if err := b.SetMaxMind(t.Context(), geoiptest.AccountID, geoiptest.LicenseKey); err != nil {
		t.Fatal(err)
	}
	const city, failing = "/stored/GeoLite2-City/download/tar.gz", "MaxMind answered 500 Internal Server Error"
	b.mm.Answer(city, geoiptest.Status(500))
	b.tick()
	b.want(Ready, failing)
	b.wantPlace(SourceDBIP, wantTown)
	b.wantFiles("dbip city", "dbip asn", "maxmind asn")

	b.publish(time.February, nil)
	b.clock = b.clock.Add(25 * time.Hour)
	b.tick()
	b.want(Ready, failing) // what is wrong is still that
	b.wantPlace(SourceDBIP, wantTown)
	b.wantFiles("dbip city", "dbip asn", "maxmind asn")
	if at := b.Status().DatabaseDate; at.Month() != time.February {
		t.Errorf("DB-IP's is still %v's", at)
	}

	// With both failing, what Settings says is about the one it asks.
	b.mirror.Answer("/geo/index.json", geoiptest.Status(503))
	b.clock = b.clock.Add(25 * time.Hour)
	b.tick()
	b.want(Ready, failing)
	b.wantPlace(SourceDBIP, wantTown)
	if !strings.Contains(b.logged.String(), "answered 503 Service Unavailable") {
		t.Error("the log says nothing of DB-IP's failing too")
	}

	b.mm.Answer(city, nil)
	b.mirror.Forget()
	for range 2 {
		b.clock = b.clock.Add(25 * time.Hour)
		b.tick()
		b.want(Ready, "")
		b.wantPlace(SourceMaxMind, b.maxMindPlace())
		b.wantFiles("maxmind city", "maxmind asn")
	}
	if seen := b.mirror.Seen(); len(seen) != 0 {
		t.Errorf("with MaxMind's in place it asked %v", seen)
	}
}

func TestMaxMindIsAskedBeforeItSends(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	b.maxMind()
	downloads := func() (n int) {
		for _, r := range b.mm.Seen() {
			if r.Method == http.MethodGet && strings.HasSuffix(r.Path, "/tar.gz") {
				n++
			}
		}
		return n
	}
	if n := downloads(); n != 2 {
		t.Errorf("%d downloads for two databases", n)
	}
	b.mm.Forget()
	b.clock = b.clock.Add(25 * time.Hour)
	b.tick()
	b.want(Ready, "")
	for _, r := range b.mm.Seen() {
		if r.Method != http.MethodHead {
			t.Errorf("with nothing newer it asked %s", r)
		}
	}
	b.mm.Publish(b.clock, geoiptest.GeoLiteTown(b.clock), geoiptest.GeoLiteProvider(b.clock))
	b.clock = b.clock.Add(25 * time.Hour)
	b.tick()
	b.want(Ready, "")
	if n := downloads(); n != 2 {
		t.Errorf("%d downloads for two newer databases", n)
	}
	b.wantFiles("maxmind city", "maxmind asn")
	if got := b.Status().DatabaseDate; !got.Equal(b.clock.Add(-25 * time.Hour)) {
		t.Errorf("the database is %v's", got)
	}
}

// MaxMind sends whoever signs in to another host for the file. The sign-in
// stays behind.
func TestTheSignInGoesToMaxMindOnly(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	b.maxMind()
	store := strings.TrimPrefix(b.mm.Store, "http://")
	stored := 0
	for _, r := range b.mm.Seen() {
		switch signedIn := r.Header.Get("Authorization") != ""; {
		case r.Host == store && signedIn:
			t.Errorf("%s took the sign-in to where the files are", r)
		case r.Host == store:
			stored++
		case !signedIn:
			t.Errorf("%s went to MaxMind without the sign-in", r)
		}
	}
	if stored == 0 {
		t.Error("nothing was fetched from where the files are")
	}
	for _, r := range b.mirror.Seen() {
		if r.Header.Get("Authorization") != "" {
			t.Errorf("%s has MaxMind's sign-in", r)
		}
	}
}

// From a page that was encrypted to one that isn't, anyone on the way could
// put another file in its place.
func TestMaxMindIsNotFollowedOutOfHTTPS(t *testing.T) {
	t.Parallel()
	reached := false
	plain := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached = true }))
	t.Cleanup(plain.Close)
	secure := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, plain.URL, http.StatusFound)
	}))
	t.Cleanup(secure.Close)
	client := *maxMindClient
	client.Transport = secure.Client().Transport
	res, err := client.Get(secure.URL)
	if err == nil || !strings.Contains(err.Error(), "redirected from https to http") {
		t.Errorf("answered %v, %v", res, err)
	}
	if reached {
		t.Error("it followed")
	}
}

// Some answer a HEAD with the date in the redirect itself, and refuse it
// where the file is.
func TestADateInTheRedirectIsEnough(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	b.mm.Publish(b.clock, geoiptest.GeoLiteTown(b.clock), geoiptest.GeoLiteProvider(b.clock))
	b.mm.Answer("/GeoLite2-City/download", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Last-Modified", b.clock.Format(http.TimeFormat))
		http.Redirect(w, r, b.mm.Store+"/refused", http.StatusFound)
	})
	at, err := b.maxMindModified(t.Context(), account{geoiptest.AccountID, geoiptest.LicenseKey}, kindTown)
	if err != nil || !at.Equal(b.clock) {
		t.Errorf("changed at %v, %v", at, err)
	}
	if seen := b.mm.Seen(); len(seen) != 1 {
		t.Errorf("it asked %v", seen)
	}
}

func TestAMaxMindSignInIsCheckedBeforeItIsKept(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	b.ready()
	b.mm.Publish(b.clock, geoiptest.GeoLiteTown(b.clock), geoiptest.GeoLiteProvider(b.clock))
	for _, c := range []struct {
		id, key string
		want    error
	}{
		{geoiptest.AccountID, "a-key-that-was-revoked", ErrRefused},
		{"999", geoiptest.LicenseKey, ErrRefused},
		{geoiptest.AccountID, "", ErrSignIn},
		{"", geoiptest.LicenseKey, ErrSignIn},
		{"someone@example.com", geoiptest.LicenseKey, ErrSignIn},
	} {
		if err := b.SetMaxMind(t.Context(), c.id, c.key); !errors.Is(err, c.want) {
			t.Errorf("%q: %v, want %v", c.id, err, c.want)
		}
	}
	for _, status := range []int{429, 500} {
		b.mm.Answer("/GeoLite2-City/download", geoiptest.Status(status))
		err := b.SetMaxMind(t.Context(), geoiptest.AccountID, geoiptest.LicenseKey)
		if _, ok := errors.AsType[*Failure](err); !ok || !strings.Contains(err.Error(), fmt.Sprint(status)) || errors.Is(err, ErrWait) != (status == 429) {
			t.Errorf("with %d: %v", status, err)
		}
	}
	if st := b.Status(); st.KeySet || st.AccountID != "" || st.Source != SourceDBIP || b.store.IsSet(t.Context(), settings.KeyPlacesMaxMindKey) {
		t.Errorf("one of them was kept: %+v", st)
	}
	if b.due() {
		t.Error("a sign-in that wasn't kept has the databases fetched again")
	}
	b.wantPlace(SourceDBIP, wantTown)
}

func TestAFailedFetchFromMaxMindIsSaidInWords(t *testing.T) {
	t.Parallel()
	const city, stored = "/GeoLite2-City/download", "/stored/GeoLite2-City/download/tar.gz"
	for name, c := range map[string]struct {
		path  string
		h     http.HandlerFunc
		words string
	}{
		"a refused sign-in":         {city, geoiptest.Status(401), "MaxMind refused the Account ID and license key"},
		"a forbidden one":           {city, geoiptest.Status(403), "MaxMind refused the Account ID and license key"},
		"too many":                  {city, geoiptest.Status(429), "MaxMind allows no more downloads for now (429 Too Many Requests)"},
		"no such page":              {city, geoiptest.Status(404), "MaxMind answered 404 Not Found"},
		"a page of theirs":          {city, geoiptest.Bytes([]byte("<html>")), "MaxMind did not say how new its database is"},
		"no file":                   {stored, geoiptest.Status(403), "MaxMind answered 403 Forbidden"},
		"a checksum that isn't one": {stored + ".sha256", geoiptest.Bytes([]byte("<html>")), "MaxMind's checksum for its database could not be read"},
		"a wrong checksum": {stored + ".sha256", geoiptest.Bytes([]byte(geoiptest.Sum([]byte("another")) + "  GeoLite2-City.tar.gz")),
			"the download from MaxMind is not the file it should be: its checksum is wrong"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			b := newBench(t)
			b.maxMind()
			b.clock = b.clock.Add(25 * time.Hour)
			b.mm.Publish(b.clock, geoiptest.GeoLiteTown(b.clock), geoiptest.GeoLiteProvider(b.clock))
			b.mm.Answer(c.path, c.h)
			b.tick()
			b.want(Ready, c.words)
			b.wantPlace(SourceMaxMind, b.maxMindPlace())
			b.wantFiles("maxmind city", "maxmind asn")
		})
	}

	// What is in the tar is held to being one database, and a small one.
	for name, c := range map[string]struct {
		packed []byte
		free   uint64
		words  string
	}{
		"no database in it": {geoiptest.Tarball("GeoLite2-City_20260102/", map[string][]byte{"README.txt": []byte("Made up")}), 0,
			"the download from MaxMind is not a database this server can read"},
		"a tar cut in half": {geoiptest.Pack(geoiptest.Tarball("a/", nil)[:4]), 0, "the download from MaxMind is not a database this server can read"},
		"a disk too full": {geoiptest.Tarball("a/", map[string][]byte{"b.mmdb": geoiptest.GeoLiteTown(built).Bytes()}), 1 << 20,
			"not enough free space where the server keeps its data: 501 MB needed, 1 MB free"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			b := newBench(t)
			b.maxMind()
			b.clock = b.clock.Add(25 * time.Hour)
			b.mm.Publish(b.clock, geoiptest.GeoLiteTown(b.clock), geoiptest.GeoLiteProvider(b.clock))
			b.mm.Answer(stored, func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Last-Modified", b.clock.Format(http.TimeFormat))
				if c.free != 0 {
					b.free = c.free
				}
				if r.Method != http.MethodHead {
					_, _ = w.Write(c.packed)
				}
			})
			b.mm.Answer(stored+".sha256", geoiptest.Bytes([]byte(geoiptest.Sum(c.packed))))
			b.tick()
			b.want(Ready, c.words)
			b.wantPlace(SourceMaxMind, b.maxMindPlace())
		})
	}
}

// MaxMind's terms give 30 days to destroy a database that a newer one has
// replaced.
func TestAMaxMindDatabaseIsNotKeptPastItsTime(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	b.maxMind()
	// One that MaxMind goes on calling the newest is not past its time.
	for range 40 {
		b.clock = b.clock.Add(24 * time.Hour)
		b.tick()
		b.wantPlace(SourceMaxMind, b.maxMindPlace())
	}
	b.mm.Answer("/GeoLite2-City/download", geoiptest.Status(500))
	b.mm.Answer("/GeoLite2-ASN/download", geoiptest.Status(500))
	confirmed := b.clock
	for range 29 {
		b.clock = b.clock.Add(24*time.Hour + 10*time.Minute)
		b.tick()
		b.wantPlace(SourceMaxMind, b.maxMindPlace())
	}
	// Its time is up within the day after a check, and the job looks every
	// hour, so it isn't left until the next.
	b.clock = confirmed.Add(maxMindLasts)
	b.tick()
	b.want(Failed, "MaxMind answered 500 Internal Server Error")
	b.wantFiles()

	// It counts from when MaxMind last said the database was the newest,
	// also for a server that was off meanwhile.
	b.mm.Answer("/GeoLite2-City/download", nil)
	b.mm.Answer("/GeoLite2-ASN/download", nil)
	b.clock = b.clock.Add(25 * time.Hour)
	b.tick()
	b.wantPlace(SourceMaxMind, b.maxMindPlace())
	b.clock = b.clock.Add(29 * 24 * time.Hour)
	b.restart()
	b.wantPlace(SourceMaxMind, b.maxMindPlace())
	b.clock = b.clock.Add(48 * time.Hour)
	b.restart()
	b.wantFiles()
	b.want(Fetching, "")

	// DB-IP's have no such term.
	if err := b.SetMaxMind(t.Context(), "", ""); err != nil {
		t.Fatal(err)
	}
	b.tick()
	b.clock = b.clock.AddDate(0, 6, 0)
	b.restart()
	b.wantPlace(SourceDBIP, wantTown)
}

// The license key is a secret: not even a failure says it.
func TestTheLicenseKeyIsNeverSaid(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	b.maxMind()
	var said []string
	for _, h := range []http.HandlerFunc{geoiptest.Status(401), geoiptest.Status(500), geoiptest.Bytes(nil), func(w http.ResponseWriter, r *http.Request) {
		// Nothing listens there: the error is Go's own, about the address.
		id, key, _ := r.BasicAuth()
		http.Redirect(w, r, "http://127.0.0.1:1/?who="+id+"&key="+key, http.StatusFound)
	}} {
		b.mm.Answer("/GeoLite2-City/download", h)
		b.clock = b.clock.Add(25 * time.Hour)
		b.tick()
		st := b.Status()
		if st.Error == "" {
			t.Error("a fetch that should have failed didn't")
		}
		err := b.SetMaxMind(t.Context(), geoiptest.AccountID, geoiptest.LicenseKey+"-2")
		if err == nil {
			t.Fatal("a sign-in that couldn't be checked was kept")
		}
		said = append(said, fmt.Sprintf("%+v", st), fmt.Sprintf("%+v %v", err, errors.Unwrap(err)))
	}
	kept, err := b.store.Get(t.Context(), settings.KeyPlacesDatabases, "")
	if err != nil {
		t.Fatal(err)
	}
	said = append(said, kept, b.logged.String())
	for _, s := range said {
		if strings.Contains(s, geoiptest.LicenseKey) {
			t.Errorf("it says the license key: %s", s)
		}
	}
}

// A server told never to reach the internet has none of this, and keeps the
// switch as it was for when it is told otherwise.
func TestNothingWithoutAnAddressToFetchFrom(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	b.ready()
	b.Close()
	url := b.mirror.URL
	b.mirror.URL = ""
	b.restart()
	b.mirror.Forget()
	st := b.Status()
	if st.Available || st.Enabled || st.State != Off {
		t.Errorf("status %+v", st)
	}
	b.wantFiles()
	for name, err := range map[string]error{"on": b.SetEnabled(t.Context(), true), "a key": b.SetMaxMind(t.Context(), geoiptest.AccountID, geoiptest.LicenseKey), "now": b.FetchNow()} {
		if !errors.Is(err, ErrUnavailable) {
			t.Errorf("%s: %v", name, err)
		}
	}
	b.tick()
	if n := len(b.mirror.Seen()) + len(b.mm.Seen()); n != 0 {
		t.Errorf("%d requests", n)
	}
	b.mirror.URL = url
	b.restart()
	b.want(Fetching, "")

	var none *Service
	if st := none.Status(); st.Available || st.State != Off || none.Find(town) != (Found{State: Off}) || none.Near(town) != "" {
		t.Errorf("without a service: %+v", st)
	}
	if err := errors.Join(none.SetEnabled(t.Context(), false), none.SetMaxMind(t.Context(), "", "")); err != nil {
		t.Error(err)
	}
	if !errors.Is(none.SetEnabled(t.Context(), true), ErrUnavailable) || !errors.Is(none.FetchNow(), ErrUnavailable) {
		t.Error("without a service it can be turned on")
	}
}

// Turning the lookup off in the middle of a download ends the download, and
// waits for no more of it.
func TestAChangeEndsTheFetchUnderWay(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	b.silence = time.Hour // nothing else is to end it
	b.publish(time.January, nil)
	const name = "/geo/dbip-city-lite-2026-01.mmdb.gz"
	reached, held := make(chan struct{}), make(chan struct{})
	t.Cleanup(func() { close(held) })
	b.mirror.Answer(name, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Length", "1000")
		_, _ = w.Write([]byte("a little"))
		_ = http.NewResponseController(w).Flush()
		close(reached)
		<-held
	})
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); b.Run(ctx) }()
	b.turn(true)
	<-reached
	b.want(Fetching, "")
	off := make(chan error, 1)
	go func() { off <- b.SetEnabled(ctx, false) }()
	select {
	case err := <-off:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("turning it off waits for the download")
	}
	b.want(Off, "")
	b.wantFiles()

	// On again it starts over, and the job sees it through by itself.
	b.mirror.Answer(name, nil)
	b.turn(true)
	for b.Status().State != Ready {
		if t.Context().Err() != nil {
			t.Fatal("it never got ready")
		}
		time.Sleep(time.Millisecond)
	}
	b.wantPlace(SourceDBIP, wantTown)
	stop()
	<-done
}

// Lists ask for the same few addresses again and again: those aren't read
// from the disk twice, and are when a newer database is in place.
func TestNearIsRememberedUntilANewerDatabase(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	b.ready()
	for addr, want := range map[string]string{geoiptest.InTown: geoiptest.Town, geoiptest.InRegion: geoiptest.OtherRegion,
		geoiptest.InCountry: geoiptest.Country, geoiptest.InTown6: geoiptest.Town6, geoiptest.Unknown: ""} {
		if got := b.Near(netip.MustParseAddr(addr)); got != want {
			t.Errorf("%s is near %q, want %q", addr, got, want)
		}
	}
	src := &counted{ReaderAt: b.using.town.src}
	b.using.town.database.src = src
	if got := b.Near(town); got != geoiptest.Town || src.reads != 0 {
		t.Errorf("near %q after %d reads", got, src.reads)
	}

	moved := geoiptest.DBIPTown(b.clock)
	moved.Records["203.0.113.0/24"] = geoiptest.City("Newtown", geoiptest.Region, geoiptest.Country, geoiptest.CountryCode)
	b.mirror.Publish("2026-02", moved, geoiptest.DBIPProvider(b.clock), nil)
	b.clock = b.clock.Add(25 * time.Hour)
	b.tick()
	if got := b.Near(town); got != "Newtown" {
		t.Errorf("near %q with a newer database", got)
	}
}

type counted struct {
	io.ReaderAt
	reads int
}

func (c *counted) ReadAt(b []byte, off int64) (int, error) {
	c.reads++
	return c.ReaderAt.ReadAt(b, off)
}

// What is kept in the settings is what is in place, and no address.
func TestWhatTheSettingsKeep(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	b.ready()
	b.Find(town)
	v, err := b.store.Get(t.Context(), settings.KeyPlacesDatabases, "")
	if err != nil {
		t.Fatal(err)
	}
	var k kept
	if err := json.Unmarshal([]byte(v), &k); err != nil || len(k.Files) != 2 || !k.CheckedAt.Equal(b.clock) {
		t.Errorf("%s: %v", v, err)
	}
	if strings.Contains(v, geoiptest.InTown) || strings.Contains(v, geoiptest.Town) {
		t.Errorf("the settings keep a place: %s", v)
	}
	// Settings that can't be read are as if nothing were in place.
	if err := b.store.Set(t.Context(), settings.KeyPlacesDatabases, "{"); err != nil {
		t.Fatal(err)
	}
	b.restart()
	b.want(Fetching, "")
	b.tick()
	b.wantPlace(SourceDBIP, wantTown)
}
