package cast

import (
	"context"
	"io"
	"log/slog"
	"maps"
	"testing"
	"time"

	"github.com/niclas3332/wavehouse/internal/airplay/device"
	raopio "github.com/niclas3332/wavehouse/internal/airplay/io"
	"github.com/niclas3332/wavehouse/internal/airplay/sender"
	"github.com/niclas3332/wavehouse/internal/audio/ring"
	"github.com/niclas3332/wavehouse/internal/library"
)

type groupLog struct {
	launchLog
	dropped []string
	volumes []float64
	latency []int
	starts  []int
	levels  []map[string]float64 // speaker volumes reported by the group
}

// newTestGroup builds a group of two speakers, "Küche" (10.0.0.5) and the
// pair "Gay + Hetero" (10.0.0.1, 10.0.0.2), each played by one fake.
func newTestGroup(t *testing.T) (*groupSender, []*fakeSender, *ring.Fanout, *groupLog) {
	t.Helper()
	log := &groupLog{}
	fakes := []*fakeSender{{}, {}}
	fan := ring.NewFanout()
	hosts := [][]string{{"10.0.0.5"}, {"10.0.0.1", "10.0.0.2"}}
	names := []string{"Küche", "Gay + Hetero"}
	ids := []string{"cast-ap-kitchen", "cast-ap-pair"}
	g := newGroupSender(2, fan, sender.Events{
		Launched: func(ok bool, why string) {
			if ok {
				log.ok++
			} else {
				log.failed++
				log.why = why
			}
		},
		Closed:                 func() { log.closed++ },
		VolumeChanged:          func(pct float64) { log.volumes = append(log.volumes, pct) },
		ReceiverLatencyChanged: func(ms int) { log.latency = append(log.latency, ms) },
	}, func(i int, ev sender.Events) groupUnit {
		r := ring.New(ringSamples)
		fakes[i].ev, fakes[i].ring = ev, r
		return groupUnit{id: ids[i], name: names[i], hosts: hosts[i], port: 7000 + uint16(i), snd: fakes[i],
			rings: []*ring.Buffer{r}}
	})
	g.dropped = func(name string) { log.dropped = append(log.dropped, name) }
	g.onStart = func(members int) { log.starts = append(log.starts, members) }
	g.volumesChanged = func(v map[string]float64) { log.levels = append(log.levels, v) }
	return g, fakes, fan, log
}

func launchGroup(g *groupSender, fakes []*fakeSender) {
	g.Start("", 0, "")
	for _, f := range fakes {
		f.ev.Launched(true, "")
	}
}

// The group counts as started only when every speaker streams.
func TestGroupSenderLaunchesWhenAllStream(t *testing.T) {
	g, fakes, _, log := newTestGroup(t)
	g.Start("", 0, "")
	if fakes[0].starts != 1 || fakes[1].starts != 1 {
		t.Fatalf("starts %d/%d, want each speaker started once", fakes[0].starts, fakes[1].starts)
	}
	if len(log.starts) != 1 || log.starts[0] != 2 {
		t.Fatalf("start gate for %v senders, want one gate for 2", log.starts)
	}
	fakes[0].ev.Launched(true, "")
	if log.ok != 0 {
		t.Fatal("launched before the second speaker streams")
	}
	fakes[1].ev.Launched(true, "")
	if log.ok != 1 {
		t.Fatalf("launched %d times, want 1", log.ok)
	}
}

// Each speaker keeps the volume it had (a HomePod mini needs more than a big
// HomePod); the group volume is the loudest of them.
func TestGroupSenderKeepsEachSpeakersVolume(t *testing.T) {
	g, fakes, _, log := newTestGroup(t)
	fakes[0].initVol, fakes[1].initVol = 40, 10
	launchGroup(g, fakes)
	if pct, ok := g.InitialVolumePercent(); !ok || pct != 40 {
		t.Fatalf("group volume %v %v, want 40", pct, ok)
	}
	if fakes[0].volume != 0 || fakes[1].volume != 0 {
		t.Fatalf("volumes sent %v/%v, want none: the speakers keep theirs", fakes[0].volume, fakes[1].volume)
	}
	want := map[string]float64{"cast-ap-kitchen": 40, "cast-ap-pair": 10}
	if len(log.levels) == 0 || !maps.Equal(log.levels[len(log.levels)-1], want) {
		t.Fatalf("speaker volumes %v, want %v", log.levels, want)
	}
}

