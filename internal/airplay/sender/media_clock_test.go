// Ported from saundo (github.com/4202217/saundo, GPL-3.0-only), commit 9be3595.

package sender

import (
	"testing"
	"time"
)

// skewedClock is a receiver PTP clock that runs ppm slower than local time.
// Its time base is the receiver's own epoch, like a HomePod's boot-relative
// PTP clock.
type skewedClock struct {
	ppm  float64
	base int64
}

func (c *skewedClock) ClockID() uint64 { return 42 }
func (c *skewedClock) Ready() bool     { return true }
func (c *skewedClock) Activate()       {}

func (c *skewedClock) Timeline(localUnixNs uint64) (uint64, uint64, bool) {
	d := int64(localUnixNs) - c.base
	return 42, uint64(int64(localUnixNs) + int64(float64(d)*(-c.ppm*1e-6))), true
}

// flakyClock drops the timeline on demand, like a follower between an
// Announce reset and its next fresh exchange.
type flakyClock struct {
	skewedClock
	down bool
}

func (c *flakyClock) Timeline(localUnixNs uint64) (uint64, uint64, bool) {
	if c.down {
		return 0, 0, false
	}
	return c.skewedClock.Timeline(localUnixNs)
}

// TestMediaClockFollowsTheReceiverRate pins the rate: a receiver clock running
// 44 ppm slow must advance the media timeline 44 ppm slower than local time.
func TestMediaClockFollowsTheReceiverRate(t *testing.T) {
	base := time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC)
	clock := &skewedClock{ppm: 44, base: base.UnixNano()}
	var c mediaClock

	got := c.elapsedFrames(base.Add(time.Minute), base, clock)
	want := float64(60*raopRate) * (1 - 44e-6)
	if diff := float64(got) - want; diff < -2 || diff > 2 {
		t.Fatalf("media frames after one minute = %d, want %.1f (44 ppm slow)", got, want)
	}
}

// TestPacerFollowsTheReceiverRate pins the pacer end to end: with a receiver
// clock 5000 ppm slow over ten seconds, the stream must send 5000 ppm fewer
// frames than the local clock alone would. A 5000 ppm test skew makes the
// gap a few packets wide, so the packet-quantised frame count cannot hide it.
func TestPacerFollowsTheReceiverRate(t *testing.T) {
	base := time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC)
	now := base
	s := New(&audioRecordIO{}, Events{}, nil)
	s.SetClock(func() time.Time { return now })
	s.clockStart = base
	s.ptpClock = &skewedClock{ppm: 5000, base: base.UnixNano()}

	for now.Before(base.Add(10 * time.Second)) {
		now = now.Add(8 * time.Millisecond)
		s.onPacerTick()
	}
	want := uint64(float64(10*raopRate) * (1 - 5000e-6))
	if got := s.framesSent; got > want || got+framesPerPacket < want {
		t.Fatalf("framesSent = %d, want within one packet below %d (receiver rate)", got, want)
	}
}

// TestMediaClockKeepsTheTimelineThroughATimelineOutage pins the fallback: a
// follower without a fresh timeline keeps pacing at the last measured offset
// and a late first anchor must not move the timeline by the anchor delay.
func TestMediaClockKeepsTheTimelineThroughATimelineOutage(t *testing.T) {
	base := time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC)
	// A 10000 ppm test skew makes the two rates a few packets apart per
	// phase; the packet-quantised frame count cannot hide the difference.
	clock := &flakyClock{skewedClock: skewedClock{ppm: 10000, base: base.UnixNano()}}
	clock.down = true
	now := base
	s := New(&audioRecordIO{}, Events{}, nil)
	s.SetClock(func() time.Time { return now })
	s.clockStart = base
	s.ptpClock = clock

	advance := func(d time.Duration) uint64 {
		start := s.framesSent
		end := now.Add(d)
		for now.Before(end) {
			now = now.Add(8 * time.Millisecond)
			s.onPacerTick()
		}
		return s.framesSent - start
	}
	check := func(name string, got, want uint64) {
		t.Helper()
		if got+framesPerPacket < want || got > want+framesPerPacket {
			t.Fatalf("%s frames = %d, want %d within one packet", name, got, want)
		}
	}

	// No timeline at the epoch: the pacer runs on local time.
	check("before the first anchor", advance(2*time.Second), 2*raopRate)
	// The first fresh timeline anchors without moving the elapsed timeline.
	clock.down = false
	check("after the first anchor", advance(2*time.Second), uint64(float64(2*raopRate)*(1-10000e-6)))
	// A later outage keeps the last measured offset instead of snapping back
	// to local time in a way that would jump the timeline.
	clock.down = true
	check("during the outage", advance(2*time.Second), 2*raopRate)
}

