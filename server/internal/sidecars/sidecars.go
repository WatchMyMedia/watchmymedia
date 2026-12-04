// Package sidecars keeps, folder by folder, the subtitle files the scanner
// and the folder watcher last saw there, so starting a play needn't list the
// folder. On a drive busy with conversions, a library scan or another
// program, listing a movie's folder took up to 5.4 s of a play's start
// (2026-12-03); the scanner reads every folder anyway.
package sidecars

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
)

// Codecs are the subtitle files that can sit beside a video, by extension.
var Codecs = map[string]string{".srt": "subrip", ".ass": "ass", ".ssa": "ass", ".vtt": "webvtt"}

// IsSubtitle reports whether name is a subtitle file by its extension.
func IsSubtitle(name string) bool {
	_, ok := Codecs[strings.ToLower(filepath.Ext(name))]
	return ok
}

// Index is the subtitle files in each folder seen, by the folder's path. A
// nil *Index knows no folder.
type Index struct {
	mu   sync.RWMutex
	dirs map[string][]string
}

func New() *Index { return &Index{dirs: map[string][]string{}} }

// Set records the subtitle files in dir: names holds file names, and only
// subtitle files are kept. An empty names records a folder with none.
func (x *Index) Set(dir string, names []string) {
	if x == nil {
		return
	}
	kept := make([]string, 0, len(names))
	for _, n := range names {
		if IsSubtitle(n) {
			kept = append(kept, n)
		}
	}
	slices.Sort(kept)
	x.mu.Lock()
	x.dirs[filepath.Clean(dir)] = kept
	x.mu.Unlock()
}

// Names is the subtitle files last seen in dir, and whether dir was seen.
func (x *Index) Names(dir string) ([]string, bool) {
	if x == nil {
		return nil, false
	}
	x.mu.RLock()
	defer x.mu.RUnlock()
	names, ok := x.dirs[filepath.Clean(dir)]
	return slices.Clone(names), ok
}

// Refresh lists dir again and records its subtitle files: regular files
// only, as a play would read them. A folder that can't be read is
// forgotten, so the next play lists it itself.
func (x *Index) Refresh(dir string) {
	if x == nil {
		return
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		x.mu.Lock()
		delete(x.dirs, filepath.Clean(dir))
		x.mu.Unlock()
		return
	}
	x.Set(dir, Regular(entries))
}

// Regular is the names of the regular files among entries: no folders and
// no links, as FindSidecars has always left them out.
func Regular(entries []os.DirEntry) []string {
	var names []string
	for _, e := range entries {
		if e.Type().IsRegular() {
			names = append(names, e.Name())
		}
	}
	return names
}
