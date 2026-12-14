package direct

import (
	"context"
	"errors"
	"testing"
)

func TestCallTurnsPanicIntoFailure(t *testing.T) {
	tr := New(nil)
	_, err := Call(tr, context.Background(), "soundcloud", "search songs", "yt-dlp", func() (int, error) {
		var m map[string]any
		return m["x"].(int), nil // an answer in an unexpected format
	})
	if err == nil {
		t.Fatal("panic not turned into an error")
	}
	f := tr.Failures()
	if len(f) != 1 || f[0].Count != 1 || f[0].Fallback != "yt-dlp" || f[0].OKAt != nil {
		t.Fatalf("failure not recorded: %+v", f)
	}
}

func TestSuccessAfterFailureMarksOK(t *testing.T) {
	tr := New(nil)
	ctx := context.Background()
	_, _ = Call(tr, ctx, "bandcamp", "search", "", func() (int, error) { return 0, errors.New("HTTP 500") })
	if _, err := Call(tr, ctx, "bandcamp", "search", "", func() (int, error) { return 1, nil }); err != nil {
		t.Fatal(err)
	}
	f := tr.Failures()
	if len(f) != 1 || f[0].OKAt == nil {
		t.Fatalf("success not recorded: %+v", f)
	}
}

func TestCanceledCallsAreNoFailure(t *testing.T) {
	tr := New(nil)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, _ = Call(tr, ctx, "youtube", "search", "", func() (int, error) { return 0, ctx.Err() })
	if f := tr.Failures(); len(f) != 0 {
		t.Fatalf("canceled call recorded: %+v", f)
	}
}
