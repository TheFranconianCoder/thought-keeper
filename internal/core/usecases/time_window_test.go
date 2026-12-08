package usecases_test

import (
	"testing"
	"time"

	"github.com/TheFranconianCoder/thought-keeper/internal/core/usecases"
)

func TestParseSince(t *testing.T) {
	now := time.Date(2026, 10, 28, 12, 0, 0, 0, time.UTC)
	tests := []struct {
		name  string
		raw   string
		want  time.Time
		error bool
	}{
		{name: "empty is no window", raw: "", want: time.Time{}},
		{name: "hours", raw: "24h", want: now.Add(-24 * time.Hour)},
		{name: "days", raw: "7d", want: now.Add(-7 * 24 * time.Hour)},
		{name: "weeks", raw: "1w", want: now.Add(-7 * 24 * time.Hour)},
		{name: "go duration", raw: "168h", want: now.Add(-168 * time.Hour)},
		{
			name: "rfc3339",
			raw:  "2026-10-27T12:00:00+02:00",
			want: time.Date(2026, 10, 27, 10, 0, 0, 0, time.UTC),
		},
		{name: "zero duration", raw: "0h", error: true},
		{name: "negative duration", raw: "-24h", error: true},
		{name: "garbage", raw: "yesterday", error: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := usecases.ParseSince(tt.raw, now)
			if tt.error {
				if err == nil {
					t.Fatalf("ParseSince(%q) = %v, want an error", tt.raw, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseSince(%q): %v", tt.raw, err)
			}
			if !got.Equal(tt.want) {
				t.Fatalf("ParseSince(%q) = %v, want %v", tt.raw, got, tt.want)
			}
		})
	}
}

// TestParseSourceActivity: the zero value is arrival, so every existing caller and every stored
// command record keeps meaning what it meant. The words are the ones a model or reader writes.
func TestParseSourceActivity(t *testing.T) {
	tests := []struct {
		raw   string
		want  string
		error bool
	}{
		{raw: "", want: ""},
		{raw: "added", want: ""},
		{raw: "new", want: ""},
		{raw: "arrival", want: ""},
		{raw: "updated", want: "updated"},
		{raw: "changed", want: "updated"},
		{raw: "any", want: "any"},
		{raw: "both", want: "any"},
		{raw: "  updated  ", want: "updated"},
		{raw: "yesterday", error: true},
	}
	for _, tt := range tests {
		got, err := usecases.ParseSourceActivity(tt.raw)
		if tt.error {
			if err == nil {
				t.Fatalf("ParseSourceActivity(%q) = %q, want an error", tt.raw, got)
			}
			continue
		}
		if err != nil {
			t.Fatalf("ParseSourceActivity(%q): %v", tt.raw, err)
		}
		if string(got) != tt.want {
			t.Fatalf("ParseSourceActivity(%q) = %q, want %q", tt.raw, got, tt.want)
		}
	}
}
