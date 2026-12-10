package services

import (
	"testing"
	"time"
)

func TestFormatUptime(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()

	tests := []struct {
		name      string
		status    string
		startedAt *time.Time
		want      string
	}{
		{"running no started_at", "running", nil, "\u2014"},
		{"stopped", "stopped", nil, "\u2014"},
		{"starting", "starting", nil, "starting\u2026"},
		{"running 0h", "running", ptrTime(now.Add(-30 * time.Second)), "0h"},
		{"running 3h", "running", ptrTime(now.Add(-3*time.Hour - 10*time.Minute)), "3h"},
		{"running 2d5h", "running", ptrTime(now.Add(-53 * time.Hour)), "2d 5h"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := formatUptime(tc.status, tc.startedAt)
			if got != tc.want {
				t.Errorf("formatUptime(%q, %v) = %q, want %q", tc.status, tc.startedAt, got, tc.want)
			}
		})
	}
}

func ptrTime(v time.Time) *time.Time { return &v }
