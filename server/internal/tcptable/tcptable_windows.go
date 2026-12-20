//go:build windows

package tcptable

import (
	"encoding/binary"
	"errors"
	"fmt"
	"net/netip"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Class is which rows Read lists.
type Class uintptr

const (
	// Listeners are the sockets listening (TCP_TABLE_OWNER_PID_LISTENER).
	Listeners Class = 3
	// Connections are the connected ones (TCP_TABLE_OWNER_PID_CONNECTIONS).
	Connections Class = 4
)

// Row is a socket as the table lists it, from its own end, with the
// process that owns it.
type Row struct {
	Local, Remote netip.AddrPort
	PID           uint32
}

var getExtendedTCPTable = windows.NewLazySystemDLL("iphlpapi.dll").NewProc("GetExtendedTcpTable")

// Read lists the sockets of one address family (windows.AF_INET or
// AF_INET6) and class. Owning processes need no access to read: any
// account may, as netstat -ano does.
func Read(family uint16, class Class) ([]Row, error) {
	if err := getExtendedTCPTable.Find(); err != nil {
		return nil, err
	}
	// A MIB_TCPROW_OWNER_PID is six DWORDs: the state, the local address
	// and port, the remote address and port, the process. A
	// MIB_TCP6ROW_OWNER_PID is the local address (16 bytes), scope and
	// port, the remote's, the state and the process: 56 bytes. Ports are
	// in network order in their DWORD's first two bytes.
	rowSize, local, localPort, remote, remotePort, pid, addr := 24, 4, 8, 12, 16, 20, 4
	if family == windows.AF_INET6 {
		rowSize, local, localPort, remote, remotePort, pid, addr = 56, 0, 20, 24, 44, 52, 16
	}
	size := uint32(16 << 10)
	for range 8 {
		buf := make([]byte, size+1024)                                                                                                               // room for sockets opened since
		size = uint32(len(buf))                                                                                                                      //nolint:gosec // G115: a few hundred kilobytes
		r, _, _ := getExtendedTCPTable.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)), 0, uintptr(family), uintptr(class), 0) //nolint:gosec // G103: the table GetExtendedTcpTable writes into buf
		switch windows.Errno(r) {
		case windows.ERROR_INSUFFICIENT_BUFFER:
			continue
		case 0:
		default:
			return nil, fmt.Errorf("GetExtendedTcpTable: %w", windows.Errno(r))
		}
		n := int(binary.LittleEndian.Uint32(buf))
		if 4+n*rowSize > len(buf) {
			return nil, errors.New("GetExtendedTcpTable: more rows than it wrote")
		}
		rows := make([]Row, n)
		for i := range rows {
			row := buf[4+i*rowSize : 4+(i+1)*rowSize]
			rows[i] = Row{
				Local:  end(row[local:local+addr], row[localPort:]),
				Remote: end(row[remote:remote+addr], row[remotePort:]),
				PID:    binary.LittleEndian.Uint32(row[pid:]),
			}
		}
		return rows, nil
	}
	return nil, errors.New("GetExtendedTcpTable: the table kept growing")
}

func end(addr, port []byte) netip.AddrPort {
	a, _ := netip.AddrFromSlice(addr)
	return netip.AddrPortFrom(a, binary.BigEndian.Uint16(port))
}
