package watch

import (
	"path/filepath"
	"testing"
)

// A working folder inside the repository is its relative path in slash form; one outside (or the parent) is
// outside, whatever the platform's separator.
func TestCwdInRepo(t *testing.T) {
	repo := filepath.Join(t.TempDir(), "repo")
	for _, c := range []struct {
		dir    string
		rel    string
		inside bool
	}{
		{repo, ".", true},
		{filepath.Join(repo, "models", "run1"), "models/run1", true},
		{filepath.Join(repo, "..dotted"), "..dotted", true},
		{filepath.Dir(repo), "", false},
		{filepath.Join(filepath.Dir(repo), "elsewhere"), "", false},
	} {
		if r, ok := cwdInRepo(repo, c.dir); r != c.rel || ok != c.inside {
			t.Errorf("cwdInRepo(%q): %q %v, want %q %v", c.dir, r, ok, c.rel, c.inside)
		}
	}
}
