// Package httpapi is the REST API of the web UI under /api/v1.
package httpapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/niclas3332/wavehouse/internal/auth"
	"github.com/niclas3332/wavehouse/internal/db"
	"github.com/niclas3332/wavehouse/internal/metrics"
)

// Access says who may call a route.
type Access int

const (
	Public Access = iota // everybody
	Logged               // logged-in user
	Admin                // admin
)

// HandlerFunc is a route handler. A returned *Error is sent as JSON; any
// other error becomes 500 and is logged.
type HandlerFunc func(w http.ResponseWriter, r *http.Request) error

// Error is an API error, sent as {"code": ..., "message": ...}. The web UI
// translates the code.
type Error struct {
	Status  int    `json:"-"`
	Code    string `json:"code"`
	Message string `json:"message,omitempty"`
}

func (e *Error) Error() string { return fmt.Sprintf("%d %s: %s", e.Status, e.Code, e.Message) }

// Errorf builds an API error.
func Errorf(status int, code, format string, args ...any) *Error {
	return &Error{Status: status, Code: code, Message: fmt.Sprintf(format, args...)}
}

// BadRequest is a 400 with code MALFORMED.
func BadRequest(format string, args ...any) *Error {
	return Errorf(http.StatusBadRequest, "MALFORMED", format, args...)
}

// NotFound is a 404.
func NotFound(what string) *Error {
	return Errorf(http.StatusNotFound, "NOT_FOUND", "%s not found", what)
}

// Router wraps http.ServeMux with access control, error handling and metrics.
type Router struct {
	Mux  *http.ServeMux
	Auth *auth.Service
	Log  *slog.Logger
}

// Handle registers a route ("GET /api/v1/tracks").
func (rt *Router) Handle(pattern string, access Access, h HandlerFunc) {
	method, route, _ := strings.Cut(pattern, " ")
	rt.Mux.Handle(pattern, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		defer func() {
			metrics.HTTPRequests.WithLabelValues(route, method, strconv.Itoa(sw.status)).Inc()
			metrics.HTTPDuration.WithLabelValues(route, method).Observe(time.Since(start).Seconds())
		}()
		if err := rt.authorize(sw, r, access, h); err != nil {
			rt.sendError(sw, r, err)
		}
	}))
}

func (rt *Router) authorize(w http.ResponseWriter, r *http.Request, access Access, h HandlerFunc) error {
	if access == Public {
		return h(w, r)
	}
	u, err := rt.Auth.Resolve(r)
	if err != nil {
		return err
	}
	if u == nil {
		return Errorf(http.StatusUnauthorized, "NOT_LOGGED_IN", "login required")
	}
	if access == Admin && !u.IsAdmin {
		return Errorf(http.StatusForbidden, "NOT_ADMIN", "admin required")
	}
	return h(w, r.WithContext(auth.WithUser(r.Context(), u)))
}

func (rt *Router) sendError(w http.ResponseWriter, r *http.Request, err error) {
	var apiErr *Error
	switch {
	case errors.As(err, &apiErr):
		WriteJSON(w, apiErr.Status, apiErr)
		return
	case errors.Is(err, db.ErrNotFound):
		WriteJSON(w, http.StatusNotFound, &Error{Code: "NOT_FOUND", Message: "not found"})
		return
	case r.Context().Err() != nil:
		return // client went away
	}
	rt.Log.Error("request failed", "method", r.Method, "path", r.URL.Path, "err", err)
	WriteJSON(w, http.StatusInternalServerError, &Error{Code: "INTERNAL", Message: "internal error"})
}

type statusWriter struct {
	http.ResponseWriter
	status int
	wrote  bool
}

func (s *statusWriter) WriteHeader(code int) {
	if !s.wrote {
		s.status, s.wrote = code, true
	}
	s.ResponseWriter.WriteHeader(code)
}

func (s *statusWriter) Write(b []byte) (int, error) {
	s.wrote = true
	return s.ResponseWriter.Write(b)
}

func (s *statusWriter) Flush() {
	if f, ok := s.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// Unwrap lets http.ResponseController reach the original writer.
func (s *statusWriter) Unwrap() http.ResponseWriter { return s.ResponseWriter }

// WriteJSON sends v as JSON.
func WriteJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// OK sends v with status 200.
func OK(w http.ResponseWriter, v any) error {
	WriteJSON(w, http.StatusOK, v)
	return nil
}

// NoContent sends 204.
func NoContent(w http.ResponseWriter) error {
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// Me returns the user of the request (never nil behind Logged and Admin).
func Me(r *http.Request) *auth.User { return auth.FromContext(r.Context()) }

// DecodeJSON reads a JSON body (max 1 MiB) into v.
func DecodeJSON(r *http.Request, v any) error { return DecodeJSONMax(r, v, 1<<20) }

// DecodeJSONMax reads a JSON body of at most max bytes.
func DecodeJSONMax(r *http.Request, v any, max int64) error {
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, max))
	if err := dec.Decode(v); err != nil {
		if errors.As(err, new(*http.MaxBytesError)) {
			return Errorf(http.StatusRequestEntityTooLarge, "BODY_TOO_LARGE", "the request is larger than %d MB", max>>20)
		}
		return BadRequest("invalid JSON body: %v", err)
	}
	return nil
}

// QueryInt reads an integer parameter within [min, max] (missing: def).
func QueryInt(r *http.Request, name string, def, min, max int) (int, error) {
	v := r.URL.Query().Get(name)
	if v == "" {
		return def, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < min || n > max {
		return 0, BadRequest("%s: integer between %d and %d expected", name, min, max)
	}
	return n, nil
}

// PathInt reads a positive integer path value.
func PathInt(r *http.Request, name string) (int64, error) {
	v, err := strconv.ParseInt(r.PathValue(name), 10, 64)
	if err != nil || v < 0 {
		return 0, NotFound(name)
	}
	return v, nil
}
