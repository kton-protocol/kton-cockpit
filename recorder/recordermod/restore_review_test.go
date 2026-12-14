package recordermod

import (
	"context"
	"strings"
	"testing"
)

// kton-review #623: a file two published steps read as it is here names no step by itself: restore asks
// which, naming both, and writes nothing.
func TestReview623RestoreAsksWhichStepWhenSeveralReadTheFile(t *testing.T) {
	_, eda, qc, _ := restoreRepo(t)
	err := cmdRestore(context.Background(), []string{"data/raw/pk_analysis.csv"})
	if err == nil || !strings.Contains(err.Error(), "name one") || !strings.Contains(err.Error(), eda) || !strings.Contains(err.Error(), qc) {
		t.Fatalf("restore of a file two steps read = %v; want it to ask, naming %s and %s", err, short(eda), short(qc))
	}
}
