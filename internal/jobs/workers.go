package jobs

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/riverqueue/river"

	"github.com/niclas3332/wavehouse/internal/audio"
	"github.com/niclas3332/wavehouse/internal/db"
	"github.com/niclas3332/wavehouse/internal/library"
	"github.com/niclas3332/wavehouse/internal/matcher"
	"github.com/niclas3332/wavehouse/internal/media"
	"github.com/niclas3332/wavehouse/internal/ytdlp"
)

// ---------- job arguments ----------

// SyncArgs synchronizes one imported playlist.
type SyncArgs struct {
	PlaylistID string `json:"playlist_id" river:"unique"`
	Refresh    bool   `json:"refresh"`
}

func (SyncArgs) Kind() string { return "sync_playlist" }
func (SyncArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: queueSync, MaxAttempts: 3, UniqueOpts: river.UniqueOpts{ByArgs: true, ByState: inFlight}}
}

// SyncAllArgs checks which imported playlists are due.
type SyncAllArgs struct{}

func (SyncAllArgs) Kind() string { return "sync_all" }
func (SyncAllArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: queueSync, MaxAttempts: 1, UniqueOpts: river.UniqueOpts{ByArgs: true, ByState: inFlight}}
}

// MatchArgs searches the YouTube video for a Spotify track.
type MatchArgs struct {
	ItemID int64  `json:"item_id" river:"unique"`
	UserID string `json:"user_id"`
}

func (MatchArgs) Kind() string { return "match" }
func (MatchArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: queueMatch, MaxAttempts: 3, UniqueOpts: river.UniqueOpts{ByArgs: true, ByState: inFlight}}
}

// DownloadArgs downloads a song of a service and adds it to the library.
type DownloadArgs struct {
	ItemID int64  `json:"item_id"`
	Ref    string `json:"ref" river:"unique"` // media ref
	UserID string `json:"user_id"`
	// YoutubeID is only read from jobs queued before media refs existed.
	YoutubeID string `json:"youtube_id,omitempty"`
}

func (a DownloadArgs) ref() media.Ref {
	if a.Ref == "" && a.YoutubeID != "" {
		return media.NewRef(media.YouTube, a.YoutubeID)
	}
	return media.Ref(a.Ref)
}

func (DownloadArgs) Kind() string { return "download" }
func (DownloadArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: queueDownload, MaxAttempts: 3, UniqueOpts: river.UniqueOpts{ByArgs: true, ByState: inFlight}}
}

// UploadArgs processes an uploaded file.
type UploadArgs struct {
	UploadID int64  `json:"upload_id"`
	TempPath string `json:"temp_path"`
	FileName string `json:"file_name"`
	UserID   string `json:"user_id"`
}

func (UploadArgs) Kind() string { return "upload" }
func (UploadArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: queueUpload, MaxAttempts: 1}
}

// ---------- sync ----------

type syncWorker struct {
	river.WorkerDefaults[SyncArgs]
	s *Service
}

func (w *syncWorker) Timeout(*river.Job[SyncArgs]) time.Duration { return 15 * time.Minute }

func (w *syncWorker) Work(ctx context.Context, job *river.Job[SyncArgs]) error {
	s := w.s
	t, err := s.Lib.SyncTarget(ctx, job.Args.PlaylistID)
	if errors.Is(err, db.ErrNotFound) {
		return nil // playlist deleted meanwhile
	}
	if err != nil {
		return err
	}
	err = w.sync(ctx, t, job.Args.Refresh)
	if serr, ok := snooze(err); ok {
		return serr
	}
	if err != nil {
		s.Log.Warn("playlist sync failed", "playlist", t.ID, "source", t.Source, "err", err)
		if lastAttempt(job) {
			_ = s.Lib.MarkSynced(ctx, t.ID, err)
		}
	}
	s.publish("playlists", t.OwnerID)
	return err
}

