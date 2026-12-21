package model

import "testing"

func TestReleasedAfter(t *testing.T) {
	for _, c := range []struct {
		release, day string
		want         bool
	}{
		{"2027-03-16", "2026-12-21", true},
		{"2026-12-22", "2026-12-21", true},
		{"2026-12-21", "2026-12-21", false}, // released on the day
		{"2026-12-20", "2026-12-21", false},
		{"2027", "2026-12-21", true}, // the release date's own precision
		{"2026", "2026-12-21", false},
		{"2026-12", "2026-12-21", false},
		{"2027-01", "2026-12-21", true},
		{"2027-03-16", "2026-12-21T23:30:00-02:00", true}, // a timestamp read by its UTC day
		{"2026-12-22", "2026-12-21T23:30:00-02:00", false},
		{"", "2026-12-21", false},
		{"2027-03-16", "", false},
		{"soon", "2026-12-21", false},
	} {
		if got := ReleasedAfter(c.release, c.day); got != c.want {
			t.Errorf("ReleasedAfter(%q, %q) = %v, want %v", c.release, c.day, got, c.want)
		}
	}
}
