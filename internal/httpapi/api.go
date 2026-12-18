package httpapi

import (
	"context"
	"errors"
	"github.com/niclas3332/wavehouse/internal/logbuf"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/niclas3332/wavehouse/internal/auth"
	"github.com/niclas3332/wavehouse/internal/cast"
	"github.com/niclas3332/wavehouse/internal/catalog"
	"github.com/niclas3332/wavehouse/internal/config"
	"github.com/niclas3332/wavehouse/internal/direct"
	"github.com/niclas3332/wavehouse/internal/events"
	"github.com/niclas3332/wavehouse/internal/images"
	"github.com/niclas3332/wavehouse/internal/jobs"
	"github.com/niclas3332/wavehouse/internal/library"
	"github.com/niclas3332/wavehouse/internal/media"
	"github.com/niclas3332/wavehouse/internal/ytdlp"
)

// API holds the dependencies of all routes.
type API struct {
	Router  *Router
	Cfg     *config.Config
	Auth    *auth.Service
	Lib     *library.Service
	Jobs    *jobs.Service
	Catalog *catalog.Service
	Images  *images.Cache   // pictures of the services, kept on disk
	Direct  *direct.Tracker // failures of the services' web APIs
	Yt      *ytdlp.Runner
	Events  *events.Broker
	Cast    *cast.Manager // speakers in the home network (nil: CAST_DEVICES off)
	Log     *slog.Logger
	Logs    *logbuf.Buffer // last warnings and errors (nil: none kept)
	Version string
}

// keyStreamCheck is how often an event stream opened with an API key checks
// that the key still exists (a deleted key ends its stream).
var keyStreamCheck = 20 * time.Second

// Register adds all routes.
func (a *API) Register() {
	a.registerAuth()    // auth_routes.go: login, me, users, settings, cookies
	a.registerLibrary() // library_routes.go: tracks, stream, likes, artists, albums
	a.registerPlaylists()
	a.registerSources() // sources_routes.go: YourSpotify, Spotify, YouTube import, downloads, review, uploads
	a.registerCatalog() // catalog_routes.go: search, artist and album pages of the music services, pictures
	a.registerStats()   // stats_routes.go: plays, listening stats, storage
	a.registerCast()    // cast_routes.go: stream URLs of Chromecasts, speaker codes, pairings
	a.registerShares()  // share_routes.go: download of the audio file, share links (public)
	a.registerKeys()    // key_routes.go: API keys for apps like Home Assistant
	// player_routes.go: shared player of all devices
	a.Events.OnDeviceGone = a.deviceGone
	a.Router.Handle("GET /api/v1/events", Logged, func(w http.ResponseWriter, r *http.Request) error {
		if Me(r).ViaKey {
			// a deleted key ends its open stream
			ctx, cancel := context.WithCancel(r.Context())
			defer cancel()
			go a.watchKey(ctx, cancel, r)
			r = r.WithContext(ctx)
		}
		a.Events.Serve(w, r, Me(r).ID, deviceOf(r))
		return nil
	})
}

// watchKey cancels the stream when the key of the request no longer resolves.
func (a *API) watchKey(ctx context.Context, cancel context.CancelFunc, r *http.Request) {
	t := time.NewTicker(keyStreamCheck)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			u, err := a.Auth.Resolve(r.WithContext(ctx))
			if err == nil && u == nil {
				cancel()
				return
			}
		}
	}
}

// ---------- auth, me, admin ----------

