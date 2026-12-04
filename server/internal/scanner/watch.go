package scanner

import (
	"context"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/fsnotify/fsnotify"

	"watchmymedia/server/internal/library"
	"watchmymedia/server/internal/parser"
	"watchmymedia/server/internal/sidecars"
)

// WatchStatus returns how much of a library the filesystem watcher covers.
func (s *Scanner) WatchStatus(libraryID int64) WatchStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	if w, ok := s.watch[libraryID]; ok {
		return w
	}
	return WatchStatus{State: "off"}
}

// FolderWatchStatus returns how much of one of a library's folders the
// filesystem watcher covers.
func (s *Scanner) FolderWatchStatus(path string) WatchStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	if w, ok := s.folderWatch[filepath.Clean(path)]; ok {
		return w
	}
	return WatchStatus{State: "off"}
}

// setWatch stores a library's watch coverage and that of each of its
// folders that is watched. gone are folders no longer watched at all.
func (s *Scanner) setWatch(libraryID int64, w WatchStatus, folders map[string]WatchStatus, gone []string) {
	s.mu.Lock()
	s.watch[libraryID] = w
	for _, root := range gone {
		delete(s.folderWatch, root)
	}
	maps.Copy(s.folderWatch, folders)
	s.mu.Unlock()
	select {
	case s.watchChanged <- struct{}{}:
	default:
	}
}

// watcher keeps a watch on every folder of every library it can, and turns
// events into scans of the paths that changed. It runs on one goroutine.
type watcher struct {
	s *Scanner
	w notifier
	// budget is what is left before the system's limit: open files where
	// each watched folder holds one (kqueue; with fsnotify's kqueue, each
	// entry in it too), else unbounded until the system refuses a watch
	// (inotify's max_user_watches).
	budget int
	// blocked is set when the budget ran out or the system refused a watch;
	// a watched folder going away clears it.
	blocked bool
	warned  bool
	dirs    map[string]watched
	// roots are the library folders being watched, each with the library
	// it belongs to; unwatched counts the folders below a root that are
	// not watched. want is how many folders each library has, so a library
	// with one that cannot be reached is not called fully watched.
	roots     map[string]int64
	unwatched map[string]int
	want      map[int64]int
}

type watched struct {
	root string
	cost int
}

// runWatcher subscribes to filesystem events under every library root and
// requests a debounced scan of the paths that changed (see debouncer). Roots that are not
// mounted yet are retried once a minute, so plugging in a drive later works.
func (s *Scanner) runWatcher(ctx context.Context) {
	fw, err := newNotifier()
	if err != nil {
		s.log.Error("filesystem watcher unavailable; relying on scheduled scans", "err", err)
		return
	}
	defer func() { _ = fw.Close() }()
	budget := watchBudget(s.log)
	if s.watchLimit > 0 {
		budget = s.watchLimit
	}
	wt := &watcher{s: s, w: fw, budget: budget, dirs: map[string]watched{}, roots: map[string]int64{}, unwatched: map[string]int{}, want: map[int64]int{}}

	changes := newDebouncer(s.opts.Debounce, maxDebounce)

	wt.addRoots(ctx, true)
	retry := time.NewTicker(time.Minute)
	defer retry.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-retry.C:
			wt.addRoots(ctx, false)
		case err := <-fw.Errors():
			if errors.Is(err, fsnotify.ErrEventOverflow) {
				// Events were dropped: only reading everything finds what they were.
				s.log.Warn("watcher dropped events; scanning every library", "err", err)
				s.RequestAll()
				continue
			}
			s.log.Warn("watcher error", "err", err)
		case b := <-changes.due:
			if id, paths, ok := changes.take(b); ok {
				s.RequestPaths(id, paths)
			}
		case ev := <-fw.Events():
			base := filepath.Base(ev.Name)
			if strings.HasPrefix(base, ".") {
				continue // .DS_Store and friends churn constantly
			}
			root, id := wt.rootFor(ev.Name)
			if id == 0 {
				continue
			}
			if sidecars.IsSubtitle(base) {
				// Not scanned, but its folder's subtitle list is read again
				// here, so a play start never has to list the folder.
				s.opts.Sidecars.Refresh(filepath.Dir(ev.Name))
				continue
			}
			if ev.Has(fsnotify.Remove) || ev.Has(fsnotify.Rename) {
				// A folder moved away keeps its watch under the old name on
				// some systems; the new name arrives as a Create.
				wt.forget(ev.Name)
			}
			fi, err := os.Stat(ev.Name)
			switch {
			case err != nil:
				// Gone: scanning the path marks what was there missing.
			case fi.IsDir():
				// Changes inside a folder arrive as events of their own; a new
				// folder (made, or moved in with files) is read whole.
				if !ev.Has(fsnotify.Create) || skipDir(root, ev.Name) {
					continue
				}
				wt.addTree(root, ev.Name)
				wt.publish(id)
			case !parser.IsVideo(base):
				continue // artwork and .nfo files are not scanned
			}
			changes.add(ctx, id, ev.Name)
		}
	}
}