func (w *syncWorker) sync(ctx context.Context, t *library.SyncTarget, refresh bool) error {
	s := w.s
	var items []library.SourceItem
	var name, image, version string
	switch t.Source {
	case "youtube":
		cookies, err := s.Lib.CookiesFor(ctx, t.OwnerID)
		if err != nil {
			return err
		}
		if err := s.checkPause(ctx, media.YouTube); err != nil {
			return err
		}
		pl, err := s.Yt.Playlist(ctx, t.SourceRef, cookies)
		if err != nil {
			return s.rateLimited(ctx, media.YouTube, err)
		}
		name = pl.Title
		if strings.HasPrefix(ytdlp.PlaylistID(t.SourceRef), "OLAK5uy_") { // album: "Album - Discovery"
			for _, kind := range []string{"Album - ", "Single - ", "EP - "} {
				name = strings.TrimPrefix(name, kind)
			}
		}
		for _, e := range pl.Entries {
			artist := e.Channel
			if artist == "" {
				artist = e.Uploader
			}
			items = append(items, library.SourceItem{Source: "youtube", ExternalID: e.ID, Title: e.Title,
				Artist: strings.TrimSuffix(artist, " - Topic"), DurationMs: int(e.Duration * 1000)})
		}
	case "yourspotify", "spotify":
		src, err := s.Source(ctx, t.OwnerID, t.Source)
		if err != nil {
			return err
		}
		if refresh {
			if err := src.Refresh(ctx); err != nil {
				s.Log.Warn("source refresh failed", "source", t.Source, "err", err)
			}
		}
		c, err := src.Content(ctx, t.SourceRef)
		if err != nil {
			return err
		}
		name, image, version = c.Playlist.Name, c.Playlist.Image, c.Playlist.Version
		if c.Playlist.IsLiked {
			name = "" // keep the user's name of the liked songs playlist
		}
		for _, tr := range c.Tracks {
			items = append(items, library.SourceItem{Source: "spotify", ExternalID: tr.ExternalID, Title: tr.Title,
				Artist: strings.Join(tr.Artists, ", "), Album: tr.Album, DurationMs: tr.DurationMs, ISRC: tr.ISRC,
				CoverURL: tr.CoverURL, AddedAt: tr.AddedAt})
		}
	default:
		return nil
	}
	if t.AsLikes { // the full list decides which likes are gone at the source
		if err := s.Lib.SyncLikeMembers(ctx, t.ID, items); err != nil {
			return err
		}
	}
	items = library.Newest(items, t.ItemLimit)
	pending, err := s.Lib.ReplaceItems(ctx, t.ID, t.OwnerID, name, image, version, items)
	if err != nil {
		return err
	}
	s.storePlaylistImage(ctx, t.ID)
	for _, id := range pending {
		if t.Source == "youtube" {
			it, err := s.Lib.Item(ctx, id)
			if err != nil {
				return err
			}
			if err := s.Lib.SetItemStatus(ctx, id, "downloading", ""); err != nil {
				return err
			}
			err = s.insert(ctx, DownloadArgs{ItemID: id, Ref: media.NewRef(media.YouTube, it.ExternalID).String(), UserID: t.OwnerID})
			if err != nil {
				return err
			}
			continue
		}
		if err := s.insert(ctx, MatchArgs{ItemID: id, UserID: t.OwnerID}); err != nil {
			return err
		}
	}
	s.publish("downloads", "")
	return nil
}

type syncAllWorker struct {
	river.WorkerDefaults[SyncAllArgs]
	s *Service
}

func (w *syncAllWorker) Work(ctx context.Context, _ *river.Job[SyncAllArgs]) error {
	s := w.s
	st, err := s.Lib.GetSettings(ctx)
	if err != nil {
		return err
	}
	due, err := s.Lib.DueSyncTargets(ctx, time.Duration(st.SyncIntervalHours)*time.Hour)
	if err != nil {
		return err
	}
	// one playlist list per user and source: only changed playlists are loaded
	versions := map[string]map[string]string{}
	for _, t := range due {
		if t.Source == "youtube" {
			if err := s.insert(ctx, SyncArgs{PlaylistID: t.ID}); err != nil {
				return err
			}
			continue
		}
		key := t.OwnerID + "/" + t.Source
		if _, ok := versions[key]; !ok {
			versions[key] = map[string]string{}
			if src, err := s.Source(ctx, t.OwnerID, t.Source); err == nil {
				if list, err := src.Playlists(ctx); err == nil {
					for _, p := range list {
						versions[key][p.ID] = p.Version
					}
				} else {
					s.Log.Warn("list source playlists", "source", t.Source, "err", err)
				}
			}
		}
		if v, ok := versions[key][t.SourceRef]; ok && v != "" && v == t.SourceVersion {
			if err := s.Lib.MarkSynced(ctx, t.ID, nil); err != nil {
				return err
			}
			s.storePlaylistImage(ctx, t.ID) // playlists imported before images were stored
			continue
		}
		if err := s.insert(ctx, SyncArgs{PlaylistID: t.ID}); err != nil {
			return err
		}
	}
	return nil
}

