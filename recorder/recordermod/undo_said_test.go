package recordermod

import (
	"errors"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit"
)

// The command line prints a refusal's reason only: what an undo did must be in it, and the refusal kept.
func TestWhatAnUndoDidIsInTheRefusalsReason(t *testing.T) {
	cause := &cockpit.Refusal{Code: "fetch.exists", Reason: "data/derived/pk.csv: something that is not a file is there"}
	err := withUndo(cause, "recorder checkout: undone; the files this call had written are gone again: models/run20.lst")
	var r *cockpit.Refusal
	if !errors.As(err, &r) || r.Code != "fetch.exists" {
		t.Fatalf("not the refusal any more: %v", err)
	}
	if !strings.Contains(r.Reason, "something that is not a file") || !strings.Contains(r.Reason, "undone; the files") {
		t.Errorf("reason %q lacks the cause or the undo", r.Reason)
	}
	if cause.Reason != "data/derived/pk.csv: something that is not a file is there" {
		t.Errorf("the cause was changed: %q", cause.Reason)
	}
	plain := withUndo(errors.New("disk full"), "recorder checkout: undone")
	if !strings.Contains(plain.Error(), "disk full") || !strings.Contains(plain.Error(), "undone") {
		t.Errorf("plain error: %v", plain)
	}
}
