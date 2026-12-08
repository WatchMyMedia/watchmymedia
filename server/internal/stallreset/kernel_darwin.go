package stallreset

import (
	"syscall"

	"golang.org/x/sys/unix"
)

type kernelInfo struct{ info unix.TCPConnectionInfo }

// read asks for TCP_CONNECTION_INFO. It has no count of acknowledged
// bytes, so progress is the new bytes sent: bytes sent less those sent
// again. Data acknowledged after the last of it was sent shows as the send
// buffer shrinking, which tracker counts too.
func read(raw syscall.RawConn) (sample, error) {
	var s sample
	var err error
	if cerr := raw.Control(func(fd uintptr) {
		var info *unix.TCPConnectionInfo
		if info, err = unix.GetsockoptTCPConnectionInfo(int(fd), unix.IPPROTO_TCP, unix.TCP_CONNECTION_INFO); err != nil { //nolint:gosec // G115: a socket descriptor fits an int
			return
		}
		sent := info.Txbytes
		if info.Txretransmitbytes <= sent {
			sent -= info.Txretransmitbytes
		}
		s = sample{queued: uint64(info.Snd_sbbytes), progress: sent, known: true, kernel: kernelInfo{*info}}
	}); cerr != nil {
		return sample{}, cerr
	}
	return s, err
}

func (k kernelInfo) attrs() []any {
	i := k.info
	return []any{
		"rto_ms", i.Rto, "srtt_ms", i.Srtt, "client_window", i.Snd_wnd, "cwnd", i.Snd_cwnd,
		"retransmitted_bytes", i.Txretransmitbytes, "retransmitted_packets", i.Txretransmitpackets,
	}
}
