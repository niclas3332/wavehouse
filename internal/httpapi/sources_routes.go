package httpapi

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/oauth2"

	"github.com/niclas3332/wavehouse/internal/auth"
	"github.com/niclas3332/wavehouse/internal/db"
	"github.com/niclas3332/wavehouse/internal/events"
	"github.com/niclas3332/wavehouse/internal/jobs"
	"github.com/niclas3332/wavehouse/internal/library"
	"github.com/niclas3332/wavehouse/internal/logbuf"
	"github.com/niclas3332/wavehouse/internal/matcher"
	"github.com/niclas3332/wavehouse/internal/media"
	"github.com/niclas3332/wavehouse/internal/secret"
	"github.com/niclas3332/wavehouse/internal/sources"
	"github.com/niclas3332/wavehouse/internal/ytdlp"
)

var eventLibrary = events.Event{Topic: "library"}

func (a *API) registerSources() {
	rt := a.Router
	rt.Handle("GET /api/v1/sources", Logged, a.sourceAccounts)
	rt.Handle("PUT /api/v1/sources/yourspotify", Logged, a.connectYourSpotify)
	rt.Handle("DELETE /api/v1/sources/{kind}", Logged, func(w http.ResponseWriter, r *http.Request) error {
		if err := a.Lib.DeleteSourceAccount(r.Context(), Me(r).ID, r.PathValue("kind")); err != nil {
			return err
		}
		return NoContent(w)
	})
	rt.Handle("GET /api/v1/sources/{kind}/playlists", Logged, a.sourcePlaylists)
	rt.Handle("POST /api/v1/sources/{kind}/import", Logged, a.importSourcePlaylists)
	rt.Handle("GET /api/v1/sources/spotify/login", Logged, a.spotifyLogin)
	rt.Handle("GET /api/v1/sources/spotify/callback", Logged, a.spotifyCallback)

	rt.Handle("POST /api/v1/import/url", Logged, a.importURL)
	rt.Handle("GET /api/v1/media/state", Logged, a.mediaStates)

	rt.Handle("GET /api/v1/downloads", Logged, a.downloads)
	rt.Handle("GET /api/v1/pauses", Logged, func(w http.ResponseWriter, r *http.Request) error {
		list, err := a.Lib.Pauses(r.Context())
		if err != nil {
			return err
		}
		return OK(w, list)
	})
	rt.Handle("GET /api/v1/admin/jobs", Admin, func(w http.ResponseWriter, r *http.Request) error {
		q, err := a.Jobs.Queue(r.Context())
		if err != nil {
			return err
		}
		return OK(w, q)
	})
	// cancel jobs: {ids} or all of {kind} ({} = all downloads and searches)
	rt.Handle("POST /api/v1/admin/jobs/cancel", Admin, func(w http.ResponseWriter, r *http.Request) error {
		var body struct {
			IDs  []int64 `json:"ids"`
			Kind string  `json:"kind"`
		}
		if err := DecodeJSON(r, &body); err != nil {
			return err
		}
		n, err := a.Jobs.CancelJobs(r.Context(), body.IDs, body.Kind)
		if errors.Is(err, jobs.ErrJobDone) {
			return Errorf(http.StatusConflict, "JOB_DONE", "%s", err.Error())
		}
		if err != nil {
			return err
		}
		return OK(w, map[string]int{"cancelled": n})
	})
	rt.Handle("GET /api/v1/admin/logs", Admin, func(w http.ResponseWriter, r *http.Request) error {
		if a.Logs == nil {
			return OK(w, []logbuf.Entry{})
		}
		return OK(w, a.Logs.List())
	})
	rt.Handle("DELETE /api/v1/admin/logs", Admin, func(w http.ResponseWriter, r *http.Request) error {
		if a.Logs != nil {
			a.Logs.Clear()
		}
		return NoContent(w)
	})
	rt.Handle("DELETE /api/v1/admin/pauses/{service}", Admin, func(w http.ResponseWriter, r *http.Request) error {
		if err := a.Jobs.Resume(r.Context(), r.PathValue("service")); err != nil {
			return err
		}
		return NoContent(w)
	})
	rt.Handle("GET /api/v1/review", Logged, func(w http.ResponseWriter, r *http.Request) error {
		list, err := a.Lib.ExternalItems(r.Context(), library.ItemFilter{Statuses: []string{"needs_review"}, UserID: a.scope(r)})
		if err != nil {
			return err
		}
		return OK(w, list)
	})
	rt.Handle("GET /api/v1/items/{id}/search", Logged, a.itemSearch)
	rt.Handle("POST /api/v1/items/{id}/choose", Logged, a.itemChoose)
	rt.Handle("POST /api/v1/items/{id}/retry", Logged, func(w http.ResponseWriter, r *http.Request) error {
		id, err := PathInt(r, "id")
		if err != nil {
			return err
		}
		if err := a.Jobs.Rematch(r.Context(), id, Me(r).ID); err != nil {
			return err
		}
		return NoContent(w)
	})
	// starts all failed and cancelled songs (of the user's playlists; admins: all) again
	rt.Handle("POST /api/v1/items/retry-all", Logged, func(w http.ResponseWriter, r *http.Request) error {
		n := 0
		for range 50 { // 1000 per round; a started song leaves the list
			list, err := a.Lib.ExternalItems(r.Context(), library.ItemFilter{Statuses: []string{"failed", "cancelled"}, UserID: a.scope(r), Limit: 1000})
			if err != nil {
				return err
			}
			if len(list) == 0 {
				break
			}
			for _, it := range list {
				if err := a.Jobs.Rematch(r.Context(), it.ID, Me(r).ID); err != nil {
					return err
				}
				n++
			}
		}
		return OK(w, map[string]int{"started": n})
	})
	rt.Handle("POST /api/v1/items/{id}/skip", Logged, func(w http.ResponseWriter, r *http.Request) error {
		id, err := PathInt(r, "id")
		if err != nil {
			return err
		}
		if err := a.Jobs.Skip(r.Context(), id); err != nil {
			return err
		}
		return NoContent(w)
	})

	rt.Handle("POST /api/v1/uploads", Logged, a.upload)
	rt.Handle("GET /api/v1/uploads", Logged, a.uploads)
}