// runCushionLoop simulates the capture cushion for one second at a time:
// delivery frames arrive, the receiver-paced stream consumes them through the
// resampler, and every ten seconds the controller steers the content rate. It
// returns the cushion range and the settled rate in ppm.
func runCushionLoop(receiverPPM, deliveryPPM float64, seconds int) (minC, maxC float64, settledPPM float64) {
	const nominal = 48000.0
	var c mediaClock
	cushion := 1634.0 // the start cushion minus the prefill packets
	delivery := nominal * (1 + deliveryPPM*1e-6)
	receiver := 1 + receiverPPM*1e-6
	now := time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC)
	minC, maxC = cushion, cushion
	for elapsed := 0; elapsed < seconds; elapsed++ {
		now = now.Add(time.Second)
		cushion += delivery - receiver*c.contentRate(nominal)
		if cushion < minC {
			minC = cushion
		}
		if cushion > maxC {
			maxC = cushion
		}
		if elapsed%10 == 0 {
			c.steerCushion(now, int(cushion), 2400) // the 50 ms start cushion at 48 kHz
		}
	}
	return minC, maxC, (c.contentRate(nominal)/nominal - 1) * 1e6
}

// TestPacerWaitsOnABackwardTimeline pins the underflow fix: a receiver
// timeline that steps backward (a PTP offset estimate jump on a congested
// network) leaves the pacer ahead of its target. The uint64 gap would
// underflow into a huge "cannot keep up" lag and pollute the late-tick
// counter; the pacer must simply wait for the target instead.
func TestPacerWaitsOnABackwardTimeline(t *testing.T) {
	base := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	now := base.Add(time.Second) // the media timeline is 44100 frames in
	s := New(&audioRecordIO{}, Events{}, nil)
	s.SetClock(func() time.Time { return now })
	s.clockStart = base
	s.state = StateStreaming
	s.framesSent = 44100 + 500 // half a packet ahead after a backward step

	s.onPacerTick()

	if s.lateTicks != 0 {
		t.Fatalf("late ticks = %d, want 0: a backward timeline step is not the host falling behind", s.lateTicks)
	}
	if s.pacerLagFrames != 0 || s.pacerLagStreak != 0 {
		t.Fatalf("pacer lag = %d frames after %d ticks, want clean", s.pacerLagFrames, s.pacerLagStreak)
	}
	if s.framesSent != 44100+500 {
		t.Fatalf("framesSent = %d, want unchanged (the pacer waits for the target)", s.framesSent)
	}
}

// TestCushionLoopHoldsAReceiverRateSkew pins the second half of the receiver
// clock fix: pacing a 37 ppm faster receiver against an exact capture stream
// would drain the 50 ms cushion in about 22 minutes, so the content rate must
// settle 37 ppm low and hold the cushion over a four-hour run.
func TestCushionLoopHoldsAReceiverRateSkew(t *testing.T) {
	minC, maxC, ppm := runCushionLoop(37, 0, 4*3600)
	if minC < 1500 || maxC > 2900 {
		t.Fatalf("cushion ranged %.0f..%.0f frames over four hours, want inside 1500..2900", minC, maxC)
	}
	if ppm > -34 || ppm < -40 {
		t.Fatalf("settled content rate = %.1f ppm, want -37 ppm", ppm)
	}
}

// TestCushionLoopFixesACaptureRateSkew pins the other side: a capture device
// running 56 ppm fast (the 2026-11-22 HDMI endpoint) needs the content rate
// raised, not lowered, and the cushion must hold while it learns.
func TestCushionLoopFixesACaptureRateSkew(t *testing.T) {
	minC, maxC, ppm := runCushionLoop(0, 56, 4*3600)
	if minC < 1500 || maxC > 2900 {
		t.Fatalf("cushion ranged %.0f..%.0f frames over four hours, want inside 1500..2900", minC, maxC)
	}
	if ppm < 53 || ppm > 59 {
		t.Fatalf("settled content rate = %.1f ppm, want 56 ppm", ppm)
	}
}

// TestCushionLoopLeavesAAlignedStreamAlone pins the no-op equilibrium: a
// capture stream that matches the output rate returns the correction to zero
// once the cushion reaches target, so a 44.1 kHz input returns to the
// resampler's pass-through path.
func TestCushionLoopLeavesAAlignedStreamAlone(t *testing.T) {
	_, _, ppm := runCushionLoop(0, 0, 3600)
	if ppm > 0.5 || ppm < -0.5 {
		t.Fatalf("settled content rate = %.2f ppm, want 0", ppm)
	}
}
