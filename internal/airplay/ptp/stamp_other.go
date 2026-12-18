//go:build !linux

package ptp

import (
	"net"
	"time"
)

// stampedReader stamps a datagram when the read returns; kernel receive
// stamps are used on Linux only (stamp_linux.go).
type stampedReader struct{ conn *net.UDPConn }

func newStampedReader(conn *net.UDPConn) *stampedReader { return &stampedReader{conn: conn} }

func (r *stampedReader) read(buf []byte) (int, *net.UDPAddr, uint64, error) {
	n, addr, err := r.conn.ReadFromUDP(buf)
	return n, addr, uint64(time.Now().UnixNano()), err
}
