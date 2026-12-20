//go:build unix

package macupdate

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"watchmymedia/server/internal/workers/floor"
)

// System is what the installer asks of the Mac. The real one runs the
// system's own tools (system_darwin.go); tests stand in for it.
type System interface {
	// Writable fails with CodeNotWritable unless the installer can replace
	// app from dir, its private folder: app's folder and app itself are
	// writable by it, and dir is on the same disk.
	Writable(app, dir string) error
	// Stage mounts the image dmg read-only and out of sight at mnt, copies
	// the app in it to dest, and detaches it whatever happens.
	Stage(ctx context.Context, dmg, mnt, dest string) error
	// Own gives everything at path the owner and group app has, following
	// no link, and takes write away from everyone but the owner.
	Own(path, app string) error
	// Check refuses the app at path unless codesign finds it whole and
	// meeting trust's requirements, Gatekeeper accepts it (trust.Assess),
	// its bundle's identifier and version are trust.Identifier and
	// version, and its service's plist holds trust.Constraint
	// (DetailLaunchConstraint).
	Check(ctx context.Context, path string, trust Trust, version string) error
	// Sync writes everything at path to the disk.
	Sync(path string) error
	// Swap exchanges the entry name of the folder from with the entry
	// toName of the folder to, both held open, in one step, and writes both
	// folders to the disk.
	Swap(from *os.File, name string, to *os.File, toName string) error
	// OS is this Mac's macOS version, such as 27.3.
	OS() string
}

// Quiesce has the worker stop taking plays, and returns once its plays
// have finished or moved off, or fails when ctx ends first (Ceiling).
// resume starts it again when the install doesn't go ahead after all.
type Quiesce func(ctx context.Context) (resume func(), err error)

// Installer installs the release a worker's server runs.
type Installer struct {
	// App is the installed app (the bundle this program is in), Dir the
	// installer's private folder.
	App, Dir string
	// Running is this program's version.
	Running string
	Trust   Trust
	Fetch   *Fetcher
	Sys     System
	Log     *slog.Logger
	// Now is the clock (time.Now when nil).
	Now func() time.Time
	// Progress is told where an install is, for the worker's status; nil
	// tells nobody.
	Progress func(Progress)
	// Wanted, asked just before the swap, says whether the worker still
	// asks for version; nil always does. Once the plays are waited for
	// that can be half an hour on.
	Wanted func(version string) bool
	// clearAway removes a staging folder; tests stand in.
	clearAway func(dir, name string) error
}

func (in *Installer) now() time.Time {
	if in.Now != nil {
		return in.Now()
	}
	return time.Now()
}

func (in *Installer) tell(p Progress) {
	if in.Progress != nil {
		in.Progress(p)
	}
}

// NextTry is when the record lets version be tried again: its own back-off
// and the limit on installs.
func (in *Installer) NextTry(version string) time.Time {
	dir, err := Private(in.Dir)
	if err != nil {
		return time.Time{}
	}
	rec := loadRecord(dir)
	return rec.NextTry(floor.Bare(version), in.now())
}

// stageName is the staging folder in the private folder.
const stageName = "stage"

