package cast

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"os/exec"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/niclas3332/wavehouse/internal/airplay/device"
	raopio "github.com/niclas3332/wavehouse/internal/airplay/io"
	"github.com/niclas3332/wavehouse/internal/airplay/ptp"
	"github.com/niclas3332/wavehouse/internal/airplay/sender"
	"github.com/niclas3332/wavehouse/internal/audio/ring"
	"github.com/niclas3332/wavehouse/internal/library"
)

// The PCM format the AirPlay sender takes: 44.1 kHz, 16 bit, stereo.
const (
	pcmRate     = 44100
	pcmChannels = 2
	samplesPerS = pcmRate * pcmChannels
	// the ring holds 4 s; the feeder keeps about 100 ms in it (a resume trims
	// the ring to saundo's 50 ms start cushion, so more would be lost)
	ringSamples = samplesPerS * 4
	feedTarget  = samplesPerS / 10
	feedChunk   = samplesPerS / 50 // 20 ms
	// presentation latency asked of the receiver: a packet plays this long
	// after it was sent. Classic AirPlay uses 2 s; with 200 ms HomePods
	// cracked on loud changes in the music.
	latencyMs    = 2000
	ptpFeatureAP = 1 << 41 // the receiver keeps its own PTP clock
)

// airplaySender is the part of saundo's sender the output uses (a fake in
// tests). Every call happens on the output's driver goroutine.
type airplaySender interface {
	Start(host string, port uint16, name string)
	Stop()
	HandleEvent(ev raopio.Event)
	Tick()
	NextDeadline() time.Time
	SetPaused(paused bool) bool
	SetVolume(pct float64)
	InitialVolumePercent() (float64, bool)
	SubmitPin(code string)
	PasswordRejected() bool
	State() sender.State
	SetNowPlaying(title, artist, album string, cover []byte, coverMIME string)
}

// airplayOutput plays on one AirPlay 2 receiver: ffmpeg decodes the song to
// PCM, a feeder keeps the ring filled and saundo's sender streams it. The
// session stays open over songs; a pause suspends the stream.
type airplayOutput struct {
	sp     Speaker
	ffmpeg string
	log    *slog.Logger
	snd    airplaySender
	hostEv <-chan raopio.Event
	ring   *ring.Buffer // the ring of the (first) receiver
	fan    *ring.Fanout // the feeder writes here and paces on it: the rings of all receivers
	cmds   chan func()
	events chan OutputEvent
	quit   chan struct{}
	done   chan struct{}
	extra  func() // closes host and PTP clock after the driver ended

	// owned by the driver goroutine
	track    library.Track
	file     string
	startMs  int // position of the first sample fed
	playing  bool
	stopping bool
	feed     *feeder
	drained  time.Time
	lastPos  time.Time
	volume   float64
	hasVol   bool
	recvLat  int
	watch    []*watchedReceiver // receivers whose stream is reported (airplay_stats.go)
	statsAt  time.Time
	infoAt   time.Time
	onCreds  func(credsJSON string)
	onForget func()
}

// NewAirPlayOutput connects to an AirPlay 2 receiver. identity is the stable
// MAC-like id of this server; creds are the stored pairing of an Apple TV
// ("" = none); onCreds stores a new pairing, onForget drops a pairing the
// speaker no longer accepts (the next start asks for the code again).
func NewAirPlayOutput(sp Speaker, ffmpeg, identity, creds string, onCreds func(string), onForget func(),
	log *slog.Logger) (Output, error) {
	if len(sp.Group) > 0 {
		return newAirPlayGroup(sp, ffmpeg, identity, log)
	}
	if sp.AirPlay == nil {
		return nil, fmt.Errorf("%s is no AirPlay receiver", sp.Name)
	}
	d := *sp.AirPlay
	logger := senderLog(sp, log)
	if d.IsStereoGroup() {
		return newAirPlayPair(sp, d, ffmpeg, identity, logger, log)
	}
	host := raopio.NewHost()
	var followers *ptp.Followers
	if usesPTP(d) {
		f, err := ptp.NewFollowers([]string{d.Host})
		if err != nil {
			host.Close()
			return nil, fmt.Errorf("PTP clock: %w", err)
		}
		f.Start()
		followers = f
	}
	var watch []*watchedReceiver
	o := newAirPlay(sp, ffmpeg, log, func(ev sender.Events, r *ring.Buffer, _ *ring.Fanout) airplaySender {
		s := sender.New(host, ev, logger)
		s.SetIdentity(sender.Identity{Name: "wavehouse", DeviceID: identity, Model: "iPhone14,3"})
		s.SetLatency(latencyMs)
		s.AttachRing(r)
		s.SetInputFormat(pcmRate)
		s.SetPulledSource(true) // the feeder tops the ring up
		s.SetAuth(d.Auth, d.AirPlay2, d.ID, creds, "")
		s.SetFamily(d.Family)
		w := &watchedReceiver{name: sp.Name, snd: s}
		if followers != nil {
			c := followers.ClockFor(d.Host)
			s.SetPTPClock(c)
			w.clock = followerClock(c)
		}
		watch = append(watch, w)
		return s
	}, host.Events())
	o.watchReceivers(watch)
	o.onCreds, o.onForget = onCreds, onForget
	o.extra = func() {
		host.Close()
		if followers != nil {
			followers.Stop()
		}
	}
	return o, nil
}