// storePlaylistImage loads the source's playlist image into the data
// directory when it is new or changed. Failures are only logged: the UI then
// shows the image through the picture cache or the song covers.
func (s *Service) storePlaylistImage(ctx context.Context, id string) {
	src, stored, err := s.Lib.PlaylistImageSource(ctx, id)
	if err != nil || src == "" || src == stored {
		return
	}
	work, err := os.MkdirTemp(s.tmpDir(), "img-")
	if err != nil {
		return
	}
	defer os.RemoveAll(work)
	f, err := fetch(ctx, src, filepath.Join(work, "src"))
	if err != nil {
		s.Log.Warn("playlist image download failed", "playlist", id, "err", err)
		return
	}
	rel := filepath.Join("playlists", id+".jpg")
	abs := filepath.Join(s.Cfg.DataDir, rel)
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		return
	}
	tmp := filepath.Join(work, "image.jpg")
	if err := s.Audio.SquareCover(ctx, f, tmp); err != nil {
		s.Log.Warn("playlist image conversion failed", "playlist", id, "err", err)
		return
	}
	if err := os.Rename(tmp, abs); err != nil {
		s.Log.Warn("store playlist image", "playlist", id, "err", err)
		return
	}
	if err := s.Lib.SetPlaylistImage(ctx, id, rel, src); err != nil {
		s.Log.Warn("store playlist image", "playlist", id, "err", err)
		return
	}
	s.publish("playlists", "")
}

// ---------- match ----------

type matchWorker struct {
	river.WorkerDefaults[MatchArgs]
	s *Service
}

func (w *matchWorker) Timeout(*river.Job[MatchArgs]) time.Duration { return 5 * time.Minute }