// Install moves the installed app to version, after quiesce, and returns
// nil once it is in place: the caller then starts the new one. It refuses
// before anything is tried (Check, ErrNoInstaller, ErrNotYet, ErrBusy), or
// fails with an *Error, which is recorded and puts that version's next try
// off. Stopped (ctx) or no longer wanted (ErrNotWanted), nothing is
// recorded.
func (in *Installer) Install(ctx context.Context, version string, quiesce Quiesce) error {
	if err := Check(version, in.Running); err != nil {
		return err
	}
	// Bare from here on: the feed's, the app's, the record's and what the
	// worker is told.
	version = floor.Bare(version)
	if in.App == "" || len(in.Trust.Key) == 0 || in.Trust.App == "" || in.Trust.Helper == "" || in.Trust.Identifier == "" {
		in.tell(Progress{Version: version, State: StateFailed, Error: CodeNoInstaller})
		return ErrNoInstaller
	}
	dir, err := Private(in.Dir)
	if err != nil {
		return fmt.Errorf("the installer's folder: %w", err)
	}
	unlock, err := lock(dir)
	if err != nil {
		return err
	}
	defer unlock()
	in.sweep(dir)
	rec := loadRecord(dir)
	now := in.now()
	if last := rec.lastInstall(); last != nil && !last.Checked {
		last.Checked = true
		if last.Version == version {
			// The app installed as version runs another: a release whose
			// program says another version than its app, or an app put
			// back. Installing it again won't change that, but may: it
			// is that version's failure, with its back-off.
			err := fail(CodeNotSigned, "the app installed as %s runs %s", version, floor.Bare(in.Running))
			return in.failed(dir, &rec, version, err)
		}
		in.save(dir, &rec)
	}
	if next := rec.NextTry(version, now); now.Before(next) {
		in.tell(rec.Progress(version, now))
		return fmt.Errorf("%w: %s tries again at %s", ErrNotYet, version, next.UTC().Truncate(time.Second).Format(time.RFC3339))
	}
	err = in.attempt(ctx, dir, version, &rec, quiesce)
	switch {
	case err == nil:
		// Kept before the old app goes: removing it removes the program
		// a launch daemon runs from, which then stops.
		rec.Succeeded(version, in.now())
		in.save(dir, &rec)
		in.clear(dir)
		_ = removeFile(dmgPath(dir, version))
		in.Log.Info("worker updated", "from", in.Running, "to", version)
		return nil
	case ctx.Err() != nil:
		// Stopped, not failed: the next start tries again.
		in.clear(dir)
		return ctx.Err()
	case errors.Is(err, ErrNotWanted):
		in.clear(dir)
		in.Log.Info("worker update dropped: the worker no longer asks for it", "version", version)
		return err
	}
	return in.failed(dir, &rec, version, err)
}

// failed records err, version's failure, tells the worker, and clears the
// staging folder, unless it holds the old app, which couldn't be put back.
func (in *Installer) failed(dir string, rec *Record, version string, err error) error {
	code := CodeOf(err)
	now := in.now()
	rec.Failed(version, code, DetailOf(err), err.Error(), now)
	in.save(dir, rec)
	if !errors.Is(err, errStuck) {
		in.clear(dir)
	}
	in.tell(rec.Progress(version, now))
	in.Log.Warn("worker update failed", "version", version, "error", code, "err", err, "next", rec.NextTry(version, now))
	return err
}

func (in *Installer) save(dir string, rec *Record) {
	if err := rec.save(dir); err != nil {
		in.Log.Warn("the installer can't keep its record", "err", err)
	}
}

// clear removes the staging folder: the copy that wasn't swapped in, or the
// old app that was swapped out.
func (in *Installer) clear(dir string) {
	if err := in.remove(dir, stageName); err != nil {
		in.Log.Warn("the installer's staging folder isn't all removed", "err", err)
	}
}

func (in *Installer) remove(dir, name string) error {
	if in.clearAway != nil {
		return in.clearAway(dir, name)
	}
	return clearAway(dir, name)
}

// sweep removes what earlier runs left in dir: staging folders that
// couldn't be removed then, and parts of downloads.
func (in *Installer) sweep(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		switch name := e.Name(); {
		case strings.HasPrefix(name, leftoverPrefix):
			if err := removeAll(filepath.Join(dir, name)); err != nil {
				in.Log.Debug("an old staging folder still won't go", "name", name, "err", err)
			}
		case strings.HasSuffix(name, ".dmg.part"):
			_ = removeFile(filepath.Join(dir, name))
		}
	}
}

