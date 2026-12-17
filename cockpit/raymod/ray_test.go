package raymod

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kton-protocol/kton-cockpit/internal/gitops"

	"github.com/gitmick/ktonpkg"
	"github.com/gitmick/ktonpkg/scope"
	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
	"github.com/kton-protocol/kton-cockpit/internal/binaries"
)

// A two-step pipeline, run twice, recorded the way a session would record it: prep copies the
// data through, count takes its first N lines. The runs differ in their data and in N — so the
// proposal must offer the data as a file candidate and N as the one parameter candidate.
func pipelineRun(t *testing.T, r *testrepo.Repo, c *cockpit.Cockpit, run string, data []string, n int) string {
	t.Helper()
	ctx := context.Background()
	prep, count := "work/"+run+"/prep", "work/"+run+"/count"
	r.Write(t, prep+"/prep.sh", "cp data.csv daten.txt\n")
	r.Write(t, prep+"/data.csv", strings.Join(data, "\n")+"\n")
	r.Write(t, prep+"/daten.txt", strings.Join(data, "\n")+"\n")
	if _, err := c.Publish(ctx, cockpit.PublishRequest{
		Cmd:     "cd " + prep + " && sh prep.sh",
		Inputs:  []string{prep + "/prep.sh", prep + "/data.csv"},
		Outputs: []string{prep + "/daten.txt"},
	}); err != nil {
		t.Fatalf("%s prep: %v", run, err)
	}
	r.Write(t, count+"/count.sh", "head -n \"$1\" daten.txt > gezaehlt.txt\n")
	r.Write(t, count+"/daten.txt", strings.Join(data, "\n")+"\n")
	r.Write(t, count+"/gezaehlt.txt", strings.Join(data[:n], "\n")+"\n")
	out, err := c.Publish(ctx, cockpit.PublishRequest{
		Cmd:     fmt.Sprintf("cd %s && sh count.sh %d", count, n),
		Inputs:  []string{count + "/count.sh", count + "/daten.txt"},
		Outputs: []string{count + "/gezaehlt.txt"},
	})
	if err != nil {
		t.Fatalf("%s count: %v", run, err)
	}
	return out.OutputHashes[count+"/gezaehlt.txt"]
}

func rayRepo(t *testing.T) (*testrepo.Repo, *cockpit.Cockpit, []string) {
	t.Helper()
	r := testrepo.New(t)
	raw := r.Config(t).Raw
	raw.Claims.AllowedTemplates = append(raw.Claims.AllowedTemplates, "derived-from")
	r.WriteConfig(t, raw)
	rayOn(t, r, nil, "extract", "install", "export")
	c := cockpit.New(cockpit.Start{Dir: r.Root})
	e1 := pipelineRun(t, r, c, "r1", []string{"a", "b", "c", "d"}, 3)
	e2 := pipelineRun(t, r, c, "r2", []string{"x", "y"}, 1)
	return r, c, []string{e1, e2}
}

func TestRay_TheProposalOffersWhatTheRunsShowAndDecidesNothing(t *testing.T) {
	_, c, ends := rayRepo(t)
	out, err := c.Ask(context.Background(), cockpit.AskRequest{Query: "ray", Refs: ends})
	if err != nil {
		t.Fatal(err)
	}
	p := out.Proposal.(*ktonpkg.Proposal)
	if p == nil || len(p.Runs) != 2 || len(p.Steps) != 2 || len(p.Conflicts) != 0 {
		t.Fatalf("2 runs, 2 steps, no conflicts expected, got %+v", p)
	}
	files := map[string]bool{}
	for _, f := range p.Files {
		files[fmt.Sprintf("%s/%s code=%v", f.Step, f.Slot, f.CommandFile)] = true
	}
	for _, want := range []string{"prep/data.csv code=false", "prep/prep.sh code=true", "count/count.sh code=true"} {
		if !files[want] {
			t.Errorf("file candidate missing: %s (have %v)", want, files)
		}
	}
	if len(p.Params) != 1 || p.Params[0].Step != "count" || p.Params[0].Position != 2 {
		t.Fatalf("exactly one parameter candidate expected (count, position 2), got %+v", p.Params)
	}
	if len(out.Included) != 4 {
		t.Fatalf("the four verified records expected, got %v", out.Included)
	}
}

func rayChoice(p *ktonpkg.Proposal, ref string) ktonpkg.Choice {
	return ktonpkg.Choice{Name: "zaehlen", Reference: ref,
		Holes:  []ktonpkg.HoleChoice{{Name: "data", Step: "prep", Slot: "data.csv"}},
		Params: []ktonpkg.ParamChoice{{Name: "n", Step: "count", Position: 2}}}
}

