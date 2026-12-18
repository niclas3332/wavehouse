package httpapi

import (
	"mime"
	"testing"
)

func TestDownloadDisposition(t *testing.T) {
	cases := map[[2]string]string{
		{"Nekodrift", "Artist"}:         "Artist - Nekodrift.m4a",
		{"Heut' Abend", ""}:             "Heut' Abend.m4a",
		{"A/B: \"C\"?", "AC\\DC"}:       "AC DC - A B C.m4a",
		{"Schöne Grüße", "Wolfgang Pé"}: "Wolfgang Pé - Schöne Grüße.m4a",
		{"", ""}:                        "song.m4a",
	}
	for in, want := range cases {
		_, params, err := mime.ParseMediaType(downloadDisposition(in[0], in[1]))
		if err != nil {
			t.Fatalf("%q: %v", in, err)
		}
		if params["filename"] != want {
			t.Errorf("%q: file name %q, want %q", in, params["filename"], want)
		}
	}
}

func TestShareURL(t *testing.T) {
	if got := shareURL("https://media.example.org", "abc"); got != "https://media.example.org/s/abc" {
		t.Errorf("with BASE_URL: %q", got)
	}
	if got := shareURL("", "abc"); got != "" {
		t.Errorf("without BASE_URL: %q, want empty (the app uses its own address)", got)
	}
}