// attempt is one try, steps 3 to 7 of the package's.
func (in *Installer) attempt(ctx context.Context, dir, version string, rec *Record, quiesce Quiesce) error {
	if err := in.Sys.Writable(in.App, dir); err != nil {
		return err
	}
	// The installed app's folder is held from here to the swap, which goes
	// through it, and the app in it is the one swapped out: another folder
	// put at the app's name meanwhile is never taken for it.
	parent, err := holdDir(filepath.Dir(in.App))
	if err != nil {
		return fail(CodeNotWritable, "the installed app's folder: %w", err)
	}
	defer func() { _ = parent.Close() }()
	installed, err := entryOf(parent, filepath.Base(in.App))
	if err != nil {
		return fail(CodeNotWritable, "the installed app: %w", err)
	}
	in.tell(Progress{Version: version, State: StateDownloading})
	dmg, err := in.download(ctx, dir, version, rec)
	if err != nil {
		return err
	}
	in.tell(Progress{Version: version, State: StateInstalling})
	if err := in.remove(dir, stageName); err != nil {
		return fail(CodeFailed, "the staging folder: %w", err)
	}
	stage := filepath.Join(dir, stageName)
	if err := os.Mkdir(stage, 0o700); err != nil {
		return fail(CodeFailed, "the staging folder: %w", err)
	}
	// Held from here to the swap, which goes through it: a folder put at
	// its name meanwhile isn't the one swapped.
	held, err := holdDir(stage)
	if err != nil {
		return fail(CodeFailed, "the staging folder: %w", err)
	}
	defer func() { _ = held.Close() }()
	staged := filepath.Join(stage, AppName)
	// Owned first and checked last: what is checked is what is swapped in.
	err = in.Sys.Stage(ctx, dmg, filepath.Join(dir, "mount"), staged)
	if err == nil {
		err = in.Sys.Own(staged, in.App)
	}
	if err == nil {
		err = in.Sys.Check(ctx, staged, in.Trust, version)
	}
	if err != nil {
		if ctx.Err() == nil {
			// The image the feed's key signed has no app that can be
			// installed: fetched again next time, which may be another.
			in.dropDownload(dir, rec)
		}
		return err
	}
	copied, err := entryOf(held, AppName)
	if err != nil {
		return fail(CodeFailed, "the staged copy: %w", err)
	}
	in.tell(Progress{Version: version, State: StateWaiting})
	qctx, cancel := context.WithTimeout(ctx, Ceiling)
	resume, err := quiesce(qctx)
	cancel()
	if err != nil {
		// Stopped rather than timed out, Install doesn't record it.
		return fail(CodePlays, "the worker's plays didn't finish or move off within %s: %w", Ceiling, err)
	}
	in.tell(Progress{Version: version, State: StateInstalling})
	swapped, err := in.swapIn(ctx, swap{held: held, parent: parent, copied: copied, installed: installed, stage: stage}, version)
	if err != nil {
		if !swapped {
			resume()
		}
		return err
	}
	return nil
}

// swap is what the swap goes through: the staging folder and the
// installed app's folder, held, and the identities of the staged copy and
// the installed app in them.
type swap struct {
	held, parent      *os.File
	copied, installed entry
	stage             string
}

// swapIn swaps the staged copy in once the worker is drained. What waited
// up to Ceiling in the staging folder is checked again just before the
// swap, and the installed app once more just after it: one that fails then
// is swapped back out, and swapped reports false. Only the copy checked and
// the app the install started from are swapped: either name holding
// another folder after the swap, or a link, has the swap undone.
func (in *Installer) swapIn(ctx context.Context, sw swap, version string) (swapped bool, err error) {
	if in.Wanted != nil && !in.Wanted(version) {
		return false, ErrNotWanted
	}
	staged := filepath.Join(sw.stage, AppName)
	// Checked again after the wait, and still the folder Stage made, just
	// before the swap.
	if err := in.Sys.Check(ctx, staged, in.Trust, version); err != nil {
		return false, err
	}
	if err := in.Sys.Sync(staged); err != nil {
		return false, fail(CodeFailed, "writing the new app to the disk: %w", err)
	}
	if err := sameEntry(sw.held, sw.stage, AppName, sw.copied); err != nil {
		return false, fail(CodeNotSigned, "the staged copy: %w", err)
	}
	base := filepath.Base(in.App)
	if err := sameEntry(sw.parent, filepath.Dir(in.App), base, sw.installed); err != nil {
		return false, fail(CodeFailed, "the installed app: %w", err)
	}
	if err := in.Sys.Swap(sw.held, AppName, sw.parent, base); err != nil {
		return false, err
	}
	// back swaps the two back, after why: the swap is undone.
	back := func(code string, why error) (bool, error) {
		if backErr := in.Sys.Swap(sw.held, AppName, sw.parent, base); backErr != nil {
			in.Log.Error("the new app failed once in place, and the old one can't be put back: it stays in the staging folder", "err", why, "back", backErr, "old", staged)
			return true, &Error{Code: code, Detail: DetailOf(why),
				Err: fmt.Errorf("the new app, once in place: %w (and the old one can't be put back: %w)", why, errors.Join(backErr, errStuck))}
		}
		return false, &Error{Code: code, Detail: DetailOf(why), Err: fmt.Errorf("the new app, once in place, was put back: %w", why)}
	}
	// Each name holds what was meant for it, or neither is kept.
	if at, err := entryOf(sw.parent, base); err != nil || at != sw.copied {
		return back(CodeFailed, errors.New("another folder than the checked copy, or a link, was swapped in"))
	}
	if out, err := entryOf(sw.held, AppName); err != nil || out != sw.installed {
		return back(CodeFailed, errors.New("another folder than the installed app was swapped out"))
	}
	// Swapped: whatever happens to ctx now, this check finishes, and the
	// old app comes back if it fails.
	if err := in.Sys.Check(context.WithoutCancel(ctx), in.App, in.Trust, version); err != nil {
		return back(CodeNotSigned, err)
	}
	return true, nil
}

