package indexmod

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gitmick/ktonpkg/scope"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/workflowmod"
	"github.com/kton-protocol/kton-cockpit/internal/config"
	"github.com/kton-protocol/kton-cockpit/internal/testrepo"
)

// buildQueryPackage installs and allows a package that brings the query "open".
func buildQueryPackage(t *testing.T, c *cockpit.Cockpit, name, label string) {
	t.Helper()
	src := filepath.Join(t.TempDir(), "queries")
	if err := os.MkdirAll(src, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "open.rq"), []byte("SELECT ?s WHERE { ?s ?p ?o }"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), name)
	if _, _, err := scope.BuildTemplates(dir, name, label, "", src, key, scope.Options{}); err != nil {
		t.Fatal(err)
	}
	if _, err := workflowmod.Install(context.Background(), c, workflowmod.InstallRequest{Path: dir, Allow: true}); err != nil {
		t.Fatalf("install %s: %v", name, err)
	}
}

func code(err error) string {
	var r *cockpit.Refusal
	if errors.As(err, &r) {
		return r.Code
	}
	return ""
}

// Two allowed packages bringing one query name are both left out under that name, and the refusal
// names both (SPEC §8.1 and SPEC §9.9); removing one from claims.allowedPackages makes the other's
// query known.
func TestQuery_ACollisionIsNamedByTheRefusal(t *testing.T) {
	ctx := context.Background()
	r := testrepo.New(t)
	raw := testrepo.DefaultConfig()
	raw.Query.Image = "oci://example.invalid/sparql@sha256:0000000000000000000000000000000000000000000000000000000000000000"
	r.WriteConfig(t, raw)
	r.Use(t)
	c := cockpit.New(cockpit.Start{})
	buildQueryPackage(t, c, "dryrun1.triage", "rul2")
	buildQueryPackage(t, c, "dryrun2.triage", "642dc76")

	cfg, err := config.Load(ctx, ".")
	if err != nil {
		t.Fatal(err)
	}
	_, err = c.Ask(ctx, cockpit.AskRequest{Query: "sparql", Name: "open"})
	if code(err) != "query.collision" || !strings.Contains(err.Error(), "dryrun1.triage@rul2") || !strings.Contains(err.Error(), "dryrun2.triage@642dc76") {
		t.Fatalf("ask sparql --name two packages bring: want query.collision naming both, got %v", err)
	}
	raw = cfg.Raw
	raw.Claims.AllowedPackages = raw.Claims.AllowedPackages[:1]
	r.WriteConfig(t, raw)
	if _, err := c.Ask(ctx, cockpit.AskRequest{Query: "sparql", Name: "open"}); code(err) == "query.collision" || code(err) == "query.unknown" {
		t.Errorf("with one package removed, its query is known: %v", err)
	}
}
