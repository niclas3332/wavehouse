// Package auth handles users, passwords, sessions and the login rate limit.
package auth

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/alexedwards/argon2id"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/niclas3332/wavehouse/internal/db"
	"github.com/niclas3332/wavehouse/internal/secret"
)

const (
	// SessionCookie holds the session token.
	SessionCookie = "wh_session"
	sessionTTL    = 180 * 24 * time.Hour
)

// Errors of the service.
var (
	ErrInvalidLogin  = errors.New("invalid username or password")
	ErrTooManyTries  = errors.New("too many login attempts, try again later")
	ErrUsernameTaken = errors.New("username already taken")
)

// User is an account.
type User struct {
	ID        string    `json:"id"`
	Username  string    `json:"username"`
	IsAdmin   bool      `json:"isAdmin"`
	Locale    string    `json:"locale"`
	CreatedAt time.Time `json:"createdAt"`
	// HideUnavailable hides songs at the services that cannot be downloaded,
	// and albums without any other song.
	HideUnavailable bool `json:"hideUnavailable"`
	// ViaKey: the request came with an API key (never admin, cannot manage
	// keys or the password)
	ViaKey bool `json:"-"`
}

// Service bundles user and session handling.
type Service struct {
	pool   *pgxpool.Pool
	box    *secret.Box
	secure bool
	log    *slog.Logger

	mu       sync.Mutex
	failures map[string][]time.Time // client IP → failed logins
}

// New creates the service. secure sets the Secure flag on cookies.
func New(pool *pgxpool.Pool, box *secret.Box, secure bool, log *slog.Logger) *Service {
	return &Service{pool: pool, box: box, secure: secure, log: log, failures: map[string][]time.Time{}}
}

var argonParams = &argon2id.Params{Memory: 64 * 1024, Iterations: 2, Parallelism: 2, SaltLength: 16, KeyLength: 32}

// HashPassword returns the argon2id hash of a password.
func HashPassword(pw string) (string, error) { return argon2id.CreateHash(pw, argonParams) }

const userCols = `id, username, is_admin, locale, created_at, hide_unavailable`

func scanUser(row pgx.Row) (*User, error) {
	var u User
	if err := row.Scan(&u.ID, &u.Username, &u.IsAdmin, &u.Locale, &u.CreatedAt, &u.HideUnavailable); err != nil {
		return nil, db.NotFound(err)
	}
	return &u, nil
}

// GetUser loads a user by id.
func (s *Service) GetUser(ctx context.Context, id string) (*User, error) {
	return scanUser(s.pool.QueryRow(ctx, `SELECT `+userCols+` FROM users WHERE id = $1`, id))
}

// ListUsers returns all users ordered by name.
func (s *Service) ListUsers(ctx context.Context) ([]User, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+userCols+` FROM users ORDER BY lower(username)`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (User, error) {
		u, err := scanUser(r)
		if err != nil {
			return User{}, err
		}
		return *u, nil
	})
}

// CreateUser adds a user.
func (s *Service) CreateUser(ctx context.Context, username, password string, admin bool) (*User, error) {
	hash, err := HashPassword(password)
	if err != nil {
		return nil, err
	}
	u, err := scanUser(s.pool.QueryRow(ctx, `INSERT INTO users (id, username, password_hash, is_admin) VALUES ($1, $2, $3, $4)
		RETURNING `+userCols, db.NewID(), username, hash, admin))
	if err != nil && strings.Contains(err.Error(), "users_username") {
		return nil, ErrUsernameTaken
	}
	return u, err
}

// UpdateUser changes admin flag and/or password (empty = unchanged).
func (s *Service) UpdateUser(ctx context.Context, id string, admin *bool, password string) error {
	if admin != nil {
		if _, err := s.pool.Exec(ctx, `UPDATE users SET is_admin = $2 WHERE id = $1`, id, *admin); err != nil {
			return err
		}
	}
	if password != "" {
		hash, err := HashPassword(password)
		if err != nil {
			return err
		}
		if _, err := s.pool.Exec(ctx, `UPDATE users SET password_hash = $2 WHERE id = $1`, id, hash); err != nil {
			return err
		}
		// other sessions end with a new password
		if _, err := s.pool.Exec(ctx, `DELETE FROM sessions WHERE user_id = $1`, id); err != nil {
			return err
		}
	}
	return nil
}

// CheckPassword reports whether pw is the password of the user.
func (s *Service) CheckPassword(ctx context.Context, id, pw string) (bool, error) {
	var hash string
	if err := s.pool.QueryRow(ctx, `SELECT password_hash FROM users WHERE id = $1`, id).Scan(&hash); err != nil {
		return false, db.NotFound(err)
	}
	return argon2id.ComparePasswordAndHash(pw, hash)
}

// SetLocale stores the UI language of the user ("", "en", "de").
func (s *Service) SetLocale(ctx context.Context, id, locale string) error {
	_, err := s.pool.Exec(ctx, `UPDATE users SET locale = $2 WHERE id = $1`, id, locale)
	return err
}

// SetHideUnavailable stores whether songs that cannot be downloaded are hidden.
func (s *Service) SetHideUnavailable(ctx context.Context, id string, hide bool) error {
	_, err := s.pool.Exec(ctx, `UPDATE users SET hide_unavailable = $2 WHERE id = $1`, id, hide)
	return err
}

// DeleteUser removes a user with sessions, playlists and likes.
func (s *Service) DeleteUser(ctx context.Context, id string) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, id)
	return err
}

// CountAdmins returns the number of admins.
func (s *Service) CountAdmins(ctx context.Context) (int, error) {
	var n int
	err := s.pool.QueryRow(ctx, `SELECT count(*) FROM users WHERE is_admin`).Scan(&n)
	return n, err
}