func senderLog(sp Speaker, log *slog.Logger) func(sender.Level, string, ...any) {
	return func(level sender.Level, format string, args ...any) {
		if level == sender.LevelWarn {
			log.Warn("airplay: "+fmt.Sprintf(format, args...), "speaker", sp.Name)
		} else {
			log.Debug("airplay: "+fmt.Sprintf(format, args...), "speaker", sp.Name)
		}
	}
}

// newAirPlayPair plays on a HomePod stereo pair: one sender per HomePod, the
// pair's group id and both HomePods as timing peers, one start gate, and this
// server as the pair's PTP master (saundo engine/cohort.go).
func newAirPlayPair(sp Speaker, d device.Device, ffmpeg, identity string, logger func(sender.Level, string, ...any),
	log *slog.Logger) (Output, error) {
	hosts := make([]*raopio.Host, len(d.Members))
	ips := make([]string, len(d.Members))
	for i, m := range d.Members {
		hosts[i], ips[i] = raopio.NewHost(), m.Host
	}
	closeHosts := func() {
		for _, h := range hosts {
			h.Close()
		}
	}
	var master *ptp.Master
	if usesPTP(d) {
		m, err := ptp.NewMaster(ips)
		if err != nil {
			closeHosts()
			return nil, fmt.Errorf("PTP clock: %w", err)
		}
		m.Start()
		master = m
	}
	// one event stream for the driver; each event is stamped with the address
	// of the HomePod whose sockets it came from, which the pair routes by
	merged := make(chan raopio.Event, 64)
	stop := make(chan struct{})
	for i, h := range hosts {
		go func(h *raopio.Host, ip string) {
			for {
				select {
				case <-stop:
					return
				case ev := <-h.Events():
					ev.Peer.IP = ip
					select {
					case merged <- ev:
					case <-stop:
						return
					}
				}
			}
		}(h, ips[i])
	}
	var watch []*watchedReceiver
	o := newAirPlay(sp, ffmpeg, log, func(ev sender.Events, r *ring.Buffer, fan *ring.Fanout) airplaySender {
		gate := sender.NewStartGate(sender.StartGateConfig{Members: len(d.Members), Cushion: sender.DefaultStartCushion, Trim: fan})
		return newPairSender(d.Members, ev, func(i int, mev sender.Events) airplaySender {
			m := d.Members[i]
			mr := r
			if i > 0 {
				mr = ring.New(ringSamples)
				fan.Add(mr)
			}
			s := sender.New(hosts[i], mev, senderLog(sp, log.With("member", m.Name)))
			s.SetIdentity(sender.Identity{Name: "wavehouse", DeviceID: identity, Model: "iPhone14,3"})
			s.SetLatency(latencyMs)
			s.SetPrefill(2)
			s.AttachRing(mr)
			s.SetInputFormat(pcmRate)
			s.SetPulledSource(true)
			s.SetStartGate(gate)
			s.SetGroupUUID(d.StereoID)
			s.SetTimingPeers(ips)
			s.SetAuth(m.Auth, m.Auth.IsHAP(), m.ID, "", "")
			s.SetFamily(m.Family)
			s.SetChannel(sender.ChannelStereo)
			if master != nil {
				s.SetPTPClock(master.ClockFor(m.Host))
			}
			watch = append(watch, &watchedReceiver{name: m.Name, snd: s})
			return s
		})
	}, merged)
	o.watchReceivers(watch)
	o.extra = func() {
		close(stop)
		closeHosts()
		if master != nil {
			master.Stop()
		}
	}
	return o, nil
}

