package binaries

import "testing"

// A seal's predicate is kton's term, and its value never moves: seals already signed keep their meaning.
func TestSealPredicate_IsKtonsTermWithTheSameValue(t *testing.T) {
	if SealPredicate != "https://kton.dev/v/sealedAt" {
		t.Fatalf("SealPredicate moved: %q", SealPredicate)
	}
}
