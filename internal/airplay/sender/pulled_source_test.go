package sender

import (
	"testing"
	"time"

	"github.com/niclas3332/wavehouse/internal/airplay/device"
	"github.com/niclas3332/wavehouse/internal/audio/ring"
)

// wavehouse decodes a file faster than realtime and tops the ring up to a
// fixed level (internal/cast feeder: 100 ms in 20 ms chunks). The cushion is
// then set by the feeder, not by the rate the receiver consumes at, so the
// sender, told so by SetPulledSource, must pass the samples through
// unchanged: a rate correction only resamples the music (linear
// interpolation, a dropped sample every few thousand) and is heard as a
// regular crackle.
func TestPulledSourcePassesSamplesUnchanged(t *testing.T) {
	r := newRig(t, modeTransient, device.AuthHAPTransient, true, nil)
	rb := ring.New(44100 * 2 * 4)
	r.sender.AttachRing(rb)
	r.sender.SetPulledSource(true)

	const level, chunk = 4410, 882 // frames: the feeder's target and chunk
	next := int16(1)
	feed := func() {
		for rb.Available()/2 < level {
			buf := make([]int16, chunk*2)
			for i := 0; i < chunk; i++ {
				buf[2*i], buf[2*i+1] = next, -next
				next++
				if next > 30000 {
					next = 1
				}
			}
			rb.Push(buf)
		}
	}
	feed()
	r.start()
	requireLaunched(t, r)
	for range 60 * 200 { // 60 s in 5 ms steps, the feeder's poll interval
		feed()
		r.advance(5 * time.Millisecond)
	}

	if st := r.sender.Stats(); st.CushionCorrPPM != 0 {
		t.Errorf("content rate corrected by %.0f ppm (saturated %v, cushion %d frames)",
			st.CushionCorrPPM, st.CushionSat, st.CushionFrames)
	}
	frames := r.rx.audioFrames
	start := 0
	for start < len(frames) && frames[start] == 0 { // silence before the first fill
		start += 2
	}
	bad := 0
	for i := start + 2; i+1 < len(frames); i += 2 {
		want := frames[i-2] + 1
		if want > 30000 {
			want = 1
		}
		if frames[i] != want || frames[i+1] != -frames[i] {
			if bad < 3 {
				t.Errorf("frame %d: got %d/%d after %d, want %d/%d", (i-start)/2, frames[i], frames[i+1], frames[i-2], want, -want)
			}
			bad++
		}
	}
	if bad > 0 {
		t.Errorf("%d of %d frames changed", bad, (len(frames)-start)/2)
	}
	if got := (len(frames) - start) / 2; got < 44100*59 {
		t.Errorf("only %d frames arrived in 60 s", got)
	}
}
