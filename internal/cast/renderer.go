package cast

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"maps"
	"sync"
	"time"

	"github.com/niclas3332/wavehouse/internal/events"
	"github.com/niclas3332/wavehouse/internal/library"
)

// Deps are what a renderer needs from the server.
type Deps struct {
	Lib       *library.Service
	Events    *events.Broker
	Registry  *Registry
	MediaPath func(library.Track) string
	Log       *slog.Logger
	Now       func() time.Time
}

// Timings of a renderer.
const (
	giveUpAfter   = 15 * time.Second // a failed speaker that does not come back
	retryEvery    = 2 * time.Second
	idleAfter     = 10 * time.Minute // paused: the session to the speaker closes
	pinWait       = 2 * time.Minute  // waiting for the code of the speaker
	saveEvery     = 10 * time.Second // position written to the database
	countAsPlay   = 30_000           // ms: a play counts from 30 s
	countAsSkip   = 1_000            // ms: shorter is no skip either
	maxPositionUp = 1_500            // ms: a bigger step is a jump, not listening
)

// Renderer plays the shared player of one user on one speaker: it follows
// every change of the player, moves on to the next song itself and records
// the plays.
type Renderer struct {
	d       Deps
	user    string
	speaker string
	out     Output
	stop    chan struct{}
	done    chan struct{}
	pins    chan string
	vols    chan speakerVolume

	vmu       sync.Mutex
	speakerVs map[string]float64 // volume of each speaker of a group (0…1)

	ended    bool
	version  int64
	index    int
	trackID  string
	playing  bool
	volume   float64
	pos      int
	sess     *playSession
	lastSave time.Time
	errSince time.Time
	retryAt  time.Time
	lastErr  error
	paused   time.Time // when the player was paused (zero while playing)
	pinSince time.Time
}

// StartRenderer starts playing the user's player on the speaker.
func StartRenderer(d Deps, userID, speakerID string, out Output) *Renderer {
	if d.Now == nil {
		d.Now = time.Now
	}
	r := &Renderer{d: d, user: userID, speaker: speakerID, out: out, stop: make(chan struct{}),
		done: make(chan struct{}), pins: make(chan string, 1), vols: make(chan speakerVolume, 8), index: -1}
	go r.run()
	return r
}

// Stop ends the renderer (the player stays as it is).
func (r *Renderer) Stop() {
	select {
	case <-r.stop:
	default:
		close(r.stop)
	}
}

// Done is closed when the renderer has ended.
func (r *Renderer) Done() <-chan struct{} { return r.done }

// SubmitPin passes the code the user read on the speaker; false when the
// renderer does not wait for one.
func (r *Renderer) SubmitPin(code string) bool {
	select {
	case r.pins <- code:
		return true
	default:
		return false
	}
}

type speakerVolume struct {
	id string
	v  float64
}

// SpeakerVolumes is the volume of each speaker of a group (nil otherwise).
func (r *Renderer) SpeakerVolumes() map[string]float64 {
	r.vmu.Lock()
	defer r.vmu.Unlock()
	return maps.Clone(r.speakerVs)
}

// SetSpeakerVolume sets the volume (0…1) of one speaker of the group.
func (r *Renderer) SetSpeakerVolume(id string, v float64) {
	select {
	case r.vols <- speakerVolume{id, v}:
	case <-r.done:
	}
}

