package httpapi

import (
	"errors"
	"net/http"
	"os"
	"strings"

	"github.com/niclas3332/wavehouse/internal/events"
	"github.com/niclas3332/wavehouse/internal/library"
	"github.com/niclas3332/wavehouse/internal/lyrics"
	"github.com/niclas3332/wavehouse/internal/media"
)

func (a *API) registerLibrary() {
	rt := a.Router
	rt.Handle("GET /api/v1/stats", Logged, func(w http.ResponseWriter, r *http.Request) error {
		st, err := a.Lib.Stats(r.Context())
		if err != nil {
			return err
		}
		return OK(w, st)
	})
	rt.Handle("GET /api/v1/tracks", Logged, a.tracks)
	rt.Handle("GET /api/v1/tracks/{id}", Logged, func(w http.ResponseWriter, r *http.Request) error {
		t, err := a.Lib.Track(r.Context(), Me(r).ID, r.PathValue("id"))
		if err != nil {
			return err
		}
		return OK(w, t)
	})
	rt.Handle("PATCH /api/v1/tracks/{id}", Admin, a.updateTrack)
	rt.Handle("GET /api/v1/me/player", Logged, a.player)
	rt.Handle("PUT /api/v1/me/player", Logged, a.savePlayer)
	rt.Handle("PUT /api/v1/me/player/position", Logged, a.savePlayerPosition)
	rt.Handle("DELETE /api/v1/tracks/{id}", Admin, func(w http.ResponseWriter, r *http.Request) error {
		if err := a.Lib.DeleteTrack(r.Context(), r.PathValue("id")); err != nil {
			return err
		}
		a.Events.Publish(eventLibrary)
		return NoContent(w)
	})
	rt.Handle("GET /api/v1/tracks/{id}/stream", Logged, a.stream)
	rt.Handle("GET /api/v1/tracks/{id}/cover", Logged, a.cover)
	rt.Handle("PUT /api/v1/tracks/{id}/like", Logged, func(w http.ResponseWriter, r *http.Request) error {
		return a.like(w, r, true)
	})
	rt.Handle("DELETE /api/v1/tracks/{id}/like", Logged, func(w http.ResponseWriter, r *http.Request) error {
		return a.like(w, r, false)
	})
	rt.Handle("GET /api/v1/tracks/{id}/origin", Logged, a.origin)
	rt.Handle("GET /api/v1/tracks/{id}/lyrics", Logged, a.lyrics)
	rt.Handle("PUT /api/v1/tracks/{id}/lyrics", Admin, a.saveLyrics)
	rt.Handle("POST /api/v1/tracks/{id}/lyrics/reload", Admin, func(w http.ResponseWriter, r *http.Request) error {
		if _, err := a.Lib.TrackLyrics(r.Context(), r.PathValue("id")); err != nil {
			return err
		}
		if err := a.Jobs.FetchLyrics(r.Context(), r.PathValue("id"), true); err != nil {
			return err
		}
		return NoContent(w)
	})
	rt.Handle("GET /api/v1/artists", Logged, func(w http.ResponseWriter, r *http.Request) error {
		list, err := a.Lib.Artists(r.Context())
		if err != nil {
			return err
		}
		return OK(w, list)
	})
	rt.Handle("GET /api/v1/albums", Logged, func(w http.ResponseWriter, r *http.Request) error {
		list, err := a.Lib.Albums(r.Context())
		if err != nil {
			return err
		}
		return OK(w, list)
	})
}

func (a *API) tracks(w http.ResponseWriter, r *http.Request) error {
	q := r.URL.Query()
	limit, err := QueryInt(r, "limit", 5000, 1, 5000)
	if err != nil {
		return err
	}
	offset, err := QueryInt(r, "offset", 0, 0, 1<<30)
	if err != nil {
		return err
	}
	list, total, err := a.Lib.Tracks(r.Context(), Me(r).ID, library.TrackQuery{
		Search: strings.TrimSpace(q.Get("search")), Artist: q.Get("artist"), Album: q.Get("album"),
		Liked: q.Get("liked") == "true", Sort: q.Get("sort"), Limit: limit, Offset: offset,
	})
	if err != nil {
		return err
	}
	return OK(w, map[string]any{"tracks": list, "total": total})
}

