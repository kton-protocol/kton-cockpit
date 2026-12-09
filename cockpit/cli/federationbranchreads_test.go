package cli

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/source"
	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
)

// One branch per user, each with its own nekton scope, on one remote: user-b reads user-a's steps and the
// claims about them through a federation source of kind git naming that remote and user-a's branch (ADR-027
// decision 9, SPEC §9.8), and a source on the same remote without that branch does not see them. This is the
// part of the recorder's check-out scenario T18 ("other branches", request K4) that the core already serves:
// `cockpit ask about` gives user-a's claims on run2 with the scope they were chained in, and `cockpit ask
// lineage` gives run2 and the step it rests on.
func TestFederation_AnotherUsersBranchIsReadThroughASourceNamingIt(t *testing.T) {
	a, steps, claim, scopeA := userABranch(t)

	b := userB(t, a, "user-a")
	about := askJSON(t, b, `{"query":"about","ref":"`+steps["run2"]+`"}`)
	if !slices.Contains(about.Included, claim) {
		t.Fatalf("user-b does not see user-a's claim %s on run2 (included %v, excluded %v)", claim, about.Included, about.Excluded)
	}
	for _, c := range about.Claims {
		if c.ID == claim && c.Scope != scopeA {
			t.Errorf("the claim is read in scope %q, want user-a's scope %s", c.Scope, scopeA)
		}
	}
	lineage := askJSON(t, b, `{"query":"lineage","ref":"`+steps["run2.lst"]+`"}`)
	var got []string
	for _, f := range lineage.Fotons {
		got = append(got, f.ID)
	}
	for _, step := range []string{"eda", "run2"} {
		if !slices.Contains(got, steps[step]) {
			t.Errorf("lineage of run2's output read by user-b lacks %s (%s): %v", step, steps[step], got)
		}
	}
	if slices.Contains(got, steps["run1"]) {
		t.Errorf("lineage of run2's output names run1, which run2 did not read: %v", got)
	}

	// The same remote, the branch every clone starts on: none of user-a's records are there.
	other := userB(t, a, "main")
	about = askJSON(t, other, `{"query":"about","ref":"`+steps["run2"]+`"}`)
	if slices.Contains(about.Included, claim) || len(about.Claims) != 0 {
		t.Errorf("a source on branch main sees user-a's claims: %+v", about)
	}
	if out, code := other.Cockpit(t, "ask", `{"query":"lineage","ref":"`+steps["run2.lst"]+`"}`); code == 0 && strings.Contains(out, steps["run2"]) {
		t.Errorf("a source on branch main gives run2 in a lineage:\n%s", out)
	}
}

