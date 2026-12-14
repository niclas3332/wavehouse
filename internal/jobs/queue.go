package jobs

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/niclas3332/wavehouse/internal/media"
)

// JobInfo is a waiting or running job for the admin's queue view.
type JobInfo struct {
	ID          int64      `json:"id"`
	Kind        string     `json:"kind"`
	Queue       string     `json:"queue"`
	State       string     `json:"state"` // running, available, retryable, scheduled, pending
	Attempt     int        `json:"attempt"`
	MaxAttempts int        `json:"maxAttempts"`
	ScheduledAt time.Time  `json:"scheduledAt"`
	AttemptedAt *time.Time `json:"attemptedAt"`
	Error       string     `json:"error"` // of the last attempt
	ItemID      int64      `json:"itemId,omitempty"`
	Ref         string     `json:"ref,omitempty"`
	Service     string     `json:"service,omitempty"`
	Title       string     `json:"title"` // song, file or playlist the job works on
	Artist      string     `json:"artist"`
}

// QueueCount counts jobs of a kind in a state.
type QueueCount struct {
	Kind  string `json:"kind"`
	State string `json:"state"`
	Count int    `json:"count"`
}

// QueueOverview is the state of the job queues.
type QueueOverview struct {
	Counts []QueueCount `json:"counts"`
	Jobs   []JobInfo    `json:"jobs"` // the first 500, running first
	// Workers per queue; downloads are also limited per service
	Workers           map[string]int `json:"workers"`
	DownloadsPerSvc   int            `json:"downloadsPerService"`
	ParallelDownloads int            `json:"parallelDownloads"`
}

const openStates = `('running', 'available', 'retryable', 'scheduled', 'pending')`

// Queue returns the waiting and running jobs.
func (s *Service) Queue(ctx context.Context) (*QueueOverview, error) {
	st, err := s.Lib.GetSettings(ctx)
	if err != nil {
		return nil, err
	}
	out := &QueueOverview{
		Workers: map[string]int{queueSync: 2, queueMatch: 2, queueDownload: s.Cfg.DownloadWorker * len(media.Services),
			queueUpload: 1, queueLyrics: 1},
		DownloadsPerSvc: s.Cfg.DownloadWorker, ParallelDownloads: st.ParallelDownloads,
	}
	rows, err := s.Lib.Pool.Query(ctx, `SELECT kind, state::text, count(*) FROM river_job WHERE state IN `+openStates+`
		GROUP BY 1, 2 ORDER BY 1, 2`)
	if err != nil {
		return nil, err
	}
	out.Counts, err = pgx.CollectRows(rows, pgx.RowToStructByPos[QueueCount])
	if err != nil {
		return nil, err
	}
	rows, err = s.Lib.Pool.Query(ctx, `SELECT j.id, j.kind, j.queue, j.state::text, j.attempt, j.max_attempts, j.scheduled_at,
			j.attempted_at, coalesce(j.errors[array_length(j.errors, 1)]->>'error', ''),
			coalesce(e.id, 0), coalesce(j.args->>'ref', ''),
			coalesce(e.title, t.title, p.name, j.args->>'file_name', ''), coalesce(e.artist, t.artist, '')
		FROM river_job j
		LEFT JOIN external_items e ON j.args ? 'item_id' AND e.id = (j.args->>'item_id')::bigint
		LEFT JOIN tracks t ON t.id = j.args->>'track_id'
		LEFT JOIN playlists p ON p.id = j.args->>'playlist_id'
		WHERE j.state IN `+openStates+`
		ORDER BY CASE j.state WHEN 'running' THEN 0 WHEN 'available' THEN 1 WHEN 'retryable' THEN 2 ELSE 3 END,
			j.scheduled_at, j.id
		LIMIT 500`)
	if err != nil {
		return nil, err
	}
	out.Jobs, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (JobInfo, error) {
		var j JobInfo
		err := r.Scan(&j.ID, &j.Kind, &j.Queue, &j.State, &j.Attempt, &j.MaxAttempts, &j.ScheduledAt, &j.AttemptedAt,
			&j.Error, &j.ItemID, &j.Ref, &j.Title, &j.Artist)
		if j.Ref != "" {
			j.Service = media.Ref(j.Ref).Service()
		}
		return j, err
	})
	if out.Jobs == nil {
		out.Jobs = []JobInfo{}
	}
	return out, err
}

// ErrJobDone: the job is not waiting or running any more.
var ErrJobDone = errors.New("the job has finished already")

// CancelJobs cancels waiting and running jobs: by id, or all of a kind
// ("" with no ids: all downloads and searches). Their songs get the status
// "cancelled" and can be started again on the downloads page.
func (s *Service) CancelJobs(ctx context.Context, ids []int64, kind string) (int, error) {
	q := `SELECT id, coalesce((args->>'item_id')::bigint, 0) FROM river_job WHERE state IN ` + openStates
	var args []any
	switch {
	case len(ids) > 0:
		q += ` AND id = ANY($1)`
		args = append(args, ids)
	case kind != "":
		q += ` AND kind = $1`
		args = append(args, kind)
	default:
		q += ` AND kind IN ('download', 'match')`
	}
	rows, err := s.Lib.Pool.Query(ctx, q, args...)
	if err != nil {
		return 0, err
	}
	type found struct{ id, item int64 }
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (found, error) {
		var f found
		return f, r.Scan(&f.id, &f.item)
	})
	if err != nil {
		return 0, err
	}
	if len(list) == 0 && len(ids) > 0 {
		return 0, ErrJobDone
	}
	var items []int64
	n := 0
	for _, f := range list {
		if _, err := s.client.JobCancel(ctx, f.id); err != nil {
			s.Log.Warn("cancel job", "job", f.id, "err", err)
			continue
		}
		n++
		if f.item > 0 {
			items = append(items, f.item)
		}
	}
	if err := s.Lib.CancelItems(ctx, items); err != nil {
		return n, err
	}
	s.publish("downloads", "")
	s.publish("jobs", "")
	return n, nil
}
