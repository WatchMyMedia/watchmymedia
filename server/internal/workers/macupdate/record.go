package macupdate

import (
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"time"
	"unicode/utf8"
)

// recordName is the record's file in the private folder.
const recordName = "record.json"

// What the record keeps.
const (
	// keepTries is how many versions' failures it keeps: the newest.
	keepTries = 4
	// maxMessage is the most of a failure's words it keeps. A feed error
	// quotes the feed's address, and the record is read to maxRecord.
	maxMessage = 400
	// Installs that succeed are limited: an hour may hold three and a day
	// six. A server that keeps changing between two versions, or a release
	// whose program says another version than its app, would otherwise
	// have the Mac download and swap the app at every start.
	hourInstalls = 3
	dayInstalls  = 6
)

// Record is what the installer keeps between tries, in its private folder:
// each version's failures in a row, the installs that succeeded within the
// last day, the download it checked, the app the last install swapped out,
// and the last put back.
type Record struct {
	Tries     []Try     `json:"tries,omitempty"`
	Installed []Install `json:"installed,omitempty"`
	// Verified is the download whose signature was checked. It is used
	// again only while the feed still lists it with the same length and
	// signature, and checked again before each use.
	Verified *Verified `json:"verified,omitempty"`
	// Kept is the app the last install swapped out, kept (keptName) until
	// the app it put in place passes its check at a start of the program
	// (Installer.Confirm).
	Kept *Kept `json:"kept,omitempty"`
	// Back is the last put back, which outlasts Kept: a program started
	// from the copy that failed can read the record only once nothing is
	// kept, and learns from this that it is to stop (Installer.behind).
	// The next swap forgets it.
	Back *Back `json:"back,omitempty"`
}

// Kept is an app swapped out and kept: Version is the version put in its
// place, which Confirm checks the installed app as, and From the kept
// app's. It is saved just before the swap (Swapping), so an installer
// stopped at any point after leaves the next start what to settle. App is
// the installed app's path, In the identity of the copy swapped in there,
// and Out that of the app swapped out into keptName: the next start checks
// the app's name only while it holds In, and puts back only Out. Failed
// says the version's failure is recorded already: the app put in place
// failed its check, and the kept one couldn't be put back then. A put back
// that fails is tried again from a minute on, doubling to an hour
// (BackTries, NextBack).
type Kept struct {
	Version   string    `json:"version"`
	From      string    `json:"from"`
	At        time.Time `json:"at"`
	App       string    `json:"app"`
	In        entry     `json:"in"`
	Out       entry     `json:"out"`
	Swapping  bool      `json:"swapping,omitempty"`
	Failed    bool      `json:"failed,omitempty"`
	BackTries int       `json:"backTries,omitempty"`
	NextBack  time.Time `json:"nextBack,omitzero"`
}

// Back is a put back: the app installed as Version failed its check, and at
// At the app it replaced, From's, went back to App's name. Old is that
// app's identity (Kept.Out).
type Back struct {
	Version string    `json:"version"`
	From    string    `json:"from"`
	At      time.Time `json:"at"`
	App     string    `json:"app"`
	Old     entry     `json:"old"`
}

// backFor is how long after a put back a program started from the copy
// swapped out is still told to stop. Such a program was started before the
// put back, and reads the record within moments of it; past this the
// record holds nobody up, whatever the app's name holds by then.
const backFor = time.Minute

// wentBack notes that k's kept app went back to app's name at now.
func (r *Record) wentBack(k *Kept, app string, now time.Time) {
	r.Back = &Back{Version: k.Version, From: k.From, At: now, App: app, Old: k.Out}
}

// entry is a file's identity: its disk and inode, which a rename or a swap
// keeps.
type entry struct {
	Dev uint64 `json:"dev"`
	Ino uint64 `json:"ino"`
}

// Put backs that fail are tried again after a minute, doubling to an hour.
const (
	firstBack = time.Minute
	mostBack  = time.Hour
)

// backAfter is how long to wait after the tries'th failed put back in a
// row.
func backAfter(tries int) time.Duration {
	wait := firstBack
	for i := 1; i < tries && wait < mostBack; i++ {
		wait *= 2
	}
	return min(wait, mostBack)
}

// Try is a version's failures in a row: the last one's code and words, and
// when it is tried again.
type Try struct {
	Version string `json:"version"`
	Tries   int    `json:"tries"`
	Code    string `json:"code"`
	// Detail refines Code for the status (DetailTooOld).
	Detail  string    `json:"detail,omitempty"`
	Message string    `json:"message,omitempty"`
	LastTry time.Time `json:"lastTry"`
	NextTry time.Time `json:"nextTry"`
}

// Install is an install that succeeded. Checked is set once the worker has
// asked again after it, running whatever the new app's program says it is.
type Install struct {
	Version string    `json:"version"`
	At      time.Time `json:"at"`
	Checked bool      `json:"checked,omitempty"`
}

// Verified is a download the feed's key signed.
type Verified struct {
	Version   string `json:"version"`
	File      string `json:"file"`
	Length    int64  `json:"length"`
	Signature []byte `json:"signature"`
}

// try is version's failures, nil when its last try didn't fail.
func (r *Record) try(version string) *Try {
	for i := range r.Tries {
		if r.Tries[i].Version == version {
			return &r.Tries[i]
		}
	}
	return nil
}

// NextTry is when version may be tried again: after its own back-off and
// within the limit on installs. A time more than a day ahead, written while
// the clock was wrong, is no wait at all: no back-off is longer.
func (r *Record) NextTry(version string, now time.Time) time.Time {
	var next time.Time
	if t := r.try(version); t != nil && t.NextTry.Sub(now) <= mostWait {
		next = t.NextTry
	}
	if until := r.limited(now); until.After(next) {
		next = until
	}
	return next
}

