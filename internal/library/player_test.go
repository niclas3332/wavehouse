package library

import (
	"context"
	"testing"
)

type playerFixture struct {
	s    *Service
	ctx  context.Context
	user string
}

func newPlayerFixture(t *testing.T) *playerFixture {
	f := &playerFixture{s: testService(t), ctx: context.Background(), user: "u1"}
	if _, err := f.s.Pool.Exec(f.ctx, `INSERT INTO users (id, username, password_hash) VALUES ('u1', 'niclas', 'x')`); err != nil {
		t.Fatal(err)
	}
	return f
}

// set stores a player with the given queue, index, active device and version.
func (f *playerFixture) set(t *testing.T, queue []string, index int, active string, version int64, repeat string) {
	t.Helper()
	if _, err := f.s.Pool.Exec(f.ctx, `INSERT INTO player_state (user_id, queue, original, idx, position_ms, playing,
			shuffle, repeat, active_device, volume, version, queue_version, updated_at)
		VALUES ($1, $2, $2, $3, 1000, true, false, $4, $5, 0.5, $6, 1, now())
		ON CONFLICT (user_id) DO UPDATE SET queue = $2, original = $2, idx = $3, repeat = $4, active_device = $5, version = $6`,
		f.user, queue, index, repeat, active, version); err != nil {
		t.Fatal(err)
	}
}

func online(string) bool { return true }

func TestUpdatePlayerStaleBase(t *testing.T) {
	f := newPlayerFixture(t)
	f.set(t, []string{"a", "b", "c"}, 1, "cast-ap-x", 5, "off")

	// a tab that saw version 4 still thinks song a plays
	p, err := f.s.UpdatePlayer(f.ctx, f.user, &PlayerUpdate{Device: "tab", Index: 0, TrackID: "a", BaseVersion: 4,
		Playing: true, Repeat: "all", Online: online})
	if err != nil {
		t.Fatal(err)
	}
	if p.Index != 1 || p.Repeat != "all" || p.Version != 6 {
		t.Fatalf("stale push: index %d repeat %q version %d, want 1 all 6", p.Index, p.Repeat, p.Version)
	}

	// with the current version the jump is taken
	p, err = f.s.UpdatePlayer(f.ctx, f.user, &PlayerUpdate{Device: "tab", Index: 0, TrackID: "a", BaseVersion: 6,
		Playing: true, Repeat: "all", Online: online})
	if err != nil {
		t.Fatal(err)
	}
	if p.Index != 0 {
		t.Fatalf("current push: index %d, want 0", p.Index)
	}

	// a stale push with a new queue keeps the song that plays now (b)
	f.set(t, []string{"a", "b", "c"}, 1, "cast-ap-x", 10, "off")
	p, err = f.s.UpdatePlayer(f.ctx, f.user, &PlayerUpdate{Device: "tab", Queue: []string{"c", "b", "a"},
		Original: []string{"a", "b", "c"}, Index: 0, BaseVersion: 9, Playing: true, Repeat: "off", Online: online})
	if err != nil {
		t.Fatal(err)
	}
	if p.Index != 1 || p.Queue[p.Index] != "b" {
		t.Fatalf("stale queue: index %d (%s), want 1 (b)", p.Index, p.Queue[p.Index])
	}
}

func TestUpdatePlayerCastPositionNeedsSeek(t *testing.T) {
	f := newPlayerFixture(t)
	f.set(t, []string{"a", "b"}, 0, "cast-ap-x", 1, "off")
	if _, err := f.s.Pool.Exec(f.ctx, `UPDATE player_state SET playing = false, position_ms = 42000 WHERE user_id = $1`, f.user); err != nil {
		t.Fatal(err)
	}
	p, err := f.s.UpdatePlayer(f.ctx, f.user, &PlayerUpdate{Device: "tab", Index: 0, TrackID: "a", BaseVersion: 1,
		PositionMs: 3000, Repeat: "off", Online: online})
	if err != nil {
		t.Fatal(err)
	}
	if p.PositionMs != 42000 {
		t.Fatalf("position without seek: %d, want 42000", p.PositionMs)
	}
	p, err = f.s.UpdatePlayer(f.ctx, f.user, &PlayerUpdate{Device: "tab", Index: 0, TrackID: "a", BaseVersion: p.Version,
		PositionMs: 3000, Seek: true, Repeat: "off", Online: online})
	if err != nil {
		t.Fatal(err)
	}
	if p.PositionMs != 3000 {
		t.Fatalf("position with seek: %d, want 3000", p.PositionMs)
	}
}

