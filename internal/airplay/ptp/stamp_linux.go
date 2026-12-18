package ptp

import (
	"encoding/binary"
	"net"
	"syscall"
	"time"
)

// stampedReader reads datagrams with the time the kernel received them
// (SO_TIMESTAMPNS, the same clock as time.Now), so how late the reading
// goroutine gets to run does not move the stamp. Without the option it falls
// back to the time the read returned.
type stampedReader struct {
	conn   *net.UDPConn
	kernel bool
	oob    []byte
}

func newStampedReader(conn *net.UDPConn) *stampedReader {
	r := &stampedReader{conn: conn, oob: make([]byte, 128)}
	if raw, err := conn.SyscallConn(); err == nil {
		_ = raw.Control(func(fd uintptr) {
			r.kernel = syscall.SetsockoptInt(int(fd), syscall.SOL_SOCKET, syscall.SO_TIMESTAMPNS, 1) == nil
		})
	}
	return r
}

func (r *stampedReader) read(buf []byte) (int, *net.UDPAddr, uint64, error) {
	if !r.kernel {
		n, addr, err := r.conn.ReadFromUDP(buf)
		return n, addr, uint64(time.Now().UnixNano()), err
	}
	n, oobn, _, addr, err := r.conn.ReadMsgUDP(buf, r.oob)
	localNs := uint64(time.Now().UnixNano())
	if err != nil {
		return n, addr, localNs, err
	}
	if msgs, perr := syscall.ParseSocketControlMessage(r.oob[:oobn]); perr == nil {
		for _, m := range msgs {
			// a timespec of two 64-bit fields (seconds, nanoseconds) on 64-bit Linux
			if m.Header.Level == syscall.SOL_SOCKET && m.Header.Type == syscall.SCM_TIMESTAMPNS && len(m.Data) == 16 {
				sec := int64(binary.NativeEndian.Uint64(m.Data[0:8]))
				nsec := int64(binary.NativeEndian.Uint64(m.Data[8:16]))
				if sec > 0 && nsec >= 0 && nsec < 1e9 {
					localNs = uint64(sec*1e9 + nsec)
				}
			}
		}
	}
	return n, addr, localNs, nil
}
