package audio

import (
	"math/rand"
	"testing"
)

func beatsAt(bpm float64, n int, jitter float64, r *rand.Rand) []float64 {
	out := make([]float64, n)
	for i := range out {
		out[i] = 1 + float64(i)*60/bpm + (r.Float64()-0.5)*2*jitter
	}
	return out
}

func TestTempoFromBeats(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	for _, want := range []float64{93, 128, 174} {
		beats := beatsAt(want, 120, 0.006, r) // ±6 ms like aubio's time steps
		// a few missed or extra beats
		beats = append(beats[:40], beats[41:]...)
		got := tempoFromBeats(beats)
		if got < want-0.5 || got > want+0.5 {
			t.Errorf("%v bpm: got %v", want, got)
		}
	}
	if got := tempoFromBeats([]float64{1, 2, 3}); got != 0 {
		t.Errorf("too few beats: got %v", got)
	}
	// no steady beat: random times
	var random []float64
	x := 0.0
	for range 60 {
		x += 0.1 + r.Float64()*2
		random = append(random, x)
	}
	if got := tempoFromBeats(random); got != 0 {
		t.Errorf("random: got %v", got)
	}
}