func TestAdvancePlayer(t *testing.T) {
	f := newPlayerFixture(t)
	f.set(t, []string{"a", "b"}, 0, "cast-ap-x", 7, "off")
	if p, err := f.s.AdvancePlayer(f.ctx, f.user, "cast-ap-x", 6); err != nil || p != nil {
		t.Fatalf("wrong version: %v %v, want nil", p, err)
	}
	if p, err := f.s.AdvancePlayer(f.ctx, f.user, "cast-cc-y", 7); err != nil || p != nil {
		t.Fatalf("wrong device: %v %v, want nil", p, err)
	}
	p, err := f.s.AdvancePlayer(f.ctx, f.user, "cast-ap-x", 7)
	if err != nil || p == nil {
		t.Fatal(p, err)
	}
	if p.Index != 1 || p.PositionMs != 0 || !p.Playing || p.Version != 8 {
		t.Fatalf("advance: index %d pos %d playing %v version %d, want 1 0 true 8", p.Index, p.PositionMs, p.Playing, p.Version)
	}
	// the end of the queue stops at index 0
	p, err = f.s.AdvancePlayer(f.ctx, f.user, "cast-ap-x", 8)
	if err != nil || p == nil {
		t.Fatal(p, err)
	}
	if p.Index != 0 || p.Playing {
		t.Fatalf("end: index %d playing %v, want 0 false", p.Index, p.Playing)
	}
}

func TestRendererUpdateAndRelease(t *testing.T) {
	f := newPlayerFixture(t)
	f.set(t, []string{"a", "b"}, 0, "cast-ap-x", 3, "off")
	v := 0.2
	if p, err := f.s.RendererUpdate(f.ctx, f.user, "tab", 5000, false, &v); err != nil || p != nil {
		t.Fatalf("not active: %v %v, want nil", p, err)
	}
	p, err := f.s.RendererUpdate(f.ctx, f.user, "cast-ap-x", 5000, true, &v)
	if err != nil || p == nil {
		t.Fatal(p, err)
	}
	if p.PositionMs != 5000 || !p.Playing || p.Volume != 0.2 || p.Version != 4 {
		t.Fatalf("renderer update: %+v", p)
	}
	p, err = f.s.ReleaseDevice(f.ctx, f.user, "cast-ap-x")
	if err != nil || p == nil {
		t.Fatal(p, err)
	}
	if p.Playing || p.ActiveDevice != "" {
		t.Fatalf("release: playing %v active %q", p.Playing, p.ActiveDevice)
	}
}

// A speaker's report must not undo a change it has not seen yet (a pause from
// a tab) and never changes play/pause.
func TestRendererReportNeedsTheVersion(t *testing.T) {
	f := newPlayerFixture(t)
	f.set(t, []string{"a", "b"}, 0, "cast-ap-x", 3, "off")
	if _, err := f.s.UpdatePlayer(f.ctx, f.user, &PlayerUpdate{Device: "tab", Index: 0, TrackID: "a", BaseVersion: 3,
		Playing: false, Repeat: "off", Online: online}); err != nil {
		t.Fatal(err)
	}
	v := 0.3
	if p, err := f.s.RendererReport(f.ctx, f.user, "cast-ap-x", 3, 9000, &v); err != nil || p != nil {
		t.Fatalf("report on version 3: %v %v, want nil", p, err)
	}
	p, err := f.s.Player(f.ctx, f.user)
	if err != nil {
		t.Fatal(err)
	}
	if p.Playing || p.PositionMs == 9000 || p.Volume == 0.3 {
		t.Fatalf("an old report changed the player: %+v", p)
	}
	p, err = f.s.RendererReport(f.ctx, f.user, "cast-ap-x", 4, 9000, &v)
	if err != nil || p == nil {
		t.Fatal(p, err)
	}
	if p.Playing || p.PositionMs != 9000 || p.Volume != 0.3 || p.Version != 5 {
		t.Fatalf("report on version 4: %+v", p)
	}
	if p, err = f.s.RendererReport(f.ctx, f.user, "cast-ap-x", 5, 10000, nil); err != nil || p == nil || p.Version != 5 || p.PositionMs != 10000 {
		t.Fatalf("position alone: %+v %v, want version 5", p, err)
	}
	if p, err = f.s.RendererReport(f.ctx, f.user, "tab", 5, 11000, nil); err != nil || p != nil {
		t.Fatalf("not the active device: %v %v, want nil", p, err)
	}
}

// A stale push with a queue that does not hold the playing song: the song the
// tab picked wins, from its own position.
func TestUpdatePlayerStaleNewQueueTakesThePushedSong(t *testing.T) {
	f := newPlayerFixture(t)
	f.set(t, []string{"a", "b", "c"}, 1, "cast-ap-x", 10, "off")
	p, err := f.s.UpdatePlayer(f.ctx, f.user, &PlayerUpdate{Device: "tab", Queue: []string{"x", "y", "z"},
		Original: []string{"x", "y", "z"}, Index: 2, PositionMs: 0, BaseVersion: 9, Playing: true, Repeat: "off",
		Online: online})
	if err != nil {
		t.Fatal(err)
	}
	if p.Index != 2 || p.PositionMs != 0 {
		t.Fatalf("index %d position %d, want 2 and 0", p.Index, p.PositionMs)
	}
}
