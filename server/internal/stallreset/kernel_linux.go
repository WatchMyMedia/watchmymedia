package stallreset

import (
	"syscall"

	"golang.org/x/sys/unix"
)

type kernelInfo struct{ info unix.TCPInfo }

// read asks for TCP_INFO, whose acknowledged-byte count grows only as the
// client acknowledges data (a zero-window probe resends an old byte), and
// SIOCOUTQ, the bytes the client has not acknowledged, sent or not.
func read(raw syscall.RawConn) (sample, error) {
	var s sample
	var err error
	if cerr := raw.Control(func(fd uintptr) {
		var info *unix.TCPInfo
		if info, err = unix.GetsockoptTCPInfo(int(fd), unix.IPPROTO_TCP, unix.TCP_INFO); err != nil { //nolint:gosec // G115: a socket descriptor fits an int
			return
		}
		var queued int
		if queued, err = unix.IoctlGetInt(int(fd), unix.SIOCOUTQ); err != nil { //nolint:gosec // G115: a socket descriptor fits an int
			return
		}
		s = sample{queued: uint64(max(queued, 0)), progress: info.Bytes_acked, known: info.Bytes_acked != 0, kernel: kernelInfo{*info}} //nolint:gosec // G115: not negative
	}); cerr != nil {
		return sample{}, cerr
	}
	return s, err
}

func (k kernelInfo) attrs() []any {
	i := k.info
	return []any{
		"rto_ms", i.Rto / 1000, "backoff", i.Backoff, "retransmits", i.Retransmits, "zero_window_probes", i.Probes,
		"unacked_segments", i.Unacked, "not_sent_bytes", i.Notsent_bytes, "client_window", i.Snd_wnd, "total_retransmits", i.Total_retrans,
	}
}