// usesPTP: HomePods and Macs that keep their own PTP clock need a PTP
// follower; without it they stay silent (saundo engine/plan.go).
func usesPTP(d device.Device) bool {
	if !d.AirPlay2 && !d.Auth.IsHAP() {
		return false
	}
	if !strings.HasPrefix(d.Model, "AudioAccessory") && !strings.HasPrefix(d.Model, "Mac") {
		return false
	}
	return !d.Features.Known() || d.Features.Has(ptpFeatureAP)
}

func newAirPlay(sp Speaker, ffmpeg string, log *slog.Logger, mk func(sender.Events, *ring.Buffer, *ring.Fanout) airplaySender,
	hostEv <-chan raopio.Event) *airplayOutput {
	o := &airplayOutput{sp: sp, ffmpeg: ffmpeg, log: log, hostEv: hostEv, ring: ring.New(ringSamples),
		cmds: make(chan func()), events: make(chan OutputEvent, 64), quit: make(chan struct{}), done: make(chan struct{})}
	o.fan = ring.NewFanout(o.ring)
	o.snd = mk(sender.Events{
		Launched:               o.launched,
		Closed:                 o.closed,
		Preempted:              func(string) { o.emit(OutputEvent{Kind: "takeover"}) },
		PinRequired:            func(string) { o.emit(OutputEvent{Kind: "pin"}) },
		CredentialsObtained:    func(_, creds string) { o.credentials(creds) },
		VolumeChanged:          func(pct float64) { o.speakerVolume(pct) },
		ReceiverLatencyChanged: func(ms int) { o.recvLat = ms },
	}, o.ring, o.fan)
	go o.drive()
	return o
}

// emit sends an event to the renderer; a full channel drops it.
func (o *airplayOutput) emit(e OutputEvent) {
	select {
	case o.events <- e:
	default:
	}
}

func (o *airplayOutput) launched(ok bool, why string) {
	if ok {
		if pct, known := o.snd.InitialVolumePercent(); known {
			o.speakerVolume(pct)
		}
		return
	}
	err := errors.New(why)
	if o.snd.PasswordRejected() || strings.Contains(strings.ToLower(why), "pair") {
		err = fmt.Errorf("%w: %s", ErrPairing, why)
		if o.onForget != nil {
			o.onForget()
		}
	}
	o.stopFeed()
	o.emit(OutputEvent{Kind: "error", Err: err})
}

func (o *airplayOutput) closed() {
	o.stopFeed()
	// a session that ends by itself while we stream is lost (a failed start
	// was reported by launched, a takeover by Preempted)
	if !o.stopping && o.playing && o.snd.State() == sender.StateIdle {
		o.emit(OutputEvent{Kind: "error", Err: errors.New("the speaker closed the connection")})
	}
}

func (o *airplayOutput) credentials(creds string) {
	if o.onCreds != nil {
		o.onCreds(creds)
	}
}

func (o *airplayOutput) speakerVolume(pct float64) {
	v := min(max(pct/100, 0), 1)
	// the speaker reads a set volume back up to one point lower (8 % is sent
	// as -27.6 dB and read as 7 %): that is the echo, not a change
	if o.hasVol && math.Abs(v-o.volume) <= 0.01+1e-9 {
		return
	}
	o.volume, o.hasVol = v, true
	o.emit(OutputEvent{Kind: "volume", Volume: v})
}

