package account

import (
	"testing"
	"time"
)

func TestParseRetryAfter(t *testing.T) {
	now := time.Date(2026, time.August, 22, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		name  string
		value string
		want  time.Duration
	}{
		{"absent", "", 0},
		{"seconds", "30", 30 * time.Second},
		{"padded seconds", "  45  ", 45 * time.Second},
		{"zero", "0", 0},
		{"negative", "-5", 0},
		{"garbage", "soon", 0},
		{"overflowing seconds", "9999999999999999999", maxRetryAfter},
		{"http date", "Sat, 22 Aug 2026 12:02:00 GMT", 2 * time.Minute},
		{"past http date", "Sat, 22 Aug 2026 11:00:00 GMT", 0},
		{"distant http date", "Sun, 30 Aug 2026 12:00:00 GMT", maxRetryAfter},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := parseRetryAfter(tc.value, now); got != tc.want {
				t.Fatalf("parseRetryAfter(%q) = %v, want %v", tc.value, got, tc.want)
			}
		})
	}
}
