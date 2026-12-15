package library

import (
	"context"
	"slices"
	"testing"
	"time"
)

const berlin = "Europe/Berlin"

// statsFixture has a user with two tracks of artist "A" and one of "B".
func statsFixture(t *testing.T) (*Service, context.Context) {
	s, ctx := testService(t), context.Background()
	for _, q := range []string{
		`INSERT INTO users (id, username, password_hash) VALUES ('u1', 'niclas', 'x')`,
		`INSERT INTO tracks (id, title, artist, source, file_path) VALUES ('a1', 'A one', 'A', 'upload', 'a1'),
			('a2', 'A two', 'A', 'upload', 'a2'), ('b1', 'B one', 'B', 'upload', 'b1')`,
	} {
		if _, err := s.Pool.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	return s, ctx
}

func play(id, track string, at time.Time, ms int) Play {
	return Play{ID: id, TrackID: track, StartedAt: at, MsPlayed: ms, Skipped: ms < 30000}
}

func record(t *testing.T, s *Service, ctx context.Context, plays ...Play) {
	t.Helper()
	if err := s.RecordPlays(ctx, "u1", plays); err != nil {
		t.Fatal(err)
	}
}

func TestCalendarAndDayUseTimeZone(t *testing.T) {
	s, ctx := statsFixture(t)
	record(t, s, ctx,
		play("p-late", "a1", time.Date(2026, 3, 9, 23, 30, 0, 0, time.UTC), 60000),      // Berlin: 10 March 00:30
		play("p-newyear", "b1", time.Date(2025, 12, 31, 23, 30, 0, 0, time.UTC), 40000), // Berlin: 1 January 2026
		play("p-skip", "a2", time.Date(2026, 3, 10, 8, 0, 0, 0, time.UTC), 5000),        // Berlin: 09:00, skipped
	)

	days, err := s.Calendar(ctx, "u1", 2026, berlin)
	if err != nil {
		t.Fatal(err)
	}
	want := []CalendarDay{{Date: "2026-01-01", Ms: 40000, Plays: 1}, {Date: "2026-03-10", Ms: 65000, Plays: 1}}
	if !slices.Equal(days, want) {
		t.Fatalf("calendar 2026 in Berlin: %+v", days)
	}
	if days, err = s.Calendar(ctx, "u1", 2025, berlin); err != nil || len(days) != 0 {
		t.Fatalf("calendar 2025 in Berlin must be empty: %+v %v", days, err)
	}
	if days, err = s.Calendar(ctx, "u1", 2026, "UTC"); err != nil || len(days) != 2 || days[0].Date != "2026-03-09" { // new year's play is in 2025 in UTC
		t.Fatalf("calendar 2026 in UTC: %+v %v", days, err)
	}

	day, err := s.Day(ctx, "u1", "2026-03-10", berlin)
	if err != nil {
		t.Fatal(err)
	}
	if day.Date != "2026-03-10" || day.Ms != 65000 || day.Plays != 1 || len(day.Items) != 2 {
		t.Fatalf("day: %+v", day)
	}
	if day.Items[0].Track.ID != "a1" || day.Items[1].Track.ID != "a2" || day.Items[0].Skipped || !day.Items[1].Skipped {
		t.Fatalf("items must be in time order with the skip marked: %+v", day.Items)
	}
	if day.Items[0].Track.Title != "A one" || day.Items[0].MsPlayed != 60000 {
		t.Fatalf("track data: %+v", day.Items[0])
	}
	if len(day.Hours) != 24 || day.Hours[0] != 60000 || day.Hours[9] != 5000 || day.Hours[23] != 0 {
		t.Fatalf("hours: %v", day.Hours)
	}
}

func TestDayWithoutPlays(t *testing.T) {
	s, ctx := statsFixture(t)
	record(t, s, ctx, play("p1", "a1", time.Date(2026, 3, 9, 12, 0, 0, 0, time.UTC), 60000))
	day, err := s.Day(ctx, "u1", "2026-03-08", berlin)
	if err != nil {
		t.Fatal(err)
	}
	if day.Ms != 0 || day.Plays != 0 || day.Items == nil || len(day.Items) != 0 || len(day.Hours) != 24 {
		t.Fatalf("empty day: %+v", day)
	}
}

func TestUserStatsHoursAndWeekdays(t *testing.T) {
	s, ctx := statsFixture(t)
	record(t, s, ctx,
		play("p-mon", "a1", time.Date(2026, 3, 9, 7, 0, 0, 0, time.UTC), 60000),    // Monday 08:00 in Berlin
		play("p-sun", "b1", time.Date(2026, 3, 15, 22, 30, 0, 0, time.UTC), 40000), // Sunday 23:30 in Berlin
		play("p-sat", "a2", time.Date(2026, 3, 14, 23, 30, 0, 0, time.UTC), 30000), // Saturday in UTC, Sunday 00:30 in Berlin
	)
	st, err := s.UserStats(ctx, "u1", time.Time{}, berlin)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(st.Weekdays, []int64{60000, 0, 0, 0, 0, 0, 70000}) {
		t.Fatalf("weekdays (Monday first): %v", st.Weekdays)
	}
	if len(st.Hours) != 24 || st.Hours[8] != 60000 || st.Hours[23] != 40000 || st.Hours[0] != 30000 {
		t.Fatalf("hours: %v", st.Hours)
	}
	if st, err = s.UserStats(ctx, "u1", time.Time{}, "UTC"); err != nil || st.Weekdays[5] != 30000 {
		t.Fatalf("weekdays in UTC: %v %v", st.Weekdays, err)
	}
}

func TestArtistStats(t *testing.T) {
	s, ctx := statsFixture(t)
	old := time.Date(2025, 1, 5, 12, 0, 0, 0, time.UTC)
	recent := time.Now().Add(-time.Hour)
	record(t, s, ctx,
		play("p-old", "a1", old, 60000),
		play("p-1", "a2", recent, 50000),
		play("p-2", "a2", recent.Add(-time.Minute), 40000),
		play("p-skip", "a1", recent.Add(-2*time.Minute), 3000),
		play("p-b", "b1", recent, 60000),
	)
	st, err := s.ArtistStats(ctx, "u1", "A", time.Now().AddDate(0, 0, -28), berlin)
	if err != nil {
		t.Fatal(err)
	}
	if st.Artist != "A" || st.Plays != 2 || st.Ms != 93000 {
		t.Fatalf("totals in the range: %+v", st)
	}
	if st.FirstAt == nil || !st.FirstAt.Equal(old) || st.LastAt == nil || !st.LastAt.Equal(recent.Truncate(time.Microsecond)) {
		t.Fatalf("first and last over all time: %v %v", st.FirstAt, st.LastAt)
	}
	if sumMs(st.Days) != 93000 {
		t.Fatalf("days: %+v", st.Days)
	}
	// a1 has only a skip in the range: not a top track
	if len(st.TopTracks) != 1 || st.TopTracks[0].Track.ID != "a2" || st.TopTracks[0].Count != 2 {
		t.Fatalf("top tracks: %+v", st.TopTracks)
	}

	all, err := s.ArtistStats(ctx, "u1", "A", time.Time{}, berlin)
	if err != nil || all.Plays != 3 || all.Days[0].Day != "2025-01-05" || sumMs(all.Days) != 153000 {
		t.Fatalf("all time: %+v %v", all, err)
	}
}

func sumMs(days []DayTotal) (ms int64) {
	for _, d := range days {
		ms += d.Ms
	}
	return ms
}

func TestArtistStatsUnknownArtist(t *testing.T) {
	s, ctx := statsFixture(t)
	record(t, s, ctx, play("p1", "a1", time.Now().Add(-time.Hour), 60000))
	st, err := s.ArtistStats(ctx, "u1", "Nobody", time.Time{}, berlin)
	if err != nil {
		t.Fatal(err)
	}
	if st.Artist != "Nobody" || st.Plays != 0 || st.Ms != 0 || st.FirstAt != nil || st.LastAt != nil ||
		st.Days == nil || len(st.Days) != 0 || st.TopTracks == nil || len(st.TopTracks) != 0 {
		t.Fatalf("unknown artist must give zeros: %+v", st)
	}
}