// scope limits lists to the user's playlists; admins see everything.
func (a *API) scope(r *http.Request) string {
	if u := Me(r); u.IsAdmin {
		return ""
	}
	return Me(r).ID
}

// ---------- source accounts ----------

func (a *API) sourceAccounts(w http.ResponseWriter, r *http.Request) error {
	list, err := a.Lib.SourceAccounts(r.Context(), Me(r).ID)
	if err != nil {
		return err
	}
	return OK(w, map[string]any{"accounts": list, "spotifyAvailable": a.Cfg.SpotifyEnabled() && a.Cfg.BaseURL != ""})
}

func (a *API) connectYourSpotify(w http.ResponseWriter, r *http.Request) error {
	var body struct {
		BaseURL string `json:"baseUrl"`
		APIKey  string `json:"apiKey"`
	}
	if err := DecodeJSON(r, &body); err != nil {
		return err
	}
	base := strings.TrimRight(strings.TrimSpace(body.BaseURL), "/")
	u, err := url.Parse(base)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return Errorf(http.StatusBadRequest, "INVALID_URL", "address must start with https:// or http://")
	}
	key := strings.TrimSpace(body.APIKey)
	if key == "" {
		return Errorf(http.StatusBadRequest, "MISSING_API_KEY", "API key is required")
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	list, err := sources.NewYourSpotify(base, key).Playlists(ctx)
	if err != nil {
		if sources.IsStatus(err, http.StatusUnauthorized) {
			return Errorf(http.StatusBadRequest, "SOURCE_UNAUTHORIZED", "the API key was not accepted")
		}
		return Errorf(http.StatusBadGateway, "SOURCE_UNREACHABLE", "%v", err)
	}
	sec, _ := json.Marshal(jobs.YourSpotifySecret{APIKey: key})
	if err := a.Lib.SaveSourceAccount(r.Context(), Me(r).ID, "yourspotify", base, u.Host, sec); err != nil {
		return err
	}
	return OK(w, map[string]int{"playlists": len(list)})
}

// SourcePlaylist is a playlist of a source with its import state.
type SourcePlaylist struct {
	sources.Playlist
	ImportedID *string `json:"importedId"` // wavehouse playlist id when imported
}

