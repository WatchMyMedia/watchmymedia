// Package tcptable reads Windows' table of TCP connections and listeners
// with the process that owns each (GetExtendedTcpTable): which process
// holds a port the server wants, and which is at the other end of a
// connection to a worker's control address. It reads nothing elsewhere.
package tcptable