func (a *API) registerAuth() {
	rt := a.Router
	rt.Handle("POST /api/v1/auth/login", Public, a.login)
	rt.Handle("POST /api/v1/auth/logout", Public, func(w http.ResponseWriter, r *http.Request) error {
		a.Auth.Logout(w, r)
		return NoContent(w)
	})
	rt.Handle("GET /api/v1/me", Logged, a.me)
	rt.Handle("PUT /api/v1/me/locale", Logged, a.setLocale)
	rt.Handle("PUT /api/v1/me/hide-unavailable", Logged, a.setHideUnavailable)
	rt.Handle("PUT /api/v1/me/password", Logged, a.changePassword)
	rt.Handle("GET /api/v1/me/cookies", Logged, func(w http.ResponseWriter, r *http.Request) error {
		return a.cookieInfo(w, r, Me(r).ID)
	})
	rt.Handle("PUT /api/v1/me/cookies", Logged, func(w http.ResponseWriter, r *http.Request) error {
		return a.setCookies(w, r, Me(r).ID)
	})
	rt.Handle("DELETE /api/v1/me/cookies", Logged, func(w http.ResponseWriter, r *http.Request) error {
		return a.deleteCookies(w, r, Me(r).ID)
	})

	rt.Handle("GET /api/v1/admin/users", Admin, a.listUsers)
	rt.Handle("POST /api/v1/admin/users", Admin, a.createUser)
	rt.Handle("PATCH /api/v1/admin/users/{id}", Admin, a.updateUser)
	rt.Handle("DELETE /api/v1/admin/users/{id}", Admin, a.deleteUser)
	rt.Handle("GET /api/v1/admin/settings", Admin, func(w http.ResponseWriter, r *http.Request) error {
		st, err := a.Lib.GetSettings(r.Context())
		if err != nil {
			return err
		}
		return OK(w, st)
	})
	rt.Handle("PUT /api/v1/admin/settings", Admin, a.saveSettings)
	rt.Handle("GET /api/v1/admin/cookies", Admin, func(w http.ResponseWriter, r *http.Request) error {
		return a.cookieInfo(w, r, library.GlobalScope)
	})
	rt.Handle("PUT /api/v1/admin/cookies", Admin, func(w http.ResponseWriter, r *http.Request) error {
		return a.setCookies(w, r, library.GlobalScope)
	})
	rt.Handle("DELETE /api/v1/admin/cookies", Admin, func(w http.ResponseWriter, r *http.Request) error {
		return a.deleteCookies(w, r, library.GlobalScope)
	})
	rt.Handle("GET /api/v1/admin/ytdlp", Admin, func(w http.ResponseWriter, r *http.Request) error {
		v, err := a.Yt.Version(r.Context())
		if err != nil {
			return Errorf(http.StatusInternalServerError, "YTDLP_FAILED", "%v", err)
		}
		return OK(w, map[string]string{"version": v})
	})
	rt.Handle("POST /api/v1/admin/ytdlp/update", Admin, func(w http.ResponseWriter, r *http.Request) error {
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Minute)
		defer cancel()
		out, err := a.Yt.Update(ctx)
		if err != nil {
			return Errorf(http.StatusInternalServerError, "YTDLP_UPDATE_FAILED", "%s", out)
		}
		v, _ := a.Yt.Version(ctx)
		return OK(w, map[string]string{"output": out, "version": v})
	})
}

func (a *API) login(w http.ResponseWriter, r *http.Request) error {
	var body struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := DecodeJSON(r, &body); err != nil {
		return err
	}
	u, err := a.Auth.Login(w, r, body.Username, body.Password)
	switch {
	case errors.Is(err, auth.ErrInvalidLogin):
		return Errorf(http.StatusUnauthorized, "INVALID_LOGIN", "invalid username or password")
	case errors.Is(err, auth.ErrTooManyTries):
		return Errorf(http.StatusTooManyRequests, "TOO_MANY_ATTEMPTS", "too many login attempts")
	case err != nil:
		return err
	}
	return OK(w, u)
}

func (a *API) me(w http.ResponseWriter, r *http.Request) error {
	return OK(w, map[string]any{
		"user":    Me(r),
		"version": a.Version,
		"features": map[string]bool{
			"spotify": a.Cfg.SpotifyEnabled() && a.Cfg.BaseURL != "",
		},
	})
}

func (a *API) setLocale(w http.ResponseWriter, r *http.Request) error {
	var body struct {
		Locale string `json:"locale"`
	}
	if err := DecodeJSON(r, &body); err != nil {
		return err
	}
	if body.Locale != "" && body.Locale != "en" && body.Locale != "de" {
		return BadRequest("locale must be '', en or de")
	}
	if err := a.Auth.SetLocale(r.Context(), Me(r).ID, body.Locale); err != nil {
		return err
	}
	return NoContent(w)
}