func (a *API) sourcePlaylists(w http.ResponseWriter, r *http.Request) error {
	kind := r.PathValue("kind")
	src, err := a.Jobs.Source(r.Context(), Me(r).ID, kind)
	if errors.Is(err, db.ErrNotFound) {
		return Errorf(http.StatusBadRequest, "SOURCE_NOT_CONNECTED", "source not connected")
	}
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	list, err := src.Playlists(ctx)
	if err != nil {
		return sourceError(err)
	}
	mine, err := a.Lib.Playlists(r.Context(), Me(r).ID)
	if err != nil {
		return err
	}
	imported := map[string]string{}
	for _, p := range mine {
		if p.Source == kind {
			imported[p.SourceRef] = p.ID
		}
	}
	out := make([]SourcePlaylist, 0, len(list))
	for _, p := range list {
		sp := SourcePlaylist{Playlist: p}
		if id, ok := imported[p.ID]; ok {
			sp.ImportedID = &id
		}
		out = append(out, sp)
	}
	return OK(w, out)
}

func sourceError(err error) error {
	switch {
	case sources.IsStatus(err, http.StatusUnauthorized):
		return Errorf(http.StatusBadGateway, "SOURCE_UNAUTHORIZED", "the source rejected the credentials")
	case sources.IsStatus(err, http.StatusBadRequest):
		return Errorf(http.StatusBadGateway, "SOURCE_ERROR", "%v", err)
	}
	return Errorf(http.StatusBadGateway, "SOURCE_UNREACHABLE", "%v", err)
}

func (a *API) importSourcePlaylists(w http.ResponseWriter, r *http.Request) error {
	kind := r.PathValue("kind")
	var body struct {
		Playlists []struct {
			ID    string `json:"id"`
			Name  string `json:"name"`
			Image string `json:"image"`
		} `json:"playlists"`
		Limit int `json:"limit"` // only the newest N songs (0: all)
		// the liked songs of Spotify feed the liked songs here (default true)
		AsLikes *bool `json:"asLikes"`
	}
	if err := DecodeJSON(r, &body); err != nil {
		return err
	}
	if len(body.Playlists) == 0 || len(body.Playlists) > 500 {
		return BadRequest("playlists: 1-500 entries")
	}
	if body.Limit < 0 || body.Limit > 100000 {
		return BadRequest("limit: 0-100000")
	}
	if _, _, err := a.Lib.SourceSecret(r.Context(), Me(r).ID, kind); err != nil {
		return Errorf(http.StatusBadRequest, "SOURCE_NOT_CONNECTED", "source not connected")
	}
	var ids []string
	for _, p := range body.Playlists {
		name := strings.TrimSpace(p.Name)
		if name == "" {
			name = p.ID
		}
		if p.ID == sources.LikedID && (kind == "yourspotify" || kind == "spotify") {
			name = "Liked Songs (Spotify)"
		}
		pl, err := a.Lib.ImportPlaylist(r.Context(), Me(r).ID, kind, p.ID, name, p.Image, body.Limit)
		if err != nil {
			return err
		}
		if p.ID == sources.LikedID && (kind == "yourspotify" || kind == "spotify") {
			want := body.AsLikes == nil || *body.AsLikes
			if want != pl.AsLikes {
				if err := a.Lib.SetAsLikes(r.Context(), Me(r).ID, pl.ID, want); err != nil {
					return err
				}
			}
		}
		if err := a.Jobs.SyncPlaylist(r.Context(), pl.ID, false); err != nil {
			return err
		}
		ids = append(ids, pl.ID)
	}
	return OK(w, map[string]any{"playlistIds": ids})
}

// ---------- Spotify OAuth (optional direct source) ----------

const spotifyStateCookie = "wh_spotify_state"

func (a *API) spotifyLogin(w http.ResponseWriter, r *http.Request) error {
	if a.Jobs.OAuth == nil {
		return Errorf(http.StatusBadRequest, "SPOTIFY_NOT_CONFIGURED", "set SPOTIFY_CLIENT_ID and SPOTIFY_CLIENT_SECRET")
	}
	state := secret.RandomToken(24)
	http.SetCookie(w, &http.Cookie{Name: spotifyStateCookie, Value: state, Path: "/api/v1/sources/spotify", HttpOnly: true,
		Secure: a.Cfg.SecureCookies(), SameSite: http.SameSiteLaxMode, MaxAge: 600})
	http.Redirect(w, r, a.Jobs.OAuth.AuthCodeURL(state, oauth2.SetAuthURLParam("show_dialog", "true")), http.StatusFound)
	return nil
}

