package cast

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/niclas3332/wavehouse/internal/airplay/device"
	raopio "github.com/niclas3332/wavehouse/internal/airplay/io"
	"github.com/niclas3332/wavehouse/internal/airplay/sender"
	"github.com/niclas3332/wavehouse/internal/audio/ring"
	"github.com/niclas3332/wavehouse/internal/library"
)

// fakeSender stands in for saundo's sender: once started it "streams" and
// takes samples from the ring at real-time speed while not paused.
type fakeSender struct {
	ev      sender.Events
	ring    *ring.Buffer
	mu      sync.Mutex
	starts  int
	started bool
	launch  string // "" = launches fine, else the failure reason
	sent    bool
	paused  bool
	last    time.Time
	volume  float64
	pin     string
	popped  int
	handled int
	initVol float64 // the volume it reports at start; 0 = 40
	host    string  // address of the last Start
	port    uint16
}

func (f *fakeSender) Start(host string, port uint16, _ string) {
	f.mu.Lock()
	f.host, f.port = host, port
	f.starts++
	f.started, f.sent = true, false
	f.mu.Unlock()
}
func (f *fakeSender) Stop()                                                { f.started = false }
func (f *fakeSender) HandleEvent(raopio.Event)                             { f.handled++ }
func (f *fakeSender) NextDeadline() time.Time                              { return time.Now().Add(10 * time.Millisecond) }
func (f *fakeSender) SetVolume(pct float64)                                { f.volume = pct }
func (f *fakeSender) SubmitPin(code string)                                { f.pin = code }
func (f *fakeSender) PasswordRejected() bool                               { return false }
func (f *fakeSender) SetNowPlaying(string, string, string, []byte, string) {}
func (f *fakeSender) InitialVolumePercent() (float64, bool) {
	if f.initVol > 0 {
		return f.initVol, true
	}
	return 40, true
}
func (f *fakeSender) SetPaused(p bool) bool {
	f.paused = p
	f.last = time.Now()
	return true
}
func (f *fakeSender) State() sender.State {
	if f.started {
		return sender.StateStreaming
	}
	return sender.StateIdle
}
func (f *fakeSender) Tick() {
	if !f.started {
		return
	}
	if !f.sent {
		f.sent = true
		if f.launch != "" {
			f.started = false
			f.ev.Launched(false, f.launch)
			f.ev.Closed()
			return
		}
		f.ev.Launched(true, "")
		f.last = time.Now()
	}
	now := time.Now()
	if !f.paused {
		n := int(now.Sub(f.last).Seconds() * 44100 * 2)
		n -= n % 2
		if n > 0 {
			buf := make([]int16, n)
			f.popped += f.ring.Pop(buf)
		}
	}
	f.last = now
}

func sineFile(t *testing.T, seconds string) string {
	t.Helper()
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg missing")
	}
	file := filepath.Join(t.TempDir(), "sine.m4a")
	out, err := exec.Command("ffmpeg", "-loglevel", "error", "-f", "lavfi", "-i", "sine=d="+seconds, "-c:a", "aac", file).CombinedOutput()
	if err != nil {
		t.Fatal(err, string(out))
	}
	return file
}

func newTestAirPlay(t *testing.T, launch string) (*airplayOutput, *fakeSender) {
	t.Helper()
	fs := &fakeSender{launch: launch}
	sp := Speaker{ID: "cast-ap-aabbccddeeff", Kind: "airplay", Name: "Küche", Host: "127.0.0.1", Port: 7000,
		AirPlay: &device.Device{Model: "AppleTV14,1"}}
	o := newAirPlay(sp, "ffmpeg", slog.New(slog.NewTextHandler(io.Discard, nil)),
		func(ev sender.Events, r *ring.Buffer, _ *ring.Fanout) airplaySender {
			fs.ev, fs.ring = ev, r
			return fs
		}, nil)
	t.Cleanup(o.Close)
	return o, fs
}

