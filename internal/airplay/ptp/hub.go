// Hub is a wavehouse addition to saundo's PTP code (2026-12-15).
//
// A single HomePod keeps its own grandmaster (wavehouse follows it), a stereo
// pair wants wavehouse as its grandmaster, and both roles bind UDP 319/320.
// saundo refuses that mix in one session. The hub binds the ports once, keeps
// a follower set and a master on the same sockets, and routes every packet by
// its source address to the role of that host.
package ptp

import (
	"fmt"
	"net"
	"sync"
	"time"
)

// Clock is what a sender needs of a PTP clock (sender.PTPClock).
type Clock interface {
	ClockID() uint64
	Ready() bool
	Timeline(localUnixNs uint64) (id uint64, networkNs uint64, ok bool)
	Activate()
}

// Hub runs a follower set and a master over one socket pair.
type Hub struct {
	event     *net.UDPConn
	general   *net.UDPConn
	followers *Followers // nil without single PTP receivers
	master    *Master    // nil without stereo pairs

	mu       sync.Mutex
	started  bool
	stopped  bool
	stop     chan struct{}
	done     chan struct{}
	stopOnce sync.Once
}

// NewHub binds UDP 319 and 320 for the follower hosts (single receivers with
// their own clock) and the master hosts (members of stereo pairs).
func NewHub(followerHosts, masterHosts []string) (*Hub, error) {
	return newHub(followerHosts, masterHosts, eventPort, generalPort)
}

func newHub(followerHosts, masterHosts []string, eventP, generalP int) (*Hub, error) {
	if len(followerHosts)+len(masterHosts) == 0 {
		return nil, fmt.Errorf("ptp: hub wants at least one peer, got 0")
	}
	follow, err := peerIPs(followerHosts)
	if err != nil {
		return nil, err
	}
	lead, err := peerIPs(masterHosts)
	if err != nil {
		return nil, err
	}
	for _, ip := range follow {
		for _, other := range lead {
			if ip.Equal(other) {
				return nil, fmt.Errorf("ptp: peer %s cannot follow and be led at once", ip)
			}
		}
	}
	event, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4zero, Port: eventP})
	if err != nil {
		return nil, fmt.Errorf("ptp: bind event port %d: %w", eventP, err)
	}
	general, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4zero, Port: generalP})
	if err != nil {
		_ = event.Close()
		return nil, fmt.Errorf("ptp: bind general port %d: %w", generalP, err)
	}
	h := &Hub{event: event, general: general, stop: make(chan struct{}), done: make(chan struct{})}
	if len(follow) > 0 {
		g := &Followers{clockID: randomClockID(), event: event, general: general,
			byIP: make(map[string]*Follower, len(follow)), stop: make(chan struct{}), done: make(chan struct{})}
		for _, ip := range follow {
			peer := &Follower{peer: ip, clockID: g.clockID, event: event, general: general, hub: g}
			g.peers = append(g.peers, peer)
			g.byIP[ip.String()] = peer
		}
		h.followers = g
	}
	if len(lead) > 0 {
		m := &Master{clockID: randomClockID(), peers: make(map[string]*masterPeer, len(lead)), event: event,
			general: general, stop: make(chan struct{}), done: make(chan struct{})}
		for _, ip := range lead {
			m.peers[ip.String()] = &masterPeer{ip: ip}
		}
		h.master = m
	}
	return h, nil
}

// peerIPs parses distinct IPv4 addresses.
func peerIPs(hosts []string) ([]net.IP, error) {
	out := make([]net.IP, 0, len(hosts))
	seen := make(map[string]bool, len(hosts))
	for _, raw := range hosts {
		ip := net.ParseIP(raw)
		if ip == nil || ip.To4() == nil {
			return nil, fmt.Errorf("ptp: bad IPv4 peer %q", raw)
		}
		v4 := ip.To4()
		if seen[v4.String()] {
			return nil, fmt.Errorf("ptp: duplicate peer %q", raw)
		}
		seen[v4.String()] = true
		out = append(out, v4)
	}
	return out, nil
}

// ClockFor is the clock a sender uses for the host: the follower of a single
// receiver, the master's view for a pair member, nil for an unknown host.
func (h *Hub) ClockFor(host string) Clock {
	if h.followers != nil {
		if f := h.followers.ClockFor(host); f != nil {
			return f
		}
	}
	if h.master != nil {
		if c := h.master.ClockFor(host); c != nil {
			return c
		}
	}
	return nil
}

// Start begins the shared exchange loop. Repeated calls, and a call after
// Stop, are ignored.
func (h *Hub) Start() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.started || h.stopped {
		return
	}
	h.started = true
	go h.run()
}

// Stop ends the loop and closes both sockets.
func (h *Hub) Stop() {
	h.mu.Lock()
	h.stopped = true
	started := h.started
	h.mu.Unlock()
	h.stopOnce.Do(func() {
		close(h.stop)
		_ = h.event.Close()
		_ = h.general.Close()
		if started {
			<-h.done
		}
	})
}

func (h *Hub) run() {
	defer close(h.done)
	seq := uint16(time.Now().UnixNano())
	buf := make([]byte, maxPacket)
	next := time.Now()
	lastAnnounce := time.Now().Add(-masterAnnounceInterval)
	for {
		select {
		case <-h.stop:
			return
		default:
		}
		now := time.Now()
		if !now.Before(next) {
			if h.followers != nil {
				h.followers.sendRound(now, seq)
			}
			if h.master != nil {
				h.master.sendRound(now, seq, &lastAnnounce)
			}
			seq++
			next = now.Add(syncInterval)
		}
		h.readOne(h.event, buf)
		h.readOne(h.general, buf)
		time.Sleep(2 * time.Millisecond)
	}
}

func (h *Hub) readOne(conn *net.UDPConn, buf []byte) {
	_ = conn.SetReadDeadline(time.Now().Add(time.Millisecond))
	n, addr, err := conn.ReadFromUDP(buf)
	if err != nil {
		return
	}
	h.dispatch(addr, buf[:n], uint64(time.Now().UnixNano()))
}

// dispatch hands a packet to the role of the host it came from; packets of
// other hosts are dropped.
func (h *Hub) dispatch(from *net.UDPAddr, data []byte, localNs uint64) {
	if from == nil {
		return
	}
	v4 := from.IP.To4()
	if v4 == nil {
		return
	}
	if h.followers != nil && h.followers.byIP[v4.String()] != nil {
		h.followers.dispatch(from, data, localNs)
		return
	}
	if h.master == nil {
		return
	}
	if peer := h.master.peerFor(from); peer != nil {
		h.master.mu.Lock()
		h.master.handle(peer, data, localNs, time.Now())
		h.master.mu.Unlock()
	}
}
