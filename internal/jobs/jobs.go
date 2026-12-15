// Package jobs runs the background work with River: synchronize playlists,
// match Spotify tracks to YouTube videos, download and process audio,
// process uploads.
package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivertype"
	"golang.org/x/oauth2"

	"github.com/niclas3332/wavehouse/internal/audio"
	"github.com/niclas3332/wavehouse/internal/catalog"
	"github.com/niclas3332/wavehouse/internal/config"
	"github.com/niclas3332/wavehouse/internal/direct"
	"github.com/niclas3332/wavehouse/internal/events"
	"github.com/niclas3332/wavehouse/internal/library"
	"github.com/niclas3332/wavehouse/internal/lyrics"
	"github.com/niclas3332/wavehouse/internal/media"
	"github.com/niclas3332/wavehouse/internal/sources"
	"github.com/niclas3332/wavehouse/internal/ytdlp"
	"github.com/niclas3332/wavehouse/internal/ytmusic"
)

// Queues.
const (
	queueSync     = river.QueueDefault
	queueMatch    = "match"
	queueDownload = "download"
	queueUpload   = "upload"
)

// inFlight are the states in which a unique job blocks a new one (finished
// jobs do not, so an item can be matched again later).
var inFlight = []rivertype.JobState{rivertype.JobStateAvailable, rivertype.JobStatePending,
	rivertype.JobStateRetryable, rivertype.JobStateRunning, rivertype.JobStateScheduled}

// Service owns the River client and the workers' dependencies.
type Service struct {
	Cfg    *config.Config
	Lib    *library.Service
	Yt     *ytdlp.Runner
	Music  *ytmusic.Client
	Audio  *audio.Tool
	Events *events.Broker
	Log    *slog.Logger
	OAuth  *oauth2.Config  // Spotify source (nil when not configured)
	Direct *direct.Tracker // failures of the web APIs (may be nil)
	// Catalog searches SoundCloud and Bandcamp for the matcher (nil: YouTube only).
	Catalog *catalog.Service
	Lyrics  *lyrics.Client // nil: no lyrics search

	client *river.Client[pgx.Tx]

	mu       sync.Mutex
	progress map[string]float64 // media ref → download percent
	limit    limiter
	switchMu sync.Mutex // one switchService search at a time
}

// Start creates the River client with all workers and starts it.
func (s *Service) Start(ctx context.Context, pool *pgxpool.Pool) error {
	s.progress = map[string]float64{}
	workers := river.NewWorkers()
	river.AddWorker(workers, &syncWorker{s: s})
	river.AddWorker(workers, &syncAllWorker{s: s})
	river.AddWorker(workers, &matchWorker{s: s})
	river.AddWorker(workers, &downloadWorker{s: s})
	river.AddWorker(workers, &uploadWorker{s: s})
	river.AddWorker(workers, &lyricsWorker{s: s})
	river.AddWorker(workers, &lyricsBackfillWorker{s: s})
	river.AddWorker(workers, &genreBackfillWorker{s: s})
	river.AddWorker(workers, &bpmBackfillWorker{s: s})
	client, err := river.NewClient(riverpgxv5.New(pool), &river.Config{
		Queues: map[string]river.QueueConfig{
			queueSync:  {MaxWorkers: 2},
			queueMatch: {MaxWorkers: 2},
			// per service the limiter allows up to DownloadWorker; jobs without a slot are snoozed
			queueDownload: {MaxWorkers: s.Cfg.DownloadWorker * len(media.Services)},
			queueUpload:   {MaxWorkers: 1},
			queueLyrics:   {MaxWorkers: 1}, // LRCLIB allows about one request per second
		},
		Workers: workers,
		PeriodicJobs: []*river.PeriodicJob{
			river.NewPeriodicJob(river.PeriodicInterval(15*time.Minute), func() (river.JobArgs, *river.InsertOpts) {
				return SyncAllArgs{}, nil
			}, &river.PeriodicJobOpts{RunOnStart: true, ID: "sync_all"}),
			river.NewPeriodicJob(river.PeriodicInterval(24*time.Hour), func() (river.JobArgs, *river.InsertOpts) {
				return LyricsBackfillArgs{}, nil
			}, &river.PeriodicJobOpts{RunOnStart: true, ID: "lyrics_backfill"}),
			river.NewPeriodicJob(river.PeriodicInterval(24*time.Hour), func() (river.JobArgs, *river.InsertOpts) {
				return GenreBackfillArgs{}, nil
			}, &river.PeriodicJobOpts{RunOnStart: true, ID: "genre_backfill"}),
			river.NewPeriodicJob(river.PeriodicInterval(24*time.Hour), func() (river.JobArgs, *river.InsertOpts) {
				return BPMBackfillArgs{}, nil
			}, &river.PeriodicJobOpts{RunOnStart: true, ID: "bpm_backfill"}),
		},
		Logger: s.Log.With("component", "river"),
	})
	if err != nil {
		return err
	}
	s.client = client
	return client.Start(ctx)
}