// limited is when the limit on installs lets the next one start, zero when
// it does now. An install dated more than a day ahead counts for nothing.
func (r *Record) limited(now time.Time) time.Time {
	var until time.Time
	for _, l := range []struct {
		n      int
		within time.Duration
	}{{hourInstalls, time.Hour}, {dayInstalls, mostWait}} {
		var in []time.Time
		for _, i := range r.Installed {
			if i.At.After(now.Add(-l.within)) && !i.At.After(now.Add(mostWait)) {
				in = append(in, i.At)
			}
		}
		if len(in) < l.n {
			continue
		}
		slices.SortFunc(in, func(a, b time.Time) int { return b.Compare(a) })
		// Once the n'th newest is older than the window, one more may go.
		if at := in[l.n-1].Add(l.within); at.After(until) {
			until = at
		}
	}
	return until
}

// Failed counts a failed try of version at now, and puts its next try off:
// an hour after its first failure in a row, doubling to a day. Other
// versions keep theirs; only the newest keepTries are kept.
func (r *Record) Failed(version, code, detail, message string, now time.Time) {
	t := r.try(version)
	if t == nil {
		r.Tries = append(r.Tries, Try{Version: version})
		t = &r.Tries[len(r.Tries)-1]
	}
	t.Tries++
	t.Code, t.Detail, t.Message, t.LastTry = code, detail, cut(message, maxMessage), now
	t.NextTry = now.Add(backoff(t.Tries))
	slices.SortStableFunc(r.Tries, func(a, b Try) int { return b.LastTry.Compare(a.LastTry) })
	if len(r.Tries) > keepTries {
		r.Tries = r.Tries[:keepTries]
	}
}

// Succeeded forgets the download, which is installed, and counts the
// install. version's failures are kept until it is seen running (Runs): a
// release whose program says another version installs without a failure,
// and its failures as wrong_version must still back off.
func (r *Record) Succeeded(version string, now time.Time) {
	r.Verified = nil
	r.Installed = slices.DeleteFunc(r.Installed, func(i Install) bool {
		return !i.At.After(now.Add(-mostWait)) || i.At.After(now.Add(mostWait))
	})
	r.Installed = append(r.Installed, Install{Version: version, At: now})
}

// Runs forgets the failures of version, which runs: what it reports. It
// says whether there were any.
func (r *Record) Runs(version string) bool {
	n := len(r.Tries)
	r.Tries = slices.DeleteFunc(r.Tries, func(t Try) bool { return t.Version == version })
	return len(r.Tries) != n
}

// lastInstall is the newest install, nil when none is kept.
func (r *Record) lastInstall() *Install {
	if len(r.Installed) == 0 {
		return nil
	}
	return &r.Installed[len(r.Installed)-1]
}

// cut is s in at most n bytes, cut between characters.
func cut(s string, n int) string {
	if len(s) <= n {
		return s
	}
	s = s[:n]
	for !utf8.ValidString(s) {
		s = s[:len(s)-1]
	}
	return s + "…"
}

// backoff is how long to wait after the tries'th failure in a row.
func backoff(tries int) time.Duration {
	wait := firstWait
	for i := 1; i < tries && wait < mostWait; i++ {
		wait *= 2
	}
	return min(wait, mostWait)
}

// Progress is what the record says of version while nothing runs: its last
// try's failure and when it tries again, the limit on installs, or nothing.
// Another version's failure is never told for it.
func (r *Record) Progress(version string, now time.Time) Progress {
	p := Progress{Version: version}
	if t := r.try(version); t != nil {
		next := r.NextTry(version, now)
		if next.IsZero() {
			next = now // a time far ahead, which counts for nothing
		}
		at := next.UTC().Truncate(time.Second)
		p.State, p.Error, p.Detail, p.RetryAt = StateFailed, t.Code, t.Detail, &at
	} else if until := r.limited(now); !until.IsZero() {
		at := until.UTC().Truncate(time.Second)
		p.State, p.Error, p.RetryAt = StateFailed, CodeLimit, &at
	}
	return p
}

// maxRecord is the most of the record file read.
const maxRecord = 64 << 10

// loadRecord reads the record in dir; one that isn't there, is a link or
// can't be read is a new one. dir is the private folder, which only the
// installer writes.
func loadRecord(dir string) Record {
	var r Record
	f, err := openNoFollow(filepath.Join(dir, recordName))
	if err != nil {
		return r
	}
	defer func() { _ = f.Close() }()
	if fi, err := f.Stat(); err != nil || !fi.Mode().IsRegular() {
		return r
	}
	b, err := io.ReadAll(io.LimitReader(f, maxRecord))
	if err != nil || json.Unmarshal(b, &r) != nil {
		return Record{}
	}
	return r
}

// syncFolder writes a folder's names to the disk (syncDir); tests stand
// in.
var syncFolder = syncDir

// save writes the record whole, through a file made new beside it, which
// goes whether or not the record could be written, and writes the folder's
// names to the disk after: a record saved before a swap is on the disk
// before the swap is.
func (r *Record) save(dir string) error {
	b, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	tmp := filepath.Join(dir, recordName+".tmp")
	if err := removeFile(tmp); err != nil {
		return err
	}
	f, err := createNew(tmp)
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	err = errors.Join(err, f.Sync(), f.Close())
	if err == nil {
		err = os.Rename(tmp, filepath.Join(dir, recordName))
	}
	if err == nil {
		return syncFolder(dir)
	}
	if rmErr := os.Remove(tmp); rmErr != nil && !errors.Is(rmErr, fs.ErrNotExist) {
		err = errors.Join(err, rmErr)
	}
	return err
}
