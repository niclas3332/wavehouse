package audio

import (
	"context"
	"fmt"
	"math"
	"os/exec"
	"slices"
	"strconv"
	"strings"
)

// Tempo finds the beats per minute of a file with aubiotrack. 0: no steady
// beat found. Errors when aubiotrack is not set or fails.
func (t *Tool) Tempo(ctx context.Context, path string) (float64, error) {
	if t.Aubiotrack == "" {
		return 0, fmt.Errorf("aubiotrack is not installed")
	}
	out, err := exec.CommandContext(ctx, t.Aubiotrack, "-i", path).Output()
	if err != nil {
		return 0, fmt.Errorf("aubiotrack: %w", exitErr(err))
	}
	var beats []float64
	for _, line := range strings.Split(string(out), "\n") {
		if v, err := strconv.ParseFloat(strings.TrimSpace(line), 64); err == nil {
			beats = append(beats, v)
		}
	}
	return tempoFromBeats(beats), nil
}

// tempoFromBeats turns beat times (seconds) into BPM: the mean of the
// intervals within 10 % of the median interval (rounded to 0.1). The median
// alone is too coarse (aubio's time steps are about 12 ms).
func tempoFromBeats(beats []float64) float64 {
	if len(beats) < 9 {
		return 0
	}
	iv := make([]float64, 0, len(beats)-1)
	for i := 1; i < len(beats); i++ {
		if d := beats[i] - beats[i-1]; d > 0 {
			iv = append(iv, d)
		}
	}
	if len(iv) < 8 {
		return 0
	}
	slices.Sort(iv)
	med := iv[len(iv)/2]
	var sum float64
	n := 0
	for _, d := range iv {
		if d > med*0.9 && d < med*1.1 {
			sum += d
			n++
		}
	}
	if n < len(iv)/2 { // no steady beat
		return 0
	}
	bpm := 60 / (sum / float64(n))
	if bpm < 30 || bpm > 300 {
		return 0
	}
	return math.Round(bpm*10) / 10
}