func referenceRun(t *testing.T, p *ktonpkg.Proposal, endpoint string) string {
	t.Helper()
	for _, r := range p.Runs {
		for _, e := range r.Endpoints {
			if e == endpoint {
				return r.ID
			}
		}
	}
	t.Fatalf("no run ends in %s", endpoint)
	return ""
}

func TestRay_PublishWritesThePackageAndRecordsWhereItCameFrom(t *testing.T) {
	r, c, ends := rayRepo(t)
	ctx := context.Background()
	prop, err := c.Ask(ctx, cockpit.AskRequest{Query: "ray", Refs: ends})
	if err != nil {
		t.Fatal(err)
	}
	out, err := c.Publish(ctx, cockpit.PublishRequest{Kind: "ray", Ray: &cockpit.RayPublish{
		Refs: ends, Dir: "packages/zaehlen",
		Choice: rayChoice(prop.Proposal.(*ktonpkg.Proposal), referenceRun(t, prop.Proposal.(*ktonpkg.Proposal), ends[0])),
	}})
	if err != nil {
		t.Fatal(err)
	}
	if out.Ray == nil || !strings.HasPrefix(out.Ray.RayID, "sha256:") || len(out.Ray.DerivedFrom) != 2 {
		t.Fatalf("a ray with two source records expected, got %+v", out.Ray)
	}
	// The scope format (ADR-036 section 2), sealed: no Bundle.
	pkg, err := scope.Open(filepath.Join(r.Root, "packages", "zaehlen"))
	if err != nil {
		t.Fatal(err)
	}
	if problems := pkg.Verify(); len(problems) > 0 {
		t.Fatalf("the package does not pass its own check: %v", problems)
	}
	rev, seal, err := pkg.Sealed()
	if err != nil || seal.ID != out.Ray.BundleID {
		t.Fatalf("a sealed revision whose seal the answer names expected: %v (seal %s, answer %s)", err, seal.ID, out.Ray.BundleID)
	}
	ray, err := rev.Ray()
	if err != nil {
		t.Fatal(err)
	}
	if len(ray.Holes) != 2 {
		t.Fatalf("the two chosen holes expected, got %+v", ray.Holes)
	}
	if got := ray.Step("count").Protocol.Command.Args; got != "sh\n<command-file>\n<n>" {
		t.Fatalf("the command line with its parameter expected, got %q", got)
	}
	if !r.OriginContains(t, out.Revision) {
		t.Fatal("the package and its claim were not pushed")
	}
	about, err := c.Ask(ctx, cockpit.AskRequest{Query: "about", Ref: out.Ray.RayID})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, cl := range about.Claims {
		if cl.ID == out.Ray.ClaimID {
			found = true
		}
	}
	if !found {
		t.Fatalf("the derived-from claim %s is not among the verified claims about the ray: %+v", out.Ray.ClaimID, about.Claims)
	}
}

func TestRay_PublishRefusesWhatWasNotOffered(t *testing.T) {
	r, c, ends := rayRepo(t)
	ctx := context.Background()
	prop, _ := c.Ask(ctx, cockpit.AskRequest{Query: "ray", Refs: ends})
	ref := referenceRun(t, prop.Proposal.(*ktonpkg.Proposal), ends[0])

	bad := rayChoice(prop.Proposal.(*ktonpkg.Proposal), ref)
	bad.Params = []ktonpkg.ParamChoice{{Name: "n", Step: "prep", Position: 1}}
	_, err := c.Publish(ctx, cockpit.PublishRequest{Kind: "ray", Ray: &cockpit.RayPublish{Refs: ends, Dir: "packages/a", Choice: bad}})
	if ref := refusalOf(t, err); ref.Code != "ray.choice" {
		t.Fatalf("a parameter nobody's runs varied must be refused as ray.choice, got %q: %s", ref.Code, ref.Reason)
	}
	if _, statErr := os.Stat(filepath.Join(r.Root, "packages", "a")); statErr == nil {
		t.Fatal("a refused extraction left a directory behind")
	}

	r.Write(t, "packages/b/x", "da\n")
	_, err = c.Publish(ctx, cockpit.PublishRequest{Kind: "ray", Ray: &cockpit.RayPublish{Refs: ends, Dir: "packages/b",
		Choice: rayChoice(prop.Proposal.(*ktonpkg.Proposal), ref)}})
	if ref := refusalOf(t, err); ref.Code != "ray.exists" {
		t.Fatalf("an existing directory must be refused as ray.exists, got %q", ref.Code)
	}
}