func (a *API) spotifyCallback(w http.ResponseWriter, r *http.Request) error {
	fail := func(reason string) error {
		http.Redirect(w, r, "/settings?spotify="+url.QueryEscape(reason), http.StatusFound)
		return nil
	}
	if a.Jobs.OAuth == nil {
		return fail("not_configured")
	}
	c, err := r.Cookie(spotifyStateCookie)
	http.SetCookie(w, &http.Cookie{Name: spotifyStateCookie, Value: "", Path: "/api/v1/sources/spotify", MaxAge: -1})
	if err != nil || subtle.ConstantTimeCompare([]byte(c.Value), []byte(r.URL.Query().Get("state"))) != 1 {
		return fail("state")
	}
	if e := r.URL.Query().Get("error"); e != "" {
		return fail(e)
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	tok, err := a.Jobs.OAuth.Exchange(ctx, r.URL.Query().Get("code"))
	if err != nil {
		a.Log.Warn("spotify token exchange", "err", err)
		return fail("exchange")
	}
	name, err := sources.NewSpotify(ctx, a.Jobs.OAuth, tok, nil).Me(ctx)
	if err != nil {
		a.Log.Warn("spotify me", "err", err)
		return fail("me")
	}
	sec, _ := json.Marshal(tok)
	if err := a.Lib.SaveSourceAccount(r.Context(), Me(r).ID, "spotify", "", name, sec); err != nil {
		return err
	}
	http.Redirect(w, r, "/import?spotify=connected", http.StatusFound)
	return nil
}

// ---------- YouTube ----------

// importURL imports a link: a YouTube playlist (synced), or a single song of
// YouTube, SoundCloud or Bandcamp (also a media ref like soundcloud:123).
func (a *API) importURL(w http.ResponseWriter, r *http.Request) error {
	var body struct {
		URL string `json:"url"`
		// optional, from a search result
		Title      string `json:"title"`
		Artist     string `json:"artist"`
		DurationMs int    `json:"durationMs"`
		Cover      string `json:"cover"` // song cover (https)
		Name       string `json:"name"`  // playlist name
		Image      string `json:"image"` // playlist cover (https)
		Limit      int    `json:"limit"` // playlist: only the newest N songs (0: all)
	}
	if err := DecodeJSON(r, &body); err != nil {
		return err
	}
	if body.Limit < 0 || body.Limit > 100000 {
		return BadRequest("limit: 0-100000")
	}
	in := strings.TrimSpace(body.URL)
	if ytdlp.IsPlaylistURL(in) {
		list := ytdlp.PlaylistID(in)
		ref := "https://www.youtube.com/playlist?list=" + url.QueryEscape(list)
		if strings.Contains(strings.ToLower(in), "music.youtube.com") {
			ref = "https://music.youtube.com/playlist?list=" + url.QueryEscape(list)
		}
		name := strings.TrimSpace(body.Name)
		if name == "" || len(name) > 300 {
			name = "YouTube " + list
		}
		p, err := a.Lib.ImportPlaylist(r.Context(), Me(r).ID, "youtube", ref, name, httpsURL(body.Image), body.Limit)
		if err != nil {
			return err
		}
		if err := a.Jobs.SyncPlaylist(r.Context(), p.ID, false); err != nil {
			return err
		}
		return OK(w, map[string]any{"type": "playlist", "playlistId": p.ID})
	}
	ref, err := a.resolveRef(r.Context(), in)
	if err != nil {
		return err
	}
	meta := library.SongMeta{Title: limit(body.Title, 300), Artist: limit(body.Artist, 300),
		DurationMs: max(body.DurationMs, 0), CoverURL: httpsURL(body.Cover)}
	if _, err := a.Jobs.AddSong(r.Context(), Me(r).ID, ref, meta); err != nil {
		return err
	}
	return OK(w, map[string]any{"type": "song", "ref": ref})
}

// resolveRef turns a link or ref into a media ref. SoundCloud page URLs carry
// no id, so yt-dlp looks them up (only single tracks).
func (a *API) resolveRef(ctx context.Context, in string) (media.Ref, error) {
	if ref, ok := media.ParseRef(in); ok {
		return ref, nil
	}
	if !media.IsSoundCloudURL(in) {
		return "", Errorf(http.StatusBadRequest, "INVALID_MEDIA_URL", "not a link to a song or a YouTube playlist")
	}
	cookies, err := a.Lib.CookiesFor(ctx, auth.FromContext(ctx).ID)
	if err != nil {
		return "", err
	}
	c, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	info, err := a.Yt.Info(c, in, cookies)
	if err != nil {
		return "", Errorf(http.StatusBadGateway, "YTDLP_FAILED", "%v", err)
	}
	ref := info.Ref()
	if ref.Service() != media.SoundCloud || !ref.Valid() {
		return "", Errorf(http.StatusBadRequest, "INVALID_MEDIA_URL", "only single SoundCloud tracks can be added")
	}
	return ref, nil
}

func httpsURL(s string) string {
	s = strings.TrimSpace(s)
	if !strings.HasPrefix(s, "https://") || len(s) > 2000 {
		return ""
	}
	return s
}

func limit(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) > n {
		return ""
	}
	return s
}

