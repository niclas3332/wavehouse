package httpapi

import "testing"

func TestBrowserFromHints(t *testing.T) {
	cases := map[string]string{
		`"Brave";v="159", "Not/A)Brand";v="8", "Chromium";v="159"`:           "Brave",
		`"Google Chrome";v="131", "Chromium";v="131", "Not_A Brand";v="24"`:  "Chrome",
		`"Not A(Brand";v="99", "Microsoft Edge";v="121", "Chromium";v="121"`: "Edge",
		`"Chromium";v="130", "Not?A_Brand";v="99"`:                           "Chromium",
		`"Opera";v="114", "Chromium";v="128", "Not;A=Brand";v="24"`:          "Opera",
		``: "",
	}
	for h, want := range cases {
		if got := browserFromHints(h); got != want {
			t.Errorf("%q: got %q, want %q", h, got, want)
		}
	}
}