// The main volume moves every speaker in the same proportion; the
// proportions survive a turn down to 0.
func TestGroupSenderMainVolumeScalesAll(t *testing.T) {
	g, fakes, _, log := newTestGroup(t)
	fakes[0].initVol, fakes[1].initVol = 40, 10
	launchGroup(g, fakes)
	g.SetVolume(20)
	if fakes[0].volume != 20 || fakes[1].volume != 5 {
		t.Fatalf("volumes %v/%v at 20, want 20/5", fakes[0].volume, fakes[1].volume)
	}
	g.SetVolume(0)
	if fakes[0].volume != 0 || fakes[1].volume != 0 {
		t.Fatalf("volumes %v/%v at 0, want 0/0", fakes[0].volume, fakes[1].volume)
	}
	g.SetVolume(40)
	if fakes[0].volume != 40 || fakes[1].volume != 10 {
		t.Fatalf("volumes %v/%v back at 40, want 40/10", fakes[0].volume, fakes[1].volume)
	}
	if v := log.levels[len(log.levels)-1]; v["cast-ap-kitchen"] != 40 || v["cast-ap-pair"] != 10 {
		t.Fatalf("reported %v, want 40/10", v)
	}
}

// One speaker's own volume changes only that speaker; the group volume
// follows the loudest.
func TestGroupSenderSpeakerVolume(t *testing.T) {
	g, fakes, _, log := newTestGroup(t)
	fakes[0].initVol, fakes[1].initVol = 40, 10
	launchGroup(g, fakes)
	if !g.SetUnitVolume("cast-ap-pair", 60) {
		t.Fatal("the pair's volume was not taken")
	}
	if fakes[1].volume != 60 || fakes[0].volume != 0 {
		t.Fatalf("volumes sent %v/%v, want only the pair at 60", fakes[0].volume, fakes[1].volume)
	}
	if pct, _ := g.InitialVolumePercent(); pct != 60 {
		t.Fatalf("group volume %v, want 60 (the loudest)", pct)
	}
	g.SetVolume(30)
	if fakes[0].volume != 20 || fakes[1].volume != 30 {
		t.Fatalf("volumes %v/%v at 30, want 20/30", fakes[0].volume, fakes[1].volume)
	}
	if v := log.levels[len(log.levels)-1]; v["cast-ap-kitchen"] != 20 || v["cast-ap-pair"] != 30 {
		t.Fatalf("reported %v, want 20/30", v)
	}
	if g.SetUnitVolume("cast-ap-unknown", 10) {
		t.Fatal("an unknown speaker took a volume")
	}
}

// A dropped speaker leaves the reported volumes.
func TestGroupSenderDropLeavesTheVolumes(t *testing.T) {
	g, fakes, _, log := newTestGroup(t)
	fakes[0].initVol, fakes[1].initVol = 40, 10
	launchGroup(g, fakes)
	fakes[0].started = false
	fakes[0].ev.Closed()
	if v := log.levels[len(log.levels)-1]; len(v) != 1 || v["cast-ap-pair"] != 10 {
		t.Fatalf("reported %v after the drop, want only the pair at 10", v)
	}
	if pct, _ := g.InitialVolumePercent(); pct != 10 {
		t.Fatalf("group volume %v after the drop, want 10", pct)
	}
}

// A speaker that cannot start fails the whole start, named in the reason.
func TestGroupSenderStartFailsAsAWhole(t *testing.T) {
	g, fakes, _, log := newTestGroup(t)
	g.Start("", 0, "")
	fakes[1].ev.Launched(true, "")
	fakes[0].ev.Launched(false, "no route to host")
	fakes[0].ev.Closed()
	if log.failed != 1 || log.why != "Küche: no route to host" {
		t.Fatalf("failed %d (%q), want one failure naming Küche", log.failed, log.why)
	}
	if fakes[1].started {
		t.Fatal("the other speaker plays on after a failed start")
	}
	if log.closed != 0 || len(log.dropped) != 0 {
		t.Fatalf("closed %d dropped %v after a failed start, want neither", log.closed, log.dropped)
	}
}

