package cockpit

import (
	"context"
	"errors"
	"io/fs"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit/backend"
	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
	"github.com/kton-protocol/kton-cockpit/internal/config"
)

// onBranch is a fixture whose configuration names the branch main (repo.branch), with git's
// checkout moved by args ("-b other", "--detach").
func onBranch(t *testing.T, args ...string) *testrepo.Repo {
	t.Helper()
	r := testrepo.New(t)
	raw := testrepo.DefaultConfig()
	raw.Repo.Branch = "main"
	r.WriteConfig(t, raw)
	cmd := exec.Command("git", append([]string{"checkout", "--quiet"}, args...)...)
	cmd.Dir = r.Root
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git checkout %v: %v\n%s", args, err, out)
	}
	return r
}

// The refusal is a typed error a caller finds through config.Load's wrapping, with both branches as
// fields, and the words it always had (SPEC §5.2).
func TestBranchMismatch_IsFoundThroughConfigLoad(t *testing.T) {
	r := onBranch(t, "-b", "other")
	_, err := config.Load(context.Background(), r.Root)
	var b *backend.BranchMismatch
	if !errors.As(err, &b) {
		t.Fatalf("config.Load on branch other for repo.branch main: want a *backend.BranchMismatch, got %T: %v", err, err)
	}
	if b.Written != "main" || b.Checkout != "other" {
		t.Errorf("want written main, checkout other, got %+v", b)
	}
	const want = "cockpit: refusing to act — branch mismatch: cockpit.config.json names the branch main, but other is checked out — refusing to write another branch"
	if err.Error() != want {
		t.Errorf("the wording changed:\n got %s\nwant %s", err, want)
	}

	r = onBranch(t, "--detach")
	_, err = config.Load(context.Background(), r.Root)
	b = nil
	if !errors.As(err, &b) || b.Written != "main" || b.Checkout != "" {
		t.Fatalf("a detached HEAD: want written main, checkout \"\", got %+v (%v)", b, err)
	}
	if !strings.Contains(err.Error(), "cockpit.config.json names the branch main: HEAD in ") ||
		!strings.HasSuffix(err.Error(), "is detached: no branch is checked out — refusing to write elsewhere") {
		t.Errorf("the detached wording changed: %s", err)
	}
}

// A verb refuses with code binding.branch-mismatch and the branches as fields, and writes nothing.
func TestBranchMismatch_SayRefusesByCodeAndWritesNothing(t *testing.T) {
	r := onBranch(t, "-b", "other")
	before := registryFiles(t, r)
	_, err := New(Start{Dir: r.Root}).Say(context.Background(), SayRequest{
		Subject: unknownHash, Template: "working-on", Fields: map[string]string{"step": "x", "by-session": "s"},
	})
	ref := refusalOf(t, err)
	if ref.Code != "binding.branch-mismatch" || ref.Clause != "SPEC §5.2" {
		t.Fatalf("got code %q clause %q, want binding.branch-mismatch / SPEC §5.2", ref.Code, ref.Clause)
	}
	if ref.Branch == nil || ref.Branch.Written != "main" || ref.Branch.Checkout != "other" {
		t.Fatalf("want branch {main, other}, got %+v", ref.Branch)
	}
	if !strings.Contains(ref.Reason, "branch mismatch: cockpit.config.json names the branch main, but other is checked out") {
		t.Errorf("the reason lost its words: %s", ref.Reason)
	}
	if len(ref.Stored) != 0 {
		t.Errorf("a refusal at binding says it stored %v", ref.Stored)
	}
	if after := registryFiles(t, r); after != before {
		t.Errorf("the refused say wrote into the registries:\nbefore %s\nafter  %s", before, after)
	}
}

// registryFiles lists what the repository's two registries hold, for "nothing was written".
func registryFiles(t *testing.T, r *testrepo.Repo) string {
	t.Helper()
	var names []string
	for _, d := range []string{".kton/plankton", ".kton/nekton"} {
		err := filepath.WalkDir(filepath.Join(r.Root, d), func(p string, e fs.DirEntry, err error) error {
			if err == nil && !e.IsDir() {
				names = append(names, p)
			}
			return err
		})
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			t.Fatal(err)
		}
	}
	return strings.Join(names, ",")
}

// Any other binding failure keeps its code, binding, and carries no branch.
func TestBranchMismatch_OtherBindingFailuresKeepTheirCode(t *testing.T) {
	if r := BindingRefusal(errors.New("cockpit: repo/remote mismatch")); r.Code != "binding" || r.Branch != nil {
		t.Errorf("want binding without branch, got %+v", r)
	}
	if r := BranchRefusal(errors.New("anything"), "x"); r != nil {
		t.Errorf("an error without a BranchMismatch: want nil, got %+v", r)
	}
}