// errStuck marks a failure that left the old app in the staging folder.
var errStuck = errors.New("the old app is left in the staging folder")

// dmgPath is where version's image is kept in dir.
func dmgPath(dir, version string) string {
	return filepath.Join(dir, "WatchMyMedia-"+version+".dmg")
}

// dropDownload forgets the download the record kept, and removes it.
func (in *Installer) dropDownload(dir string, rec *Record) {
	if v := rec.Verified; v != nil {
		if err := removeFile(dmgPath(dir, v.Version)); err != nil {
			in.Log.Warn("the installer can't remove its download", "err", err)
		}
	}
	rec.Verified = nil
}

// download is version's image in dir, checked against the feed's key. The
// feed is always read: a download checked before is used again only while
// the feed lists version with the same length and signature, so a release
// taken down or published again is never installed from what was kept.
func (in *Installer) download(ctx context.Context, dir, version string, rec *Record) (string, error) {
	feed, err := in.Fetch.Feed(ctx)
	if err != nil {
		return "", err
	}
	item, err := FindItem(feed, version, in.Fetch.Host)
	if err != nil {
		return "", err
	}
	if min := item.MinimumSystem; min != "" && olderSystem(in.Sys.OS(), min) {
		return "", fail(CodeSystem, "%s needs macOS %s; this Mac runs %s", version, min, in.Sys.OS())
	}
	path := dmgPath(dir, version)
	if v := rec.Verified; v != nil && v.Version == version && v.Length == item.Length && bytes.Equal(v.Signature, item.Signature) {
		if err := Verify(path, v.Length, v.Signature, in.Trust.Key); err == nil {
			in.Log.Info("worker update uses the download it checked before", "version", version)
			return path, nil
		}
		in.Log.Warn("the download checked before no longer passes: fetching it again", "version", version)
	}
	// Only one download is kept: any other goes.
	in.dropDownload(dir, rec)
	part := path + ".part"
	if err := in.Fetch.Download(ctx, item, part); err != nil {
		return "", err
	}
	if err := Verify(part, item.Length, item.Signature, in.Trust.Key); err != nil {
		_ = removeFile(part)
		return "", err
	}
	if err := os.Rename(part, path); err != nil {
		_ = removeFile(part)
		return "", fail(CodeFailed, "the download: %w", err)
	}
	rec.Verified = &Verified{Version: version, File: filepath.Base(path), Length: item.Length, Signature: item.Signature}
	in.save(dir, rec)
	return path, nil
}

// olderSystem reports whether macOS version have is older than want, both
// dotted numbers; one that can't be read isn't held against the release.
func olderSystem(have, want string) bool {
	h, w := strings.Split(have, "."), strings.Split(want, ".")
	for i := range max(len(h), len(w)) {
		var a, b int
		var errA, errB error
		if i < len(h) {
			a, errA = strconv.Atoi(h[i])
		}
		if i < len(w) {
			b, errB = strconv.Atoi(w[i])
		}
		if errA != nil || errB != nil {
			return false
		}
		if a != b {
			return a < b
		}
	}
	return false
}
