package ptp

import (
	"net"
	"testing"
	"time"
)

// newTestHub binds ephemeral ports; a running app holds 319/320.
func newTestHub(t *testing.T, followers, masters []string) *Hub {
	t.Helper()
	h, err := newHub(followers, masters, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Stop)
	return h
}

// One socket pair serves a single HomePod (wavehouse follows its clock) and a
// stereo pair (wavehouse is its clock): each host gets the clock of its role.
func TestHubClockPerRole(t *testing.T) {
	h := newTestHub(t, []string{"192.0.2.10"}, []string{"127.0.0.1", "192.0.2.21"})
	if _, ok := h.ClockFor("192.0.2.10").(*Follower); !ok {
		t.Fatalf("single HomePod clock %T, want *Follower", h.ClockFor("192.0.2.10"))
	}
	if _, ok := h.ClockFor("192.0.2.21").(*PeerClock); !ok {
		t.Fatalf("pair member clock %T, want *PeerClock", h.ClockFor("192.0.2.21"))
	}
	if c := h.ClockFor("192.0.2.99"); c != nil {
		t.Fatalf("unknown host has clock %T", c)
	}
}

// Packets go to the role of the host they came from.
func TestHubRoutesBySource(t *testing.T) {
	h := newTestHub(t, []string{"192.0.2.10"}, []string{"127.0.0.1"})
	follower := h.ClockFor("192.0.2.10").(*Follower)
	follower.Activate() // the sender does this at SETPEERS
	syncPacket, followUp := syncFrom(0x77, 1, time.Now().UnixNano(), 0)
	h.dispatch(&net.UDPAddr{IP: net.ParseIP("192.0.2.10").To4(), Port: eventPort}, syncPacket, uint64(time.Now().UnixNano()))
	h.dispatch(&net.UDPAddr{IP: net.ParseIP("192.0.2.10").To4(), Port: generalPort}, followUp, uint64(time.Now().UnixNano()))
	reached := func() uint64 { st := follower.Stats(); return st.Received + st.Rejected }
	if got := reached(); got != 2 {
		t.Fatalf("%d packets reached the follower, want 2", got)
	}

	request := header(2, 54, 0x9999, 7, 0x0408, -3)
	h.dispatch(&net.UDPAddr{IP: net.ParseIP("127.0.0.1").To4(), Port: eventPort}, request, uint64(time.Now().UnixNano()))
	peer := h.master.peers["127.0.0.1"]
	h.master.mu.Lock()
	exchanges := peer.exchanges
	h.master.mu.Unlock()
	if exchanges != 1 {
		t.Fatalf("master exchanges with the pair member %d, want 1", exchanges)
	}
	if got := reached(); got != 2 {
		t.Fatalf("the pair member's packet reached the follower (%d packets)", got)
	}

	// a packet of a host in no role is dropped
	h.dispatch(&net.UDPAddr{IP: net.ParseIP("192.0.2.99").To4(), Port: eventPort}, syncPacket, 1)
}

// A host cannot be in both roles, and a hub needs at least one host.
func TestHubValidation(t *testing.T) {
	if _, err := newHub([]string{"192.0.2.10"}, []string{"192.0.2.10"}, 0, 0); err == nil {
		t.Fatal("a host in both roles was accepted")
	}
	if _, err := newHub(nil, nil, 0, 0); err == nil {
		t.Fatal("a hub without hosts was accepted")
	}
}

// Followers only or master only work too, so one code path serves every mix.
func TestHubSingleRole(t *testing.T) {
	if h := newTestHub(t, []string{"192.0.2.10"}, nil); h.master != nil || h.followers == nil {
		t.Fatal("followers-only hub built a master")
	}
	if h := newTestHub(t, nil, []string{"192.0.2.20"}); h.followers != nil || h.master == nil {
		t.Fatal("master-only hub built followers")
	}
}