func (w *matchWorker) Work(ctx context.Context, job *river.Job[MatchArgs]) error {
	s := w.s
	it, err := s.Lib.Item(ctx, job.Args.ItemID)
	if errors.Is(err, db.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if it.Status != "pending" && it.Status != "matching" {
		return nil
	}
	if err := s.Lib.SetItemStatus(ctx, it.ID, "matching", ""); err != nil {
		return err
	}
	s.publish("downloads", "")
	err = w.match(ctx, it, job.Args.UserID)
	if serr, ok := snooze(err); ok {
		_ = s.Lib.SetItemStatus(ctx, it.ID, "pending", "")
		s.publish("downloads", "")
		return serr
	}
	if err != nil && ctx.Err() != nil { // cancelled (admin, shutdown)
		return err
	}
	if err != nil {
		status := "matching"
		if lastAttempt(job) {
			status = "failed"
		}
		_ = s.Lib.SetItemStatus(ctx, it.ID, status, err.Error())
		s.publish("downloads", "")
	}
	return err
}

func (w *matchWorker) match(ctx context.Context, it *library.ExternalItem, userID string) error {
	s := w.s
	st, err := s.Lib.GetSettings(ctx)
	if err != nil {
		return err
	}
	cookies, err := s.Lib.CookiesFor(ctx, userID)
	if err != nil {
		return err
	}
	ms := st.Matcher()
	target := targetOf(it)
	paused, err := s.pausedServices(ctx)
	if err != nil {
		return err
	}
	// services in a fixed order (YouTube Music, SoundCloud, Bandcamp; those the
	// admin turned on); the next one is only searched while no candidate of a
	// service that is not paused passes. One failing or paused service does
	// not stop the others.
	var results []ytdlp.Info
	var errs []error
	var pausedErr error
	collect := func(list []ytdlp.Info, err error) error {
		if _, ok := snooze(err); ok {
			pausedErr = err
			return nil
		}
		if err != nil {
			errs = append(errs, err)
		}
		results = append(results, list...)
		return nil
	}
	query := matcher.Query(target)
	// found reports a candidate of a service that is not paused, that passes
	// with at least min points
	found := func(min int) bool {
		b := matcher.Best(without(matcher.Rank(target, results, ms), paused), ms)
		return b != nil && b.Score >= min
	}
	if st.Matches(media.YouTube) {
		// ISRC search finds the exact recording on YouTube Music most of the time
		if it.ISRC != "" {
			if err := collect(s.search(ctx, it.ISRC, 3, cookies, false)); err != nil {
				return err
			}
		}
		if !found(85) { // an ISRC hit with fewer points may be another recording
			if err := collect(s.Search(ctx, query, 8, cookies)); err != nil {
				return err
			}
		}
	}
	if s.Catalog != nil {
		for _, svc := range []string{media.SoundCloud, media.Bandcamp} {
			if st.Matches(svc) && !found(ms.MinScore) {
				_ = collect(s.Catalog.MatchCandidates(ctx, svc, query, 6))
			}
		}
	}
	ranked := matcher.Rank(target, results, ms)
	// a service that is not paused first; while a search could not run, wait
	// for the pause and search again; else a song of a paused service (its
	// download waits for the end of the pause)
	if pick := matcher.Pick(without(ranked, paused), ms); pick != nil {
		return w.accept(ctx, it, ranked, pick, userID)
	}
	if pausedErr != nil {
		return pausedErr
	}
	if len(results) == 0 && len(errs) > 0 {
		return errors.Join(errs...)
	}
	if pick := matcher.Pick(ranked, ms); pick != nil {
		return w.accept(ctx, it, ranked, pick, userID)
	}
	if len(ranked) > 5 {
		ranked = ranked[:5]
	}
	if err := s.Lib.SetItemMatch(ctx, it.ID, ranked, ""); err != nil {
		return err
	}
	s.publish("review", "")
	s.publish("downloads", "")
	return nil
}

func (w *matchWorker) accept(ctx context.Context, it *library.ExternalItem, ranked []matcher.Candidate, best *matcher.Candidate, userID string) error {
	s := w.s
	pick := *best
	if len(ranked) > 5 {
		ranked = ranked[:5]
	}
	found := false
	for _, c := range ranked {
		found = found || c.Ref == pick.Ref
	}
	if !found { // chosen for its quality: keep it in the stored list
		ranked = append(ranked, pick)
	}
	best = &pick
	if err := s.Lib.SetItemMatch(ctx, it.ID, ranked, media.Ref(best.Ref)); err != nil {
		return err
	}
	s.publish("downloads", "")
	return s.insert(ctx, DownloadArgs{ItemID: it.ID, Ref: best.Ref, UserID: userID})
}

// ---------- download ----------

type downloadWorker struct {
	river.WorkerDefaults[DownloadArgs]
	s *Service
}

func (w *downloadWorker) Timeout(*river.Job[DownloadArgs]) time.Duration { return 30 * time.Minute }

func (w *downloadWorker) Work(ctx context.Context, job *river.Job[DownloadArgs]) error {
	s := w.s
	a := job.Args
	ref := a.ref()
	defer s.setProgress(ref.String(), -1)
	err := w.download(ctx, a, ref)
	var pe *PausedError
	paused := errors.As(err, &pe)
	if (paused || ytdlp.IsUnavailable(err)) && a.ItemID > 0 {
		// the service is paused (rate limit, refused downloads): take the song
		// from another service when one has it; only this song cannot be
		// loaded (age check, removed …): take the next candidate
		switched, serr := s.switchService(ctx, a.ItemID, ref, a.UserID, !paused)
		if serr != nil {
			s.Log.Warn("look for another service", "ref", ref, "err", serr)
		}
		if switched {
			return nil
		}
	}
	if serr, ok := snooze(err); ok { // rate limit or no free slot: try later, the item keeps its status
		return serr
	}
	if err != nil && ctx.Err() != nil { // cancelled (admin, shutdown): the item keeps the status set by the canceller
		return err
	}
	if err != nil {
		s.Log.Warn("download failed", "ref", ref, "attempt", job.Attempt, "err", err)
		if a.ItemID > 0 {
			status := "downloading"
			if lastAttempt(job) {
				status = "failed"
			}
			_ = s.Lib.SetItemStatus(ctx, a.ItemID, status, err.Error())
		}
		s.publish("downloads", "")
	}
	return err
}

func (w *downloadWorker) download(ctx context.Context, a DownloadArgs, ref media.Ref) error {
	s := w.s
	if !ref.Valid() {
		return river.JobCancel(fmt.Errorf("invalid media ref %q", ref))
	}
	if id, err := s.Lib.TrackIDByRef(ctx, ref); err != nil {
		return err
	} else if id != "" {
		return w.done(ctx, ref, id)
	}
	var item *library.ExternalItem
	if a.ItemID > 0 {
		var err error
		if item, err = s.Lib.Item(ctx, a.ItemID); err != nil && !errors.Is(err, db.ErrNotFound) {
			return err
		}
	}
	cookies, err := s.Lib.CookiesFor(ctx, a.UserID)
	if err != nil {
		return err
	}
	service := ref.Service()
	if err := s.checkPause(ctx, service); err != nil {
		return err
	}
	st, err := s.Lib.GetSettings(ctx)
	if err != nil {
		return err
	}
	release, err := s.limit.acquire(service, st)
	if err != nil {
		return err
	}
	defer release()
	info, err := s.Yt.Info(ctx, ref.URL(), cookies)
	if err != nil {
		return s.rateLimited(ctx, service, err)
	}
	if item != nil && item.Source != "spotify" && item.Title == item.ExternalID { // single song added by link: name it
		if err := s.Lib.SetItemMeta(ctx, item.ID, info.TrackTitle(), info.ArtistName(), info.DurationMs()); err != nil {
			return err
		}
	}
	work, err := os.MkdirTemp(s.tmpDir(), "dl-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	s.setProgress(ref.String(), 0)
	raw, err := s.Yt.Download(ctx, ref.URL(), work, cookies, func(p float64) { s.setProgress(ref.String(), p) })
	if err != nil {
		return s.rateLimited(ctx, service, err)
	}
	tags := audio.Tags{Title: info.TrackTitle(), Artist: info.ArtistName(), Album: info.Album}
	if len(info.Genres) > 0 {
		tags.Genre = info.Genres[0]
	}
	coverURL := info.Thumbnail
	var isrc string
	if item != nil && item.Source == "spotify" { // Spotify metadata is cleaner
		tags = audio.Tags{Title: item.Title, Artist: item.Artist, Album: item.Album, Genre: tags.Genre}
		isrc = item.ISRC
		if item.CoverURL != "" {
			coverURL = item.CoverURL
		}
	}
	trackID, err := s.process(ctx, raw, work, coverURL, "", tags, ref.Service(), &ref, isrc, a.UserID)
	if err != nil {
		return err
	}
	return w.done(ctx, ref, trackID)
}

func (w *downloadWorker) done(ctx context.Context, ref media.Ref, trackID string) error {
	if err := w.s.Lib.LinkTrack(ctx, ref, trackID); err != nil {
		return err
	}
	if err := w.s.FetchLyrics(ctx, trackID, false); err != nil {
		w.s.Log.Warn("queue lyrics", "track", trackID, "err", err)
	}
	w.s.publish("library", "")
	w.s.publish("downloads", "")
	w.s.publish("playlists", "")
	return nil
}

func (s *Service) tmpDir() string {
	dir := filepath.Join(s.Cfg.DataDir, "tmp")
	_ = os.MkdirAll(dir, 0o700)
	return dir
}

// process trims silence, encodes, stores cover and inserts the track.
// coverURL (http) or coverFile (local image) may be empty. Returns the track
// id (the existing one when the video was added meanwhile).
func (s *Service) process(ctx context.Context, raw, work, coverURL, coverFile string, tags audio.Tags,
	source string, ref *media.Ref, isrc, userID string) (string, error) {
	st, err := s.Lib.GetSettings(ctx)
	if err != nil {
		return "", err
	}
	probe, err := s.Audio.Probe(ctx, raw)
	if err != nil {
		return "", err
	}
	if !probe.HasAudio {
		return "", errors.New("file has no audio stream")
	}
	trim, err := s.Audio.DetectSilence(ctx, raw, probe.DurationMs, st.SilenceThresholdDB, st.SilenceMinSeconds)
	if err != nil {
		return "", err
	}
	id := db.NewID()
	cover := ""
	if coverFile == "" && coverURL != "" {
		if f, err := fetch(ctx, coverURL, filepath.Join(work, "cover-src")); err == nil {
			coverFile = f
		} else {
			s.Log.Warn("cover download failed", "url", coverURL, "err", err)
		}
	}
	coverRel := ""
	if coverFile != "" {
		coverRel = filepath.Join("covers", id[:2], id+".jpg")
		abs := filepath.Join(s.Cfg.DataDir, coverRel)
		if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
			return "", err
		}
		if err := s.Audio.SquareCover(ctx, coverFile, abs); err != nil {
			s.Log.Warn("cover conversion failed", "err", err)
			coverRel = ""
		} else {
			cover = abs
		}
	}
	rel := filepath.Join(id[:2], id+".m4a")
	out := filepath.Join(s.Cfg.MediaDir, rel)
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return "", err
	}
	if tags.Title == "" {
		tags.Title = "Unknown"
	}
	if err := s.Audio.Encode(ctx, raw, out+".part", trim, tags, cover); err != nil {
		return "", err
	}
	if err := os.Rename(out+".part", out); err != nil {
		return "", err
	}
	final, err := s.Audio.Probe(ctx, out)
	if err != nil {
		return "", err
	}
	fi, err := os.Stat(out)
	if err != nil {
		return "", err
	}
	bpm := s.tempo(ctx, out)
	var coverPtr, isrcPtr, userPtr, refPtr *string
	if ref != nil {
		r := ref.String()
		refPtr = &r
	}
	if coverRel != "" {
		coverPtr = &coverRel
	}
	if isrc != "" {
		isrcPtr = &isrc
	}
	if userID != "" {
		userPtr = &userID
	}
	var got string
	var codec *string
	var kbps, hz *int
	if probe.Codec != "" {
		codec = &probe.Codec
	}
	if probe.Kbps > 0 {
		kbps = &probe.Kbps
	}
	if probe.SampleRate > 0 {
		hz = &probe.SampleRate
	}
	err = s.Lib.Pool.QueryRow(ctx, `INSERT INTO tracks (id, title, artist, album, duration_ms, isrc, source, media_ref,
			file_path, size_bytes, cover_path, trim_start_ms, trim_end_ms, added_by, source_codec, source_kbps, source_hz, genre, bpm)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19)
		ON CONFLICT (media_ref) DO NOTHING RETURNING id`,
		id, tags.Title, tags.Artist, tags.Album, final.DurationMs, isrcPtr, source, refPtr, rel, fi.Size(),
		coverPtr, trim.StartMs, trim.EndMs, userPtr, codec, kbps, hz, strings.TrimSpace(tags.Genre), bpm).Scan(&got)
	if err != nil {
		os.Remove(out)
		if cover != "" {
			os.Remove(cover)
		}
		if ref != nil && errors.Is(db.NotFound(err), db.ErrNotFound) { // added by another job meanwhile
			return s.Lib.TrackIDByRef(ctx, *ref)
		}
		return "", err
	}
	return got, nil
}

