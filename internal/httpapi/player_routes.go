package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/niclas3332/wavehouse/internal/events"
	"github.com/niclas3332/wavehouse/internal/library"
)

// One player per user, shared by all devices (like Spotify Connect): every
// change goes to the server, which sends it to all devices as a "player"
// event. Only the active device plays the sound; the others control it.

var deviceIDRe = regexp.MustCompile(`^[A-Za-z0-9-]{8,64}$`)

// deviceOf returns the device of an event stream request (nil: none, e.g. an
// independent session that is not listed).
func deviceOf(r *http.Request) *events.Device {
	q := r.URL.Query()
	id := q.Get("device")
	if !deviceIDRe.MatchString(id) {
		return nil
	}
	cut := func(s string) string {
		if len(s) > 40 {
			return s[:40]
		}
		return s
	}
	browser, os := cut(q.Get("browser")), cut(q.Get("os"))
	// the client hints name the real browser (Brave, Edge, … say "Chrome" in the user agent);
	// the app installed from the browser stays "App", iPhone and iPad stay as the user agent says
	if b := browserFromHints(r.Header.Get("Sec-Ch-Ua")); b != "" && browser != "App" {
		browser = cut(b)
	}
	if p := strings.Trim(r.Header.Get("Sec-Ch-Ua-Platform"), `"`); p != "" && os != "iPhone" && os != "iPad" {
		if p == "Chrome OS" {
			p = "ChromeOS"
		}
		os = cut(p)
	}
	return &events.Device{ID: id, Browser: browser, OS: os}
}

var hintBrandRe = regexp.MustCompile(`"([^"]+)"\s*;\s*v="[^"]*"`)

// browserFromHints returns the browser of a Sec-CH-UA header ("" when none):
// the brand that is neither a made-up one ("Not/A)Brand") nor the engine.
func browserFromHints(h string) string {
	engine := ""
	for _, m := range hintBrandRe.FindAllStringSubmatch(h, -1) {
		b := m[1]
		switch {
		case strings.Contains(b, "Not") && strings.Contains(b, "Brand"):
			continue
		case b == "Chromium":
			engine = b
			continue
		case b == "Google Chrome":
			return "Chrome"
		case b == "Microsoft Edge":
			return "Edge"
		}
		return b
	}
	return engine
}

// playerView is the player as devices see it; position is the one of now.
func playerView(p *library.PlayerState) map[string]any {
	return map[string]any{
		"index": p.Index, "positionMs": p.Position(), "playing": p.Playing, "shuffle": p.Shuffle, "repeat": p.Repeat,
		"context": p.Context, "activeDevice": p.ActiveDevice, "volume": p.Volume, "version": p.Version,
		"queueVersion": p.QueueVersion, "trackId": trackAt(p.Queue, p.Index),
	}
}

func trackAt(queue []string, i int) string {
	if i >= 0 && i < len(queue) {
		return queue[i]
	}
	return ""
}

// publishPlayer sends the change to all devices of the user. by is the device
// that made it (it ignores its own event); seek: devices go to the position.
func (a *API) publishPlayer(userID string, p *library.PlayerState, by string, seek bool) {
	v := playerView(p)
	v["by"], v["seek"] = by, seek
	a.Events.Publish(events.Event{Topic: "player", Data: v, UserID: userID})
}

// player returns the player with the tracks of the queue (null when none).
// Deleted tracks are left out; index and position follow.
func (a *API) player(w http.ResponseWriter, r *http.Request) error {
	p, err := a.Lib.Player(r.Context(), Me(r).ID)
	if err != nil || p == nil {
		if err != nil {
			return err
		}
		return OK(w, nil)
	}
	tracks, err := a.Lib.TracksByIDs(r.Context(), Me(r).ID, p.Queue)
	if err != nil {
		return err
	}
	exists := make(map[string]bool, len(tracks))
	for _, t := range tracks {
		exists[t.ID] = true
	}
	v := playerView(p)
	index, kept := 0, 0
	for i, id := range p.Queue {
		if i == p.Index {
			index = kept
			if !exists[id] {
				v["positionMs"] = 0 // the song itself is gone: the next one from its start
			}
		}
		if exists[id] {
			kept++
		}
	}
	if index >= len(tracks) {
		index = max(0, len(tracks)-1)
	}
	original := make([]string, 0, len(p.Original))
	for _, id := range p.Original {
		if exists[id] {
			original = append(original, id)
		}
	}
	v["queue"], v["original"], v["index"] = tracks, original, index
	return OK(w, v)
}

