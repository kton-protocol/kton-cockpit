package workflowmod

import (
	"crypto/ed25519"
	"crypto/rand"
	"os"
	"path/filepath"
	"testing"

	"github.com/gitmick/ktonpkg/scope"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
)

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