func (a *API) updateTrack(w http.ResponseWriter, r *http.Request) error {
	var body struct {
		Title  string   `json:"title"`
		Artist string   `json:"artist"`
		Album  string   `json:"album"`
		Genre  string   `json:"genre"`
		BPM    *float64 `json:"bpm"` // null: unknown
	}
	if err := DecodeJSON(r, &body); err != nil {
		return err
	}
	body.Title = strings.TrimSpace(body.Title)
	if body.Title == "" || len(body.Title) > 300 || len(body.Artist) > 300 || len(body.Album) > 300 || len(body.Genre) > 100 {
		return BadRequest("title is required, max 300 characters per field (genre 100)")
	}
	if body.BPM != nil && (*body.BPM < 20 || *body.BPM > 400) {
		return BadRequest("bpm must be between 20 and 400")
	}
	if err := a.Lib.UpdateTrack(r.Context(), r.PathValue("id"), body.Title, strings.TrimSpace(body.Artist),
		strings.TrimSpace(body.Album), strings.TrimSpace(body.Genre), body.BPM); err != nil {
		return err
	}
	a.Events.Publish(eventLibrary)
	return NoContent(w)
}

// stream sends the audio file with range support (seeking, offline caching).
func (a *API) stream(w http.ResponseWriter, r *http.Request) error {
	t, err := a.Lib.Track(r.Context(), Me(r).ID, r.PathValue("id"))
	if err != nil {
		return err
	}
	f, err := os.Open(a.Lib.FilePath(t))
	if errors.Is(err, os.ErrNotExist) {
		return NotFound("audio file")
	}
	if err != nil {
		return err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "audio/mp4")
	// the file of a track id never changes
	w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
	http.ServeContent(w, r, "", st.ModTime(), f)
	return nil
}

func (a *API) cover(w http.ResponseWriter, r *http.Request) error {
	t, err := a.Lib.Track(r.Context(), Me(r).ID, r.PathValue("id"))
	if err != nil {
		return err
	}
	p := a.Lib.CoverPath(t)
	if p == "" {
		return NotFound("cover")
	}
	f, err := os.Open(p)
	if errors.Is(err, os.ErrNotExist) {
		return NotFound("cover")
	}
	if err != nil {
		return err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "private, max-age=86400")
	http.ServeContent(w, r, "", st.ModTime(), f)
	return nil
}

func (a *API) like(w http.ResponseWriter, r *http.Request, liked bool) error {
	if err := a.Lib.SetLike(r.Context(), Me(r).ID, r.PathValue("id"), liked); err != nil {
		return err
	}
	return NoContent(w)
}

// ---------- playlists ----------

func (a *API) registerPlaylists() {
	rt := a.Router
	rt.Handle("GET /api/v1/playlists", Logged, func(w http.ResponseWriter, r *http.Request) error {
		list, err := a.Lib.Playlists(r.Context(), Me(r).ID)
		if err != nil {
			return err
		}
		return OK(w, list)
	})
	rt.Handle("POST /api/v1/playlists", Logged, a.createPlaylist)
	rt.Handle("GET /api/v1/playlists/{id}", Logged, a.playlist)
	rt.Handle("PATCH /api/v1/playlists/{id}", Logged, a.updatePlaylist)
	rt.Handle("DELETE /api/v1/playlists/{id}", Logged, func(w http.ResponseWriter, r *http.Request) error {
		if err := a.Lib.DeletePlaylist(r.Context(), Me(r).ID, r.PathValue("id")); err != nil {
			return err
		}
		return NoContent(w)
	})
	rt.Handle("POST /api/v1/playlists/{id}/tracks", Logged, a.addToPlaylist)
	rt.Handle("DELETE /api/v1/playlists/{id}/items/{position}", Logged, a.removeFromPlaylist)
	rt.Handle("POST /api/v1/playlists/{id}/move", Logged, a.movePlaylistItem)
	rt.Handle("PUT /api/v1/playlists/{id}/order", Logged, a.reorderPlaylist)
	rt.Handle("POST /api/v1/playlists/{id}/items/remove", Logged, a.removeFromPlaylistMany)
	rt.Handle("PUT /api/v1/me/likes/order", Logged, a.reorderLikes)
	rt.Handle("POST /api/v1/playlists/{id}/sync", Logged, a.syncPlaylist)
	rt.Handle("GET /api/v1/playlists/{id}/image", Logged, func(w http.ResponseWriter, r *http.Request) error {
		p, err := a.Lib.Playlist(r.Context(), Me(r).ID, r.PathValue("id"))
		if err != nil {
			return err
		}
		path := a.Lib.ImagePath(p)
		if path == "" {
			return NotFound("image")
		}
		// the address carries a version of the image
		return serveImage(w, r, path, "private, max-age=31536000, immutable")
	})
}

