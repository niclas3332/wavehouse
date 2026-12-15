// Ported from saundo (github.com/4202217/saundo, GPL-3.0-only), commit 9be3595.

package creds

import (
	"fmt"
	"strings"
	"testing"
)

func TestSecretFormattingRedacts(t *testing.T) {
	key := Secret{1, 2, 3, 4}
	for _, got := range []string{
		fmt.Sprintf("%v", key),
		fmt.Sprintf("%s", key),
		fmt.Sprintf("%x", key),
		fmt.Sprintf("%q", key),
		fmt.Sprintf("%+v", key),
	} {
		if got != "[redacted]" {
			t.Fatalf("formatted secret = %q, want [redacted]", got)
		}
	}
	c := Credentials{ClientID: "c", LTSK: key}
	got := fmt.Sprintf("%+v", c)
	if !strings.Contains(got, "[redacted]") || strings.Contains(got, "[1 2 3 4]") || strings.Contains(got, "01020304") {
		t.Fatalf("credentials = %q, want the long-term key redacted", got)
	}
}

func TestMarshalParseRoundTrip(t *testing.T) {
	want := Credentials{
		ATVID:    []byte{0xaa, 0xbb},
		ClientID: "0f0e0d0c-1111-2222-3333-444455556666",
		LTPK:     []byte{1, 2, 3},
		LTSK:     make([]byte, 32),
	}
	text := Marshal(want)
	got, ok := Parse(text)
	if !ok {
		t.Fatalf("Parse(%q) failed", text)
	}
	if got.ClientID != want.ClientID || string(got.ATVID) != string(want.ATVID) ||
		string(got.LTPK) != string(want.LTPK) || len(got.LTSK) != 32 {
		t.Fatalf("round trip mismatch: %+v", got)
	}
}

func TestParseRejects(t *testing.T) {
	for _, text := range []string{
		"",
		"{}",
		`{"atvId":"zz","clientId":"x","ltpk":"00","ltsk":"00"}`,
		`{"atvId":"00","clientId":"","ltpk":"00","ltsk":"00"}`,
		"not json",
	} {
		if _, ok := Parse(text); ok {
			t.Fatalf("Parse(%q) accepted invalid credentials", text)
		}
	}
}