// userABranch is user-a's checkout on branch user-a of its fixture's bare remote, with a small synthetic
// analysis published there: data delivered, an EDA step deriving a data set and a figure from it, run1 and
// run2 (run2 based on run1) reading the derived set, and one claim on run2 chained in user-a's own scope. It
// returns the checkout, the foton ids by step (and run2's output hash as "run2.lst"), the claim and the scope.
func userABranch(t *testing.T) (*testrepo.Repo, map[string]string, string, string) {
	t.Helper()
	a := testrepo.New(t)
	// main holds an empty registry, so a source on main is read and finds nothing rather than failing.
	for _, d := range []string{"plankton", "nekton"} {
		a.Write(t, ".kton/"+d+"/.keep", "")
	}
	gitIn(t, a.Root, "add", "-A")
	gitIn(t, a.Root, "-c", "user.name=user-a", "-c", "user.email=user-a@example.invalid", "commit", "--quiet", "-m", "empty registry")
	gitIn(t, a.Root, "push", "--quiet", a.Origin, "HEAD:refs/heads/main")
	gitIn(t, a.Root, "checkout", "--quiet", "-b", "user-a")
	scope := a.SeedScope(t, "user-a")
	raw := a.Config(t).Raw
	raw.Claims.AllowedTemplates = append(raw.Claims.AllowedTemplates, "describes")
	raw.Claims.Scopes = map[string]string{"user-a": scope}
	a.WriteConfig(t, raw)
	a.Write(t, "data/raw/pk_analysis.csv", "id,time,conc\n1,0,0\n1,1,4.2\n2,0,0\n2,1,3.9\n")
	a.Write(t, "R/03_eda.R", "# eda v1\nwrite.csv(subset(d, conc > 0), 'data/derived/x.csv')\n")
	a.Write(t, "models/run1.mod", "$PROBLEM run1\n$DATA data/derived/x.csv\n")
	a.Write(t, "models/run2.mod", "; based_on: run1\n$PROBLEM run2\n$DATA data/derived/x.csv\n")
	gitIn(t, a.Root, "add", "-A")
	gitIn(t, a.Root, "-c", "user.name=user-a", "-c", "user.email=user-a@example.invalid", "commit", "--quiet", "-m", "user-a: data and steps")

	steps := map[string]string{}
	publish := func(name, cmd string, inputs, outputs []string, files map[string]string) {
		t.Helper()
		for p, s := range files {
			a.Write(t, p, s)
		}
		req, _ := json.Marshal(map[string]any{"cmd": cmd, "inputs": inputs, "outputs": outputs})
		out, code := a.Cockpit(t, "publish", string(req))
		if code != 0 {
			t.Fatalf("publish %s exited %d:\n%s", name, code, out)
		}
		var res struct {
			FotonID      string            `json:"fotonId"`
			OutputHashes map[string]string `json:"outputHashes"`
		}
		if err := json.Unmarshal([]byte(out), &res); err != nil {
			t.Fatalf("publish %s: %v\n%s", name, err, out)
		}
		steps[name] = res.FotonID
		if name == "run2" {
			steps["run2.lst"] = res.OutputHashes["models/run2.lst"]
		}
	}
	publish("eda", "sh -c 'Rscript R/03_eda.R'", []string{"data/raw/pk_analysis.csv", "R/03_eda.R"},
		[]string{"data/derived/x.csv", "figures/eda/conc.png"},
		map[string]string{"data/derived/x.csv": "id,time,conc\n1,1,4.2\n2,1,3.9\n", "figures/eda/conc.png": "png:eda-v1\n"})
	publish("run1", "sh -c 'nmfe models/run1.mod models/run1.lst'", []string{"models/run1.mod", "data/derived/x.csv"},
		[]string{"models/run1.lst"}, map[string]string{"models/run1.lst": "OFV 120.5\n"})
	publish("run2", "sh -c 'nmfe models/run2.mod models/run2.lst'", []string{"models/run2.mod", "data/derived/x.csv"},
		[]string{"models/run2.lst"}, map[string]string{"models/run2.lst": "OFV 112.3\n"})

	req, _ := json.Marshal(map[string]any{"subject": steps["run2"], "template": "describes", "scope": "user-a",
		"fields": map[string]string{"value": "run2: run1 with a second compartment"}})
	out, code := a.Cockpit(t, "say", string(req), "--field", "claimId")
	if code != 0 {
		t.Fatalf("say exited %d:\n%s", code, out)
	}
	claim := strings.TrimSpace(out)

	// Whatever publish and say left uncommitted goes with the rest; the branch is on the remote.
	gitIn(t, a.Root, "add", "-A")
	if exec.Command("git", "-C", a.Root, "diff", "--cached", "--quiet").Run() != nil {
		gitIn(t, a.Root, "-c", "user.name=user-a", "-c", "user.email=user-a@example.invalid", "commit", "--quiet", "-m", "user-a: registry")
	}
	gitIn(t, a.Root, "push", "--quiet", a.Origin, "HEAD:refs/heads/user-a")
	return a, steps, claim, scope
}

// userB is user-b's checkout, trusting user-a's public keys in a tier of their own and reading user-a's remote
// through one git source named user-a on the given branch. Each call has a source cache of its own.
func userB(t *testing.T, a *testrepo.Repo, branch string) *testrepo.Repo {
	t.Helper()
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	b := testrepo.New(t)
	gitIn(t, b.Root, "checkout", "--quiet", "-b", "user-b")
	cfg := b.Config(t)
	for _, k := range []string{testrepo.SessionID, testrepo.SessionID + "-claims"} {
		pub, err := os.ReadFile(filepath.Join(a.Root, ".kton", "keys", "self", k+".pub"))
		if err != nil {
			t.Fatal(err)
		}
		testrepo.TrustPub(t, cfg, "user-a", k, string(pub))
	}
	var spec source.Spec
	raw, _ := json.Marshal(map[string]string{"name": "user-a", "remote": a.Origin, "branch": branch})
	if err := json.Unmarshal(raw, &spec); err != nil {
		t.Fatal(err)
	}
	cfg.Raw.Federation.Sources = []source.Spec{spec}
	b.WriteConfig(t, cfg.Raw)
	return b
}

func askJSON(t *testing.T, r *testrepo.Repo, req string) cockpit.AskResult {
	t.Helper()
	out, errOut, code := r.CockpitSplit(t, "ask", req)
	if code != 0 {
		t.Fatalf("ask %s exited %d:\n%s%s", req, code, out, errOut)
	}
	var res cockpit.AskResult
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatalf("ask %s: %v\n%s", req, err, out)
	}
	return res
}

func gitIn(t *testing.T, dir string, args ...string) {
	t.Helper()
	c := exec.Command("git", args...)
	c.Dir = dir
	if out, err := c.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}