func (a *API) createPlaylist(w http.ResponseWriter, r *http.Request) error {
	var body struct {
		Name        string `json:"name"`
		Description string `json:"description"`
	}
	if err := DecodeJSON(r, &body); err != nil {
		return err
	}
	body.Name = strings.TrimSpace(body.Name)
	if body.Name == "" || len([]rune(body.Name)) > 200 || len(body.Description) > 2000 {
		return BadRequest("name: 1-200 characters")
	}
	p, err := a.Lib.CreatePlaylist(r.Context(), Me(r).ID, body.Name, strings.TrimSpace(body.Description))
	if err != nil {
		return err
	}
	return OK(w, p)
}

func (a *API) playlist(w http.ResponseWriter, r *http.Request) error {
	uid := Me(r).ID
	p, err := a.Lib.Playlist(r.Context(), uid, r.PathValue("id"))
	if err != nil {
		return err
	}
	items, err := a.Lib.Items(r.Context(), uid, p.ID)
	if err != nil {
		return err
	}
	return OK(w, map[string]any{"playlist": p, "items": items})
}

func (a *API) updatePlaylist(w http.ResponseWriter, r *http.Request) error {
	var body struct {
		Name        *string `json:"name"`
		Description *string `json:"description"`
		SyncEnabled *bool   `json:"syncEnabled"`
		ItemLimit   *int    `json:"itemLimit"` // 0: all songs
	}
	if err := DecodeJSON(r, &body); err != nil {
		return err
	}
	if body.ItemLimit != nil && (*body.ItemLimit < 0 || *body.ItemLimit > 100000) {
		return BadRequest("itemLimit: 0-100000")
	}
	if body.Name != nil {
		n := strings.TrimSpace(*body.Name)
		if n == "" || len([]rune(n)) > 200 {
			return BadRequest("name: 1-200 characters")
		}
		body.Name = &n
	}
	id := r.PathValue("id")
	changed, err := a.Lib.UpdatePlaylist(r.Context(), Me(r).ID, id, library.PlaylistChange{
		Name: body.Name, Description: body.Description, SyncEnabled: body.SyncEnabled, ItemLimit: body.ItemLimit})
	if err != nil {
		return err
	}
	if changed {
		if err := a.Jobs.SyncPlaylist(r.Context(), id, false); err != nil {
			return err
		}
	}
	return NoContent(w)
}

func playlistChangeError(err error) error {
	if library.IsNotManual(err) {
		return Errorf(http.StatusBadRequest, "NOT_MANUAL", "%v", err)
	}
	return err
}

func (a *API) addToPlaylist(w http.ResponseWriter, r *http.Request) error {
	var body struct {
		TrackIDs []string `json:"trackIds"`
	}
	if err := DecodeJSON(r, &body); err != nil {
		return err
	}
	if len(body.TrackIDs) == 0 || len(body.TrackIDs) > 5000 {
		return BadRequest("trackIds: 1-5000 ids")
	}
	if err := a.Lib.AddTracks(r.Context(), Me(r).ID, r.PathValue("id"), body.TrackIDs); err != nil {
		return playlistChangeError(err)
	}
	return NoContent(w)
}

func (a *API) removeFromPlaylist(w http.ResponseWriter, r *http.Request) error {
	pos, err := PathInt(r, "position")
	if err != nil {
		return err
	}
	if err := a.Lib.RemoveItem(r.Context(), Me(r).ID, r.PathValue("id"), int(pos)); err != nil {
		return playlistChangeError(err)
	}
	return NoContent(w)
}

