package workflowmod

import (
	"strings"
	"testing"

	"github.com/gitmick/ktonpkg"

	"github.com/kton-protocol/kton-cockpit/cockpit/backend/git"
	"github.com/kton-protocol/kton-cockpit/cockpit/backend/local"
	"github.com/kton-protocol/kton-cockpit/internal/config"
)

func rangeBundle() *ktonpkg.Bundle {
	return &ktonpkg.Bundle{Ray: &ktonpkg.Ray{Holes: []ktonpkg.Hole{
		{Name: "commits", Step: "s", Slot: "commits/", Type: "dir"},
		{Name: "file", Step: "s", Slot: "f.txt", Type: "file"},
		{Name: "label", Step: "s", Param: "label", Type: "string"},
	}}}
}

// A folder hole bound to a range is bound to its folder in the run's own folder; a path stays a path.
func TestRangeBindings_RebindTheFolderHoleToTheRunsRangeFolder(t *testing.T) {
	cfg := &config.Config{Backend: git.Backend{}}
	r := "range:" + strings.Repeat("a", 40) + ".." + strings.Repeat("b", 40)
	b := ktonpkg.Bindings{"commits": r, "file": "data/f.txt"}
	got, err := rangeBindings(cfg, rangeBundle(), "work/x", b)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].dir != "work/x/.range/commits" || b["commits"] != "work/x/.range/commits" || b["file"] != "data/f.txt" {
		t.Errorf("got %+v, bindings %v", got, b)
	}
}

// A backend without a RangeWriter refuses the form (local, improve), and so do a file hole and a parameter,
// with workflow.range (ADR-030 items 1 and 3).
func TestRangeBindings_RefusedWithoutAWriterAndOutsideAFolderHole(t *testing.T) {
	r := "range:" + strings.Repeat("a", 40) + ".." + strings.Repeat("b", 40)
	for name, c := range map[string]struct {
		cfg *config.Config
		b   ktonpkg.Bindings
	}{
		"local":     {&config.Config{Backend: local.Backend{}, Raw: config.Raw{Repo: config.RepoRef{Mode: config.ModeLocal}}}, ktonpkg.Bindings{"commits": r}},
		"file":      {&config.Config{Backend: git.Backend{}}, ktonpkg.Bindings{"file": r}},
		"parameter": {&config.Config{Backend: git.Backend{}}, ktonpkg.Bindings{"label": r}},
		"short":     {&config.Config{Backend: git.Backend{}}, ktonpkg.Bindings{"commits": "range:abc..def"}},
	} {
		_, err := rangeBindings(c.cfg, rangeBundle(), "work/x", c.b)
		if err == nil || refusalOf(t, err).Code != "workflow.range" {
			t.Errorf("%s: want workflow.range, got %v", name, err)
		}
	}
}
