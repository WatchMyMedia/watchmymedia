package shares

import (
	"slices"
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
