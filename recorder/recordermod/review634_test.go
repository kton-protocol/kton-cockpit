package recordermod

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// kton-review #634: a delivered input whose bytes equal another step's output at another path (a reference
// copy of the derived data) is not made by that step: it is fetched, at its own path, and the step reproduces.
func TestReview634ADeliveredInputWithAnOutputsBytesIsFetched(t *testing.T) {
	r, _, _, step := reproRepo(t)
	b, err := os.ReadFile(filepath.Join(r.Root, "data/derived/d.csv"))
	if err != nil {
		t.Fatal(err)
	}
	r.Write(t, "data/ref.csv", string(b)) // delivered: a copy someone kept, same bytes as derive's output
	r.Write(t, "R/check.sh", "mkdir -p out && cmp data/ref.csv data/derived/d.csv && wc -l < data/ref.csv | tr -d ' ' > out/check.txt\n")
	check := step("sh R/check.sh", []string{"data/ref.csv", "data/derived/d.csv", "R/check.sh"}, []string{"out/check.txt"})
	a := reproJSON(t, check)
	for _, s := range a.Steps {
		if s.Result != "same" {
			t.Errorf("%s (%s): %s %s %v", short(s.ID), s.Cmd, s.Result, s.Reason, s.Differs)
		}
	}
}

// kton-review #634: --into a folder that is not empty is refused: what lies there could pass for a step's bytes.
func TestReview634IntoAFolderNotEmptyIsRefused(t *testing.T) {
	_, _, fit, _ := reproRepo(t)
	into := t.TempDir()
	if err := os.WriteFile(filepath.Join(into, "left.txt"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := cmdReproduce(context.Background(), []string{fit, "--into", into}); err == nil || !strings.Contains(err.Error(), "not empty") {
		t.Errorf("--into a folder not empty: %v", err)
	}
}

// kton-review #634: a step whose command is a program of the project (bin/tool.sh) runs it as fetched: the
// fetch keeps the bytes, not the mode, so reproduce makes it executable.
func TestReview634AStepRunsAProgramOfTheProject(t *testing.T) {
	r, _, _, step := reproRepo(t)
	r.Write(t, "bin/tool.sh", "#!/bin/sh\nmkdir -p out && wc -l < data/derived/d.csv | tr -d ' ' > out/tool.txt\n")
	if err := os.Chmod(filepath.Join(r.Root, "bin/tool.sh"), 0o755); err != nil {
		t.Fatal(err)
	}
	tool := step("bin/tool.sh", []string{"bin/tool.sh", "data/derived/d.csv"}, []string{"out/tool.txt"})
	a := reproJSON(t, tool)
	if last := a.Steps[len(a.Steps)-1]; last.Result != "same" {
		t.Errorf("bin/tool.sh: %+v, want same", last)
	}
}

// A link outside the working folder that points into it is the working folder.
func TestReproduceRefusesALinkIntoTheWorkingFolder(t *testing.T) {
	r, _, fit, _ := reproRepo(t)
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(r.Root, link); err != nil {
		t.Fatal(err)
	}
	err := cmdReproduce(context.Background(), []string{fit, "--into", filepath.Join(link, "repro")})
	if err == nil || !strings.Contains(err.Error(), "inside the working folder") {
		t.Errorf("--into through a link into the working folder: %v", err)
	}
}