func (r *Renderer) run() {
	defer close(r.done)
	defer r.d.Registry.Release(r.speaker, r.user)
	defer r.out.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	feed, unsubscribe := r.d.Events.Subscribe(r.user)
	defer unsubscribe()

	p, err := r.d.Lib.Player(ctx, r.user)
	if err != nil || p == nil || p.ActiveDevice != r.speaker {
		return
	}
	r.version, r.volume = p.Version, p.Volume
	if v, ok := r.out.Volume(ctx); ok && v != p.Volume {
		if np, err := r.d.Lib.RendererUpdate(ctx, r.user, r.speaker, p.Position(), p.Playing, &v); err == nil && np != nil {
			p = np
			r.version, r.volume = np.Version, v
			r.publish(np, false)
		}
	}
	r.load(ctx, p, p.Position())

	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for !r.ended {
		select {
		case <-r.stop:
			r.saveSession(ctx)
			return
		case e, ok := <-feed:
			if !ok {
				return
			}
			if e.Topic != "player" {
				continue
			}
			data, _ := e.Data.(map[string]any)
			if by, _ := data["by"].(string); by == r.speaker {
				continue
			}
			seek, _ := data["seek"].(bool)
			r.sync(ctx, seek)
		case oe := <-r.out.Events():
			r.handle(ctx, oe)
		case sv := <-r.vols:
			if g, ok := r.out.(GroupOutput); ok {
				if err := g.SetSpeakerVolume(ctx, sv.id, sv.v); err != nil {
					r.d.Log.Warn("setting a speaker volume failed", "speaker", sv.id, "err", err)
				}
			}
		case code := <-r.pins:
			if po, ok := r.out.(PinOutput); ok && !r.pinSince.IsZero() {
				r.pinSince = time.Time{}
				po.SubmitPin(code)
			}
		case <-tick.C:
			r.timers(ctx)
		}
	}
}

// load prepares the song at the player's index from fromMs and starts it
// when the player plays.
func (r *Renderer) load(ctx context.Context, p *library.PlayerState, fromMs int) {
	if r.sess != nil {
		r.sess.finish(ctx, r, false)
		r.sess = nil
	}
	r.version, r.index, r.playing, r.volume, r.pos = p.Version, p.Index, p.Playing, p.Volume, fromMs
	r.trackID = ""
	if p.Index < 0 || p.Index >= len(p.Queue) {
		r.pauseOutput(ctx)
		return
	}
	r.trackID = p.Queue[p.Index]
	tracks, err := r.d.Lib.TracksByIDs(ctx, r.user, []string{r.trackID})
	if err != nil {
		r.fail(ctx, err)
		return
	}
	if len(tracks) == 0 {
		r.advance(ctx) // the song was deleted
		return
	}
	if err := r.out.Load(ctx, tracks[0], r.d.MediaPath(tracks[0]), fromMs); err != nil {
		r.fail(ctx, err)
		return
	}
	r.sess = newPlaySession(r.trackID, contextHref(p.Context), r.d.Now())
	if p.Playing {
		r.paused = time.Time{}
		if err := r.out.Resume(ctx); err != nil {
			r.fail(ctx, err)
		}
	} else {
		r.pauseOutput(ctx)
	}
}

func (r *Renderer) pauseOutput(ctx context.Context) {
	if r.paused.IsZero() {
		r.paused = r.d.Now()
	}
	if err := r.out.Pause(ctx); err != nil {
		r.fail(ctx, err)
	}
}

// sync makes the speaker follow a change of the player by another device.
func (r *Renderer) sync(ctx context.Context, seek bool) {
	p, err := r.d.Lib.Player(ctx, r.user)
	if err != nil || p == nil {
		return
	}
	if p.ActiveDevice != r.speaker {
		r.saveSession(ctx)
		r.ended = true // the sound went to another device
		return
	}
	r.version = p.Version
	if p.Index < 0 || p.Index >= len(p.Queue) || p.Queue[p.Index] != r.trackID {
		r.load(ctx, p, p.PositionMs) // another song: from where the device asked, usually 0
		return
	}
	r.index = p.Index // the same song, maybe at another place of the queue: it plays on
	if seek {
		r.pos = p.Position()
		if r.sess != nil {
			r.sess.jumped()
		}
		if err := r.out.Seek(ctx, r.pos); err != nil {
			r.fail(ctx, err)
			return
		}
	}
	if p.Playing != r.playing {
		r.playing = p.Playing
		if p.Playing {
			r.paused = time.Time{}
			if err := r.out.Resume(ctx); err != nil {
				r.fail(ctx, err)
				return
			}
		} else {
			r.pauseOutput(ctx)
		}
	}
	if p.Volume != r.volume {
		r.volume = p.Volume
		if err := r.out.SetVolume(ctx, p.Volume); err != nil {
			r.fail(ctx, err)
		}
	}
}

