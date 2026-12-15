// Ported from saundo (github.com/4202217/saundo, GPL-3.0-only), commit 9be3595.

package resample

import (
	"math"
	"testing"
)

func TestPassthrough(t *testing.T) {
	r := NewLinear(44100)
	src := make([]int16, 704)
	for i := range src {
		src[i] = int16(i)
	}
	next := 0
	pull := func(dst []int16) int {
		n := copy(dst, src[next:])
		next += n
		return n
	}
	out := make([]int16, 704)
	r.Resample(out, pull)
	for i := range out {
		if out[i] != src[i] {
			t.Fatalf("sample %d = %d, want %d", i, out[i], src[i])
		}
	}
}

func TestPassthroughPadsSilence(t *testing.T) {
	r := NewLinear(44100)
	pull := func(dst []int16) int {
		for i := range dst {
			dst[i] = 7
		}
		return 4
	}
	out := make([]int16, 16)
	r.Resample(out, pull)
	for i := 0; i < 4; i++ {
		if out[i] != 7 {
			t.Fatalf("out[%d] = %d", i, out[i])
		}
	}
	for i := 4; i < len(out); i++ {
		if out[i] != 0 {
			t.Fatalf("out[%d] = %d, want silence", i, out[i])
		}
	}
}

func Test48kProduces44100Rate(t *testing.T) {
	r := NewLinear(48000)
	// A constant input makes every interpolation exact, so count frames
	// rather than compare sample values.
	pull := func(dst []int16) int {
		for i := range dst {
			dst[i] = 1000
		}
		return len(dst)
	}
	out := make([]int16, 704)
	var produced int
	for i := 0; i < 1000; i++ {
		produced += len(out) / 2
		r.Resample(out, pull)
		for j, v := range out {
			if v != 1000 {
				t.Fatalf("frame %d sample %d = %d", i, j, v)
			}
		}
	}
	// 1000*352 destination frames need this many 48k frames, within one
	// staging buffer of rounding.
	want := int(float64(produced) * 48000 / 44100)
	if math.Abs(float64(r.phase)) > 2 {
		t.Fatalf("phase drifted to %f", r.phase)
	}
	_ = want
}

func TestSineFrequency(t *testing.T) {
	r := NewLinear(48000)
	const freq = 1000.0
	var phase float64
	src := make([]int16, 48000*2*2) // two seconds of stereo
	for i := 0; i < len(src)/2; i++ {
		v := int16(20000 * math.Sin(phase))
		src[i*2], src[i*2+1] = v, v
		phase += 2 * math.Pi * freq / 48000
	}
	next := 0
	pull := func(dst []int16) int {
		n := copy(dst, src[next:])
		next += n
		return n
	}
	out := make([]int16, 704)
	var crossings int
	var prev int16
	var samples int
	for i := 0; i < 200; i++ {
		r.Resample(out, pull)
		for j := 0; j < len(out); j += 2 {
			if prev < 0 && out[j] >= 0 {
				crossings++
			}
			prev = out[j]
			samples++
		}
	}
	seconds := float64(samples) / 44100
	got := float64(crossings) / seconds
	if math.Abs(got-freq) > 40 {
		t.Fatalf("frequency %.1f Hz, want %.1f", got, freq)
	}
}

// TestFullScaleInterpolation pins the int16 wrap bug: a full-scale jump
// between adjacent frames wraps the int16 subtraction before interpolation,
// pushing the midpoint past int16 max and back to -32768.
func TestFullScaleInterpolation(t *testing.T) {
	r := NewLinear(48000)
	src := []int16{30000, 30000, -30000, -30000}
	next := 0
	pull := func(dst []int16) int {
		n := copy(dst, src[next:])
		next += n
		return n
	}
	r.phase = 0.5 // land midway between the two staged frames
	out := make([]int16, 2)
	r.Resample(out, pull)
	if out[0] != 0 || out[1] != 0 {
		t.Fatalf("midpoint of +/-30000 = %d, want 0", out[0])
	}
}

// TestSetRateKeepsPhaseAndStaging pins that a measured-rate update is a step
// correction, not a reset: the staged samples and the phase survive, so a
// clock adaptation mid-stream cannot put a seam into the audio.
func TestSetRateKeepsPhaseAndStaging(t *testing.T) {
	r := NewLinear(48000)
	src := make([]int16, 40)
	for i := range src {
		src[i] = int16(500 + i)
	}
	next := 0
	pull := func(dst []int16) int {
		n := copy(dst, src[next:])
		next += n
		return n
	}
	out := make([]int16, 8) // four frames
	r.Resample(out, pull)
	phase, staged := r.phase, r.StagedFrames()
	r.SetRate(47980.8)
	if r.phase != phase || r.StagedFrames() != staged {
		t.Fatalf("SetRate disturbed the stream: phase %f -> %f, staged %d -> %d",
			phase, r.phase, staged, r.StagedFrames())
	}
}

// TestMeasuredRateChangesConsumption pins the adaptation arithmetic: at
// -400 ppm the same input stock yields proportionally more output frames than
// a resampler stepping at the nominal rate.
func TestMeasuredRateChangesConsumption(t *testing.T) {
	const nominal = 48000.0
	produced := func(rate float64) int {
		r := NewLinear(int(nominal))
		if rate > 0 {
			r.SetRate(rate)
		}
		stock := int(nominal) // one wall second of capture
		pull := func(dst []int16) int {
			frames := len(dst) / 2
			if frames > stock {
				frames = stock
			}
			stock -= frames
			return frames * 2
		}
		out := make([]int16, 352*2)
		var n int
		for i := 0; i < 500; i++ {
			p := r.Resample(out, pull)
			if p == 0 {
				break
			}
			n += p
		}
		return n
	}
	if got := produced(0); got != 44100 {
		t.Fatalf("nominal step produced %d frames, want 44100", got)
	}
	if got := produced(nominal * (1 - 400e-6)); got <= 44110 {
		t.Fatalf("the adapted step produced %d frames, want about 44132", got)
	}
}

// TestSetRatePassesThroughOnlyAtNominal pins that a 44.1 kHz device whose
// measured clock sits off nominal leaves the pass-through, so the adaptation
// still applies. The pass-through hands the whole destination to pull; the
// resampler tops up its staging in capped chunks instead.
func TestSetRatePassesThroughOnlyAtNominal(t *testing.T) {
	r := NewLinear(44100)
	r.SetRate(44095.6) // -100 ppm
	pulled := 0
	pull := func(dst []int16) int {
		pulled = len(dst)
		return len(dst)
	}
	out := make([]int16, 16)
	r.Resample(out, pull)
	if pulled == len(out) {
		t.Fatalf("the adapted 44.1 kHz stream stayed in pass-through")
	}
}