func (a *API) movePlaylistItem(w http.ResponseWriter, r *http.Request) error {
	var body struct {
		From int `json:"from"`
		To   int `json:"to"`
	}
	if err := DecodeJSON(r, &body); err != nil {
		return err
	}
	if body.From < 0 || body.To < 0 {
		return BadRequest("from/to must be >= 0")
	}
	if err := a.Lib.MoveItem(r.Context(), Me(r).ID, r.PathValue("id"), body.From, body.To); err != nil {
		return playlistChangeError(err)
	}
	return NoContent(w)
}

// reorderPlaylist stores a new own order: {positions} of all entries.
func (a *API) reorderPlaylist(w http.ResponseWriter, r *http.Request) error {
	var body struct {
		Positions []int `json:"positions"`
	}
	if err := DecodeJSON(r, &body); err != nil {
		return err
	}
	if len(body.Positions) == 0 || len(body.Positions) > 20000 {
		return BadRequest("positions: 1-20000 entries")
	}
	if err := a.Lib.Reorder(r.Context(), Me(r).ID, r.PathValue("id"), body.Positions); err != nil {
		if errors.Is(err, library.ErrBadOrder) {
			return Errorf(http.StatusConflict, "ORDER_OUTDATED", "%s", err.Error())
		}
		return err
	}
	a.Events.Publish(events.Event{Topic: "playlists", UserID: Me(r).ID})
	return NoContent(w)
}

func (a *API) removeFromPlaylistMany(w http.ResponseWriter, r *http.Request) error {
	var body struct {
		Positions []int `json:"positions"`
	}
	if err := DecodeJSON(r, &body); err != nil {
		return err
	}
	if len(body.Positions) == 0 || len(body.Positions) > 20000 {
		return BadRequest("positions: 1-20000 entries")
	}
	if err := a.Lib.RemoveItems(r.Context(), Me(r).ID, r.PathValue("id"), body.Positions); err != nil {
		return playlistChangeError(err)
	}
	a.Events.Publish(events.Event{Topic: "playlists", UserID: Me(r).ID})
	return NoContent(w)
}

// reorderLikes stores the own order of the liked songs: {trackIds}.
func (a *API) reorderLikes(w http.ResponseWriter, r *http.Request) error {
	var body struct {
		TrackIDs []string `json:"trackIds"`
	}
	if err := DecodeJSON(r, &body); err != nil {
		return err
	}
	if len(body.TrackIDs) == 0 || len(body.TrackIDs) > 50000 {
		return BadRequest("trackIds: 1-50000 ids")
	}
	if err := a.Lib.ReorderLikes(r.Context(), Me(r).ID, body.TrackIDs); err != nil {
		return err
	}
	a.Events.Publish(events.Event{Topic: "library", UserID: Me(r).ID})
	return NoContent(w)
}

func (a *API) syncPlaylist(w http.ResponseWriter, r *http.Request) error {
	var body struct {
		Refresh bool `json:"refresh"`
	}
	_ = DecodeJSON(r, &body)
	p, err := a.Lib.Playlist(r.Context(), Me(r).ID, r.PathValue("id"))
	if err != nil {
		return err
	}
	if p.Source == "manual" {
		return Errorf(http.StatusBadRequest, "NOT_IMPORTED", "manual playlists have no source")
	}
	if err := a.Jobs.SyncPlaylist(r.Context(), p.ID, body.Refresh); err != nil {
		return err
	}
	WriteJSON(w, http.StatusAccepted, map[string]string{"code": "SYNC_STARTED"})
	return nil
}

// lyrics returns the lyrics of a track; when they were never searched, the
// search is queued and Source stays "" (the UI waits for the "lyrics" event).
func (a *API) lyrics(w http.ResponseWriter, r *http.Request) error {
	l, err := a.Lib.TrackLyrics(r.Context(), r.PathValue("id"))
	if err != nil {
		return err
	}
	if l.Source == "" {
		if err := a.Jobs.FetchLyrics(r.Context(), l.TrackID, false); err != nil {
			return err
		}
	}
	return OK(w, l)
}