func TestRay_PublishNeedsTheTemplateAdmitted(t *testing.T) {
	r := testrepo.New(t)
	rayOn(t, r, nil, "extract")
	c := cockpit.New(cockpit.Start{Dir: r.Root})
	_, err := c.Publish(context.Background(), cockpit.PublishRequest{Kind: "ray", Ray: &cockpit.RayPublish{
		Refs: []string{unknownHash}, Dir: "packages/x", Choice: ktonpkg.Choice{Name: "x"}}})
	if ref := refusalOf(t, err); ref.Code != "template.not-allowed" {
		t.Fatalf("without derived-from admitted, a ray must be refused, got %q", ref.Code)
	}
}

// With an entrypoint configured, a recorded shell line takes a package's form: the image first,
// the entrypoint dropped. A line that does not start with it is refused, not rewritten.
func TestRay_TheAdapterTranslatesOnlyTheNamedEntrypoint(t *testing.T) {
	rec := &binaries.FotonDetail{ID: "sha256:x", Cmd: "cd work/s && Rscript s.R 3",
		EnvRef: "oci://docker.io/example/r@sha256:00",
		Inputs: []binaries.FotonFile{{Path: "work/s/s.R", Hash: "sha256:1"}}}
	e, err := executionOf(cockpit.RecordOf(rec), "Rscript")
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(e.Command, "|"); got != "example/r@sha256:00|s.R|3" || e.CommandFile != "s.R" {
		t.Fatalf("the package form expected, got %q (command file %q)", got, e.CommandFile)
	}
	if _, err := executionOf(cockpit.RecordOf(rec), "python"); err == nil {
		t.Fatal("a command line that does not start with the named entrypoint must be refused")
	}
}

// A record made on a host names where it ran, not an image (ADR-028): with an entrypoint configured
// its command line is kept as it ran, so the extracted step has no image line and names no image
// (SPEC §9.7, SPEC §10.5).
func TestRay_AHostRecordGivesAStepWithNoImage(t *testing.T) {
	rec := &binaries.FotonDetail{ID: "sha256:x", Cmd: "cd work/s && Rscript s.R 3", EnvRef: "host:ci-box",
		Inputs: []binaries.FotonFile{{Path: "work/s/s.R", Hash: "sha256:1"}}}
	for _, entrypoint := range []string{"", "Rscript", "python"} {
		e, err := executionOf(cockpit.RecordOf(rec), entrypoint)
		if err != nil {
			t.Fatalf("entrypoint %q: %v", entrypoint, err)
		}
		if got := strings.Join(e.Command, "|"); got != "Rscript|s.R|3" || e.CommandFile != "s.R" {
			t.Fatalf("entrypoint %q: the command line as it ran expected, got %q (command file %q)", entrypoint, got, e.CommandFile)
		}
	}
}