// waitFor reads output events until one of the kind arrives.
func waitFor(t *testing.T, o Output, kind string, within time.Duration) OutputEvent {
	t.Helper()
	deadline := time.After(within)
	for {
		select {
		case e := <-o.Events():
			if e.Kind == kind {
				return e
			}
		case <-deadline:
			t.Fatalf("no %s event within %s", kind, within)
		}
	}
}

func TestAirPlayOutputPlaysToTheEnd(t *testing.T) {
	file := sineFile(t, "2")
	o, fs := newTestAirPlay(t, "")
	ctx := context.Background()
	if err := o.Load(ctx, library.Track{ID: "a", Title: "Sine"}, file, 0); err != nil {
		t.Fatal(err)
	}
	if err := o.Resume(ctx); err != nil {
		t.Fatal(err)
	}
	if e := waitFor(t, o, "volume", 2*time.Second); e.Volume != 0.4 {
		t.Fatalf("speaker volume %v, want 0.4", e.Volume)
	}
	start := time.Now()
	waitFor(t, o, "position", 2*time.Second)
	waitFor(t, o, "ended", 5*time.Second)
	if d := time.Since(start); d < 1500*time.Millisecond {
		t.Fatalf("ended after %s, faster than the song", d)
	}
	if fs.starts != 1 {
		t.Fatalf("session started %d times, want 1", fs.starts)
	}
}

// The speaker echoes a set volume one point lower (8 % is sent as -27.6 dB and
// read back as 7 %): that echo must not move the player's volume; a real change
// on the speaker must.
func TestAirPlayOutputIgnoresVolumeEcho(t *testing.T) {
	o, fs := newTestAirPlay(t, "")
	ctx := context.Background()
	if err := o.SetVolume(ctx, 0.08); err != nil {
		t.Fatal(err)
	}
	if err := o.do(ctx, func() {
		fs.ev.VolumeChanged(7)
		fs.ev.VolumeChanged(20)
	}); err != nil {
		t.Fatal(err)
	}
	if e := waitFor(t, o, "volume", time.Second); e.Volume != 0.2 {
		t.Fatalf("first volume event %v, want 0.2 (the 7 %% echo of 8 %% must be ignored)", e.Volume)
	}
}

func TestAirPlayOutputPauseKeepsSession(t *testing.T) {
	file := sineFile(t, "5")
	o, fs := newTestAirPlay(t, "")
	ctx := context.Background()
	_ = o.Load(ctx, library.Track{ID: "a"}, file, 0)
	_ = o.Resume(ctx)
	waitFor(t, o, "position", 2*time.Second)
	if err := o.Pause(ctx); err != nil {
		t.Fatal(err)
	}
	if err := o.Resume(ctx); err != nil {
		t.Fatal(err)
	}
	waitFor(t, o, "position", 2*time.Second)
	if err := o.Seek(ctx, 4000); err != nil {
		t.Fatal(err)
	}
	if e := waitFor(t, o, "position", 2*time.Second); e.PositionMs < 4000 {
		t.Fatalf("position after seek %d, want ≥ 4000", e.PositionMs)
	}
	if fs.starts != 1 {
		t.Fatalf("session started %d times, want 1", fs.starts)
	}
}

// A packet plays latencyMs after it was sent, so the position is what the
// speaker plays now, not what was sent. Otherwise the progress bar and the
// lyrics run ahead, and a pause (which flushes the speaker) skips the
// latency.
func TestAirPlayOutputPositionIsWhatTheSpeakerPlays(t *testing.T) {
	file := sineFile(t, "10")
	o, _ := newTestAirPlay(t, "")
	ctx := context.Background()
	_ = o.Load(ctx, library.Track{ID: "a"}, file, 3000)
	_ = o.Resume(ctx)
	waitFor(t, o, "position", 2*time.Second)
	time.Sleep(1500 * time.Millisecond)
	var sent, heard int
	if err := o.do(ctx, func() {
		sent = int((o.feed.pushed.Load() - int64(o.fan.Available())) * 1000 / samplesPerS)
		heard = o.position()
	}); err != nil {
		t.Fatal(err)
	}
	want := 3000 + max(sent-latencyMs, 0)
	if heard < want-100 || heard > want+100 {
		t.Fatalf("position %d ms after %d ms sent, want %d (the speaker plays %d ms later)", heard, sent, want, latencyMs)
	}
}