// saveLyrics stores lyrics an admin wrote or corrected (LRC or plain text;
// empty text marks the song as instrumental).
func (a *API) saveLyrics(w http.ResponseWriter, r *http.Request) error {
	var body struct {
		Body string `json:"body"`
	}
	if err := DecodeJSON(r, &body); err != nil {
		return err
	}
	text := strings.TrimSpace(strings.ReplaceAll(body.Body, "\r\n", "\n"))
	if len(text) > 100_000 {
		return BadRequest("body: at most 100000 characters")
	}
	l, err := a.Lib.TrackLyrics(r.Context(), r.PathValue("id"))
	if err != nil {
		return err
	}
	l.Body, l.Synced, l.Instrumental, l.Source = text, lyrics.IsLRC(text), text == "", library.LyricsManual
	if err := a.Lib.SaveLyrics(r.Context(), l); err != nil {
		return err
	}
	a.Events.Publish(events.Event{Topic: "lyrics"})
	return a.lyrics(w, r)
}

// origin redirects to the page of the song at the service it came from.
func (a *API) origin(w http.ResponseWriter, r *http.Request) error {
	t, err := a.Lib.Track(r.Context(), Me(r).ID, r.PathValue("id"))
	if err != nil {
		return err
	}
	if t.MediaRef == nil || !media.Ref(*t.MediaRef).Valid() {
		return NotFound("page of an uploaded song")
	}
	page, err := a.Catalog.SongPage(r.Context(), media.Ref(*t.MediaRef))
	if err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "private, max-age=3600")
	http.Redirect(w, r, page, http.StatusFound)
	return nil
}

// player returns the stored player with the tracks of the queue (null when
// none). Deleted tracks are left out; index and position follow.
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
	index, position := 0, p.PositionMs
	kept := 0
	for i, id := range p.Queue {
		if i == p.Index {
			index = kept
			if !exists[id] {
				position = 0 // the song itself is gone: the next one from its start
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
	return OK(w, map[string]any{
		"queue": tracks, "original": original, "index": index, "positionMs": position,
		"shuffle": p.Shuffle, "repeat": p.Repeat, "context": p.Context, "updatedAt": p.UpdatedAt,
	})
}

func (a *API) savePlayer(w http.ResponseWriter, r *http.Request) error {
	var p library.PlayerState
	if err := DecodeJSON(r, &p); err != nil {
		return err
	}
	if len(p.Queue) > library.MaxQueue || len(p.Original) > library.MaxQueue {
		return BadRequest("the queue may have at most %d songs", library.MaxQueue)
	}
	if p.Queue == nil {
		p.Queue = []string{}
	}
	if p.Original == nil {
		p.Original = []string{}
	}
	if p.Index < 0 || (len(p.Queue) > 0 && p.Index >= len(p.Queue)) || p.PositionMs < 0 {
		return BadRequest("index or position out of range")
	}
	if p.Repeat != "off" && p.Repeat != "all" && p.Repeat != "one" {
		p.Repeat = "off"
	}
	if len(p.Context) > 2000 {
		return BadRequest("context too long")
	}
	at, err := a.Lib.SavePlayer(r.Context(), Me(r).ID, &p)
	if err != nil {
		return err
	}
	return OK(w, map[string]any{"updatedAt": at})
}

// savePlayerPosition stores song and position only (small: also sent while
// the page closes).
func (a *API) savePlayerPosition(w http.ResponseWriter, r *http.Request) error {
	var body struct {
		TrackID    string `json:"trackId"`
		Index      int    `json:"index"`
		PositionMs int    `json:"positionMs"`
	}
	if err := DecodeJSON(r, &body); err != nil {
		return err
	}
	if body.Index < 0 || body.PositionMs < 0 {
		return BadRequest("index or position out of range")
	}
	at, err := a.Lib.SavePlayerPosition(r.Context(), Me(r).ID, body.TrackID, body.Index, body.PositionMs)
	if errors.Is(err, library.ErrQueueChanged) {
		return Errorf(http.StatusConflict, "QUEUE_CHANGED", "%s", err.Error())
	}
	if err != nil {
		return err
	}
	return OK(w, map[string]any{"updatedAt": at})
}