// addRoots watches every folder of every library that is reachable. After
// startup, a folder that becomes reachable (a drive was mounted) is scanned
// right away; at startup the scheduler already queues the first scan of
// everything. A folder that left its library is no longer watched, one
// that moved to another library keeps its watches under the new one, and a
// folder with folders below it left unwatched gets another try once
// watches have freed up.
func (wt *watcher) addRoots(ctx context.Context, startup bool) {
	libs, err := wt.s.q.ListLibraries(ctx)
	if err != nil {
		wt.s.log.Error("watcher: list libraries", "err", err)
		return
	}
	type folder struct {
		root    string
		library int64
	}
	var folders []folder
	current := map[string]int64{}
	want := map[int64]int{}
	for _, lib := range libs {
		roots, err := library.Roots(ctx, wt.s.q, lib)
		if err != nil {
			wt.s.log.Error("watcher: list folders", "library", lib.ID, "err", err)
			return
		}
		want[lib.ID] = len(roots)
		for _, root := range roots {
			current[root] = lib.ID
			folders = append(folders, folder{root, lib.ID})
		}
	}
	wt.want = want
	changed := map[int64]bool{}
	var gone []string
	for root, id := range wt.roots {
		switch owner, ok := current[root]; {
		case !ok:
			wt.forget(root)
			delete(wt.roots, root)
			delete(wt.unwatched, root)
			gone = append(gone, root)
			changed[id] = true
		case owner != id:
			wt.roots[root] = owner
			changed[id], changed[owner] = true, true
		}
	}
	for _, f := range folders {
		_, known := wt.roots[f.root]
		if known && (wt.unwatched[f.root] == 0 || wt.blocked) {
			continue
		}
		changed[f.library] = true
		if fi, err := os.Stat(f.root); err != nil || !fi.IsDir() {
			continue
		}
		wt.roots[f.root] = f.library
		wt.unwatched[f.root] = 0
		wt.addTree(f.root, f.root)
		if !known {
			st := wt.folderStatus(f.root)
			wt.s.log.Info("watching library", "library", f.library, "path", f.root, "dirs", st.Folders, "unwatched", st.Unwatched)
			if !startup {
				wt.s.Request(f.library)
			}
		}
	}
	for id := range changed {
		if _, ok := want[id]; ok {
			wt.publishGone(id, gone)
		}
	}
}

// rootFor is the watched library folder p is in, and its library.
func (wt *watcher) rootFor(p string) (string, int64) {
	best := ""
	for root := range wt.roots {
		if (p == root || within(root, p)) && len(root) > len(best) {
			best = root
		}
	}
	return best, wt.roots[best]
}

