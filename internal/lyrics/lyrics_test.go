package lyrics

import "testing"

func TestFromVTT(t *testing.T) {
	vtt := "WEBVTT\nKind: captions\nLanguage: en\n\n" +
		"00:00:12.340 --> 00:00:15.000\n<c>First</c> line\n\n" +
		"00:00:15.000 --> 00:00:18.500 align:start\nFirst line\n\n" +
		"1\n00:01:05.090 --> 00:01:07.000\nsecond &amp; more\nwrapped ♪\n\n" +
		"01:00:00.000 --> 01:00:01.000\nlate\n"
	got, err := FromVTT(vtt)
	if err != nil {
		t.Fatal(err)
	}
	want := "[00:12.34] First line\n[01:05.09] second & more wrapped\n[60:00.00] late"
	if got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
	if !IsLRC(got) || IsLRC("plain text\nno tags") {
		t.Fatal("IsLRC wrong")
	}
	if _, err := FromVTT("WEBVTT\n\n00:00:01.000 --> 00:00:02.000\n♪\n"); err != ErrNoText {
		t.Fatalf("want ErrNoText, got %v", err)
	}
}