// Stop waits for running jobs (up to the context deadline).
func (s *Service) Stop(ctx context.Context) error {
	if s.client == nil {
		return nil
	}
	return s.client.Stop(ctx)
}

func (s *Service) insert(ctx context.Context, args river.JobArgs) error {
	_, err := s.client.Insert(ctx, args, nil)
	return err
}

// ---------- public actions (API) ----------

// SyncPlaylist queues a sync. refresh asks the source for its newest state first.
func (s *Service) SyncPlaylist(ctx context.Context, playlistID string, refresh bool) error {
	return s.insert(ctx, SyncArgs{PlaylistID: playlistID, Refresh: refresh})
}

// Rematch searches a source item again.
func (s *Service) Rematch(ctx context.Context, itemID int64, userID string) error {
	it, err := s.Lib.Item(ctx, itemID)
	if err != nil {
		return err
	}
	if it.Source != "spotify" { // a song of a service: download it again
		if err := s.Lib.SetItemStatus(ctx, itemID, "downloading", ""); err != nil {
			return err
		}
		return s.insert(ctx, DownloadArgs{ItemID: itemID, Ref: media.NewRef(it.Source, it.ExternalID).String(), UserID: userID})
	}
	if err := s.Lib.SetItemStatus(ctx, itemID, "pending", ""); err != nil {
		return err
	}
	s.publish("downloads", "")
	return s.insert(ctx, MatchArgs{ItemID: itemID, UserID: userID})
}

// Choose downloads the chosen song for a source item.
func (s *Service) Choose(ctx context.Context, itemID int64, ref media.Ref, userID string) error {
	if err := s.Lib.ChooseMedia(ctx, itemID, ref); err != nil {
		return err
	}
	s.publish("downloads", "")
	return s.insert(ctx, DownloadArgs{ItemID: itemID, Ref: ref.String(), UserID: userID})
}

// Skip marks a source item as skipped (no audio wanted).
func (s *Service) Skip(ctx context.Context, itemID int64) error {
	if err := s.Lib.SetItemStatus(ctx, itemID, "skipped", ""); err != nil {
		return err
	}
	s.publish("downloads", "")
	return nil
}

// AddSong downloads a single song of a service into the library.
func (s *Service) AddSong(ctx context.Context, userID string, ref media.Ref, meta library.SongMeta) (int64, error) {
	id, status, err := s.Lib.AddSingle(ctx, userID, ref, meta)
	if err != nil {
		return 0, err
	}
	if status == "done" {
		return id, nil
	}
	if err := s.Lib.SetItemStatus(ctx, id, "downloading", ""); err != nil {
		return 0, err
	}
	s.publish("downloads", "")
	return id, s.insert(ctx, DownloadArgs{ItemID: id, Ref: ref.String(), UserID: userID})
}

