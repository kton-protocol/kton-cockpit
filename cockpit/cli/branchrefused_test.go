package cli

import (
	"encoding/json"
	"errors"
	"os/exec"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
)

// onBranch is a fixture whose configuration names the branch main (repo.branch), with git's
// checkout moved by args ("-b other", "--detach").
func onBranch(t *testing.T, r *testrepo.Repo, args ...string) {
	t.Helper()
	raw := testrepo.DefaultConfig()
	raw.Repo.Branch = "main"
	r.WriteConfig(t, raw)
	cmd := exec.Command("git", append([]string{"checkout", "--quiet"}, args...)...)
	cmd.Dir = r.Root
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git checkout %v: %v\n%s", args, err, out)
	}
}

type refusedJSON struct {
	Ready  bool            `json:"ready"`
	Steps  []doctorStep    `json:"steps"`
	Fields json.RawMessage `json:"fields"`
	Repo   struct {
		Mode, Branch, Head, Problem string
		Detached                    bool
	} `json:"repo"`
	Refused *struct {
		Reason   string  `json:"reason"`
		Code     string  `json:"code"`
		Written  string  `json:"written"`
		Checkout *string `json:"checkout"`
	} `json:"refused"`
}

// doctor --json on a checkout of another branch than repo.branch is a report, not a failure: not
// ready, with the refusal's code and both branches as fields, and exit 3 (SPEC §6, SPEC §5.2).
func TestDoctorJSON_ABranchMismatchIsReportedWithBothBranches(t *testing.T) {
	r := testrepo.New(t)
	t.Chdir(r.Root)
	onBranch(t, r, "-b", "other")

	out, err := doctorOut(t, "--json")
	if !errors.Is(err, errNotReady) {
		t.Fatalf("want errNotReady (exit 3), got %v\n%s", err, out)
	}
	var rep refusedJSON
	if jerr := json.Unmarshal([]byte(out), &rep); jerr != nil {
		t.Fatalf("not JSON alone: %v\n%s", jerr, out)
	}
	if rep.Ready || rep.Refused == nil || rep.Refused.Reason != "branch mismatch" || rep.Refused.Code != "binding.branch-mismatch" ||
		rep.Refused.Written != "main" || rep.Refused.Checkout == nil || *rep.Refused.Checkout != "other" {
		t.Fatalf("want not ready, refused {branch mismatch, binding.branch-mismatch, main, other}, got %s", out)
	}
	if len(rep.Steps) != 1 || !rep.Steps[0].Must || !strings.Contains(rep.Steps[0].Text, "names the branch main, but other is checked out") {
		t.Errorf("want one must step saying the refusal, got %+v", rep.Steps)
	}
	if string(rep.Fields) != "{}" {
		t.Errorf("want fields {}, as nothing of a configuration that did not load is read, got %s", rep.Fields)
	}
	if rep.Repo.Mode != "git" || rep.Repo.Branch != "" || rep.Repo.Head != "" || rep.Repo.Detached ||
		!strings.Contains(rep.Repo.Problem, "names the branch main, but other is checked out") {
		t.Errorf("want repo {mode git, the refusal as problem, nothing read past it}, got %+v", rep.Repo)
	}

	text, err := doctorOut(t)
	if !errors.Is(err, errNotReady) || strings.Count(strings.TrimSpace(text), "\n") != 0 ||
		!strings.Contains(text, "other is checked out, not main") {
		t.Errorf("text doctor: want one line naming both branches and errNotReady, got %v\n%s", err, text)
	}

	onBranch(t, r, "--detach")
	out, err = doctorOut(t, "--json")
	rep = refusedJSON{}
	if jerr := json.Unmarshal([]byte(out), &rep); jerr != nil || !errors.Is(err, errNotReady) {
		t.Fatalf("detached: %v %v\n%s", jerr, err, out)
	}
	if rep.Refused == nil || rep.Refused.Written != "main" || rep.Refused.Checkout == nil || *rep.Refused.Checkout != "" {
		t.Fatalf("detached: want written main and checkout \"\" (present), got %s", out)
	}

	// Any other refusal to load still fails doctor, as before.
	raw := testrepo.DefaultConfig()
	raw.Repo.Owner = "someone-else"
	r.WriteConfig(t, raw)
	if _, err := doctorOut(t, "--json"); err == nil || errors.Is(err, errNotReady) {
		t.Errorf("another binding failure: want doctor to fail with it, got %v", err)
	}
}

