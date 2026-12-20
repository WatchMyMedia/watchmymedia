//go:build windows

package workers

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"unsafe"

	"golang.org/x/sys/windows"

	"watchmymedia/server/internal/tcptable"
)

// controlSessions tells the control address's connections apart by the
// Windows session of the process at their other end (connSessions).
var controlSessions = connSessions

// connSessions is the session of the process at the other end of each
// loopback connection, or noSession where it can't tell. The system's TCP
// table names each connection's process, and its list of processes each
// process's session; neither opens the process, which the worker
// service's account (NT SERVICE\...) may not do for another account's,
// and ProcessIdToSessionId does.
func connSessions(conns []net.Conn) []int64 {
	out := make([]int64, len(conns))
	for i := range out {
		out[i] = noSession
	}
	pids, err := connProcesses(conns)
	if err != nil {
		return out
	}
	sessions, err := processSessions()
	if err != nil {
		return out
	}
	for i, pid := range pids {
		if s, ok := sessions[pid]; ok && pid != 0 {
			out[i] = int64(s)
		}
	}
	return out
}

// connProcesses is the process at the other end of each IPv4 connection,
// or 0, from the system's TCP table: the other end's row has the
// connection's addresses the other way round.
func connProcesses(conns []net.Conn) ([]uint32, error) {
	rows, err := tcptable.Read(windows.AF_INET, tcptable.Connections)
	if err != nil {
		return nil, err
	}
	type ends struct{ local, remote netip.AddrPort }
	owners := make(map[ends]uint32, len(rows))
	for _, r := range rows {
		owners[ends{r.Local, r.Remote}] = r.PID
	}
	pids := make([]uint32, len(conns))
	for i, c := range conns {
		pids[i] = owners[ends{connEnd(c.RemoteAddr()), connEnd(c.LocalAddr())}]
	}
	return pids, nil
}

func connEnd(a net.Addr) netip.AddrPort {
	if t, ok := a.(*net.TCPAddr); ok {
		ap := t.AddrPort()
		return netip.AddrPortFrom(ap.Addr().Unmap(), ap.Port())
	}
	return netip.AddrPort{}
}

// processSessions is every process's session, from the system's list of
// processes (NtQuerySystemInformation's SystemProcessInformation), which
// Task Manager reads.
func processSessions() (map[uint32]uint32, error) {
	size := uint32(256 << 10)
	for range 8 {
		buf := make([]uint64, size/8+1)
		bytes := uint32(len(buf) * 8)                                                                                    //nolint:gosec // G115: at most a few megabytes
		err := windows.NtQuerySystemInformation(windows.SystemProcessInformation, unsafe.Pointer(&buf[0]), bytes, &size) //nolint:gosec // G103: the list NtQuerySystemInformation writes into buf
		if errors.Is(err, windows.STATUS_INFO_LENGTH_MISMATCH) {
			size += 64 << 10
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("NtQuerySystemInformation: %w", err)
		}
		sessions := map[uint32]uint32{}
		entry := uintptr(unsafe.Sizeof(windows.SYSTEM_PROCESS_INFORMATION{}))
		for off := uintptr(0); off+entry <= uintptr(bytes); {
			p := (*windows.SYSTEM_PROCESS_INFORMATION)(unsafe.Add(unsafe.Pointer(&buf[0]), off)) //nolint:gosec // G103: an entry of the list, inside buf
			sessions[uint32(p.UniqueProcessID)] = p.SessionID                                    //nolint:gosec // G115: process IDs are DWORDs
			if p.NextEntryOffset == 0 {
				break
			}
			off += uintptr(p.NextEntryOffset)
		}
		return sessions, nil
	}
	return nil, errors.New("NtQuerySystemInformation: the list kept growing")
}
