package main

import (
	"testing"
	"time"
)

func TestParseRetention(t *testing.T) {
	for v, want := range map[string]time.Duration{"": 0, "30d": 30 * 24 * time.Hour, " 1d ": 24 * time.Hour, "720h": 720 * time.Hour, "1h": time.Hour} {
		if got, err := parseRetention(v); err != nil || got != want {
			t.Errorf("%q: %v %v", v, got, err)
		}
	}
	for _, v := range []string{"30", "d", "-1d", "0d", "59m", "abc"} {
		if _, err := parseRetention(v); err == nil {
			t.Errorf("%q accepted", v)
		}
	}
}
