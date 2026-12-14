package jobs

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/niclas3332/wavehouse/internal/media"
	"github.com/riverqueue/river"
)

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// GenreBackfillArgs reads the genre tag of tracks stored before the genre
// was kept in the database (the files carry it since the first version).
type GenreBackfillArgs struct{}

func (GenreBackfillArgs) Kind() string { return "genre_backfill" }
func (GenreBackfillArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: queueSync, MaxAttempts: 1, UniqueOpts: river.UniqueOpts{ByArgs: true, ByState: inFlight}}
}

type genreBackfillWorker struct {
	river.WorkerDefaults[GenreBackfillArgs]
	s *Service
}

func (w *genreBackfillWorker) Timeout(*river.Job[GenreBackfillArgs]) time.Duration {
	return 30 * time.Minute
}

func (w *genreBackfillWorker) Work(ctx context.Context, _ *river.Job[GenreBackfillArgs]) error {
	s := w.s
	rows, err := s.Lib.Pool.Query(ctx, `SELECT id FROM tracks WHERE genre IS NULL LIMIT 5000`)
	if err != nil {
		return err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	for _, id := range ids {
		t, err := s.Lib.Track(ctx, "", id)
		if err != nil {
			continue
		}
		genre := "" // checked, none
		if p, err := s.Audio.Probe(ctx, s.Lib.FilePath(t)); err == nil {
			genre = p.Genre
		}
		// the file has none: SoundCloud keeps the genre the uploader set
		if ref := media.Ref(deref(t.MediaRef)); genre == "" && s.Catalog != nil && ref.Service() == media.SoundCloud {
			if g, err := s.Catalog.SoundCloudGenre(ctx, ref); err == nil {
				genre = g
			} else {
				continue // try again with the next run
			}
		}
		if _, err := s.Lib.Pool.Exec(ctx, `UPDATE tracks SET genre = $2 WHERE id = $1`, id, genre); err != nil {
			return err
		}
	}
	if len(ids) > 0 {
		s.publish("library", "")
	}
	return nil
}
