package workflowmod

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gitmick/ktonpkg"
	"github.com/gitmick/ktonpkg/scope"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
)

// A ray publish cancelled while git commits its claim is committed all the same: once the derived-from
// claim is in the store, the commit runs without the caller's cancel (SPEC §6). The package folder's own
// commit before it is not waited in: it stages nothing under the registry.
func TestRay_ACancelAfterTheClaimIsStoredStillCommitsAndAnswers(t *testing.T) {
	r, c, ends := rayRepo(t)
	prop, err := c.Ask(context.Background(), cockpit.AskRequest{Query: "ray", Refs: ends})
	if err != nil {
		t.Fatal(err)
	}
	p := prop.Proposal.(*ktonpkg.Proposal)
	before := r.HeadSHA(t)
	ctx := r.CancelInCommit(t, ".kton/nekton")
	out, err := c.Publish(ctx, cockpit.PublishRequest{Kind: "ray", Ray: &cockpit.RayPublish{
		Refs: ends, Dir: "packages/zaehlen", Choice: rayChoice(p, referenceRun(t, p, ends[0])),
	}})
	if err != nil {
		t.Fatalf("a ray publish cancelled after its claim: want the normal answer, got %v", err)
	}
	if ctx.Err() == nil {
		t.Fatal("the commit never waited in its hook: the test cancelled nothing")
	}
	if out.Ray == nil || !strings.HasPrefix(out.Ray.ClaimID, "sha256:") || out.Pending != nil || out.Revision != r.HeadSHA(t) {
		t.Errorf("want the claim committed as the answer's revision: %+v", out)
	}
	r.CommittedWhole(t, before)
}

// An install cancelled while git commits it is committed all the same: once the package's records are
// in the registries, the scope, the installed claim and the commit run without the caller's cancel
// (SPEC §6).
func TestInstall_ACancelAfterTheRecordsAreStoredStillCommitsAndAnswers(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	src := t.TempDir()
	os.MkdirAll(filepath.Join(src, "templates"), 0o755)
	os.WriteFile(filepath.Join(src, "templates", "requests.json"), []byte(`{"name": "requests", "target": "either",
  "predicate": "https://example.org/ln/requests", "fields": {"lane": {"type": "string"}}}`), 0o644)
	_, key, _ := ed25519.GenerateKey(rand.Reader)
	pkg := filepath.Join(t.TempDir(), "inbox")
	if _, _, err := scope.BuildTemplates(pkg, "inbox", "v1", filepath.Join(src, "templates"), "", key, scope.Options{}); err != nil {
		t.Fatal(err)
	}
	before := r.HeadSHA(t)
	ctx := r.CancelInCommit(t, ".kton/nekton")
	inst, err := Install(ctx, cockpit.New(cockpit.Start{}), InstallRequest{Path: pkg, Allow: true})
	if err != nil {
		t.Fatalf("an install cancelled after its store: want the normal answer, got %v", err)
	}
	if ctx.Err() == nil {
		t.Fatal("the commit never waited in its hook: the test cancelled nothing")
	}
	if inst.Scope == "" {
		t.Errorf("answer: %+v", inst)
	}
	r.CommittedWhole(t, before)
}
