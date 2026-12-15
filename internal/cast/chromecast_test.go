package cast

import (
	"testing"

	ccast "github.com/vishen/go-chromecast/cast"
)

func TestChromecastStatusMapping(t *testing.T) {
	ours := &ccast.Application{AppId: defaultMediaReceiver}
	kinds := func(evs []OutputEvent) []string {
		var k []string
		for _, e := range evs {
			k = append(k, e.Kind)
		}
		return k
	}
	evs := mapStatus(ours, &ccast.Media{PlayerState: "IDLE", IdleReason: "FINISHED"}, defaultMediaReceiver)
	if len(evs) != 1 || evs[0].Kind != "ended" {
		t.Fatalf("finished: %v", kinds(evs))
	}
	evs = mapStatus(ours, &ccast.Media{PlayerState: "PLAYING", CurrentTime: 12.5}, defaultMediaReceiver)
	if len(evs) != 1 || evs[0].Kind != "position" || evs[0].PositionMs != 12500 {
		t.Fatalf("playing: %+v", evs)
	}
	evs = mapStatus(&ccast.Application{AppId: "CA5E8412", DisplayName: "Netflix"}, nil, defaultMediaReceiver)
	if len(evs) != 1 || evs[0].Kind != "takeover" {
		t.Fatalf("other app: %v", kinds(evs))
	}
	evs = mapStatus(ours, &ccast.Media{PlayerState: "IDLE", IdleReason: "ERROR"}, defaultMediaReceiver)
	if len(evs) != 1 || evs[0].Kind != "error" {
		t.Fatalf("media error: %v", kinds(evs))
	}
	if evs := mapStatus(ours, &ccast.Media{PlayerState: "BUFFERING"}, defaultMediaReceiver); len(evs) != 0 {
		t.Fatalf("buffering: %v", kinds(evs))
	}
}