// A speaker that leaves while the group plays is dropped: its ring leaves the
// fanout, it gets no more calls, and the others play on.
func TestGroupSenderDropsAClosedSpeaker(t *testing.T) {
	g, fakes, fan, log := newTestGroup(t)
	launchGroup(g, fakes)
	fakes[0].started = false
	fakes[0].ev.Closed()
	if len(log.dropped) != 1 || log.dropped[0] != "Küche" {
		t.Fatalf("dropped %v, want Küche", log.dropped)
	}
	if log.closed != 0 {
		t.Fatal("the group closed while the pair plays on")
	}
	if g.State() != sender.StateStreaming {
		t.Fatalf("group state %v, want streaming", g.State())
	}
	fan.Push(make([]int16, 100))
	if fakes[0].ring.Available() != 0 || fakes[1].ring.Available() != 100 {
		t.Fatalf("rings %d/%d after the drop, want 0/100", fakes[0].ring.Available(), fakes[1].ring.Available())
	}
	g.SetVolume(5)
	if fakes[0].volume == 5 || fakes[1].volume != 5 {
		t.Fatalf("volumes %v/%v, want only the pair set", fakes[0].volume, fakes[1].volume)
	}
}

// A takeover of one speaker (another app plays on it) drops only that one.
func TestGroupSenderTakeoverDropsTheSpeaker(t *testing.T) {
	g, fakes, _, log := newTestGroup(t)
	preempted := 0
	g.ev.Preempted = func(string) { preempted++ }
	launchGroup(g, fakes)
	fakes[1].ev.Preempted("another sender")
	fakes[1].started = false
	fakes[1].ev.Closed()
	if preempted != 0 || len(log.dropped) != 1 || log.dropped[0] != "Gay + Hetero" {
		t.Fatalf("preempted %d dropped %v, want the pair dropped and no takeover of the group", preempted, log.dropped)
	}
}

// The group closes when its last speaker leaves.
func TestGroupSenderClosesWithTheLastSpeaker(t *testing.T) {
	g, fakes, _, log := newTestGroup(t)
	launchGroup(g, fakes)
	for _, f := range fakes {
		f.started = false
		f.ev.Closed()
	}
	if log.closed != 1 || len(log.dropped) != 1 {
		t.Fatalf("closed %d dropped %v, want one drop then one close", log.closed, log.dropped)
	}
}

// A new start (after the session ended) tries every speaker again.
func TestGroupSenderStartBringsDroppedSpeakersBack(t *testing.T) {
	g, fakes, fan, log := newTestGroup(t)
	launchGroup(g, fakes)
	fakes[0].started = false
	fakes[0].ev.Closed()
	g.Stop()
	g.Start("", 0, "")
	if fakes[0].starts != 2 || !fakes[0].started {
		t.Fatalf("Küche starts %d, want it started again", fakes[0].starts)
	}
	if len(log.starts) != 2 || log.starts[1] != 2 {
		t.Fatalf("start gates %v, want a second gate for 2 senders", log.starts)
	}
	fan.Push(make([]int16, 10))
	if fakes[0].ring.Available() != 10 {
		t.Fatal("Küche's ring is not fed again")
	}
}

// Volume reports of single speakers are not taken over; the latency is the
// largest of the speakers; network events reach the speaker they came from.
func TestGroupSenderEvents(t *testing.T) {
	g, fakes, _, log := newTestGroup(t)
	launchGroup(g, fakes)
	fakes[0].ev.VolumeChanged(70)
	if len(log.volumes) != 0 {
		t.Fatalf("volume reports %v reached the group", log.volumes)
	}
	fakes[0].ev.ReceiverLatencyChanged(300)
	fakes[1].ev.ReceiverLatencyChanged(150)
	if last := log.latency[len(log.latency)-1]; last != 300 {
		t.Fatalf("latency %d, want the largest 300", last)
	}
	g.HandleEvent(raopio.Event{Peer: raopio.Endpoint{IP: "10.0.0.2"}})
	if fakes[0].handled != 0 || fakes[1].handled != 1 {
		t.Fatalf("events handled %d/%d, want the pair's", fakes[0].handled, fakes[1].handled)
	}
}

