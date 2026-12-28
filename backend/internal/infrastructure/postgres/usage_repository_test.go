package postgres

import "testing"

func TestThousandTokensCostPointOneCredits(t *testing.T) {
	if got := unitsToCredits(1_000); got != 0.1 {
		t.Fatalf("1,000 token units cost %v credits, want 0.1", got)
	}
}