func (r *Renderer) handle(ctx context.Context, e OutputEvent) {
	switch e.Kind {
	case "position":
		// the song moves on: the speaker plays again (a retry first reports the
		// place it starts from, before it is connected)
		if e.PositionMs > r.pos {
			r.errSince, r.lastErr = time.Time{}, nil
		}
		r.pos = e.PositionMs
		if r.sess != nil {
			r.sess.tick(ctx, r, e.PositionMs, r.playing)
		}
		if now := r.d.Now(); now.Sub(r.lastSave) >= saveEvery {
			r.lastSave = now
			if _, err := r.d.Lib.RendererReport(ctx, r.user, r.speaker, r.version, r.pos, nil); err != nil {
				r.d.Log.Warn("saving the speaker position failed", "err", err)
			}
		}
	case "ended":
		if r.sess != nil {
			r.sess.finish(ctx, r, true)
			r.sess = nil
		}
		r.advance(ctx)
	case "volume":
		if e.Volume == r.volume {
			return
		}
		v := e.Volume
		np, err := r.d.Lib.RendererReport(ctx, r.user, r.speaker, r.version, r.pos, &v)
		if err == nil && np != nil { // nil: a change of a device comes first
			r.volume, r.version = v, np.Version
			r.publish(np, false)
		}
	case "takeover":
		r.saveSession(ctx)
		r.release(ctx)
		r.castEvent("CAST_TAKEOVER")
		r.ended = true
	case "pin":
		r.pinSince = r.d.Now()
		r.castEvent("CAST_PIN")
	case "volumes":
		r.vmu.Lock()
		r.speakerVs = e.Volumes
		r.vmu.Unlock()
		r.d.Events.Publish(events.Event{Topic: "volumes", UserID: r.user,
			Data: map[string]any{"device": r.speaker, "volumes": e.Volumes}})
	case "dropped":
		r.d.Log.Warn("a speaker left the group", "speaker", e.Name)
		r.d.Events.Publish(events.Event{Topic: "cast", UserID: r.user,
			Data: map[string]any{"speaker": r.speaker, "code": "CAST_DROPPED", "name": e.Name}})
	case "error":
		r.fail(ctx, e.Err)
	}
}

// advance moves the player to the next song (end of a song).
func (r *Renderer) advance(ctx context.Context) {
	np, err := r.d.Lib.AdvancePlayer(ctx, r.user, r.speaker, r.version)
	if err != nil {
		r.fail(ctx, err)
		return
	}
	if np == nil { // another device changed the player meanwhile
		r.sync(ctx, true)
		return
	}
	r.publish(np, true)
	r.load(ctx, np, 0)
}

// fail handles an error of the speaker: it tries again for 15 s, then it
// pauses the player and frees the speaker. A pairing error ends at once.
func (r *Renderer) fail(ctx context.Context, err error) {
	if err == nil {
		err = errors.New("speaker error")
	}
	now := r.d.Now()
	if r.errSince.IsZero() {
		r.errSince = now
	}
	r.lastErr = err
	r.retryAt = now.Add(retryEvery)
	pairing := errors.Is(err, ErrPairing)
	if !pairing && now.Sub(r.errSince) < giveUpAfter {
		return
	}
	code := "CAST_LOST"
	if pairing {
		code = "CAST_PAIRING"
	}
	r.d.Log.Warn("speaker stopped playing", "speaker", r.speaker, "err", err)
	r.saveSession(ctx)
	r.release(ctx)
	r.castEvent(code)
	r.ended = true
}