// When the first speaker (the output's own ring) leaves a group, the song
// still plays at the pace of the speakers left and does not end early.
func TestAirPlayOutputPacesOnTheRingsLeft(t *testing.T) {
	file := sineFile(t, "2")
	fs := &fakeSender{}
	sp := Speaker{ID: "cast-ap-a,cast-ap-b", Kind: "airplay", Name: "Küche, Bad", AirPlay: &device.Device{}}
	o := newAirPlay(sp, "ffmpeg", slog.New(slog.NewTextHandler(io.Discard, nil)),
		func(ev sender.Events, r *ring.Buffer, fan *ring.Fanout) airplaySender {
			fan.Remove(r) // the first speaker dropped out
			other := ring.New(ringSamples)
			fan.Add(other)
			fs.ev, fs.ring = ev, other
			return fs
		}, nil)
	t.Cleanup(o.Close)
	ctx := context.Background()
	if err := o.Load(ctx, library.Track{ID: "a", Title: "Sine"}, file, 0); err != nil {
		t.Fatal(err)
	}
	if err := o.Resume(ctx); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	waitFor(t, o, "ended", 5*time.Second)
	if d := time.Since(start); d < 1500*time.Millisecond {
		t.Fatalf("ended after %s, faster than the song", d)
	}
}

// Each speaker is started at its own address (a pair ignores it: its
// HomePods have their own).
func TestGroupSenderStartsEachSpeakerAtItsAddress(t *testing.T) {
	g, fakes, _, _ := newTestGroup(t)
	g.Start("", 0, "")
	if fakes[0].host != "10.0.0.5" || fakes[0].port != 7000 {
		t.Fatalf("Küche started at %s:%d, want 10.0.0.5:7000", fakes[0].host, fakes[0].port)
	}
}

// The output passes one speaker's volume to the group and reports the volume
// of each speaker and of the group (the loudest) to the renderer.
func TestAirPlayOutputSpeakerVolume(t *testing.T) {
	fakes := []*fakeSender{{initVol: 40}, {initVol: 10}}
	ids := []string{"cast-ap-kitchen", "cast-ap-pair"}
	sp := Speaker{ID: "cast-ap-kitchen,cast-ap-pair", Kind: "airplay", Name: "Küche, Paar", AirPlay: &device.Device{}}
	o := newAirPlay(sp, "ffmpeg", slog.New(slog.NewTextHandler(io.Discard, nil)),
		func(ev sender.Events, r *ring.Buffer, fan *ring.Fanout) airplaySender {
			return newGroupSender(2, fan, ev, func(i int, uev sender.Events) groupUnit {
				fakes[i].ev, fakes[i].ring = uev, r
				return groupUnit{id: ids[i], name: ids[i], hosts: []string{"10.0.0." + string(rune('1'+i))}, snd: fakes[i]}
			})
		}, nil)
	o.attachGroup(o.snd.(*groupSender))
	t.Cleanup(o.Close)
	ctx := context.Background()
	if err := o.Load(ctx, library.Track{ID: "a"}, "", 0); err != nil {
		t.Fatal(err)
	}
	if e := waitFor(t, o, "volumes", 2*time.Second); e.Volumes["cast-ap-kitchen"] != 0.4 || e.Volumes["cast-ap-pair"] != 0.1 {
		t.Fatalf("speaker volumes at start %v, want 0.4/0.1", e.Volumes)
	}
	if err := o.SetSpeakerVolume(ctx, "cast-ap-pair", 0.6); err != nil {
		t.Fatal(err)
	}
	e := waitFor(t, o, "volumes", 2*time.Second)
	if e.Volumes["cast-ap-kitchen"] != 0.4 || e.Volumes["cast-ap-pair"] != 0.6 {
		t.Fatalf("speaker volumes %v, want 0.4/0.6", e.Volumes)
	}
	if v, _ := o.Volume(ctx); v != 0.6 {
		t.Fatalf("output volume %v, want 0.6 (the loudest)", v)
	}
	if err := o.SetSpeakerVolume(ctx, "cast-ap-unknown", 0.6); err == nil {
		t.Fatal("an unknown speaker took a volume")
	}
}

// Another app takes the last speaker of the group: a takeover, not an error.
func TestGroupSenderTakeoverOfTheLastSpeaker(t *testing.T) {
	g, fakes, _, log := newTestGroup(t)
	preempted := 0
	g.ev.Preempted = func(string) { preempted++ }
	launchGroup(g, fakes)
	fakes[0].started = false
	fakes[0].ev.Closed()
	fakes[1].ev.Preempted("another sender")
	fakes[1].started = false
	fakes[1].ev.Closed()
	if preempted != 1 || log.closed != 0 {
		t.Fatalf("preempted %d closed %d, want a takeover and no close", preempted, log.closed)
	}
}