// A verb on the command line refuses with the code and the branches in its JSON refusal, exit 2,
// and writes nothing.
func TestVerbs_ABranchMismatchRefusesWithItsCode(t *testing.T) {
	r := testrepo.New(t)
	onBranch(t, r, "-b", "other")
	head := r.HeadSHA(t)
	stdout, _, code := r.CockpitSplit(t, "say",
		`{"subject":"sha256:`+strings.Repeat("0", 64)+`","template":"working-on","fields":{"step":"x","by-session":"session-1"}}`)
	if code != 2 {
		t.Fatalf("want exit 2, got %d\n%s", code, stdout)
	}
	var ref struct {
		Code   string `json:"code"`
		Clause string `json:"clause"`
		Reason string `json:"reason"`
		Branch *struct {
			Written  string  `json:"written"`
			Checkout *string `json:"checkout"`
		} `json:"branch"`
	}
	if err := json.Unmarshal([]byte(stdout), &ref); err != nil {
		t.Fatalf("not one JSON document: %v\n%s", err, stdout)
	}
	if ref.Code != "binding.branch-mismatch" || ref.Branch == nil || ref.Branch.Written != "main" ||
		ref.Branch.Checkout == nil || *ref.Branch.Checkout != "other" || !strings.Contains(ref.Reason, "branch mismatch") {
		t.Fatalf("want code binding.branch-mismatch with branch {main, other}, got %s", stdout)
	}
	if r.HeadSHA(t) != head {
		t.Error("the refused say committed")
	}

	// A command that loads the configuration itself refuses the same way.
	stdout, _, code = r.CockpitSplit(t, "config", "--json")
	if code != 2 || !strings.Contains(stdout, `"code":"binding.branch-mismatch"`) {
		t.Errorf("config --json: want exit 2 with the code, got %d\n%s", code, stdout)
	}
}

// serve answers the refusal with the code and the branches in the error's data: at initialize, and on
// a request after the checkout moved (SPEC §12.5).
func TestServe_ABranchMismatchCarriesTheCode(t *testing.T) {
	r := testrepo.New(t)
	raw := testrepo.DefaultConfig()
	raw.Repo.Branch = "main"
	r.WriteConfig(t, raw)
	c := startServe(t)
	c.ok("initialize", map[string]any{"root": r.Root})

	onBranch(t, r, "-b", "other")
	branchOf := func(rep serveReply) string {
		var d struct {
			Branch *struct{ Written, Checkout string } `json:"branch"`
		}
		if rep.Error == nil || json.Unmarshal(rep.Error.Data, &d) != nil || d.Branch == nil {
			return ""
		}
		return d.Branch.Written + "/" + d.Branch.Checkout
	}
	for _, m := range []string{"say", "doctor"} {
		rep := c.call(m, map[string]any{})
		if rep.refusalCode() != "binding.branch-mismatch" || branchOf(rep) != "main/other" || rep.Error.Code != serveCodeRefusal {
			t.Errorf("%s on another branch: want refusal binding.branch-mismatch main/other, got %+v", m, rep.Error)
		}
	}

	fresh := startServe(t)
	rep := fresh.call("initialize", map[string]any{"root": r.Root})
	if rep.refusalCode() != "binding.branch-mismatch" || branchOf(rep) != "main/other" {
		t.Errorf("initialize on another branch: want binding.branch-mismatch main/other, got %+v", rep.Error)
	}
}
