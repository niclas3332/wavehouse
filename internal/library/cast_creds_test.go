package library

import (
	"bytes"
	"context"
	"testing"

	"github.com/niclas3332/wavehouse/internal/secret"
)

func TestCastCredentials(t *testing.T) {
	s := testService(t)
	s.Box = secret.New("test secret")
	ctx := context.Background()
	if c, err := s.CastCredentials(ctx, "cast-ap-d6e14d654478"); err != nil || c != "" {
		t.Fatalf("none stored: %q %v", c, err)
	}
	creds := `{"ltsk":"aa","ltpk":"bb","atvid":"cc","client_id":"dd"}`
	if err := s.SaveCastCredentials(ctx, "cast-ap-d6e14d654478", "Heimkino", creds); err != nil {
		t.Fatal(err)
	}
	var stored []byte
	if err := s.Pool.QueryRow(ctx, `SELECT creds FROM cast_credentials WHERE speaker_id = 'cast-ap-d6e14d654478'`).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(stored, []byte("ltsk")) {
		t.Fatal("the pairing is stored in plain text")
	}
	if c, err := s.CastCredentials(ctx, "cast-ap-d6e14d654478"); err != nil || c != creds {
		t.Fatalf("read back: %q %v", c, err)
	}
	list, err := s.CastPairings(ctx)
	if err != nil || len(list) != 1 || list[0].Name != "Heimkino" {
		t.Fatalf("pairings: %+v %v", list, err)
	}
	if err := s.DeleteCastCredentials(ctx, "cast-ap-d6e14d654478"); err != nil {
		t.Fatal(err)
	}
	if c, _ := s.CastCredentials(ctx, "cast-ap-d6e14d654478"); c != "" {
		t.Fatal("still stored after delete")
	}
}
