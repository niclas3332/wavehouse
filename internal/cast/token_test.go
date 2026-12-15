package cast

import (
	"testing"
	"time"
)

func TestStreamToken(t *testing.T) {
	secret := []byte("0123456789abcdef0123456789abcdef")
	now := time.Unix(2_000_000_000, 0)
	tok := SignStream(secret, "track-1", now.Add(6*time.Hour))
	id, err := VerifyStream(secret, tok, now)
	if err != nil || id != "track-1" {
		t.Fatalf("round trip: %q %v", id, err)
	}
	if _, err := VerifyStream(secret, tok, now.Add(6*time.Hour+time.Second)); err == nil {
		t.Fatal("an expired token is accepted")
	}
	b := []byte(tok)
	b[2] ^= 1
	if _, err := VerifyStream(secret, string(b), now); err == nil {
		t.Fatal("a changed token is accepted")
	}
	if _, err := VerifyStream([]byte("another secret, another secret!!"), tok, now); err == nil {
		t.Fatal("a token of another secret is accepted")
	}
	for _, bad := range []string{"", "x", "a.b", "...."} {
		if _, err := VerifyStream(secret, bad, now); err == nil {
			t.Fatalf("%q is accepted", bad)
		}
	}
}