func (a *API) setHideUnavailable(w http.ResponseWriter, r *http.Request) error {
	var body struct {
		Hide bool `json:"hide"`
	}
	if err := DecodeJSON(r, &body); err != nil {
		return err
	}
	if err := a.Auth.SetHideUnavailable(r.Context(), Me(r).ID, body.Hide); err != nil {
		return err
	}
	return NoContent(w)
}

func (a *API) changePassword(w http.ResponseWriter, r *http.Request) error {
	if err := sessionOnly(r); err != nil {
		return err
	}
	var body struct {
		Current string `json:"current"`
		New     string `json:"new"`
	}
	if err := DecodeJSON(r, &body); err != nil {
		return err
	}
	if len(body.New) < 8 {
		return Errorf(http.StatusBadRequest, "PASSWORD_TOO_SHORT", "at least 8 characters")
	}
	ok, err := a.Auth.CheckPassword(r.Context(), Me(r).ID, body.Current)
	if err != nil {
		return err
	}
	if !ok {
		return Errorf(http.StatusBadRequest, "WRONG_PASSWORD", "current password is wrong")
	}
	if err := a.Auth.UpdateUser(r.Context(), Me(r).ID, nil, body.New); err != nil {
		return err
	}
	a.Auth.Logout(w, r)
	return NoContent(w)
}

func (a *API) listUsers(w http.ResponseWriter, r *http.Request) error {
	list, err := a.Auth.ListUsers(r.Context())
	if err != nil {
		return err
	}
	return OK(w, list)
}

func validUsername(s string) bool {
	if len(s) < 2 || len(s) > 40 {
		return false
	}
	for _, c := range s {
		if !(c == '_' || c == '-' || c == '.' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z') {
			return false
		}
	}
	return true
}

func (a *API) createUser(w http.ResponseWriter, r *http.Request) error {
	var body struct {
		Username string `json:"username"`
		Password string `json:"password"`
		IsAdmin  bool   `json:"isAdmin"`
	}
	if err := DecodeJSON(r, &body); err != nil {
		return err
	}
	body.Username = strings.TrimSpace(body.Username)
	if !validUsername(body.Username) {
		return Errorf(http.StatusBadRequest, "INVALID_USERNAME", "2-40 characters: letters, digits, . _ -")
	}
	if len(body.Password) < 8 {
		return Errorf(http.StatusBadRequest, "PASSWORD_TOO_SHORT", "at least 8 characters")
	}
	u, err := a.Auth.CreateUser(r.Context(), body.Username, body.Password, body.IsAdmin)
	if errors.Is(err, auth.ErrUsernameTaken) {
		return Errorf(http.StatusConflict, "USERNAME_TAKEN", "username already taken")
	}
	if err != nil {
		return err
	}
	return OK(w, u)
}

func (a *API) updateUser(w http.ResponseWriter, r *http.Request) error {
	var body struct {
		IsAdmin  *bool  `json:"isAdmin"`
		Password string `json:"password"`
	}
	if err := DecodeJSON(r, &body); err != nil {
		return err
	}
	id := r.PathValue("id")
	if body.Password != "" && len(body.Password) < 8 {
		return Errorf(http.StatusBadRequest, "PASSWORD_TOO_SHORT", "at least 8 characters")
	}
	if body.IsAdmin != nil && !*body.IsAdmin && id == Me(r).ID {
		return Errorf(http.StatusBadRequest, "LAST_ADMIN", "you cannot remove your own admin rights")
	}
	if _, err := a.Auth.GetUser(r.Context(), id); err != nil {
		return err
	}
	if err := a.Auth.UpdateUser(r.Context(), id, body.IsAdmin, body.Password); err != nil {
		return err
	}
	return NoContent(w)
}

func (a *API) deleteUser(w http.ResponseWriter, r *http.Request) error {
	id := r.PathValue("id")
	if id == Me(r).ID {
		return Errorf(http.StatusBadRequest, "CANNOT_DELETE_SELF", "you cannot delete yourself")
	}
	if err := a.Auth.DeleteUser(r.Context(), id); err != nil {
		return err
	}
	return NoContent(w)
}

