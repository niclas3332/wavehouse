package library

import "testing"

func TestNextAuto(t *testing.T) {
	cases := []struct {
		name            string
		n, index        int
		repeat          string
		wantIndex       int
		wantPlay, wantR bool
	}{
		{"next song", 3, 0, "off", 1, true, false},
		{"end stops", 3, 2, "off", 0, false, false},
		{"end repeat all", 3, 2, "all", 0, true, false},
		{"repeat one", 3, 1, "one", 1, true, true},
		{"one song", 1, 0, "off", 0, false, false},
		{"one song repeat all", 1, 0, "all", 0, true, false},
		{"end of window", 5000, 4999, "off", 0, false, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p := &PlayerState{Queue: make([]string, c.n), Index: c.index, Repeat: c.repeat, Playing: true}
			i, play, restart := NextAuto(p)
			if i != c.wantIndex || play != c.wantPlay || restart != c.wantR {
				t.Fatalf("NextAuto = (%d, %v, %v), want (%d, %v, %v)", i, play, restart, c.wantIndex, c.wantPlay, c.wantR)
			}
		})
	}
}

func TestIsCastDevice(t *testing.T) {
	if !IsCastDevice("cast-ap-aabbccddeeff") || !IsCastDevice("cast-cc-1234") || IsCastDevice("d-1234567890") || IsCastDevice("") {
		t.Fatal("IsCastDevice is wrong")
	}
}
