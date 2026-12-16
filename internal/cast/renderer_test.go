package cast

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/niclas3332/wavehouse/internal/db"
	"github.com/niclas3332/wavehouse/internal/events"
	"github.com/niclas3332/wavehouse/internal/library"
)

const spk = "cast-ap-aabbccddeeff"

// testLib creates a fresh database on the local test Postgres (env
// WAVEHOUSE_TEST_DB); without the variable the test is skipped.
func testLib(t *testing.T) *library.Service {
	t.Helper()
	base := os.Getenv("WAVEHOUSE_TEST_DB")
	if base == "" {
		t.Skip("WAVEHOUSE_TEST_DB not set")
	}
	ctx := context.Background()
	admin, err := pgx.Connect(ctx, base)
	if err != nil {
		t.Fatal(err)
	}
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	name := "wh_test_" + hex.EncodeToString(b)
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+name+" TEMPLATE template0"); err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(base)
	u.Path = "/" + name
	pool, err := db.Open(ctx, u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		pool.Close()
		_, _ = admin.Exec(context.Background(), "DROP DATABASE "+name+" WITH (FORCE)")
		admin.Close(context.Background())
	})
	if err := db.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	return &library.Service{Pool: pool, DataDir: t.TempDir(), MediaDir: t.TempDir()}
}

// fakeOutput records the calls of the renderer; the test sends its events.
type fakeOutput struct {
	mu     sync.Mutex
	calls  []string
	events chan OutputEvent
	volume float64
	closed bool
	pins   []string
}

func newFakeOutput() *fakeOutput { return &fakeOutput{events: make(chan OutputEvent, 64), volume: 0.3} }

func (f *fakeOutput) add(s string) {
	f.mu.Lock()
	f.calls = append(f.calls, s)
	f.mu.Unlock()
}

func (f *fakeOutput) Load(_ context.Context, t library.Track, _ string, fromMs int) error {
	f.add(fmt.Sprintf("load %s %d", t.ID, fromMs))
	return nil
}
func (f *fakeOutput) Pause(context.Context) error  { f.add("pause"); return nil }
func (f *fakeOutput) Resume(context.Context) error { f.add("resume"); return nil }
func (f *fakeOutput) Seek(_ context.Context, ms int) error {
	f.add(fmt.Sprintf("seek %d", ms))
	return nil
}
func (f *fakeOutput) SetVolume(_ context.Context, v float64) error {
	f.add(fmt.Sprintf("volume %.2f", v))
	return nil
}
func (f *fakeOutput) Volume(context.Context) (float64, bool) { return f.volume, true }
func (f *fakeOutput) Events() <-chan OutputEvent             { return f.events }
func (f *fakeOutput) Close() {
	f.mu.Lock()
	f.closed = true
	f.mu.Unlock()
	f.add("close")
}
func (f *fakeOutput) SubmitPin(code string) { f.add("pin " + code) }
func (f *fakeOutput) SetSpeakerVolume(_ context.Context, id string, v float64) error {
	f.add(fmt.Sprintf("speaker volume %s %.2f", id, v))
	return nil
}

func (f *fakeOutput) has(s string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Contains(f.calls, s)
}

func (f *fakeOutput) list() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.calls)
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for i := 0; i < 200; i++ {
		if ok() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for: %s", what)
}

type rig struct {
	lib    *library.Service
	broker *events.Broker
	out    *fakeOutput
	clock  *safeClock
	logs   *syncBuffer
	r      *Renderer
	ctx    context.Context
	feed   <-chan events.Event
}

type safeClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *safeClock) now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *safeClock) add(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}
func (s *syncBuffer) String() string { s.mu.Lock(); defer s.mu.Unlock(); return s.b.String() }

