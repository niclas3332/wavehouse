// Package telemetry sends an optional usage ping once a day, so the author
// can see how many installations exist and whether they are used. It runs
// only with TELEMETRY=true (off when the variable is missing). Payload lists
// everything that is sent. When the endpoint is not reachable, the data is
// dropped: no retry, no queue.
package telemetry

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
	"runtime"
	"time"

	"github.com/niclas3332/wavehouse/internal/db"
)

// Endpoint receives the ping.
const Endpoint = "https://tracked.niclas.xyz/track"

const (
	firstDelay = time.Minute    // first ping after the start
	interval   = 24 * time.Hour // then once a day
)

// Payload is the complete data of one ping (sent as JSON).
type Payload struct {
	App         string `json:"app"`          // always "wavehouse"
	ID          string `json:"id"`           // random id of this installation, stored in the database
	Version     string `json:"version"`      // app version, e.g. "1.0.0"
	Arch        string `json:"arch"`         // CPU architecture, e.g. "amd64" or "arm64"
	HasTracks   bool   `json:"has_tracks"`   // the library has at least one song
	Active7d    bool   `json:"active_7d"`    // at least one song was played in the last 7 days
	Downloads7d bool   `json:"downloads_7d"` // at least one song was added in the last 7 days
}

// Sender collects the payload and sends it.
type Sender struct {
	pool    db.Querier
	url     string
	version string
	client  *http.Client
	log     *slog.Logger
	// collect gathers the payload; set to a stub in tests.
	collect func(ctx context.Context) (Payload, error)
}

// New returns a Sender for Endpoint.
func New(pool db.Querier, version string, log *slog.Logger) *Sender {
	s := &Sender{pool: pool, url: Endpoint, version: version, client: &http.Client{Timeout: 10 * time.Second}, log: log}
	s.collect = s.fromDatabase
	return s
}

// Run sends the first ping after one minute, then once a day, until ctx ends.
func (s *Sender) Run(ctx context.Context) {
	s.log.Info("telemetry: on. Once a day the app sends anonymous usage data to " + s.url +
		": app, id (random), version, arch, has_tracks, active_7d, downloads_7d. " +
		"To turn it off, remove TELEMETRY or set it to false.")
	timer := time.NewTimer(firstDelay)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			if err := s.Send(ctx); err != nil && ctx.Err() == nil {
				s.log.Info("telemetry: not sent, data dropped", "err", err)
			}
			timer.Reset(interval)
		}
	}
}

// Send collects the payload and posts it once. The caller drops the data
// when an error is returned.
func (s *Sender) Send(ctx context.Context) error {
	p, err := s.collect(ctx)
	if err != nil {
		return fmt.Errorf("collect: %w", err)
	}
	body, err := json.Marshal(p)
	if err != nil {
		return err
	}
	s.log.Info("telemetry: sending", "url", s.url, "data", string(body))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "wavehouse/"+s.version)
	resp, err := s.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return fmt.Errorf("endpoint answered %d", resp.StatusCode)
	}
	return nil
}

func (s *Sender) fromDatabase(ctx context.Context) (Payload, error) {
	id, err := installID(ctx, s.pool)
	if err != nil {
		return Payload{}, err
	}
	p := Payload{App: "wavehouse", ID: id, Version: s.version, Arch: runtime.GOARCH}
	err = s.pool.QueryRow(ctx, `SELECT
		EXISTS (SELECT 1 FROM tracks),
		EXISTS (SELECT 1 FROM plays WHERE started_at > now() - interval '7 days'),
		EXISTS (SELECT 1 FROM tracks WHERE created_at > now() - interval '7 days')`).
		Scan(&p.HasTracks, &p.Active7d, &p.Downloads7d)
	return p, err
}

// installID returns the stored id of this installation. On the first call it
// stores a new one: 32 random bytes from crypto/rand as 64 hex characters.
func installID(ctx context.Context, q db.Querier) (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	var id string
	err := q.QueryRow(ctx, `UPDATE app_settings SET install_id = COALESCE(install_id, $1)
		RETURNING install_id`, hex.EncodeToString(b)).Scan(&id)
	return id, err
}
