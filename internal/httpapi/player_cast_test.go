package httpapi

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/niclas3332/wavehouse/internal/airplay/device"
	"github.com/niclas3332/wavehouse/internal/auth"
	"github.com/niclas3332/wavehouse/internal/cast"
	"github.com/niclas3332/wavehouse/internal/db"
	"github.com/niclas3332/wavehouse/internal/events"
	"github.com/niclas3332/wavehouse/internal/library"
	"github.com/niclas3332/wavehouse/internal/secret"
)

const speakerID = "cast-ap-aabbccddeeff"

// quietOutput is a speaker that does what it is told and reports nothing.
type quietOutput struct{ ev chan cast.OutputEvent }

func (quietOutput) Load(context.Context, library.Track, string, int) error { return nil }
func (quietOutput) Pause(context.Context) error                            { return nil }
func (quietOutput) Resume(context.Context) error                           { return nil }
func (quietOutput) Seek(context.Context, int) error                        { return nil }
func (quietOutput) SetVolume(context.Context, float64) error               { return nil }
func (quietOutput) Volume(context.Context) (float64, bool)                 { return 0, false }
func (o quietOutput) Events() <-chan cast.OutputEvent                      { return o.ev }
func (quietOutput) Close()                                                 {}

type castRig struct {
	a     *API
	ctx   context.Context
	opens int
}