// timers retries a failed speaker, closes the session after a long pause and
// gives up waiting for a code.
func (r *Renderer) timers(ctx context.Context) {
	now := r.d.Now()
	switch {
	case !r.errSince.IsZero() && !now.Before(r.retryAt):
		if now.Sub(r.errSince) >= giveUpAfter {
			r.fail(ctx, r.lastErr)
			return
		}
		p, err := r.d.Lib.Player(ctx, r.user)
		if err != nil || p == nil || p.ActiveDevice != r.speaker {
			r.ended = err == nil
			return
		}
		r.retryAt = now.Add(retryEvery)
		r.load(ctx, p, r.pos)
	case !r.pinSince.IsZero() && now.Sub(r.pinSince) >= pinWait:
		r.pinSince = time.Time{}
		r.release(ctx)
		r.castEvent("CAST_PIN_TIMEOUT")
		r.ended = true
	case !r.paused.IsZero() && !r.playing && now.Sub(r.paused) >= idleAfter:
		// the speaker is free again; a later play starts a new renderer
		r.saveSession(ctx)
		r.ended = true
	}
}

// release pauses the player and frees the active device.
func (r *Renderer) release(ctx context.Context) {
	np, err := r.d.Lib.ReleaseDevice(ctx, r.user, r.speaker)
	if err != nil {
		r.d.Log.Warn("releasing the speaker failed", "err", err)
		return
	}
	if np != nil {
		r.publish(np, false)
	}
}

func (r *Renderer) publish(p *library.PlayerState, seek bool) {
	v := p.View()
	v["by"], v["seek"] = r.speaker, seek
	r.d.Events.Publish(events.Event{Topic: "player", Data: v, UserID: r.user})
}

func (r *Renderer) castEvent(code string) {
	r.d.Events.Publish(events.Event{Topic: "cast", Data: map[string]any{"speaker": r.speaker, "code": code}, UserID: r.user})
}

func (r *Renderer) saveSession(ctx context.Context) {
	if r.sess != nil {
		r.sess.save(ctx, r)
	}
}

func (r *Renderer) record(ctx context.Context, p library.Play) {
	if err := r.d.Lib.RecordPlays(ctx, r.user, []library.Play{p}); err != nil {
		r.d.Log.Warn("recording a play failed", "err", err)
	}
}

// contextHref is the page the queue came from (stored with a play).
func contextHref(raw json.RawMessage) string {
	var c struct {
		Href string `json:"href"`
	}
	_ = json.Unmarshal(raw, &c)
	return c.Href
}

// playSession counts the listened time of one song, with the same rules as
// the web player (web/src/lib/plays.ts).
type playSession struct {
	play     library.Play
	ms       int
	last     int
	hasLast  bool
	reported bool
}

func newPlaySession(trackID, context string, now time.Time) *playSession {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return &playSession{play: library.Play{ID: hex.EncodeToString(b), TrackID: trackID, StartedAt: now, Context: context}}
}

func (s *playSession) jumped() { s.hasLast = false }

func (s *playSession) tick(ctx context.Context, r *Renderer, pos int, playing bool) {
	if s.hasLast && playing {
		if d := pos - s.last; d > 0 && d < maxPositionUp {
			s.ms += d
		}
	}
	s.last, s.hasLast = pos, true
	if s.ms >= countAsPlay && !s.reported {
		s.reported = true
		r.record(ctx, s.report(false, false))
	}
}

func (s *playSession) finish(ctx context.Context, r *Renderer, completed bool) {
	switch {
	case completed || s.ms >= countAsPlay:
		r.record(ctx, s.report(completed, false))
	case s.ms >= countAsSkip:
		r.record(ctx, s.report(false, true))
	}
}

func (s *playSession) save(ctx context.Context, r *Renderer) {
	if s.reported {
		r.record(ctx, s.report(false, false))
	}
}

func (s *playSession) report(completed, skipped bool) library.Play {
	p := s.play
	p.MsPlayed, p.Completed, p.Skipped = s.ms, completed, skipped
	return p
}