func TestAirPlayOutputTakeover(t *testing.T) {
	file := sineFile(t, "5")
	o, fs := newTestAirPlay(t, "")
	ctx := context.Background()
	_ = o.Load(ctx, library.Track{ID: "a"}, file, 0)
	_ = o.Resume(ctx)
	waitFor(t, o, "position", 2*time.Second)
	o.do(ctx, func() { fs.started = false; fs.ev.Preempted("another sender"); fs.ev.Closed() })
	waitFor(t, o, "takeover", time.Second)
}

func TestAirPlayOutputPairingError(t *testing.T) {
	file := sineFile(t, "2")
	o, _ := newTestAirPlay(t, "Pair-verify could not be decrypted")
	ctx := context.Background()
	_ = o.Load(ctx, library.Track{ID: "a"}, file, 0)
	_ = o.Resume(ctx)
	e := waitFor(t, o, "error", 2*time.Second)
	if !errors.Is(e.Err, ErrPairing) {
		t.Fatalf("error %v, want ErrPairing", e.Err)
	}
}

func TestAirPlayOutputPin(t *testing.T) {
	file := sineFile(t, "2")
	o, fs := newTestAirPlay(t, "")
	ctx := context.Background()
	_ = o.Load(ctx, library.Track{ID: "a"}, file, 0)
	o.do(ctx, func() { fs.ev.PinRequired("Fernseher Apfel") })
	waitFor(t, o, "pin", time.Second)
	o.SubmitPin("1234")
	o.do(ctx, func() {})
	if fs.pin != "1234" {
		t.Fatalf("pin %q, want 1234", fs.pin)
	}
}

var pairDevice = device.Device{ID: "stereo:95C1", Name: "Home Theater", GroupName: "Home Theater", StereoID: "95C1",
	Model: "AudioAccessory1,1", Online: true, AirPlay2: true, Auth: device.AuthHAPTransient,
	Members: []device.Device{
		{ID: "EA:C6:8D:D6:BC:4F", Name: "Niclas", Host: "10.0.0.1", Port: 7000, Online: true},
		{ID: "46:5D:10:B2:01:89", Name: "Niclas (2)", Host: "10.0.0.2", Port: 7001, Online: true},
	}}

type launchLog struct {
	ok, failed int
	why        string
	closed     int
}

func newTestPair(t *testing.T) (*pairSender, []*fakeSender, *launchLog) {
	t.Helper()
	log := &launchLog{}
	fakes := []*fakeSender{{}, {}}
	p := newPairSender(pairDevice.Members, sender.Events{
		Launched: func(ok bool, why string) {
			if ok {
				log.ok++
			} else {
				log.failed++
				log.why = why
			}
		},
		Closed: func() { log.closed++ },
	}, func(i int, ev sender.Events) airplaySender {
		fakes[i].ev, fakes[i].ring = ev, ring.New(ringSamples)
		return fakes[i]
	})
	return p, fakes, log
}

// The pair counts as started only when both HomePods stream.
func TestPairSenderLaunchesWhenBothStream(t *testing.T) {
	p, fakes, log := newTestPair(t)
	p.Start("", 0, "")
	if fakes[0].starts != 1 || fakes[1].starts != 1 {
		t.Fatalf("starts %d/%d, want each member started once", fakes[0].starts, fakes[1].starts)
	}
	fakes[0].ev.Launched(true, "")
	if log.ok != 0 {
		t.Fatal("launched with one member only")
	}
	fakes[1].ev.Launched(true, "")
	if log.ok != 1 {
		t.Fatalf("launch reported %d times, want 1", log.ok)
	}
	if p.State() != sender.StateStreaming {
		t.Fatalf("state %v, want streaming", p.State())
	}
}