// ytmusicSearch searches songs (type=songs) or albums (type=albums) on YouTube Music.
// mediaStates says which songs (refs=youtube:a,soundcloud:b; max 100) are in
// the library or on their way.
func (a *API) mediaStates(w http.ResponseWriter, r *http.Request) error {
	var refs []string
	for _, s := range strings.Split(r.URL.Query().Get("refs"), ",") {
		if ref := media.Ref(strings.TrimSpace(s)); ref.Valid() {
			refs = append(refs, ref.String())
		}
	}
	if len(refs) > 100 {
		return BadRequest("refs: at most 100")
	}
	states, err := a.Lib.MediaStates(r.Context(), refs)
	if err != nil {
		return err
	}
	return OK(w, states)
}

// ---------- downloads and review ----------

func (a *API) downloads(w http.ResponseWriter, r *http.Request) error {
	scope := a.scope(r)
	active, err := a.Lib.ExternalItems(r.Context(), library.ItemFilter{
		Statuses: []string{"pending", "matching", "downloading"}, UserID: scope})
	if err != nil {
		return err
	}
	failed, err := a.Lib.ExternalItems(r.Context(), library.ItemFilter{Statuses: []string{"failed", "cancelled"}, UserID: scope, Limit: 500})
	if err != nil {
		return err
	}
	done, err := a.Lib.ExternalItems(r.Context(), library.ItemFilter{Statuses: []string{"done"}, UserID: scope, Limit: 50})
	if err != nil {
		return err
	}
	return OK(w, map[string]any{"active": active, "failed": failed, "done": done, "progress": a.Jobs.Progress()})
}

// itemSearch searches YouTube for the review list (q defaults to artist + title).
func (a *API) itemSearch(w http.ResponseWriter, r *http.Request) error {
	id, err := PathInt(r, "id")
	if err != nil {
		return err
	}
	it, err := a.Lib.Item(r.Context(), id)
	if err != nil {
		return err
	}
	target := matcher.Target{Title: it.Title, DurationMs: it.DurationMs}
	for _, s := range strings.Split(it.Artist, ", ") {
		if s != "" {
			target.Artists = append(target.Artists, s)
		}
	}
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if q == "" {
		q = matcher.Query(target)
	}
	cookies, err := a.Lib.CookiesFor(r.Context(), Me(r).ID)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()
	results, err := a.Jobs.Search(ctx, q, 8, cookies)
	var pe *jobs.PausedError
	if errors.As(err, &pe) {
		return Errorf(http.StatusServiceUnavailable, "SOURCE_PAUSED", "%v", err)
	}
	if err != nil {
		return Errorf(http.StatusBadGateway, "YTDLP_FAILED", "%v", err)
	}
	st, err := a.Lib.GetSettings(r.Context())
	if err != nil {
		return err
	}
	return OK(w, matcher.Rank(target, results, st.Matcher()))
}

