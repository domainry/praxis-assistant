package recording

import (
	"testing"
	"time"
)

func TestDeletionRetryRequiresStalledProgress(t *testing.T) {
	now := time.Date(2026, 12, 12, 2, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name, status, updatedAt string
		want                    bool
	}{
		{"processing", string(Deleting), now.Add(-time.Second).Format(time.RFC3339Nano), false},
		{"at threshold", string(Deleting), now.Add(-45 * time.Second).Format(time.RFC3339Nano), false},
		{"stalled", string(Deleting), now.Add(-46 * time.Second).Format(time.RFC3339Nano), true},
		{"completed", DeletionComplete, now.Add(-46 * time.Second).Format(time.RFC3339Nano), false},
		{"no clock evidence", string(Deleting), "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := CanRetryDeletion(tc.status, tc.updatedAt, now); got != tc.want {
				t.Fatalf("CanRetryDeletion = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestDeletionConfirmationAndResumeAreMutuallyExclusive(t *testing.T) {
	for _, tc := range []struct {
		confirm  bool
		sequence int64
		valid    bool
	}{
		{true, 0, true}, {false, 4, true}, {false, 0, false},
		{false, -1, false}, {true, -1, false}, {true, 4, false},
	} {
		if ValidDeletionRequest(tc.confirm, tc.sequence) != tc.valid {
			t.Errorf("confirm=%v sequence=%d", tc.confirm, tc.sequence)
		}
	}
}
