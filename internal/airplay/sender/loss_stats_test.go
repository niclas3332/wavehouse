package sender

import (
	"testing"
	"time"

	"github.com/niclas3332/wavehouse/internal/airplay/device"
	raopio "github.com/niclas3332/wavehouse/internal/airplay/io"
	"github.com/niclas3332/wavehouse/internal/audio/ring"
)

// Every packet a receiver asks for again was lost on the way (packet loss);
// one the backlog no longer holds cannot be repaired and is a gap in the
// sound. Both are counted for the diagnostics.
func TestRetransmitRequestsCountLostAndMissedPackets(t *testing.T) {
	r := newRig(t, modeTransient, device.AuthHAPTransient, true, nil)
	rb := ring.New(44100 * 2 * 4)
	rb.Push(make([]int16, 44100*2))
	r.sender.AttachRing(rb)
	r.start()
	requireLaunched(t, r)
	r.advance(500 * time.Millisecond)
	if len(r.rx.audioSeqs) < 10 || r.sender.hostIP == "" {
		t.Fatalf("no stream: %d packets, host %q", len(r.rx.audioSeqs), r.sender.hostIP)
	}
	from := raopio.Endpoint{IP: r.sender.hostIP, Port: 6001}
	sent := r.rx.audioSeqs[len(r.rx.audioSeqs)-1]

	r.sender.onControlDatagram(retransmitRequest(sent-3, 2), from) // in the backlog
	st := r.sender.Stats()
	if st.LostPackets != 2 || st.Retransmits != 2 || st.MissedPackets != 0 {
		t.Fatalf("after a served request: lost %d, retransmitted %d, missed %d", st.LostPackets, st.Retransmits, st.MissedPackets)
	}

	r.sender.onControlDatagram(retransmitRequest(sent+100, 3), from) // never sent: not in the backlog
	st = r.sender.Stats()
	if st.LostPackets != 5 || st.Retransmits != 2 || st.MissedPackets != 3 {
		t.Fatalf("after an unserved request: lost %d, retransmitted %d, missed %d", st.LostPackets, st.Retransmits, st.MissedPackets)
	}

	// 40 asked, over the burst cap of 32: sent-10…sent (11) are served,
	// sent+1…sent+21 (21) were never sent, the 8 over the cap are not served
	r.sender.onControlDatagram(retransmitRequest(sent-10, 40), from)
	st = r.sender.Stats()
	if st.LostPackets != 45 || st.Retransmits != 13 || st.MissedPackets != 32 {
		t.Fatalf("after a request over the cap: lost %d, retransmitted %d, missed %d", st.LostPackets, st.Retransmits, st.MissedPackets)
	}

	// a request from another address is no loss of this stream
	r.sender.onControlDatagram(retransmitRequest(sent-3, 2), raopio.Endpoint{IP: "10.9.9.9", Port: 6001})
	if got := r.sender.Stats().LostPackets; got != 45 {
		t.Fatalf("a foreign request counted: lost %d", got)
	}
}