// addTree watches dir and every folder below it that scans read, as far as
// the budget goes, and counts the folders left unwatched.
func (wt *watcher) addTree(root, dir string) {
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if p == dir {
				return err
			}
			return nil // unreadable subfolder: the scheduled scan reports it
		}
		if !d.IsDir() {
			return nil
		}
		if p != dir && skipDir(root, p) {
			return filepath.SkipDir
		}
		if _, ok := wt.dirs[p]; ok {
			return nil
		}
		if wt.blocked {
			wt.unwatched[root]++
			return nil
		}
		cost := 1
		if watchesEntries {
			entries, _ := os.ReadDir(p)
			cost += len(entries)
		}
		if cost > wt.budget {
			wt.block(errOpenFiles)
			wt.unwatched[root]++
			return nil
		}
		if err := wt.w.Add(p); err != nil {
			if errors.Is(err, syscall.ENOSPC) || errors.Is(err, syscall.EMFILE) || errors.Is(err, syscall.ENFILE) {
				wt.block(err)
				wt.unwatched[root]++
			}
			return nil // unreadable folder: the scheduled scan still covers it
		}
		wt.dirs[p] = watched{root: root, cost: cost}
		wt.budget -= cost
		return nil
	})
}

// errOpenFiles is the watch budget running out before the system says so.
var errOpenFiles = errors.New("open file limit")

func (wt *watcher) block(err error) {
	wt.blocked = true
	if wt.warned {
		return
	}
	wt.warned = true
	hint := ""
	switch {
	case errors.Is(err, syscall.ENOSPC):
		hint = "raise fs.inotify.max_user_watches on the host"
	case errors.Is(err, errOpenFiles), errors.Is(err, syscall.EMFILE), errors.Is(err, syscall.ENFILE):
		hint = "raise the open-file limits (ulimit -n; kern.maxfiles on macOS)"
	}
	wt.s.log.Warn("cannot watch more folders; changes in the rest are found by the scheduled scan",
		"watched", len(wt.dirs), "err", err, "hint", hint, "interval", wt.s.Interval())
}

// forget drops the watches on p and every folder below it, if p was a
// watched folder.
func (wt *watcher) forget(p string) {
	if _, ok := wt.dirs[p]; !ok {
		return
	}
	libs := map[int64]bool{}
	for d, w := range wt.dirs {
		if d == p || within(p, d) {
			_ = wt.w.Remove(d) // already gone when the folder was deleted
			wt.budget += w.cost
			delete(wt.dirs, d)
			if id, ok := wt.roots[w.root]; ok {
				libs[id] = true
			}
		}
	}
	wt.blocked = false
	for id := range libs {
		wt.publish(id)
	}
}

// folderStatus is how much of one watched library folder is covered.
func (wt *watcher) folderStatus(root string) WatchStatus {
	st := WatchStatus{State: "watching", Unwatched: wt.unwatched[root]}
	for _, w := range wt.dirs {
		if w.root == root {
			st.Folders++
		}
	}
	switch {
	case st.Unwatched > 0:
		st.State = "partial"
	case st.Folders == 0:
		st.State = "off"
	}
	return st
}

// publish stores the library's watch coverage, and each of its folders',
// for the API.
func (wt *watcher) publish(id int64) WatchStatus { return wt.publishGone(id, nil) }

// publishGone is publish for a library when the folders in gone have just
// stopped being watched.
func (wt *watcher) publishGone(id int64, gone []string) WatchStatus {
	st := WatchStatus{State: "watching"}
	folders := map[string]WatchStatus{}
	for root, owner := range wt.roots {
		if owner != id {
			continue
		}
		f := wt.folderStatus(root)
		folders[root] = f
		st.Folders += f.Folders
		st.Unwatched += f.Unwatched
	}
	switch {
	case st.Unwatched > 0:
		st.State = "partial"
	case st.Folders == 0:
		st.State = "off"
	case len(folders) < wt.want[id]:
		// One of the library's folders can't be reached.
		st.State = "partial"
	}
	wt.s.setWatch(id, st, folders, gone)
	return st
}