func newCastRig(t *testing.T, castOn bool) *castRig {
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
	lib := &library.Service{Pool: pool, DataDir: t.TempDir(), MediaDir: t.TempDir(), Box: secret.New("x")}
	for _, sql := range []string{
		`INSERT INTO users (id, username, password_hash) VALUES ('u1', 'niclas', 'x'), ('u2', 'anna', 'x')`,
		`INSERT INTO tracks (id, title, source, file_path) VALUES ('a', 'a', 'upload', 'a'), ('b', 'b', 'upload', 'b')`,
		`INSERT INTO player_state (user_id, queue, original, idx, position_ms, playing, shuffle, repeat, active_device,
			volume, version, queue_version, updated_at)
		 VALUES ('u1', '{a,b}', '{a,b}', 0, 0, true, false, 'off', '', 0.5, 1, 1, now()),
		        ('u2', '{a,b}', '{a,b}', 0, 0, true, false, 'off', '', 0.5, 1, 1, now())`,
	} {
		if _, err := pool.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	rig := &castRig{ctx: ctx}
	rig.a = &API{Lib: lib, Events: events.New(), Log: log}
	if castOn {
		m := cast.NewManager(lib, rig.a.Events, log, "ffmpeg", "http://192.168.1.2:8080", ":8080", "secret")
		m.NewOutput = func(context.Context, cast.Speaker) (cast.Output, error) {
			rig.opens++
			return quietOutput{ev: make(chan cast.OutputEvent)}, nil
		}
		m.Registry.Upsert(cast.Speaker{ID: speakerID, Kind: "airplay", Name: "Küche"})
		rig.a.Cast = m
		rig.a.Events.Speakers = m.Registry.Devices
		t.Cleanup(m.Close)
	}
	return rig
}

// call runs a handler as the user and returns the status and the error code.
func (rg *castRig) call(t *testing.T, h HandlerFunc, user, method string, body any) (int, string) {
	t.Helper()
	data, _ := json.Marshal(body)
	r := httptest.NewRequest(method, "/", bytes.NewReader(data))
	r.Header.Set("Content-Type", "application/json")
	r = r.WithContext(auth.WithUser(r.Context(), &auth.User{ID: user, Username: map[string]string{"u1": "niclas", "u2": "anna"}[user]}))
	w := httptest.NewRecorder()
	err := h(w, r)
	if err == nil {
		return w.Code, ""
	}
	if e, ok := err.(*Error); ok {
		return e.Status, e.Code
	}
	t.Fatalf("handler error: %v", err)
	return 0, ""
}

func (rg *castRig) player(t *testing.T, user string) *library.PlayerState {
	t.Helper()
	p, err := rg.a.Lib.Player(rg.ctx, user)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestTransferToSpeaker(t *testing.T) {
	rg := newCastRig(t, true)
	if st, code := rg.call(t, rg.a.transferPlayer, "u1", "POST", map[string]string{"device": speakerID}); st != 200 {
		t.Fatalf("transfer: %d %s", st, code)
	}
	if p := rg.player(t, "u1"); p.ActiveDevice != speakerID {
		t.Fatalf("active %q, want the speaker", p.ActiveDevice)
	}
	if rg.opens != 1 {
		t.Fatalf("speaker opened %d times, want 1", rg.opens)
	}
}

func TestTransferBusy(t *testing.T) {
	rg := newCastRig(t, true)
	rg.call(t, rg.a.transferPlayer, "u1", "POST", map[string]string{"device": speakerID})
	if st, code := rg.call(t, rg.a.transferPlayer, "u2", "POST", map[string]string{"device": speakerID}); st != 409 || code != "CAST_BUSY" {
		t.Fatalf("second user: %d %s, want 409 CAST_BUSY", st, code)
	}
	if p := rg.player(t, "u1"); p.ActiveDevice != speakerID || !p.Playing {
		t.Fatalf("first user: active %q playing %v", p.ActiveDevice, p.Playing)
	}
	for _, d := range rg.a.Events.Devices("u2") {
		if d.ID == speakerID && d.Busy != "niclas" {
			t.Fatalf("u2 sees busy %q, want niclas", d.Busy)
		}
	}
}

func TestTransferUnknown(t *testing.T) {
	rg := newCastRig(t, true)
	if st, code := rg.call(t, rg.a.transferPlayer, "u1", "POST", map[string]string{"device": "cast-cc-0000000000"}); st != 404 || code != "CAST_UNKNOWN" {
		t.Fatalf("unknown: %d %s, want 404 CAST_UNKNOWN", st, code)
	}
}

func TestPlayWakesSpeaker(t *testing.T) {
	rg := newCastRig(t, true)
	// paused on the speaker, no renderer (it ended after a long pause)
	if _, err := rg.a.Lib.Pool.Exec(rg.ctx, `UPDATE player_state SET active_device = $1, playing = false WHERE user_id = 'u1'`, speakerID); err != nil {
		t.Fatal(err)
	}
	p := rg.player(t, "u1")
	st, code := rg.call(t, rg.a.savePlayer, "u1", "PUT", map[string]any{"device": "tab-00000001", "trackId": "a", "index": 0,
		"playing": true, "repeat": "off", "baseVersion": p.Version})
	if st != 200 {
		t.Fatalf("play: %d %s", st, code)
	}
	if rg.opens != 1 {
		t.Fatalf("speaker opened %d times, want 1", rg.opens)
	}
	if p := rg.player(t, "u1"); p.ActiveDevice != speakerID || !p.Playing {
		t.Fatalf("active %q playing %v, want the speaker playing", p.ActiveDevice, p.Playing)
	}
}

func TestCastOff(t *testing.T) {
	rg := newCastRig(t, false)
	if st, code := rg.call(t, rg.a.transferPlayer, "u1", "POST", map[string]string{"device": speakerID}); st != 503 || code != "CAST_OFF" {
		t.Fatalf("off: %d %s, want 503 CAST_OFF", st, code)
	}
	if d := rg.a.Events.Devices("u1"); len(d) != 0 {
		t.Fatalf("devices %v, want none", d)
	}
}

func TestCastStream(t *testing.T) {
	rg := newCastRig(t, true)
	if err := os.WriteFile(rg.a.Lib.MediaDir+"/a", []byte("audio"), 0o644); err != nil {
		t.Fatal(err)
	}
	get := func(token string) int {
		r := httptest.NewRequest("GET", "/api/v1/cast/stream/"+token, nil)
		r.SetPathValue("token", token)
		w := httptest.NewRecorder()
		if err := rg.a.castStream(w, r); err != nil {
			if e, ok := err.(*Error); ok {
				return e.Status
			}
			t.Fatal(err)
		}
		return w.Code
	}
	if st := get(cast.SignStream(rg.a.Cast.StreamSecret(), "a", time.Now().Add(time.Hour))); st != 200 {
		t.Fatalf("valid token: %d", st)
	}
	if st := get(cast.SignStream([]byte("wrong"), "a", time.Now().Add(time.Hour))); st != 403 {
		t.Fatalf("wrong token: %d, want 403", st)
	}
}

var _ http.Handler = http.NotFoundHandler()

// One speaker of the group the user plays on takes its own volume; other
// speakers, bad volumes and users without a group are refused.
func TestSpeakerVolumeRoutes(t *testing.T) {
	rg := newCastRig(t, true)
	for _, id := range []string{"cast-ap-aaa", "cast-ap-bbb"} {
		rg.a.Cast.Registry.Upsert(cast.Speaker{ID: id, Kind: "airplay", Name: id, AirPlay: &device.Device{}})
	}
	group := "cast-ap-aaa,cast-ap-bbb"
	if st, code := rg.call(t, rg.a.setSpeakerVolume, "u1", "PUT", map[string]any{"speaker": "cast-ap-aaa", "volume": 0.3}); st != 404 {
		t.Fatalf("volume without a group: %d %s, want 404", st, code)
	}
	if st, code := rg.call(t, rg.a.transferPlayer, "u1", "POST", map[string]string{"device": group}); st != 200 {
		t.Fatalf("transfer to the group: %d %s", st, code)
	}
	if st, code := rg.call(t, rg.a.setSpeakerVolume, "u1", "PUT", map[string]any{"speaker": "cast-ap-aaa", "volume": 0.3}); st != 204 {
		t.Fatalf("speaker volume: %d %s, want 204", st, code)
	}
	if st, _ := rg.call(t, rg.a.setSpeakerVolume, "u1", "PUT", map[string]any{"speaker": speakerID, "volume": 0.3}); st != 404 {
		t.Fatalf("volume of a speaker outside the group: %d, want 404", st)
	}
	if st, _ := rg.call(t, rg.a.setSpeakerVolume, "u1", "PUT", map[string]any{"speaker": "cast-ap-aaa", "volume": 1.5}); st != 400 {
		t.Fatalf("volume 1.5: %d, want 400", st)
	}
	if st, _ := rg.call(t, rg.a.setSpeakerVolume, "u2", "PUT", map[string]any{"speaker": "cast-ap-aaa", "volume": 0.3}); st != 404 {
		t.Fatalf("another user's group: %d, want 404", st)
	}
	if st, _ := rg.call(t, rg.a.speakerVolumes, "u1", "GET", nil); st != 200 {
		t.Fatalf("GET volumes: %d, want 200", st)
	}
}

// A speaker that cannot be reached: the old speaker has stopped already, so the
// player is paused and free instead of shown as playing on the old one.
func TestTransferFailureFreesTheOldSpeaker(t *testing.T) {
	rg := newCastRig(t, true)
	other := "cast-ap-bbbbbbbbbbbb"
	rg.a.Cast.Registry.Upsert(cast.Speaker{ID: other, Kind: "airplay", Name: "Bad"})
	rg.a.Cast.NewOutput = func(_ context.Context, sp cast.Speaker) (cast.Output, error) {
		if sp.ID == other {
			return nil, fmt.Errorf("dial tcp: i/o timeout")
		}
		return quietOutput{ev: make(chan cast.OutputEvent)}, nil
	}
	if st, code := rg.call(t, rg.a.transferPlayer, "u1", "POST", map[string]string{"device": speakerID}); st != 200 {
		t.Fatalf("first transfer: %d %s", st, code)
	}
	if st, code := rg.call(t, rg.a.transferPlayer, "u1", "POST", map[string]string{"device": other}); st != 502 || code != "CAST_LOST" {
		t.Fatalf("second transfer: %d %s, want 502 CAST_LOST", st, code)
	}
	if p := rg.player(t, "u1"); p.ActiveDevice != "" || p.Playing {
		t.Fatalf("active %q playing %v, want paused and free", p.ActiveDevice, p.Playing)
	}
}