// savePlayer takes a change of a device. Without queue only song, position,
// playing and the settings change (small: also sent while a page closes).
func (a *API) savePlayer(w http.ResponseWriter, r *http.Request) error {
	var body struct {
		Device     string          `json:"device"`
		Queue      []string        `json:"queue"`
		Original   []string        `json:"original"`
		TrackID    string          `json:"trackId"`
		Index      int             `json:"index"`
		PositionMs int             `json:"positionMs"`
		Playing    bool            `json:"playing"`
		Shuffle    bool            `json:"shuffle"`
		Repeat     string          `json:"repeat"`
		Context    json.RawMessage `json:"context"`
		Volume     *float64        `json:"volume"`
		Seek       bool            `json:"seek"`
	}
	if err := DecodeJSON(r, &body); err != nil {
		return err
	}
	if !deviceIDRe.MatchString(body.Device) {
		return BadRequest("invalid device")
	}
	if len(body.Queue) > library.MaxQueue || len(body.Original) > library.MaxQueue {
		return BadRequest("the queue may have at most %d songs", library.MaxQueue)
	}
	if body.Queue != nil && body.Original == nil {
		body.Original = []string{}
	}
	if body.Index < 0 || (body.Queue != nil && len(body.Queue) > 0 && body.Index >= len(body.Queue)) || body.PositionMs < 0 {
		return BadRequest("index or position out of range")
	}
	if body.Repeat != "off" && body.Repeat != "all" && body.Repeat != "one" {
		body.Repeat = "off"
	}
	if len(body.Context) > 2000 {
		return BadRequest("context too long")
	}
	if body.Volume != nil && (*body.Volume < 0 || *body.Volume > 1) {
		return BadRequest("volume out of range")
	}
	if body.Queue != nil {
		body.TrackID = trackAt(body.Queue, body.Index)
	}
	user := Me(r).ID
	p, err := a.Lib.UpdatePlayer(r.Context(), user, &library.PlayerUpdate{
		Device: body.Device, Queue: body.Queue, Original: body.Original, TrackID: body.TrackID, Index: body.Index,
		PositionMs: body.PositionMs, Playing: body.Playing, Shuffle: body.Shuffle, Repeat: body.Repeat,
		Context: body.Context, Volume: body.Volume,
		Online: func(d string) bool { return a.Events.Online(user, d) },
	})
	if errors.Is(err, library.ErrQueueChanged) {
		return Errorf(http.StatusConflict, "QUEUE_CHANGED", "%s", err.Error())
	}
	if err != nil {
		return err
	}
	a.publishPlayer(user, p, body.Device, body.Seek)
	return OK(w, playerView(p))
}

// transferPlayer moves the sound to another device ("" = none: stops).
func (a *API) transferPlayer(w http.ResponseWriter, r *http.Request) error {
	var body struct {
		Device string `json:"device"`
	}
	if err := DecodeJSON(r, &body); err != nil {
		return err
	}
	user := Me(r).ID
	if body.Device != "" && !a.Events.Online(user, body.Device) {
		return NotFound("device not connected")
	}
	p, err := a.Lib.TransferPlayer(r.Context(), user, body.Device)
	if err != nil {
		return err
	}
	if p == nil {
		return NotFound("no player yet")
	}
	a.publishPlayer(user, p, "", true)
	return OK(w, playerView(p))
}

// deviceGone pauses the player when its active device went away without a
// word (closed, crashed, no network).
func (a *API) deviceGone(userID, deviceID string, at time.Time) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	p, err := a.Lib.StopPlayer(ctx, userID, deviceID, at)
	if err != nil {
		a.Log.Warn("stopping player of a gone device failed", "err", err)
		return
	}
	if p != nil {
		a.publishPlayer(userID, p, "", false)
	}
}