// drive runs the sender: all its calls happen here.
func (o *airplayOutput) drive() {
	defer close(o.done)
	check := time.NewTicker(50 * time.Millisecond)
	defer check.Stop()
	timer := time.NewTimer(time.Hour)
	defer timer.Stop()
	for {
		timer.Stop()
		if dl := o.snd.NextDeadline(); !dl.IsZero() {
			timer.Reset(max(time.Until(dl), 0))
		}
		select {
		case <-o.quit:
			o.stopping = true
			o.stopFeed()
			o.snd.Stop()
			return
		case f := <-o.cmds:
			f()
		case ev, ok := <-o.hostEv:
			if !ok {
				o.hostEv = nil
				continue
			}
			o.snd.HandleEvent(ev)
		case <-timer.C:
			o.snd.Tick()
		case <-check.C:
			o.checkPlayback()
		}
	}
}

// watchReceivers hands the receivers to report on to the driver goroutine.
func (o *airplayOutput) watchReceivers(w []*watchedReceiver) {
	_ = o.do(context.Background(), func() { o.watch = w })
}

// do runs f on the driver goroutine and waits for it.
func (o *airplayOutput) do(ctx context.Context, f func()) error {
	done := make(chan struct{})
	select {
	case o.cmds <- func() { f(); close(done) }:
	case <-o.done:
		return errors.New("speaker output closed")
	case <-ctx.Done():
		return ctx.Err()
	}
	select {
	case <-done:
		return nil
	case <-o.done:
		return errors.New("speaker output closed")
	case <-ctx.Done():
		return ctx.Err()
	}
}

// position is where the sound on the speaker is now: what was sent, less the
// latency the speaker waits before it plays a packet.
func (o *airplayOutput) position() int {
	if o.feed == nil {
		return o.startMs
	}
	sent := o.feed.pushed.Load() - int64(o.fan.Available())
	played := sent - int64(latencyMs)*samplesPerS/1000
	return o.startMs + int(max(played, 0)*1000/samplesPerS)
}

// checkPlayback reports the position every second and the end of the song
// once the receiver played the last samples.
func (o *airplayOutput) checkPlayback() {
	if !o.playing || o.feed == nil {
		return
	}
	now := time.Now()
	if now.Sub(o.lastPos) >= time.Second {
		o.lastPos = now
		o.emit(OutputEvent{Kind: "position", PositionMs: o.position()})
	}
	if now.Sub(o.statsAt) >= statsEvery {
		o.reportStats(now)
	}
	if !o.feed.eof.Load() || o.fan.Available() > 0 {
		o.drained = time.Time{}
		return
	}
	if err := o.feed.err.Load(); err != nil {
		o.stopFeed()
		o.emit(OutputEvent{Kind: "error", Err: *err})
		return
	}
	if o.drained.IsZero() {
		o.drained = now
	}
	if now.Sub(o.drained) >= time.Duration(latencyMs+o.recvLat)*time.Millisecond {
		o.stopFeed()
		o.playing = false
		o.emit(OutputEvent{Kind: "ended"})
	}
}

func (o *airplayOutput) stopFeed() {
	if o.feed != nil {
		o.feed.stop()
		o.feed = nil
	}
	o.fan.Reset()
	o.drained = time.Time{}
}

// startFeed decodes the song from startMs into the ring.
func (o *airplayOutput) startFeed() {
	o.stopFeed()
	o.feed = startFeeder(o.ffmpeg, o.file, o.startMs, o.fan)
	o.lastPos = time.Time{}
}

// session opens the connection to the speaker when none is open.
func (o *airplayOutput) session() {
	if o.snd.State() == sender.StateIdle {
		o.snd.Start(o.sp.Host, o.sp.Port, o.sp.Name)
	}
}

func (o *airplayOutput) Load(ctx context.Context, t library.Track, file string, fromMs int) error {
	return o.do(ctx, func() {
		o.stopFeed()
		o.track, o.file, o.startMs, o.playing = t, file, fromMs, false
		o.snd.SetPaused(true)
		o.session()
		o.snd.SetNowPlaying(t.Title, t.Artist, t.Album, nil, "")
	})
}

func (o *airplayOutput) Pause(ctx context.Context) error {
	return o.do(ctx, func() {
		if o.playing {
			o.startMs = o.position()
		}
		o.playing = false
		o.stopFeed()
		o.snd.SetPaused(true)
	})
}

func (o *airplayOutput) Resume(ctx context.Context) error {
	return o.do(ctx, func() {
		if o.file == "" {
			return
		}
		o.session()
		o.playing = true
		o.fan.Reset()
		o.snd.SetPaused(false) // flushes the receiver and starts at its latency
		o.startFeed()
	})
}