func (a *API) itemChoose(w http.ResponseWriter, r *http.Request) error {
	id, err := PathInt(r, "id")
	if err != nil {
		return err
	}
	var body struct {
		Ref string `json:"ref"` // media ref or song URL
	}
	if err := DecodeJSON(r, &body); err != nil {
		return err
	}
	ref, err := a.resolveRef(r.Context(), body.Ref)
	if err != nil {
		return err
	}
	if err := a.Jobs.Choose(r.Context(), id, ref, Me(r).ID); err != nil {
		return err
	}
	return NoContent(w)
}

// ---------- uploads ----------

var audioExt = map[string]bool{".mp3": true, ".m4a": true, ".aac": true, ".flac": true, ".wav": true, ".ogg": true,
	".opus": true, ".wma": true, ".aiff": true, ".aif": true, ".alac": true, ".webm": true, ".mp4": true}

func (a *API) upload(w http.ResponseWriter, r *http.Request) error {
	maxBytes := int64(a.Cfg.MaxUploadMB) << 20
	r.Body = http.MaxBytesReader(w, r.Body, maxBytes*20+(1<<20))
	mr, err := r.MultipartReader()
	if err != nil {
		return BadRequest("multipart form expected")
	}
	dir := filepath.Join(a.Cfg.DataDir, "tmp")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	type result struct {
		File  string `json:"file"`
		ID    int64  `json:"id,omitempty"`
		Error string `json:"error,omitempty"`
	}
	var results []result
	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return BadRequest("read upload: %v", err)
		}
		name := filepath.Base(part.FileName())
		if part.FormName() != "files" || name == "" || name == "." {
			part.Close()
			continue
		}
		if !audioExt[strings.ToLower(filepath.Ext(name))] {
			results = append(results, result{File: name, Error: "UNSUPPORTED_FILE_TYPE"})
			part.Close()
			continue
		}
		id, err := a.saveUpload(r.Context(), part, dir, name, maxBytes)
		part.Close()
		if err != nil {
			results = append(results, result{File: name, Error: err.Error()})
			continue
		}
		results = append(results, result{File: name, ID: id})
	}
	if len(results) == 0 {
		return BadRequest("no files")
	}
	return OK(w, results)
}

func (a *API) saveUpload(ctx context.Context, part *multipart.Part, dir, name string, maxBytes int64) (int64, error) {
	f, err := os.CreateTemp(dir, "upload-*"+strings.ToLower(filepath.Ext(name)))
	if err != nil {
		return 0, err
	}
	n, err := io.Copy(f, io.LimitReader(part, maxBytes+1))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil && n > maxBytes {
		err = fmt.Errorf("FILE_TOO_LARGE")
	}
	if err != nil {
		os.Remove(f.Name())
		return 0, err
	}
	uid := auth.FromContext(ctx).ID
	var id int64
	if err := a.Lib.Pool.QueryRow(ctx, `INSERT INTO uploads (user_id, file_name) VALUES ($1, $2) RETURNING id`, uid, name).Scan(&id); err != nil {
		os.Remove(f.Name())
		return 0, err
	}
	if err := a.Jobs.Upload(ctx, jobs.UploadArgs{UploadID: id, TempPath: f.Name(), FileName: name, UserID: uid}); err != nil {
		return 0, err
	}
	return id, nil
}

func (a *API) uploads(w http.ResponseWriter, r *http.Request) error {
	rows, err := a.Lib.Pool.Query(r.Context(), `SELECT u.id, u.file_name, u.status, u.error, coalesce(u.track_id, ''), u.created_at,
		coalesce(t.title, ''), coalesce(t.artist, '')
		FROM uploads u LEFT JOIN tracks t ON t.id = u.track_id WHERE u.user_id = $1 ORDER BY u.id DESC LIMIT 100`, Me(r).ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	type upload struct {
		ID        int64     `json:"id"`
		FileName  string    `json:"fileName"`
		Status    string    `json:"status"`
		Error     string    `json:"error"`
		TrackID   string    `json:"trackId"`
		CreatedAt time.Time `json:"createdAt"`
		Title     string    `json:"title"`
		Artist    string    `json:"artist"`
	}
	list := []upload{}
	for rows.Next() {
		var u upload
		if err := rows.Scan(&u.ID, &u.FileName, &u.Status, &u.Error, &u.TrackID, &u.CreatedAt, &u.Title, &u.Artist); err != nil {
			return err
		}
		list = append(list, u)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	return OK(w, list)
}
