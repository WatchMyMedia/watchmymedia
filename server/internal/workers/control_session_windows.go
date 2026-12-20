//go:build windows

package workers

import (
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"unsafe"

	"golang.org/x/sys/windows"
)

// controlSessions tells the control address's connections apart by the
// Windows session of the process at their other end (connSessions).
var controlSessions = connSessions

var getExtendedTCPTable = windows.NewLazySystemDLL("iphlpapi.dll").NewProc("GetExtendedTcpTable")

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

// tcpEnds is a TCP connection as the table lists it, from its own end.
type tcpEnds struct{ local, remote netip.AddrPort }

// connProcesses is the process at the other end of each IPv4 connection,
// or 0, from the system's TCP table: the other end's row has the
// connection's addresses the other way round.
func connProcesses(conns []net.Conn) ([]uint32, error) {
	if err := getExtendedTCPTable.Find(); err != nil {
		return nil, err
	}
	const tcpTableOwnerPIDConnections = 4 // TCP_TABLE_OWNER_PID_CONNECTIONS
	size := uint32(16 << 10)
	for range 8 {
		// MIB_TCPTABLE_OWNER_PID: a count, then rows of six DWORDs
		// (MIB_TCPROW_OWNER_PID: state, local address and port, remote
		// address and port, process).
		buf := make([]uint32, size/4+1)
		r, _, _ := getExtendedTCPTable.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)), 0, windows.AF_INET, tcpTableOwnerPIDConnections, 0) //nolint:gosec // G103: the table GetExtendedTcpTable writes into buf
		switch windows.Errno(r) {
		case windows.ERROR_INSUFFICIENT_BUFFER:
			continue
		case 0:
		default:
			return nil, fmt.Errorf("GetExtendedTcpTable: %w", windows.Errno(r))
		}
		n := int(buf[0])
		if 1+n*6 > len(buf) {
			return nil, errors.New("GetExtendedTcpTable: more rows than it wrote")
		}
		owners := make(map[tcpEnds]uint32, n)
		for i := range n {
			row := buf[1+i*6 : 1+i*6+6]
			owners[tcpEnds{tableEnd(row[1], row[2]), tableEnd(row[3], row[4])}] = row[5]
		}
		pids := make([]uint32, len(conns))
		for i, c := range conns {
			pids[i] = owners[tcpEnds{connEnd(c.RemoteAddr()), connEnd(c.LocalAddr())}]
		}
		return pids, nil
	}
	return nil, errors.New("GetExtendedTcpTable: the table kept growing")
}

// tableEnd is an address and port as the TCP table holds them: the
// address's bytes in network order, and the port in network order in the
// DWORD's first two bytes.
func tableEnd(addr, port uint32) netip.AddrPort {
	var a [4]byte
	binary.LittleEndian.PutUint32(a[:], addr)
	p := uint16(port) //nolint:gosec // G115: the port is the DWORD's low 16 bits
	return netip.AddrPortFrom(netip.AddrFrom4(a), p>>8|p<<8)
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