// A failing member fails the pair once; the closes that follow stay quiet.
func TestPairSenderFailsOnce(t *testing.T) {
	p, fakes, log := newTestPair(t)
	p.Start("", 0, "")
	fakes[0].ev.Launched(false, "no route")
	fakes[1].ev.Launched(false, "other")
	fakes[0].ev.Closed()
	fakes[1].ev.Closed()
	if log.failed != 1 || log.why != "no route" || log.closed != 0 {
		t.Fatalf("failed %d (%q), closed %d; want one failure, no close", log.failed, log.why, log.closed)
	}
	// a new start may launch again
	p.Start("", 0, "")
	fakes[0].ev.Launched(true, "")
	fakes[1].ev.Launched(true, "")
	if log.ok != 1 {
		t.Fatalf("restart launch reported %d times, want 1", log.ok)
	}
}

// A member that ends a streaming pair closes the pair once.
func TestPairSenderClosesOnce(t *testing.T) {
	p, fakes, log := newTestPair(t)
	p.Start("", 0, "")
	fakes[0].ev.Launched(true, "")
	fakes[1].ev.Launched(true, "")
	fakes[1].ev.Closed()
	fakes[0].ev.Closed()
	if log.closed != 1 {
		t.Fatalf("closed %d times, want 1", log.closed)
	}
}

// A HomePod that cannot connect stops the other one too: no half pair.
func TestPairSenderFailureStopsTheOtherMember(t *testing.T) {
	p, fakes, log := newTestPair(t)
	p.Start("", 0, "")
	fakes[1].ev.Launched(true, "")
	fakes[0].started = false
	fakes[0].ev.Launched(false, "dial tcp4 10.0.0.1:7000: i/o timeout")
	if fakes[1].started {
		t.Fatal("the other HomePod keeps its session after its partner failed")
	}
	if log.failed != 1 || p.State() != sender.StateIdle {
		t.Fatalf("failed %d, state %v; want one failure and idle", log.failed, p.State())
	}
}

// A HomePod that drops out while the pair streams ends the pair: the other one
// stops, the pair reports idle and closes once.
func TestPairSenderDropStopsTheOtherMember(t *testing.T) {
	p, fakes, log := newTestPair(t)
	p.Start("", 0, "")
	fakes[0].ev.Launched(true, "")
	fakes[1].ev.Launched(true, "")
	fakes[1].started = false
	fakes[1].ev.Closed()
	if fakes[0].started {
		t.Fatal("the left HomePod plays on alone after the right one dropped")
	}
	if p.State() != sender.StateIdle || log.closed != 1 {
		t.Fatalf("state %v, closed %d; want idle and one close", p.State(), log.closed)
	}
}

// Network events go to the member whose address they came from.
func TestPairSenderRoutesEvents(t *testing.T) {
	p, fakes, _ := newTestPair(t)
	p.HandleEvent(raopio.Event{Peer: raopio.Endpoint{IP: "10.0.0.2"}})
	p.HandleEvent(raopio.Event{Peer: raopio.Endpoint{IP: "10.9.9.9"}})
	if fakes[0].handled != 0 || fakes[1].handled != 1 {
		t.Fatalf("handled %d/%d, want 0/1", fakes[0].handled, fakes[1].handled)
	}
}

// Both HomePods get the whole song.
func TestAirPlayPairPlaysToTheEnd(t *testing.T) {
	file := sineFile(t, "2")
	var fakes []*fakeSender
	sp := Speaker{ID: "cast-ap-stereo95c1", Kind: "airplay", Name: "Niclas + Niclas (2)", AirPlay: &pairDevice}
	o := newAirPlay(sp, "ffmpeg", slog.New(slog.NewTextHandler(io.Discard, nil)),
		func(ev sender.Events, r *ring.Buffer, fan *ring.Fanout) airplaySender {
			return newPairSender(pairDevice.Members, ev, func(i int, mev sender.Events) airplaySender {
				f := &fakeSender{ev: mev, ring: r}
				if i > 0 {
					f.ring = ring.New(ringSamples)
					fan.Add(f.ring)
				}
				fakes = append(fakes, f)
				return f
			})
		}, nil)
	t.Cleanup(o.Close)
	ctx := context.Background()
	if err := o.Load(ctx, library.Track{ID: "a", Title: "Sine"}, file, 0); err != nil {
		t.Fatal(err)
	}
	if err := o.Resume(ctx); err != nil {
		t.Fatal(err)
	}
	waitFor(t, o, "ended", 8*time.Second)
	_ = o.do(ctx, func() {
		for i, f := range fakes {
			if f.popped < 44100*2*3/2 { // at least 1.5 s of the 2 s song
				t.Errorf("member %d played %d samples, want the whole song", i, f.popped)
			}
		}
	})
}