// An extract whose package commit meets the repository's lock leaves nothing behind: nothing is
// committed or signed yet, so the folder goes and the same extract can be tried again, rather than
// meeting ray.exists (kton-review R1 on #158; SPEC §12.1).
func TestRay_ABusyCommitLeavesNoFolderAndTheSameExtractWorksAgain(t *testing.T) {
	r, c, ends := rayRepo(t)
	ctx := context.Background()
	prop, err := c.Ask(ctx, cockpit.AskRequest{Query: "ray", Refs: ends})
	if err != nil {
		t.Fatal(err)
	}
	req := cockpit.PublishRequest{Kind: "ray", Ray: &cockpit.RayPublish{
		Refs: ends, Dir: "packages/zaehlen",
		Choice: rayChoice(prop.Proposal.(*ktonpkg.Proposal), referenceRun(t, prop.Proposal.(*ktonpkg.Proposal), ends[0])),
	}}
	restore := gitops.SetLockWaitForTest(300 * time.Millisecond)
	lock := filepath.Join(r.Root, ".git", "index.lock")
	if err := os.WriteFile(lock, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	_, err = c.Publish(ctx, req)
	if ref := refusalOf(t, err); ref.Code != "store.busy" {
		t.Fatalf("want store.busy, got %+v", ref)
	}
	if _, serr := os.Stat(filepath.Join(r.Root, "packages", "zaehlen")); !os.IsNotExist(serr) {
		t.Fatalf("the package folder was left behind: %v", serr)
	}
	os.Remove(lock)
	restore()
	if _, err := c.Publish(ctx, req); err != nil {
		t.Fatalf("the same extract once the lock is gone: %v", err)
	}
}

// A write whose commit fails after git add leaves nothing staged, and a later write commits only its
// own paths: an extract refused by a failing pre-commit hook does not end up in the next claim's
// commit (kton-review S1 on #163).
func TestRay_AFailedCommitLeavesNothingForTheNextWriteToCommit(t *testing.T) {
	r, c, ends := rayRepo(t)
	ctx := context.Background()
	prop, err := c.Ask(ctx, cockpit.AskRequest{Query: "ray", Refs: ends})
	if err != nil {
		t.Fatal(err)
	}
	hook := filepath.Join(r.Root, ".git", "hooks", "pre-commit")
	os.MkdirAll(filepath.Dir(hook), 0o755)
	if err := os.WriteFile(hook, []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Publish(ctx, cockpit.PublishRequest{Kind: "ray", Ray: &cockpit.RayPublish{
		Refs: ends, Dir: "packages/zaehlen",
		Choice: rayChoice(prop.Proposal.(*ktonpkg.Proposal), referenceRun(t, prop.Proposal.(*ktonpkg.Proposal), ends[0])),
	}}); err == nil {
		t.Fatal("the extract committed through a failing hook")
	}
	git := func(args ...string) string {
		out, _ := exec.Command("git", append([]string{"-C", r.Root}, args...)...).Output()
		return strings.TrimSpace(string(out))
	}
	if staged := git("diff", "--cached", "--name-only"); staged != "" {
		t.Fatalf("a failed write left files staged:\n%s", staged)
	}
	os.Remove(hook)
	if _, err := c.Say(ctx, cockpit.SayRequest{Subject: ends[0], Template: "working-on", Fields: map[string]string{"step": "x"}}); err != nil {
		t.Fatal(err)
	}
	for _, f := range strings.Fields(git("show", "--name-only", "--format=", "HEAD")) {
		if !strings.HasPrefix(f, ".kton/") {
			t.Errorf("the claim's commit carries %s", f)
		}
	}
}

// The ray's provenance claim names no scope, so it takes the default (ADR-031 item 6): with the rule on it
// goes into its branch's scope, opened with it; on a detached HEAD the publish is refused scope.nobranch
// before the package is written.
func TestRay_TheClaimTakesTheBranchScope(t *testing.T) {
	r, c, ends := rayRepo(t)
	raw := r.Config(t).Raw
	raw.Claims.DefaultScope = "branch"
	r.WriteConfig(t, raw)
	ctx := context.Background()
	prop, err := c.Ask(ctx, cockpit.AskRequest{Query: "ray", Refs: ends})
	if err != nil {
		t.Fatal(err)
	}
	choice := rayChoice(prop.Proposal.(*ktonpkg.Proposal), referenceRun(t, prop.Proposal.(*ktonpkg.Proposal), ends[0]))

	head := r.HeadSHA(t)
	git := exec.Command("git", "checkout", "--quiet", "--detach")
	git.Dir = r.Root
	if out, err := git.CombinedOutput(); err != nil {
		t.Fatalf("git checkout --detach: %v\n%s", err, out)
	}
	_, err = c.Publish(ctx, cockpit.PublishRequest{Kind: "ray", Ray: &cockpit.RayPublish{Refs: ends, Dir: "packages/detached", Choice: choice}})
	var ref *cockpit.Refusal
	if !errors.As(err, &ref) || ref.Code != "scope.nobranch" {
		t.Errorf("a ray on a detached HEAD: want scope.nobranch, got %v", err)
	}
	if _, serr := os.Stat(filepath.Join(r.Root, "packages", "detached")); serr == nil || r.HeadSHA(t) != head {
		t.Error("a refused ray wrote its package")
	}
	git = exec.Command("git", "checkout", "--quiet", "main")
	git.Dir = r.Root
	if out, err := git.CombinedOutput(); err != nil {
		t.Fatalf("git checkout main: %v\n%s", err, out)
	}

	out, err := c.Publish(ctx, cockpit.PublishRequest{Kind: "ray", Ray: &cockpit.RayPublish{Refs: ends, Dir: "packages/zaehlen", Choice: choice}})
	if err != nil {
		t.Fatal(err)
	}
	id, err := binaries.New(r.Config(t)).OwnScope(ctx, "branch/main", r.Key(testrepo.SessionID+"-claims"))
	if err != nil || id == "" {
		t.Fatalf("want branch/main opened by the ray's claim: %q %v", id, err)
	}
	if tip, n, _ := r.ScopeHead(t, id); tip != out.Ray.ClaimID || n != 1 {
		t.Errorf("want the ray's claim the one claim of branch/main, got %s (%d)", tip, n)
	}
	if !r.OriginContains(t, out.Revision) {
		t.Error("the seed and the claim were not pushed")
	}
}