// Bootstrap creates the admin from ADMIN_USERNAME/ADMIN_PASSWORD when there
// is no user yet.
func (s *Service) Bootstrap(ctx context.Context, username, password string) error {
	var n int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM users`).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return nil
	}
	if username == "" || len(password) < 8 {
		s.log.Warn("no user exists: set ADMIN_USERNAME and ADMIN_PASSWORD (min. 8 characters) to create the first admin")
		return nil
	}
	if _, err := s.CreateUser(ctx, username, password, true); err != nil {
		return err
	}
	s.log.Info("created admin user", "username", username)
	return nil
}

// ---------- login and sessions ----------

// clientIP returns the address used for the rate limit (first X-Forwarded-For
// entry behind the reverse proxy, else the remote address).
func clientIP(r *http.Request) string {
	if f := r.Header.Get("X-Forwarded-For"); f != "" {
		return strings.TrimSpace(strings.Split(f, ",")[0])
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

const (
	maxFailures   = 10
	failureWindow = 15 * time.Minute
)

func (s *Service) blocked(ip string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	cut := time.Now().Add(-failureWindow)
	list := s.failures[ip][:0]
	for _, t := range s.failures[ip] {
		if t.After(cut) {
			list = append(list, t)
		}
	}
	s.failures[ip] = list
	if len(list) == 0 {
		delete(s.failures, ip)
	}
	return len(list) >= maxFailures
}

func (s *Service) fail(ip string) {
	s.mu.Lock()
	s.failures[ip] = append(s.failures[ip], time.Now())
	s.mu.Unlock()
}

// Login checks the password and starts a session (cookie).
func (s *Service) Login(w http.ResponseWriter, r *http.Request, username, password string) (*User, error) {
	ip := clientIP(r)
	if s.blocked(ip) {
		return nil, ErrTooManyTries
	}
	var id, hash string
	err := s.pool.QueryRow(r.Context(), `SELECT id, password_hash FROM users WHERE lower(username) = lower($1)`,
		strings.TrimSpace(username)).Scan(&id, &hash)
	if errors.Is(err, pgx.ErrNoRows) {
		// same work as a real check, so the answer time does not reveal names
		_, _ = argon2id.ComparePasswordAndHash(password, "$argon2id$v=19$m=65536,t=2,p=2$c29tZXNhbHRzb21lc2FsdA$aGFzaGhhc2hoYXNoaGFzaGhhc2hoYXNoaGFzaGhhc2g")
		s.fail(ip)
		return nil, ErrInvalidLogin
	}
	if err != nil {
		return nil, err
	}
	ok, err := argon2id.ComparePasswordAndHash(password, hash)
	if err != nil {
		return nil, err
	}
	if !ok {
		s.fail(ip)
		return nil, ErrInvalidLogin
	}
	token := secret.RandomToken(32)
	if _, err := s.pool.Exec(r.Context(), `INSERT INTO sessions (token_hash, user_id, expires_at) VALUES ($1, $2, $3)`,
		s.box.Hash(token), id, time.Now().Add(sessionTTL)); err != nil {
		return nil, err
	}
	http.SetCookie(w, &http.Cookie{Name: SessionCookie, Value: token, Path: "/", HttpOnly: true, Secure: s.secure,
		SameSite: http.SameSiteLaxMode, MaxAge: int(sessionTTL.Seconds())})
	return s.GetUser(r.Context(), id)
}

// Logout ends the session of the request.
func (s *Service) Logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(SessionCookie); err == nil {
		_, _ = s.pool.Exec(r.Context(), `DELETE FROM sessions WHERE token_hash = $1`, s.box.Hash(c.Value))
	}
	http.SetCookie(w, &http.Cookie{Name: SessionCookie, Value: "", Path: "/", HttpOnly: true, Secure: s.secure,
		SameSite: http.SameSiteLaxMode, MaxAge: -1})
}

// Resolve returns the user of the API key ("Authorization: Bearer wh_…") or
// of the session cookie, or nil.
func (s *Service) Resolve(r *http.Request) (*User, error) {
	// only a wavehouse key takes this path: another Authorization header (a
	// proxy with a password) leaves the cookie login as it is
	if h := r.Header.Get("Authorization"); strings.HasPrefix(h, "Bearer "+keyPrefix) {
		return s.resolveKey(r.Context(), h)
	}
	c, err := r.Cookie(SessionCookie)
	if err != nil || c.Value == "" {
		return nil, nil
	}
	hash := s.box.Hash(c.Value)
	var uid string
	var lastSeen time.Time
	err = s.pool.QueryRow(r.Context(), `SELECT user_id, last_seen_at FROM sessions WHERE token_hash = $1 AND expires_at > now()`,
		hash).Scan(&uid, &lastSeen)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if time.Since(lastSeen) > time.Hour {
		_, _ = s.pool.Exec(r.Context(), `UPDATE sessions SET last_seen_at = now(), expires_at = $2 WHERE token_hash = $1`,
			hash, time.Now().Add(sessionTTL))
	}
	u, err := s.GetUser(r.Context(), uid)
	if errors.Is(err, db.ErrNotFound) {
		return nil, nil
	}
	return u, err
}

// Cleanup deletes expired sessions once an hour.
func (s *Service) Cleanup(ctx context.Context) {
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		_, _ = s.pool.Exec(ctx, `DELETE FROM sessions WHERE expires_at < now()`)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

type ctxKey struct{}

// WithUser stores the user in the context.
func WithUser(ctx context.Context, u *User) context.Context {
	return context.WithValue(ctx, ctxKey{}, u)
}

// FromContext returns the user of the request (nil when not logged in).
func FromContext(ctx context.Context) *User {
	u, _ := ctx.Value(ctxKey{}).(*User)
	return u
}
