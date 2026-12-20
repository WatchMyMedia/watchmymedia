package winui

import "strings"

// proc is a running process, as Windows lists them.
type proc struct {
	pid, parent, session uint32
	name, dir            string // the program's file name, and its folder
}

// busy is the processes of this installation that still use its files:
// ours, in folder dir, other than the one asking (self), what started it
// (the installer and, for an update, the app that runs it), and the
// services' own processes (services), which an installer stops after
// asking.
func busy(ps []proc, dir string, self uint32, services map[uint32]bool) []proc {
	byPID := make(map[uint32]proc, len(ps))
	for _, p := range ps {
		byPID[p.pid] = p
	}
	skip := map[uint32]bool{}
	for pid, n := self, 0; n < 64 && !skip[pid]; n++ {
		skip[pid] = true
		p, ok := byPID[pid]
		if !ok {
			break
		}
		pid = p.parent
	}
	var out []proc
	for _, p := range ps {
		if skip[p.pid] || under(byPID, p.pid, services) || !ours(p.name) || !strings.EqualFold(p.dir, dir) {
			continue
		}
		out = append(out, p)
	}
	return out
}

// under: pid is one of roots or was started by one, as far as Windows
// still knows who started whom.
func under(byPID map[uint32]proc, pid uint32, roots map[uint32]bool) bool {
	for n := 0; n < 64; n++ {
		if roots[pid] {
			return true
		}
		p, ok := byPID[pid]
		if !ok || p.parent == pid {
			return false
		}
		pid = p.parent
	}
	return false
}

func ours(name string) bool {
	return strings.EqualFold(name, "WatchMyMedia.exe") || strings.EqualFold(name, "watchmymedia-server.exe")
}

// inSession is the trays, of what busy found, in a Windows session.
func inSession(ps []proc, session uint32) []proc {
	var out []proc
	for _, p := range ps {
		if p.session == session && strings.EqualFold(p.name, "WatchMyMedia.exe") {
			out = append(out, p)
		}
	}
	return out
}