func (o *airplayOutput) Seek(ctx context.Context, ms int) error {
	return o.do(ctx, func() {
		o.stopFeed()
		o.startMs = ms
		if o.playing {
			o.snd.SetPaused(true)
			o.snd.SetPaused(false)
			o.startFeed()
		}
	})
}

func (o *airplayOutput) SetVolume(ctx context.Context, v float64) error {
	return o.do(ctx, func() {
		o.volume, o.hasVol = v, true
		o.snd.SetVolume(v * 100)
	})
}

func (o *airplayOutput) Volume(ctx context.Context) (float64, bool) {
	var v float64
	var ok bool
	if err := o.do(ctx, func() { v, ok = o.volume, o.hasVol }); err != nil {
		return 0, false
	}
	return v, ok
}

func (o *airplayOutput) SubmitPin(code string) {
	_ = o.do(context.Background(), func() { o.snd.SubmitPin(code) })
}

func (o *airplayOutput) Events() <-chan OutputEvent { return o.events }

func (o *airplayOutput) Close() {
	select {
	case <-o.quit:
	default:
		close(o.quit)
	}
	<-o.done
	if o.extra != nil {
		o.extra()
		o.extra = nil
	}
}

// feeder runs ffmpeg and keeps about feedTarget samples in the ring.
type feeder struct {
	cancel context.CancelFunc
	done   chan struct{}
	pushed atomic.Int64
	eof    atomic.Bool
	err    atomic.Pointer[error]
}

// startFeeder decodes into the rings of fan, at the pace of the fullest one
// (a speaker that left the group took its ring out of fan).
func startFeeder(ffmpeg, file string, fromMs int, fan *ring.Fanout) *feeder {
	ctx, cancel := context.WithCancel(context.Background())
	f := &feeder{cancel: cancel, done: make(chan struct{})}
	go func() {
		defer close(f.done)
		defer f.eof.Store(true)
		args := []string{"-nostdin", "-hide_banner", "-loglevel", "error"}
		if fromMs > 0 {
			args = append(args, "-ss", strconv.FormatFloat(float64(fromMs)/1000, 'f', 3, 64))
		}
		// A HomePod distorts on every bass hit of a loud master sent near full
		// scale; the browser and macOS send it quieter and play clean. So the
		// feeder leaves 6 dB of headroom (the speaker volume makes up for it).
		// Masters still over full scale after that go through the limiter
		// (to -0.2 dB, so rounding never hits the rail); level=false keeps it
		// from raising the rest, latency=true keeps the position exact.
		args = append(args, "-i", file, "-vn", "-af", "volume=-6dB,alimiter=limit=0.977:level=false:latency=true",
			"-f", "s16le", "-ac", "2", "-ar", strconv.Itoa(pcmRate), "-")
		cmd := exec.CommandContext(ctx, ffmpeg, args...)
		var stderr strings.Builder
		cmd.Stderr = &stderr
		out, err := cmd.StdoutPipe()
		if err == nil {
			err = cmd.Start()
		}
		if err != nil {
			f.fail(err)
			return
		}
		buf := make([]byte, feedChunk*2)
		samples := make([]int16, feedChunk)
		for ctx.Err() == nil {
			if fan.Available() >= feedTarget {
				time.Sleep(5 * time.Millisecond)
				continue
			}
			n, err := io.ReadFull(out, buf)
			n -= n % 4 // whole stereo frames
			for i := 0; i < n/2; i++ {
				samples[i] = int16(uint16(buf[2*i]) | uint16(buf[2*i+1])<<8)
			}
			if n > 0 {
				fan.Push(samples[:n/2])
				f.pushed.Add(int64(n / 2))
			}
			if err != nil {
				break
			}
		}
		if err := cmd.Wait(); err != nil && ctx.Err() == nil && f.pushed.Load() == 0 {
			f.fail(fmt.Errorf("decoding failed: %v %s", err, strings.TrimSpace(stderr.String())))
		}
	}()
	return f
}

func (f *feeder) fail(err error) { f.err.Store(&err) }

func (f *feeder) stop() {
	f.cancel()
	<-f.done
}
