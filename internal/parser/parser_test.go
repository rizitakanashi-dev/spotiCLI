package parser

import "testing"

func TestParse(t *testing.T) {
	id := "4uLU6hMCjMI75M1A2tKUQC"
	for _, input := range []string{"https://open.spotify.com/track/" + id + "?si=abc", "spotify:track:" + id, " https://open.spotify.com/intl-id/track/" + id + " "} {
		r, err := Parse(input)
		if err != nil || r.Kind != "track" || r.ID != id {
			t.Fatalf("%q: %+v %v", input, r, err)
		}
	}
	for _, input := range []string{"https://open.spotify.com.evil/track/" + id, "http://open.spotify.com/track/" + id, "https://u@open.spotify.com/track/" + id, "https://open.spotify.com/track/short", "https://open.spotify.com/track/" + id + "/extra", "spotify:show:" + id, "https://open.spotify.com:444/track/" + id, "https://open.spotify.com/track/%2e%2e"} {
		if _, err := Parse(input); err == nil {
			t.Errorf("accepted %q", input)
		}
	}
}
