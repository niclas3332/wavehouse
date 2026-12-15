// Ported from saundo (github.com/4202217/saundo, GPL-3.0-only), commit 9be3595.

package sender

import "time"

// mediaClock is the clock whose rate the RTP timeline advances at. With a
// receiver PTP clock it follows that receiver's clock: a host crystal and a
// HomePod crystal commonly differ by tens of ppm, and a timeline paced by the
// local clock makes the receiver's realtime jitter buffer fill or drain until
// it glitches (measured 2026-11-27: 44 ppm, static after 30-60 minutes). With
// no clock the local monotonic rate stays, which NTP receivers follow and
// which a PTP master session's receivers are slaved to.
//
// The resampler correction below is the other half: it holds the capture
// cushion, so every member of a cohort consumes the capture stream at the
// same rate even when each follows its own receiver clock. That keeps a
// combo's channels content-aligned while each receiver's buffer stays level.
//
// The mediaClock is owned by one sender and driven on the engine goroutine.
// The PTP clock it holds is safe for concurrent use.
type mediaClock struct {
	ptp      PTPClock
	epoch    time.Time
	base     int64 // media nanoseconds at the epoch
	offset   int64 // last good PTP - local, nanoseconds
	anchored bool
	// corrPPM is the resampler correction that keeps the capture cushion
	// stable. A receiver clock faster than the capture clock consumes input
	// frames faster than they arrive, so without it the start cushion drains
	// in tens of minutes; a capture clock off nominal needs the same fix.
	corrPPM      float64
	corrIntegral float64
	cushionAt    time.Time
	// saturated reports whether the last steer clamped the correction at the
	// rail: the loop has no authority left, so a capture deficit beyond it
	// drains the cushion into pads.
	saturated bool
}

// elapsedFrames is the number of 44.1 kHz media frames since epoch, and zero
// before it. Without a receiver clock it is the local monotonic duration; with
// one it is the elapsed receiver time, so the pacer's frame target tracks the
// clock the receiver renders with. A PTP outage keeps the last measured offset
// instead of snapping back to the local rate.
func (c *mediaClock) elapsedFrames(t time.Time, epoch time.Time, ptp PTPClock) uint64 {
	if ptp != c.ptp {
		c.ptp, c.anchored = ptp, false
	}
	if epoch.IsZero() || t.Before(epoch) {
		return 0
	}
	if epoch != c.epoch {
		c.begin(epoch)
	}
	local := t.UnixNano()
	localElapsed := int64(t.Sub(epoch))
	if c.ptp == nil {
		return framesFromNs(localElapsed)
	}
	if !c.anchored {
		// The clock should be ready at the epoch: the stream SETUP waits for
		// it. If it is not, anchor on the first usable sample without moving
		// the timeline off the local elapsed time.
		_, net, ok := c.ptp.Timeline(uint64(local))
		if !ok {
			return framesFromNs(localElapsed)
		}
		c.base = int64(net) - localElapsed
		c.offset = int64(net) - local
		c.anchored = true
		return framesFromNs(localElapsed)
	}
	if _, net, ok := c.ptp.Timeline(uint64(local)); ok {
		c.offset = int64(net) - local
		return framesFromNs(int64(net) - c.base)
	}
	return framesFromNs(local + c.offset - c.base)
}

// begin anchors the timeline at the shared start epoch.
func (c *mediaClock) begin(epoch time.Time) {
	c.epoch = epoch
	c.anchored = false
	if c.ptp == nil {
		return
	}
	if _, net, ok := c.ptp.Timeline(uint64(epoch.UnixNano())); ok {
		c.base = int64(net)
		c.offset = int64(net) - epoch.UnixNano()
		c.anchored = true
	}
}

// The cushion loop steers the resampler rate so the capture cushion (the
// resampler staging plus the ring) holds at the start cushion. It is a
// parallel PI: the integral term settles the correction exactly at the rate
// the capture stream and the receiver clock need, and the proportional term
// damps the loop against the packet-scale noise in one sample. A pure
// proportional loop would tie the cushion level to the size of the
// correction, and a large correction would sag the cushion into starvation.
const (
	cushionSteerEvery = 10 * time.Second
	// cushionKp is ppm of correction per frame of cushion error (damping).
	cushionKp = 0.2
	// cushionKi is ppm of correction per frame of error per interval, so a
	// 37 ppm rate error settles the correction within a few minutes.
	cushionKi = 0.05
	// cushionMaxPPM bounds the correction: a broken measurement or a wild
	// device cannot run the content rate away from the capture rate.
	cushionMaxPPM = 500
)

func clampCushionPPM(ppm float64) float64 {
	if ppm > cushionMaxPPM {
		return cushionMaxPPM
	}
	if ppm < -cushionMaxPPM {
		return -cushionMaxPPM
	}
	return ppm
}

// steerCushion slowly corrects the content rate so the capture cushion holds
// at target: pacing the output at a receiver clock faster than the capture
// clock would otherwise drain the start cushion, and a capture device off
// nominal needs the same correction. The first sample after a session start or
// a resume only starts the interval, so a prefill or trim transient is not
// mistaken for a rate error.
func (c *mediaClock) steerCushion(now time.Time, frames, target int) {
	if c.cushionAt.IsZero() {
		c.cushionAt = now
		return
	}
	if now.Sub(c.cushionAt) < cushionSteerEvery {
		return
	}
	c.cushionAt = now
	e := float64(frames - target)
	c.corrIntegral = clampCushionPPM(c.corrIntegral + cushionKi*e)
	c.corrPPM = clampCushionPPM(cushionKp*e + c.corrIntegral)
	c.saturated = c.corrPPM >= cushionMaxPPM || c.corrPPM <= -cushionMaxPPM
}

// holdCushion makes the next sample start a fresh interval. A resume trims the
// ring to the start cushion again, so the level the stream settles at is the
// same one the session started with.
func (c *mediaClock) holdCushion() {
	c.cushionAt = time.Time{}
}

// contentRate is the effective source rate the resampler steps at: the nominal
// rate plus the cushion correction, within the correction bound.
func (c *mediaClock) contentRate(nominal float64) float64 {
	return nominal * (1 + clampCushionPPM(c.corrPPM)*1e-6)
}

// correctionPPM reports the cushion controller's current content-rate
// correction, for diagnostics.
func (c *mediaClock) correctionPPM() float64 { return c.corrPPM }

// framesFromNs converts nanoseconds to 44.1 kHz frames. The split keeps the
// multiply inside uint64: whole seconds times 44100 overflows only after
// millions of years, where the un-split nanosecond product wrapped after 4.84
// days.
func framesFromNs(ns int64) uint64 {
	if ns <= 0 {
		return 0
	}
	whole := uint64(ns) / uint64(time.Second)
	frac := uint64(ns) % uint64(time.Second)
	return whole*raopRate + frac*raopRate/1_000_000_000
}