// fetch downloads a URL to a file (max 20 MB).
func fetch(ctx context.Context, url, path string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	f, err := os.Create(path)
	if err != nil {
		return "", err
	}
	_, err = io.Copy(f, io.LimitReader(resp.Body, 20<<20))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return path, err
}

// ---------- upload ----------

type uploadWorker struct {
	river.WorkerDefaults[UploadArgs]
	s *Service
}

func (w *uploadWorker) Timeout(*river.Job[UploadArgs]) time.Duration { return 30 * time.Minute }

func (w *uploadWorker) Work(ctx context.Context, job *river.Job[UploadArgs]) error {
	s := w.s
	a := job.Args
	defer os.Remove(a.TempPath)
	trackID, err := w.process(ctx, a)
	status, msg := "done", ""
	var tid *string
	if err != nil {
		status, msg = "failed", err.Error()
		s.Log.Warn("upload failed", "file", a.FileName, "err", err)
	} else {
		tid = &trackID
		if err := s.FetchLyrics(ctx, trackID, false); err != nil {
			s.Log.Warn("queue lyrics", "track", trackID, "err", err)
		}
	}
	if _, uerr := s.Lib.Pool.Exec(ctx, `UPDATE uploads SET status = $2, error = $3, track_id = $4, updated_at = now() WHERE id = $1`,
		a.UploadID, status, msg, tid); uerr != nil {
		return uerr
	}
	s.publish("uploads", a.UserID)
	s.publish("library", "")
	return nil
}

func (w *uploadWorker) process(ctx context.Context, a UploadArgs) (string, error) {
	s := w.s
	probe, err := s.Audio.Probe(ctx, a.TempPath)
	if err != nil {
		return "", err
	}
	work, err := os.MkdirTemp(s.tmpDir(), "up-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(work)
	tags := audio.Tags{Title: probe.Title, Artist: probe.Artist, Album: probe.Album, Genre: probe.Genre}
	if tags.Title == "" { // "Artist - Title.mp3"
		base := strings.TrimSuffix(a.FileName, filepath.Ext(a.FileName))
		if artist, title, ok := strings.Cut(base, " - "); ok && tags.Artist == "" {
			tags.Artist, tags.Title = strings.TrimSpace(artist), strings.TrimSpace(title)
		} else {
			tags.Title = strings.TrimSpace(base)
		}
	}
	coverFile := ""
	if probe.HasCover {
		f := filepath.Join(work, "cover.jpg")
		if err := s.Audio.ExtractCover(ctx, a.TempPath, f); err == nil {
			coverFile = f
		}
	}
	return s.process(ctx, a.TempPath, work, "", coverFile, tags, "upload", nil, "", a.UserID)
}
