// exchange.go is a wavehouse change to saundo's PTP loops (2026-12-18).
//
// saundo ran each role in one loop: send a round when due, read each socket
// with a 1 ms deadline, sleep 2 ms. A packet waited in the socket until the
// loop came by and was stamped then: measured up to 4 ms late, by a different
// amount every time. A stereo pair takes its time from wavehouse; with those
// stamps in its Delay_Resp both HomePods saw a clock jumping by milliseconds,
// kept correcting, and every correction cracked on a bass.

package ptp

import (
	"errors"
	"net"
	"sync"
	"time"
)

// exchange runs one PTP role until stop closes: round sends every
// syncInterval (the first at once), and one goroutine per socket blocks on
// reads and hands each datagram to handle with the time it arrived. It returns
// once stop is closed and the reads ended, which needs the caller to close
// the sockets after stop. round runs on the calling goroutine only; handle
// runs on the reading goroutines, one call at a time per socket.
func exchange(stop <-chan struct{}, conns []*net.UDPConn, round func(now time.Time),
	handle func(from *net.UDPAddr, data []byte, localNs uint64)) {
	var readers sync.WaitGroup
	for _, conn := range conns {
		readers.Add(1)
		go func() {
			defer readers.Done()
			receive(conn, stop, handle)
		}()
	}
	tick := time.NewTicker(syncInterval)
	defer tick.Stop()
	round(time.Now())
	for {
		select {
		case <-stop:
			readers.Wait()
			return
		case now := <-tick.C:
			round(now)
		}
	}
}

// receive reads conn until it is closed and stamps each datagram with the
// time it arrived: by the kernel on Linux, else when the blocking read returns.
func receive(conn *net.UDPConn, stop <-chan struct{}, handle func(from *net.UDPAddr, data []byte, localNs uint64)) {
	r := newStampedReader(conn)
	buf := make([]byte, maxPacket)
	for {
		n, addr, localNs, err := r.read(buf)
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}
			select {
			case <-stop:
				return
			case <-time.After(time.Millisecond): // a passing error (e.g. ICMP unreachable)
			}
			continue
		}
		handle(addr, buf[:n], localNs)
	}
}
