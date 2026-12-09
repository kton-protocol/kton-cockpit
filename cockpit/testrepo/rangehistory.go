package testrepo

import (
	"slices"
	"testing"
)

// RangeHistory is ADR-030's history on top of the repository: Base (everything so far, committed) -> two ->
// Since, a branch from Base merged after Since, then Commit. The range Since..Commit is the branch's commit,
// the merge and Commit (Range, sorted); its boundary is Since and Base.
type RangeHistory struct {
	Base, Since, Commit string
	Range               []string
}

// MakeRangeHistory commits ADR-030's history in the working repository and leaves main checked out at its end.
// Nothing is pushed.
func (r *Repo) MakeRangeHistory(t *testing.T) RangeHistory {
	t.Helper()
	commit := func(msg string) string {
		t.Helper()
		git(t, r.Root, "add", "-A")
		git(t, r.Root, "-c", "user.name=fixture", "-c", "user.email=fixture@cockpit.local", "commit", "--quiet", "--allow-empty", "-m", msg)
		return git(t, r.Root, "rev-parse", "HEAD")
	}
	var h RangeHistory
	r.Write(t, "src/a.txt", "base\n")
	h.Base = commit("base")
	r.Write(t, "src/a.txt", "two\n")
	commit("two")
	r.Write(t, "src/a.txt", "three\n")
	h.Since = commit("three")
	git(t, r.Root, "checkout", "--quiet", "-b", "side", h.Base)
	r.Write(t, "side/s.txt", "side\n")
	side := commit("side")
	git(t, r.Root, "checkout", "--quiet", "main")
	git(t, r.Root, "-c", "user.name=fixture", "-c", "user.email=fixture@cockpit.local", "merge", "--quiet", "--no-ff", "-m", "merge side", "side")
	merge := git(t, r.Root, "rev-parse", "HEAD")
	r.Write(t, "src/a.txt", "four\n")
	h.Commit = commit("four")
	h.Range = []string{side, merge, h.Commit}
	slices.Sort(h.Range)
	return h
}

// Git runs git in the working repository and returns its output, trimmed.
func (r *Repo) Git(t *testing.T, args ...string) string {
	t.Helper()
	return git(t, r.Root, args...)
}