func (a *API) saveSettings(w http.ResponseWriter, r *http.Request) error {
	var st library.Settings
	if err := DecodeJSON(r, &st); err != nil {
		return err
	}
	switch {
	case st.TolerancePercent < 0 || st.TolerancePercent > 50:
		return BadRequest("tolerancePercent: 0-50")
	case st.ToleranceMinSeconds < 0 || st.ToleranceMinSeconds > 60:
		return BadRequest("toleranceMinSeconds: 0-60")
	case st.MinMatchScore < 0 || st.MinMatchScore > 100:
		return BadRequest("minMatchScore: 0-100")
	case st.SilenceThresholdDB < -90 || st.SilenceThresholdDB > -20:
		return BadRequest("silenceThresholdDb: -90 to -20")
	case st.SilenceMinSeconds < 0.1 || st.SilenceMinSeconds > 10:
		return BadRequest("silenceMinSeconds: 0.1-10")
	case st.SyncIntervalHours < 1 || st.SyncIntervalHours > 168:
		return BadRequest("syncIntervalHours: 1-168")
	case st.ParallelDownloads < 1 || st.ParallelDownloads > a.Cfg.DownloadWorker:
		return BadRequest("parallelDownloads: 1-%d (DOWNLOAD_WORKERS)", a.Cfg.DownloadWorker)
	case st.DownloadWaitMinSeconds < 0 || st.DownloadWaitMinSeconds > 600:
		return BadRequest("downloadWaitMinSeconds: 0-600")
	case st.DownloadWaitMaxSeconds < st.DownloadWaitMinSeconds || st.DownloadWaitMaxSeconds > 600:
		return BadRequest("downloadWaitMaxSeconds: downloadWaitMinSeconds-600")
	case st.RateLimitPauseMinutes < 1 || st.RateLimitPauseMinutes > 24*60:
		return BadRequest("rateLimitPauseMinutes: 1-1440")
	}
	services := []string{}
	for _, x := range media.Services { // known services, in search order, once
		for _, y := range st.MatchServices {
			if x == y {
				services = append(services, x)
				break
			}
		}
	}
	if len(services) == 0 || len(services) != len(st.MatchServices) {
		return BadRequest("matchServices: at least one of youtube, soundcloud, bandcamp, each once")
	}
	st.MatchServices = services
	if err := a.Lib.SaveSettings(r.Context(), &st); err != nil {
		return err
	}
	return OK(w, st)
}

// ---------- cookies.txt ----------

func (a *API) cookieInfo(w http.ResponseWriter, r *http.Request, scope string) error {
	st, err := a.Lib.CookieInfo(r.Context(), scope)
	if err != nil {
		return err
	}
	return OK(w, st)
}

// setCookies stores a cookies.txt sent as {"content": "..."}.
func (a *API) setCookies(w http.ResponseWriter, r *http.Request, scope string) error {
	var body struct {
		Content string `json:"content"`
	}
	// a cookies.txt exported from the whole browser easily has more than 1 MB
	if err := DecodeJSONMax(r, &body, 20<<20); err != nil {
		return err
	}
	c := strings.TrimSpace(body.Content)
	if !looksLikeCookies(c) {
		return Errorf(http.StatusBadRequest, "INVALID_COOKIES", "not a cookies.txt in Netscape format")
	}
	if err := a.Lib.SetCookies(r.Context(), scope, []byte(c+"\n")); err != nil {
		return err
	}
	return a.cookieInfo(w, r, scope)
}

// looksLikeCookies checks for the Netscape format: tab-separated lines with 7 fields.
func looksLikeCookies(s string) bool {
	for _, line := range strings.Split(s, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || (strings.HasPrefix(line, "#") && !strings.HasPrefix(line, "#HttpOnly_")) {
			continue
		}
		if len(strings.Split(line, "\t")) >= 7 {
			return true
		}
	}
	return false
}

func (a *API) deleteCookies(w http.ResponseWriter, r *http.Request, scope string) error {
	if err := a.Lib.DeleteCookies(r.Context(), scope); err != nil {
		return err
	}
	return NoContent(w)
}