// newRig stores a player with queue [a,b,c] at index with position posMs,
// active on the speaker, and starts a renderer.
func newRig(t *testing.T, index, posMs int, repeat string, queue ...string) *rig {
	t.Helper()
	if len(queue) == 0 {
		queue = []string{"a", "b", "c"}
	}
	lib := testLib(t)
	ctx := context.Background()
	exec := func(sql string, args ...any) {
		if _, err := lib.Pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO users (id, username, password_hash) VALUES ('u1', 'niclas', 'x')`)
	for _, id := range []string{"a", "b", "c"} {
		exec(`INSERT INTO tracks (id, title, source, file_path, duration_ms) VALUES ($1, $1, 'upload', $1, 180000)`, id)
	}
	exec(`INSERT INTO player_state (user_id, queue, original, idx, position_ms, playing, shuffle, repeat, context,
			active_device, volume, version, queue_version, updated_at)
		VALUES ('u1', $1, $1, $2, $3, true, false, $4, '{"href":"/playlist/p1"}', $5, 0.5, 1, 1, now())`,
		queue, index, posMs, repeat, spk)
	reg := NewRegistry(time.Now)
	reg.Upsert(Speaker{ID: spk, Kind: "airplay", Name: "Küche"})
	if err := reg.Claim(spk, "u1", "niclas"); err != nil {
		t.Fatal(err)
	}
	broker := events.New()
	feed, cancel := broker.Subscribe("u1")
	t.Cleanup(cancel)
	rg := &rig{lib: lib, broker: broker, out: newFakeOutput(), clock: &safeClock{t: time.Unix(2_000_000_000, 0)},
		logs: &syncBuffer{}, ctx: ctx, feed: feed}
	rg.r = StartRenderer(Deps{Lib: lib, Events: broker, Registry: reg, MediaPath: func(t library.Track) string { return t.ID },
		Log: slog.New(slog.NewTextHandler(rg.logs, nil)), Now: rg.clock.now}, "u1", spk, rg.out)
	t.Cleanup(func() {
		rg.r.Stop()
		<-rg.r.Done()
	})
	return rg
}

func (rg *rig) player(t *testing.T) *library.PlayerState {
	t.Helper()
	p, err := rg.lib.Player(rg.ctx, "u1")
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// castEvent waits for a cast event with the code.
func (rg *rig) castEvent(t *testing.T, code string) {
	t.Helper()
	deadline := time.After(2 * time.Second)
	for {
		select {
		case e := <-rg.feed:
			if e.Topic == "cast" && e.Data.(map[string]any)["code"] == code {
				return
			}
		case <-deadline:
			t.Fatalf("no cast event %s", code)
		}
	}
}

// pushFromTab changes the player like a tab does and publishes it.
func (rg *rig) pushFromTab(t *testing.T, u library.PlayerUpdate) {
	t.Helper()
	u.Device = "tab-00000001"
	u.Online = func(string) bool { return true }
	if u.Repeat == "" {
		u.Repeat = "off"
	}
	p, err := rg.lib.UpdatePlayer(rg.ctx, "u1", &u)
	if err != nil {
		t.Fatal(err)
	}
	v := p.View()
	v["by"], v["seek"] = u.Device, u.Seek
	rg.broker.Publish(events.Event{Topic: "player", Data: v, UserID: "u1"})
}

func TestRendererLoadsCurrentSong(t *testing.T) {
	rg := newRig(t, 1, 42000, "off")
	eventually(t, "load b and resume", func() bool { return rg.out.has("resume") })
	calls := rg.out.list()
	if !strings.HasPrefix(calls[0], "load b 4") || calls[1] != "resume" {
		t.Fatalf("calls = %v, want load b ~42000 then resume", calls)
	}
	// the speaker's own volume is taken over
	eventually(t, "volume 0.3 stored", func() bool { return rg.player(t).Volume == 0.3 })
}

func TestRendererFollowsJump(t *testing.T) {
	rg := newRig(t, 1, 0, "off")
	eventually(t, "start", func() bool { return rg.out.has("resume") })
	rg.pushFromTab(t, library.PlayerUpdate{Index: 2, TrackID: "c", Playing: true, BaseVersion: rg.player(t).Version})
	eventually(t, "load c 0", func() bool { return rg.out.has("load c 0") })
}

func TestRendererEndAdvances(t *testing.T) {
	rg := newRig(t, 1, 0, "off")
	eventually(t, "start", func() bool { return rg.out.has("resume") })
	rg.out.events <- OutputEvent{Kind: "ended"}
	eventually(t, "load c 0", func() bool { return rg.out.has("load c 0") })
	if p := rg.player(t); p.Index != 2 || !p.Playing {
		t.Fatalf("player index %d playing %v, want 2 true", p.Index, p.Playing)
	}
	deadline := time.After(2 * time.Second)
	for {
		select {
		case e := <-rg.feed:
			if e.Topic == "player" && e.Data.(map[string]any)["by"] == spk && e.Data.(map[string]any)["index"] == 2 {
				return
			}
		case <-deadline:
			t.Fatal("no player event by the speaker")
		}
	}
}

func TestRendererRepeatOne(t *testing.T) {
	rg := newRig(t, 1, 0, "one")
	eventually(t, "start", func() bool { return rg.out.has("resume") })
	rg.out.events <- OutputEvent{Kind: "ended"}
	eventually(t, "load b 0 again", func() bool {
		calls, n := rg.out.list(), 0
		for _, c := range calls {
			if strings.HasPrefix(c, "load b ") {
				n++
			}
		}
		return n == 2 && slices.Contains(calls, "load b 0")
	})
	if p := rg.player(t); p.Index != 1 || !p.Playing {
		t.Fatalf("player index %d playing %v, want 1 true", p.Index, p.Playing)
	}
}

func TestRendererEndOfQueueStops(t *testing.T) {
	rg := newRig(t, 2, 0, "off")
	eventually(t, "start", func() bool { return rg.out.has("resume") })
	rg.out.events <- OutputEvent{Kind: "ended"}
	eventually(t, "pause", func() bool { return rg.out.has("pause") })
	if p := rg.player(t); p.Index != 0 || p.Playing || p.ActiveDevice != spk {
		t.Fatalf("player index %d playing %v active %q, want 0 false speaker", p.Index, p.Playing, p.ActiveDevice)
	}
}

func TestRendererErrorPauses(t *testing.T) {
	rg := newRig(t, 0, 0, "off")
	eventually(t, "start", func() bool { return rg.out.has("resume") })
	rg.out.events <- OutputEvent{Kind: "error", Err: fmt.Errorf("connection reset")}
	time.Sleep(100 * time.Millisecond) // the first error is taken at the old time
	rg.clock.add(16 * time.Second)
	rg.out.events <- OutputEvent{Kind: "error", Err: fmt.Errorf("connection reset")}
	rg.castEvent(t, "CAST_LOST")
	eventually(t, "renderer ended", func() bool {
		select {
		case <-rg.r.Done():
			return true
		default:
			return false
		}
	})
	if p := rg.player(t); p.Playing || p.ActiveDevice != "" {
		t.Fatalf("player playing %v active %q, want paused and free", p.Playing, p.ActiveDevice)
	}
	if !strings.Contains(rg.logs.String(), "level=WARN") {
		t.Fatal("no warning in the log")
	}
}

func TestRendererTakeover(t *testing.T) {
	rg := newRig(t, 0, 0, "off")
	eventually(t, "start", func() bool { return rg.out.has("resume") })
	rg.out.events <- OutputEvent{Kind: "takeover"}
	rg.castEvent(t, "CAST_TAKEOVER")
	eventually(t, "closed", func() bool { return rg.out.has("close") })
	if p := rg.player(t); p.Playing || p.ActiveDevice != "" {
		t.Fatalf("player playing %v active %q, want paused and free", p.Playing, p.ActiveDevice)
	}
	if strings.Contains(rg.logs.String(), "level=WARN") {
		t.Fatal("a takeover is no error")
	}
}

func TestRendererRecordsPlays(t *testing.T) {
	rg := newRig(t, 0, 0, "off")
	eventually(t, "start", func() bool { return rg.out.has("resume") })
	for ms := 0; ms <= 31000; ms += 1000 {
		rg.out.events <- OutputEvent{Kind: "position", PositionMs: ms}
	}
	rg.out.events <- OutputEvent{Kind: "ended"}
	eventually(t, "load b", func() bool { return rg.out.has("load b 0") })
	var n, ms int
	var completed bool
	var context string
	eventually(t, "completed play", func() bool {
		err := rg.lib.Pool.QueryRow(rg.ctx, `SELECT count(*), max(ms_played), bool_or(completed), max(context)
			FROM plays WHERE user_id = 'u1' AND track_id = 'a'`).Scan(&n, &ms, &completed, &context)
		return err == nil && completed
	})
	if n != 1 || ms < 30000 || context != "/playlist/p1" {
		t.Fatalf("plays: %d, ms %d, context %q; want 1 play ≥ 30000 ms in /playlist/p1", n, ms, context)
	}
}

func TestRendererStopsWhenTransferredAway(t *testing.T) {
	rg := newRig(t, 0, 0, "off")
	eventually(t, "start", func() bool { return rg.out.has("resume") })
	p, err := rg.lib.TransferPlayer(rg.ctx, "u1", "tab-00000001")
	if err != nil {
		t.Fatal(err)
	}
	v := p.View()
	v["by"], v["seek"] = "", true
	rg.broker.Publish(events.Event{Topic: "player", Data: v, UserID: "u1"})
	eventually(t, "closed", func() bool { return rg.out.has("close") })
	select {
	case <-rg.r.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("renderer still running")
	}
}

func TestRendererPauseAndVolumeFromTab(t *testing.T) {
	rg := newRig(t, 0, 0, "off")
	eventually(t, "start", func() bool { return rg.out.has("resume") })
	v := 0.7
	rg.pushFromTab(t, library.PlayerUpdate{Index: 0, TrackID: "a", Playing: false, Volume: &v, BaseVersion: rg.player(t).Version})
	eventually(t, "pause and volume", func() bool { return rg.out.has("pause") && rg.out.has("volume 0.70") })
	rg.pushFromTab(t, library.PlayerUpdate{Index: 0, TrackID: "a", Playing: false, PositionMs: 60000, Seek: true,
		BaseVersion: rg.player(t).Version})
	eventually(t, "seek", func() bool { return rg.out.has("seek 60000") })
}

func TestRendererPinFlow(t *testing.T) {
	rg := newRig(t, 0, 0, "off")
	eventually(t, "start", func() bool { return rg.out.has("resume") })
	if rg.r.SubmitPin("0000") && rg.out.has("pin 0000") {
		t.Fatal("a code is passed on while no code is asked")
	}
	rg.out.events <- OutputEvent{Kind: "pin"}
	rg.castEvent(t, "CAST_PIN")
	eventually(t, "pin passed on", func() bool { rg.r.SubmitPin("1234"); return rg.out.has("pin 1234") })
	if rg.out.has("pin 0000") {
		t.Fatal("the early code was passed on")
	}
}

func TestRendererPinTimeout(t *testing.T) {
	rg := newRig(t, 0, 0, "off")
	eventually(t, "start", func() bool { return rg.out.has("resume") })
	rg.out.events <- OutputEvent{Kind: "pin"}
	rg.castEvent(t, "CAST_PIN")
	rg.clock.add(2*time.Minute + time.Second)
	rg.castEvent(t, "CAST_PIN_TIMEOUT")
	if p := rg.player(t); p.Playing || p.ActiveDevice != "" {
		t.Fatalf("player playing %v active %q, want paused and free", p.Playing, p.ActiveDevice)
	}
}

// A speaker that leaves a group is named to the user; the others play on.
func TestRendererDroppedSpeakerOfAGroup(t *testing.T) {
	rg := newRig(t, 0, 0, "off")
	eventually(t, "start", func() bool { return rg.out.has("resume") })
	rg.out.events <- OutputEvent{Kind: "dropped", Name: "Küche"}
	deadline := time.After(2 * time.Second)
	for {
		select {
		case e := <-rg.feed:
			data, _ := e.Data.(map[string]any)
			if e.Topic != "cast" || data["code"] != "CAST_DROPPED" {
				continue
			}
			if data["name"] != "Küche" {
				t.Fatalf("dropped event names %v, want Küche", data["name"])
			}
			if p := rg.player(t); !p.Playing || p.ActiveDevice != spk {
				t.Fatalf("player playing %v active %q, want it playing on on the group", p.Playing, p.ActiveDevice)
			}
			if rg.out.has("close") {
				t.Fatal("the output closed")
			}
			return
		case <-deadline:
			t.Fatal("no CAST_DROPPED event")
		}
	}
}

// The volumes of the speakers of a group reach every device, and one
// speaker's volume reaches the output.
func TestRendererSpeakerVolumes(t *testing.T) {
	rg := newRig(t, 0, 0, "off")
	eventually(t, "start", func() bool { return rg.out.has("resume") })
	rg.out.events <- OutputEvent{Kind: "volumes", Volumes: map[string]float64{"cast-ap-a": 0.4, "cast-ap-b": 0.1}}
	deadline := time.After(2 * time.Second)
	for got := false; !got; {
		select {
		case e := <-rg.feed:
			if e.Topic != "volumes" {
				continue
			}
			data, _ := e.Data.(map[string]any)
			vols, _ := data["volumes"].(map[string]float64)
			if data["device"] != spk || vols["cast-ap-a"] != 0.4 || vols["cast-ap-b"] != 0.1 {
				t.Fatalf("volumes event %v", data)
			}
			got = true
		case <-deadline:
			t.Fatal("no volumes event")
		}
	}
	if v := rg.r.SpeakerVolumes(); v["cast-ap-a"] != 0.4 || len(v) != 2 {
		t.Fatalf("SpeakerVolumes = %v", v)
	}
	rg.r.SetSpeakerVolume("cast-ap-b", 0.25)
	eventually(t, "speaker volume set", func() bool { return rg.out.has("speaker volume cast-ap-b 0.25") })
}

// A retry reports the place where the song stands: that is no sign that the
// speaker plays again, so the renderer still gives up after 15 s.
func TestRendererGivesUpWhenThePositionStands(t *testing.T) {
	rg := newRig(t, 0, 0, "off")
	eventually(t, "start", func() bool { return rg.out.has("resume") })
	rg.out.events <- OutputEvent{Kind: "error", Err: fmt.Errorf("dial tcp: i/o timeout")}
	time.Sleep(100 * time.Millisecond)
	loads := func() int {
		n := 0
		for _, c := range rg.out.list() {
			if strings.HasPrefix(c, "load a ") {
				n++
			}
		}
		return n
	}
	rg.clock.add(2 * time.Second)
	eventually(t, "retry", func() bool { return loads() == 2 })
	var from int
	fmt.Sscanf(rg.out.list()[len(rg.out.list())-2], "load a %d", &from)
	rg.out.events <- OutputEvent{Kind: "position", PositionMs: from}
	time.Sleep(100 * time.Millisecond)
	rg.clock.add(14 * time.Second)
	rg.out.events <- OutputEvent{Kind: "error", Err: fmt.Errorf("dial tcp: i/o timeout")}
	rg.castEvent(t, "CAST_LOST")
}

// A position that moves on means the speaker plays again: the 15 s start anew.
func TestRendererErrorEndsWhenThePositionMoves(t *testing.T) {
	rg := newRig(t, 0, 0, "off")
	eventually(t, "start", func() bool { return rg.out.has("resume") })
	rg.out.events <- OutputEvent{Kind: "error", Err: fmt.Errorf("connection reset")}
	time.Sleep(100 * time.Millisecond)
	rg.clock.add(10 * time.Second)
	rg.out.events <- OutputEvent{Kind: "position", PositionMs: 50_000}
	time.Sleep(100 * time.Millisecond)
	rg.clock.add(10 * time.Second)
	rg.out.events <- OutputEvent{Kind: "error", Err: fmt.Errorf("connection reset")}
	time.Sleep(300 * time.Millisecond)
	select {
	case <-rg.r.Done():
		t.Fatal("the renderer gave up although the speaker played in between")
	default:
	}
}

// The same song at another index (shuffle, a song before it removed) plays on
// without a new start.
func TestRendererSameSongAtAnotherIndexPlaysOn(t *testing.T) {
	rg := newRig(t, 1, 0, "off")
	eventually(t, "start", func() bool { return rg.out.has("resume") })
	rg.pushFromTab(t, library.PlayerUpdate{Queue: []string{"b", "a", "c"}, Original: []string{"a", "b", "c"},
		Index: 0, TrackID: "b", Playing: true, BaseVersion: rg.player(t).Version})
	rg.pushFromTab(t, library.PlayerUpdate{Index: 0, TrackID: "b", Playing: false, BaseVersion: rg.player(t).Version})
	eventually(t, "pause", func() bool { return rg.out.has("pause") })
	n := 0
	for _, c := range rg.out.list() {
		if strings.HasPrefix(c, "load b ") {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("song b loaded %d times, want once: %v", n, rg.out.list())
	}
}
