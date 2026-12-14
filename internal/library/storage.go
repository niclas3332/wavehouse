package library

import (
	"context"
	"io/fs"
	"path/filepath"
	"syscall"

	"github.com/jackc/pgx/v5"
)

// SourceSize is the size of the songs of one source.
type SourceSize struct {
	Source string `json:"source"` // youtube, soundcloud, bandcamp, upload
	Count  int    `json:"count"`
	Bytes  int64  `json:"bytes"`
}

// MonthSize is what was added in a month.
type MonthSize struct {
	Month string `json:"month"` // YYYY-MM
	Count int    `json:"count"`
	Bytes int64  `json:"bytes"`
}

// DirSize is the size of a folder of the data directory.
type DirSize struct {
	Name  string `json:"name"` // covers, playlists, cache, tmp
	Bytes int64  `json:"bytes"`
}

// Storage is the disk use of the library.
type Storage struct {
	DiskBytes  int64        `json:"diskBytes"` // size of the disk of the media folder
	FreeBytes  int64        `json:"freeBytes"`
	MediaBytes int64        `json:"mediaBytes"` // all songs
	Sources    []SourceSize `json:"sources"`
	Dirs       []DirSize    `json:"dirs"`
	Largest    []Track      `json:"largest"`
	Unused     SourceSize   `json:"unused"` // songs in no playlist and liked by nobody (Source empty)
	Growth     []MonthSize  `json:"growth"`
}

// Storage measures the disk use; userID is for the liked flag of the tracks.
func (s *Service) Storage(ctx context.Context, userID string) (*Storage, error) {
	st := &Storage{Dirs: []DirSize{}}
	var sfs syscall.Statfs_t
	if err := syscall.Statfs(s.MediaDir, &sfs); err == nil {
		st.DiskBytes = int64(sfs.Blocks) * int64(sfs.Bsize)
		st.FreeBytes = int64(sfs.Bavail) * int64(sfs.Bsize)
	}
	rows, err := s.Pool.Query(ctx, `SELECT source, count(*), coalesce(sum(size_bytes), 0) FROM tracks GROUP BY source ORDER BY 3 DESC`)
	if err != nil {
		return nil, err
	}
	st.Sources, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (SourceSize, error) {
		var x SourceSize
		return x, r.Scan(&x.Source, &x.Count, &x.Bytes)
	})
	if err != nil {
		return nil, err
	}
	for _, x := range st.Sources {
		st.MediaBytes += x.Bytes
	}
	if st.Sources == nil {
		st.Sources = []SourceSize{}
	}
	rows, err = s.Pool.Query(ctx, `SELECT `+trackCols+` FROM tracks t ORDER BY t.size_bytes DESC LIMIT 10`, userID)
	if err != nil {
		return nil, err
	}
	if st.Largest, err = collectTracks(rows); err != nil {
		return nil, err
	}
	err = s.Pool.QueryRow(ctx, `SELECT count(*), coalesce(sum(t.size_bytes), 0) FROM tracks t
		WHERE NOT EXISTS (SELECT 1 FROM likes l WHERE l.track_id = t.id)
		AND NOT EXISTS (SELECT 1 FROM playlist_items pi WHERE pi.track_id = t.id)
		AND NOT EXISTS (SELECT 1 FROM playlist_items pi JOIN external_items e ON e.id = pi.external_item_id WHERE e.track_id = t.id)`).
		Scan(&st.Unused.Count, &st.Unused.Bytes)
	if err != nil {
		return nil, err
	}
	rows, err = s.Pool.Query(ctx, `SELECT to_char(date_trunc('month', created_at), 'YYYY-MM') m, count(*), coalesce(sum(size_bytes), 0)
		FROM tracks GROUP BY m ORDER BY m DESC LIMIT 24`)
	if err != nil {
		return nil, err
	}
	st.Growth, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (MonthSize, error) {
		var x MonthSize
		return x, r.Scan(&x.Month, &x.Count, &x.Bytes)
	})
	if err != nil {
		return nil, err
	}
	if st.Growth == nil {
		st.Growth = []MonthSize{}
	}
	for _, name := range []string{"covers", "playlists", "cache", "tmp"} {
		st.Dirs = append(st.Dirs, DirSize{Name: name, Bytes: dirSize(filepath.Join(s.DataDir, name))})
	}
	return st, nil
}

// dirSize sums the sizes of all files below dir (0 when it does not exist).
func dirSize(dir string) int64 {
	var n int64
	_ = filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.Type().IsRegular() {
			if info, err := d.Info(); err == nil {
				n += info.Size()
			}
		}
		return nil
	})
	return n
}
