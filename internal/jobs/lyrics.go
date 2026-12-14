package jobs

import (
	"context"
	"errors"
	"time"

	"github.com/riverqueue/river"

	"github.com/niclas3332/wavehouse/internal/db"
	"github.com/niclas3332/wavehouse/internal/library"
	"github.com/niclas3332/wavehouse/internal/lyrics"
	"github.com/niclas3332/wavehouse/internal/media"
)

const queueLyrics = "lyrics"

// lyricsRetry is how long "nothing found" stays before the next search.
const lyricsRetry = 30 * 24 * time.Hour

// LyricsArgs searches the lyrics of a track. Force searches again even when
// lyrics are stored (admin "reload").
type LyricsArgs struct {
	TrackID string `json:"track_id" river:"unique"`
	Force   bool   `json:"force"`
}

func (LyricsArgs) Kind() string { return "lyrics" }
func (LyricsArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: queueLyrics, MaxAttempts: 3, UniqueOpts: river.UniqueOpts{ByArgs: true, ByState: inFlight}}
}

// LyricsBackfillArgs queues the lyrics search for tracks without lyrics.
type LyricsBackfillArgs struct{}

func (LyricsBackfillArgs) Kind() string { return "lyrics_backfill" }
func (LyricsBackfillArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: queueLyrics, MaxAttempts: 1, UniqueOpts: river.UniqueOpts{ByArgs: true, ByState: inFlight}}
}

// FetchLyrics queues the lyrics search of a track.
func (s *Service) FetchLyrics(ctx context.Context, trackID string, force bool) error {
	if s.Lyrics == nil {
		return nil
	}
	return s.insert(ctx, LyricsArgs{TrackID: trackID, Force: force})
}

type lyricsBackfillWorker struct {
	river.WorkerDefaults[LyricsBackfillArgs]
	s *Service
}

func (w *lyricsBackfillWorker) Work(ctx context.Context, _ *river.Job[LyricsBackfillArgs]) error {
	ids, err := w.s.Lib.TracksWithoutLyrics(ctx, lyricsRetry, 5000)
	if err != nil || len(ids) == 0 {
		return err
	}
	params := make([]river.InsertManyParams, len(ids))
	for i, id := range ids {
		params[i] = river.InsertManyParams{Args: LyricsArgs{TrackID: id}}
	}
	_, err = w.s.client.InsertMany(ctx, params)
	return err
}

type lyricsWorker struct {
	river.WorkerDefaults[LyricsArgs]
	s *Service
}

func (w *lyricsWorker) Timeout(*river.Job[LyricsArgs]) time.Duration { return 3 * time.Minute }

func (w *lyricsWorker) Work(ctx context.Context, job *river.Job[LyricsArgs]) error {
	err := w.fetch(ctx, job.Args)
	if serr, ok := snooze(err); ok { // YouTube paused: the subtitles wait
		return serr
	}
	return err
}

func (w *lyricsWorker) fetch(ctx context.Context, a LyricsArgs) error {
	s := w.s
	old, err := s.Lib.TrackLyrics(ctx, a.TrackID)
	if errors.Is(err, db.ErrNotFound) {
		return nil // track deleted meanwhile
	}
	if err != nil {
		return err
	}
	if !a.Force && old.Source != "" && (old.Source != library.LyricsNone || time.Since(old.FetchedAt) < lyricsRetry) {
		return nil
	}
	t, err := s.Lib.Track(ctx, "", a.TrackID)
	if err != nil {
		return err
	}
	l := &library.Lyrics{TrackID: t.ID, Source: library.LyricsNone}
	res, err := s.Lyrics.Find(ctx, t.Artist, t.Title, t.Album, t.DurationMs)
	if err != nil {
		return err
	}
	if res != nil {
		l.Synced, l.Instrumental, l.Body, l.Source = res.Synced, res.Instrumental, res.Body, library.LyricsLRCLIB
	} else if t.MediaRef != nil && media.Ref(*t.MediaRef).Service() == media.YouTube {
		// fallback: subtitles the uploader added to the video
		if err := s.checkPause(ctx, media.YouTube); err != nil {
			return err
		}
		cookies, err := s.Lib.CookiesFor(ctx, "")
		if err != nil {
			return err
		}
		vtt, err := s.Yt.Subtitles(ctx, media.Ref(*t.MediaRef).URL(), cookies)
		if err != nil {
			if err := s.rateLimited(ctx, media.YouTube, err); isPaused(err) {
				return err
			}
			s.Log.Info("lyrics: no subtitles", "track", t.ID, "err", err)
		} else if lrc, err := lyrics.FromVTT(vtt); err == nil {
			l.Synced, l.Body, l.Source = true, lrc, library.LyricsYouTube
		}
	}
	if err := s.Lib.SaveLyrics(ctx, l); err != nil {
		return err
	}
	s.publish("lyrics", "")
	return nil
}

// isPaused reports a paused service (after a rate limit).
func isPaused(err error) bool {
	var pe *PausedError
	return errors.As(err, &pe)
}