// Search searches songs on YouTube Music: first directly through its web
// API (one request), then with yt-dlp when that fails or finds nothing.
func (s *Service) Search(ctx context.Context, query string, n int, cookies []byte) ([]ytdlp.Info, error) {
	return s.search(ctx, query, n, cookies, true)
}

// search: fallbackOnEmpty=false skips yt-dlp when the web API answered
// without results (used for ISRC searches, which often find nothing).
// While YouTube is paused after a rate limit, yt-dlp is not used and a
// PausedError is returned instead.
func (s *Service) search(ctx context.Context, query string, n int, cookies []byte, fallbackOnEmpty bool) ([]ytdlp.Info, error) {
	if s.Music != nil {
		songs, err := direct.Call(s.Direct, ctx, media.YouTube, "search songs (matching)", "yt-dlp", func() ([]ytmusic.Song, error) {
			return s.Music.Songs(ctx, query, n)
		})
		switch {
		case err == nil && (len(songs) > 0 || !fallbackOnEmpty):
			out := make([]ytdlp.Info, len(songs))
			for i, song := range songs {
				out[i] = song.Info()
			}
			return out, nil
		case err != nil:
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}

		}
	}
	if err := s.checkPause(ctx, media.YouTube); err != nil {
		return nil, err
	}
	list, err := s.Yt.Search(ctx, query, n, cookies)
	return list, s.rateLimited(ctx, media.YouTube, err)
}

// Upload queues the processing of an uploaded file.
func (s *Service) Upload(ctx context.Context, args UploadArgs) error { return s.insert(ctx, args) }

// Progress returns the download progress per video.
func (s *Service) Progress() map[string]float64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make(map[string]float64, len(s.progress))
	for k, v := range s.progress {
		out[k] = v
	}
	return out
}

func (s *Service) setProgress(id string, v float64) {
	s.mu.Lock()
	old, ok := s.progress[id]
	if v < 0 {
		delete(s.progress, id)
	} else {
		s.progress[id] = v
	}
	s.mu.Unlock()
	if v < 0 || !ok || v-old >= 5 || v >= 100 {
		s.Events.Publish(events.Event{Topic: "progress", Data: map[string]any{"ref": id, "percent": v}})
	}
}

func (s *Service) publish(topic, userID string) {
	s.Events.Publish(events.Event{Topic: topic, UserID: userID})
}

// ---------- sources ----------

// YourSpotifySecret is the stored secret of a YourSpotify connection.
type YourSpotifySecret struct {
	APIKey string `json:"apiKey"`
}

// Source returns the playlist source of a user.
func (s *Service) Source(ctx context.Context, userID, kind string) (sources.Source, error) {
	base, secret, err := s.Lib.SourceSecret(ctx, userID, kind)
	if err != nil {
		return nil, err
	}
	switch kind {
	case "yourspotify":
		var sec YourSpotifySecret
		if err := json.Unmarshal(secret, &sec); err != nil {
			return nil, err
		}
		return sources.NewYourSpotify(base, sec.APIKey), nil
	case "spotify":
		if s.OAuth == nil {
			return nil, errors.New("Spotify is not configured on this server (SPOTIFY_CLIENT_ID)")
		}
		var tok oauth2.Token
		if err := json.Unmarshal(secret, &tok); err != nil {
			return nil, err
		}
		return sources.NewSpotify(context.WithoutCancel(ctx), s.OAuth, &tok, func(t *oauth2.Token) {
			b, _ := json.Marshal(t)
			if err := s.Lib.UpdateSourceSecret(context.Background(), userID, "spotify", b); err != nil {
				s.Log.Warn("store refreshed spotify token", "err", err)
			}
		}), nil
	}
	return nil, fmt.Errorf("unknown source %q", kind)
}

// lastAttempt reports whether a failing job will not be retried.
func lastAttempt[T river.JobArgs](job *river.Job[T]) bool { return job.Attempt >= job.MaxAttempts }
