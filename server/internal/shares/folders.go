package shares

import (
	"slices"
	"strings"
	"time"
)

// LocalFolder is a library folder on this PC that a Windows service has to
// read; Write is a recordings library's folder, which it writes to as well.
type LocalFolder struct {
	Path      string
	LibraryID int64
	Write     bool
}

// recheck is how long the folders' answer is kept: the notification-area
// app asks every few seconds, and a folder on a sleeping disk shouldn't be
// woken that often.
const recheck = 30 * time.Second

// Unreadable is which of folders the service isn't allowed to read, by
// refused (a folder that is there, but not for this account). A folder that
// stops being readable is logged once; back are those readable again since
// the last look, for their libraries to be scanned. The answer is kept for
// half a minute.
func (m *Manager) Unreadable(folders []LocalFolder, refused func(string) bool) (unreadable, back []LocalFolder) {
	if !m.Service() {
		return nil, nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()
	if m.foldersChecked.Add(recheck).After(now) && slices.Equal(m.foldersAsked, folders) {
		return slices.Clone(m.unreadable), nil
	}
	was := map[string]bool{}
	for _, f := range m.unreadable {
		was[f.Path] = true
	}
	var out []LocalFolder
	for _, f := range folders {
		if refused(f.Path) {
			out = append(out, f)
			if !was[f.Path] {
				m.log.Warn("folder: not readable by the service account", "path", f.Path, "account", m.account)
			}
			continue
		}
		if was[f.Path] {
			back = append(back, f)
			m.log.Info("folder: readable by the service account again", "path", f.Path)
		}
	}
	m.unreadable, m.foldersAsked, m.foldersChecked = out, slices.Clone(folders), now
	return slices.Clone(out), back
}

// closedFor is how long a folder the folder check found closed to the
// service stays among the unreadable: long enough to give it access from
// the notification area and check again while it is being added.
const closedFor = 15 * time.Minute

// NoteClosed keeps a folder on this PC that the folder check found closed
// to the service, before it is any library's, so the notification-area app
// offers to give it access, as it does for a library's folder.
func (m *Manager) NoteClosed(path string) {
	if !m.Service() {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed == nil {
		m.closed = map[string]time.Time{}
	}
	m.closed[path] = m.now()
}

// Opened forgets a folder NoteClosed kept, once the service can read it.
func (m *Manager) Opened(path string) {
	if !m.Service() {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.closed, path)
}

// WithClosed adds to a library's folders those NoteClosed kept in the last
// quarter of an hour that no library has, with no library: the folders the
// service has to read, for Unreadable.
func (m *Manager) WithClosed(folders []LocalFolder) []LocalFolder {
	if !m.Service() {
		return folders
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()
	var paths []string
	for p, at := range m.closed {
		if now.Sub(at) > closedFor {
			delete(m.closed, p)
			continue
		}
		if !slices.ContainsFunc(folders, func(f LocalFolder) bool { return strings.EqualFold(f.Path, p) }) {
			paths = append(paths, p)
		}
	}
	slices.Sort(paths)
	out := slices.Clone(folders)
	for _, p := range paths {
		out = append(out, LocalFolder{Path: p})
	}
	return out
}
