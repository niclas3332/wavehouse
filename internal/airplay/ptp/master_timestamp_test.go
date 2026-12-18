package ptp

import (
	"math/rand/v2"
	"net"
	"slices"
	"testing"
	"time"
)

// A stereo pair takes its time from this master: each HomePod measures its
// path delay from the receive time the master puts into the Delay_Resp. A
// receive time stamped late, and late by a different amount each time, makes
// both HomePods see a clock that jumps by milliseconds; they keep correcting
// and every correction is a crack in the sound. The stamp must be the time the
// request arrived, within a fraction of a millisecond.
func TestMasterStampsDelayRequestsOnArrival(t *testing.T) {
	// the peer sends from the PTP event port and gets answers on the general port
	peerEvent, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4zero, Port: eventPort})
	if err != nil {
		t.Skipf("event port %d unavailable: %v", eventPort, err)
	}
	defer peerEvent.Close()
	peerGeneral, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4zero, Port: generalPort})
	if err != nil {
		t.Skipf("general port %d unavailable: %v", generalPort, err)
	}
	defer peerGeneral.Close()
	event, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	general, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	peerIP := net.ParseIP("127.0.0.1").To4()
	m := &Master{clockID: 0x0123456789abcdef, event: event, general: general,
		peers: map[string]*masterPeer{peerIP.String(): {ip: peerIP}},
		stop:  make(chan struct{}), done: make(chan struct{})}
	m.Start()
	defer m.Stop()

	masterEvent := event.LocalAddr().(*net.UDPAddr)
	buf := make([]byte, 256)
	var errs []time.Duration
	for i := range 100 {
		time.Sleep(time.Duration(rand.IntN(9000)+1000) * time.Microsecond) // at random points of the loop
		seq := uint16(1000 + i)
		request := header(1, 44, 0x9999, seq, 0x0408, -3)
		sentAt := time.Now()
		if _, err := peerEvent.WriteToUDP(request, masterEvent); err != nil {
			t.Fatal(err)
		}
		deadline := time.Now().Add(time.Second)
		for {
			_ = peerGeneral.SetReadDeadline(deadline)
			n, _, err := peerGeneral.ReadFromUDP(buf)
			if err != nil {
				t.Fatalf("no delay response to request %d: %v", i, err)
			}
			resp := buf[:n]
			// a Delay_Resp (9) to this request; Sync follow-ups and announces pass by
			if n < 54 || resp[0]&0x0f != 9 || resp[30] != byte(seq>>8) || resp[31] != byte(seq) {
				continue
			}
			stamped, ok := readTimestamp(resp[34:44])
			if !ok {
				t.Fatalf("bad timestamp in response %d", i)
			}
			errs = append(errs, time.Duration(int64(stamped)-sentAt.UnixNano()))
			break
		}
	}
	slices.Sort(errs)
	p50, p95, worst := errs[len(errs)/2], errs[len(errs)*95/100], errs[len(errs)-1]
	t.Logf("receive stamp after the send: median %v, p95 %v, worst %v", p50, p95, worst)
	if p95 > 300*time.Microsecond {
		t.Errorf("delay requests are stamped up to %v (p95) after they arrived; HomePods see a clock that jumps", p95)
	}
}
