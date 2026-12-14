package audio

import "testing"

func TestParseSilence(t *testing.T) {
	log := `[silencedetect @ 0x1] silence_start: 0
[silencedetect @ 0x1] silence_end: 2.004 | silence_duration: 2.004
[silencedetect @ 0x1] silence_start: 60.5
[silencedetect @ 0x1] silence_end: 61.5 | silence_duration: 1
[silencedetect @ 0x1] silence_start: 177.001
[silencedetect @ 0x1] silence_end: 180 | silence_duration: 2.999`
	got := parseSilence(log, 180_000)
	// start and end are cut (with 100 ms kept), the pause in the middle stays
	if got.StartMs != 1904 || got.EndMs != 177101 {
		t.Errorf("got %+v, want {StartMs:1904 EndMs:177101}", got)
	}
}