// A loud master decodes to more than full scale (AAC: +1.7 dB measured on a
// bass-heavy song). Cut off at 16 bit, every bass hit cracks on the speaker;
// the feeder limits those peaks instead and leaves the level alone.
func TestFeederLimitsPeaksOverFullScale(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg missing")
	}
	file := filepath.Join(t.TempDir(), "bass.wav")
	// a 60 Hz bass at 1.5 × full scale, kept as float
	out, err := exec.Command("ffmpeg", "-loglevel", "error", "-f", "lavfi", "-i", "sine=f=60:d=2",
		"-af", "volume=12", "-c:a", "pcm_f32le", "-ac", "2", file).CombinedOutput()
	if err != nil {
		t.Fatal(err, string(out))
	}
	r := ring.New(ringSamples)
	f := startFeeder("ffmpeg", file, 0, ring.NewFanout(r))
	defer f.stop()
	var got []int16
	buf := make([]int16, 4096)
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		n := r.Pop(buf)
		got = append(got, buf[:n]...)
		if n == 0 && f.eof.Load() && r.Available() == 0 {
			break
		}
		if n == 0 {
			time.Sleep(time.Millisecond)
		}
	}
	if len(got) < 44100*2*2*9/10 {
		t.Fatalf("only %d samples decoded", len(got))
	}
	clipped, loudest := 0, 0
	for _, s := range got {
		a := int(s)
		if a < 0 {
			a = -a
		}
		loudest = max(loudest, a)
		if a >= 32767 {
			clipped++
		}
	}
	if clipped > 0 {
		t.Errorf("%d samples cut off at full scale", clipped)
	}
	if loudest < 15000 {
		t.Errorf("loudest sample %d: more than the 6 dB headroom was taken away", loudest)
	}
}

// A HomePod distorts on every bass hit of a loud master sent near full scale
// (the browser and macOS send it quieter and play clean). The feeder leaves
// 6 dB of headroom: a sine at full scale comes out at half of it.
func TestFeederLeavesHeadroom(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg missing")
	}
	file := filepath.Join(t.TempDir(), "full.wav")
	// a 60 Hz bass at exactly full scale (lavfi sine is 1/8 of it); pan copies
	// it to both channels unchanged (-ac 2 would lower it by 3 dB)
	out, err := exec.Command("ffmpeg", "-loglevel", "error", "-f", "lavfi", "-i", "sine=f=60:d=2",
		"-af", "volume=8,pan=stereo|c0=c0|c1=c0", "-c:a", "pcm_f32le", file).CombinedOutput()
	if err != nil {
		t.Fatal(err, string(out))
	}
	r := ring.New(ringSamples)
	f := startFeeder("ffmpeg", file, 0, ring.NewFanout(r))
	defer f.stop()
	loudest, total := 0, 0
	buf := make([]int16, 4096)
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		n := r.Pop(buf)
		total += n
		for _, s := range buf[:n] {
			loudest = max(loudest, int(s), -int(s))
		}
		if n == 0 && f.eof.Load() && r.Available() == 0 {
			break
		}
		if n == 0 {
			time.Sleep(time.Millisecond)
		}
	}
	if total < 44100*2*2*9/10 {
		t.Fatalf("only %d samples decoded", total)
	}
	if loudest > 16500 || loudest < 16000 {
		t.Errorf("loudest sample %d, want about 16400 (full scale - 6 dB)", loudest)
	}
}
