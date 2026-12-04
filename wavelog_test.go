package main

import (
	"encoding/json"
	"testing"
)

func TestHz(t *testing.T) {
	// Wavelog documents a frequency as a number but sends it as text on some endpoints.
	for in, want := range map[string]hz{`14075000`: 14075000, `"14075000"`: 14075000, `null`: 0, `"0"`: 0} {
		var got hz
		if err := json.Unmarshal([]byte(in), &got); err != nil || got != want {
			t.Errorf("%s: got %d, %v; want %d", in, got, err, want)
		}
	}
	for _, in := range []string{`"14.074"`, `"abc"`, `true`} {
		var got hz
		if err := json.Unmarshal([]byte(in), &got); err == nil {
			t.Errorf("%s: want an error, got %d", in, got)
		}
	}
}
