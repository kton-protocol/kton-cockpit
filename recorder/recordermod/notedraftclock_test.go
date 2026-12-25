package recordermod

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// A note for a file goes to the step that wrote the file as it is now, not to the step the wall clock puts last:
// the clock can step back between two runs (an NTP step, WSL's sync with its host), and the later run then sorts
// first. Neither command names the file here, so draftTarget goes by what the steps wrote.
func TestANoteGoesToTheRunThatWroteTheFileWhenTheClockSteppedBack(t *testing.T) {
	root := t.TempDir()
	p := filepath.Join(root, "fig", "out.txt")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("3\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1797653882, 154281308)
	if err := os.Chtimes(p, now, now); err != nil {
		t.Fatal(err)
	}
	wrote := func(id string, start int64, mtime time.Time) *traceStep {
		return &traceStep{ID: id, Command: "sh scripts/plot.sh", Start: start,
			Writes: []traceFile{{Path: "fig/out.txt", Hash: "sha256:x", left: fileStat{size: 2, mtime: mtime.UnixNano()}}}}
	}
	later := wrote("trace/2-2", 1, now)                              // the run that wrote it last, stamped before the clock stepped back
	earlier := wrote("trace/1-1", 2, now.Add(-100*time.Millisecond)) // the run before, stamped later
	s, err := draftTarget(root, []*traceStep{later, earlier}, &checkInState{Steps: map[string]string{}}, "fig/out.txt")
	if err != nil {
		t.Fatal(err)
	}
	if s != later {
		t.Fatalf("the note goes to %s, want %s (the run whose write the file still is)", s.ID, later.ID)
	}
	// a file rewritten since by no traced step: the newest that wrote it, as before
	if err := os.Chtimes(p, now.Add(time.Second), now.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if s, err := draftTarget(root, []*traceStep{later, earlier}, &checkInState{Steps: map[string]string{}}, "fig/out.txt"); err != nil || s != earlier {
		t.Fatalf("after a rewrite: %v %v, want %s", s, err, earlier.ID)
	}
}

// A step that names the file but touched none of the checkout's is not what the draft is for.
func TestADraftIsForAStepThatTouchedAFile(t *testing.T) {
	made := &traceStep{ID: "trace/1-1", Command: "Rscript a.R", Reads: []traceFile{{Path: "a.R"}}, Writes: []traceFile{{Path: "out.txt"}}}
	looked := &traceStep{ID: "trace/2-2", Command: "pandoc a.R", quiet: []span{{from: 1, program: "pandoc"}}}
	s, err := draftTarget(t.TempDir(), []*traceStep{made, looked}, &checkInState{Steps: map[string]string{}}, "a.R")
	if err != nil || s != made {
		t.Errorf("got %+v, %v", s, err)
	}
}
