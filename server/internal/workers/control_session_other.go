//go:build !windows

package workers

import "net"

// controlSessions is nil off Windows: the control address's connections
// are not told apart by session there.
var controlSessions func([]net.Conn) []int64
