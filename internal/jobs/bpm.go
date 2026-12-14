package jobs

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"
)

// tempo analyses the BPM of a stored file. nil: not analysed (no aubiotrack,
// or it failed), so the backfill tries again; 0: no steady beat.
func (s *Service) tempo(ctx context.Context, path string) *float64 {
	if s.Audio.Aubiotrack == "" {
		return nil
	}
	bpm, err := s.Audio.Tempo(ctx, path)
	if err != nil {
		s.Log.Warn("tempo analysis failed", "file", path, "err", err)
		return nil
	}
	return &bpm
}

// BPMBackfillArgs analyses the tempo of tracks stored before BPM was kept
// (or while aubiotrack was missing).
type BPMBackfillArgs struct{}

func (BPMBackfillArgs) Kind() string { return "bpm_backfill" }
func (BPMBackfillArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: queueSync, MaxAttempts: 1, UniqueOpts: river.UniqueOpts{ByArgs: true, ByState: inFlight}}
}

type bpmBackfillWorker struct {
	river.WorkerDefaults[BPMBackfillArgs]
	s *Service
}

func (w *bpmBackfillWorker) Timeout(*river.Job[BPMBackfillArgs]) time.Duration {
	return 30 * time.Minute
}

const bpmBatch = 200

func (w *bpmBackfillWorker) Work(ctx context.Context, _ *river.Job[BPMBackfillArgs]) error {
	s := w.s
	if s.Audio.Aubiotrack == "" {
		return nil
	}
	rows, err := s.Lib.Pool.Query(ctx, `SELECT id FROM tracks WHERE bpm IS NULL ORDER BY created_at DESC LIMIT $1`, bpmBatch)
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
		bpm, err := s.Audio.Tempo(ctx, s.Lib.FilePath(t))
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil { // e.g. a broken file: keep 0 so it is not tried every day
			s.Log.Warn("tempo analysis failed", "track", id, "err", err)
			bpm = 0
		}
		if _, err := s.Lib.Pool.Exec(ctx, `UPDATE tracks SET bpm = $2 WHERE id = $1 AND bpm IS NULL`, id, bpm); err != nil {
			return err
		}
	}
	if len(ids) > 0 {
		s.publish("library", "")
	}
	if len(ids) == bpmBatch { // more left: go on shortly
		return river.JobSnooze(time.Second)
	}
	return nil
}
