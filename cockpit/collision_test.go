package cockpit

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

	"github.com/kton-protocol/kton-cockpit/internal/config"
	"github.com/kton-protocol/kton-cockpit/internal/testrepo"
)

// buildCollidingPackage builds and installs (allowing it, or not) a vocabulary package that brings the
// template "triage-rule" and the query "open", the names two packages share in these tests.
func buildCollidingPackage(t *testing.T, c *Cockpit, name, label string, allow bool) *InstallResult {
	t.Helper()
	src := t.TempDir()
	noErr(t, os.MkdirAll(filepath.Join(src, "templates"), 0o755))
	noErr(t, os.MkdirAll(filepath.Join(src, "queries"), 0o755))
	noErr(t, os.WriteFile(filepath.Join(src, "templates", "triage-rule.json"), []byte(`{"name": "triage-rule", "target": "either",
  "predicate": "https://example.org/`+name+`/triage-rule", "fields": {"note": {"type": "string"}}}`), 0o644))
	noErr(t, os.WriteFile(filepath.Join(src, "queries", "open.rq"), []byte("SELECT ?s WHERE { ?s ?p ?o }"), 0o644))
	_, key, err := ed25519.GenerateKey(rand.Reader)
	noErr(t, err)
	dir := filepath.Join(t.TempDir(), name)
	if _, _, err := scope.BuildTemplates(dir, name, label, filepath.Join(src, "templates"), filepath.Join(src, "queries"), key, scope.Options{}); err != nil {
		t.Fatal(err)
	}
	out, err := c.Install(context.Background(), InstallRequest{Path: dir, Allow: allow})
	if err != nil {
		t.Fatalf("install %s: %v", name, err)
	}
	return out
}

func collisionCode(err error) string {
	var r *Refusal
	if errors.As(err, &r) {
		return r.Code
	}
	return ""
}

// Two allowed packages bringing one template or query name are both left out under that name, and the
// refusal says so, naming both, instead of "no template" or "no allowed package brings the query"
// (SPEC §8.1 and SPEC §9.9). Removing one from claims.allowedPackages makes the other's names work.
func TestVocabulary_ACollisionIsNamedByTheRefusal(t *testing.T) {
	ctx := context.Background()
	r := testrepo.New(t)
	raw := testrepo.DefaultConfig()
	raw.Query.Image = "oci://example.invalid/sparql@sha256:0000000000000000000000000000000000000000000000000000000000000000"
	r.WriteConfig(t, raw)
	r.Use(t)
	c := New(Start{})

	first := buildCollidingPackage(t, c, "dryrun1.triage", "rul2", true)
	if len(first.Warnings) != 0 {
		t.Errorf("the first package collides with nothing: %v", first.Warnings)
	}
	second := buildCollidingPackage(t, c, "dryrun2.triage", "642dc76", true)
	if !second.Allowed || len(second.Warnings) != 2 {
		t.Fatalf("install --allow of a colliding package still installs, with a warning per name: %+v", second)
	}
	for _, w := range second.Warnings {
		if !strings.Contains(w, "dryrun1.triage@rul2 and dryrun2.triage@642dc76") || !strings.Contains(w, "claims.allowedPackages") {
			t.Errorf("the warning does not name both packages and the way out: %q", w)
		}
	}
	if !strings.Contains(FormatInstall(second), "warning: ") {
		t.Errorf("the install report does not print the warning:\n%s", FormatInstall(second))
	}

	_, err := c.Say(ctx, SayRequest{Subject: "urn:example:x", Template: "triage-rule", Fields: map[string]string{"note": "x"}})
	if collisionCode(err) != "template.collision" || !strings.Contains(err.Error(), "dryrun1.triage@rul2") || !strings.Contains(err.Error(), "dryrun2.triage@642dc76") {
		t.Fatalf("say with the colliding name: want template.collision naming both, got %v", err)
	}

	cfg, err := config.Load(ctx, ".")
	noErr(t, err)
	_, err = runQuery(ctx, cfg, "open")
	if collisionCode(err) != "query.collision" || !strings.Contains(err.Error(), "dryrun1.triage@rul2") || !strings.Contains(err.Error(), "dryrun2.triage@642dc76") {
		t.Fatalf("a named query two packages bring: want query.collision naming both, got %v", err)
	}
	_, err = c.Ask(ctx, AskRequest{Query: "sparql", Name: "open"})
	if collisionCode(err) != "query.collision" {
		t.Fatalf("ask sparql --name: want query.collision, got %v", err)
	}

	// A name nobody brings is still unknown, and removing one package from the configuration makes the
	// other's names work again.
	_, err = c.Say(ctx, SayRequest{Subject: "urn:example:x", Template: "nobody-brings-this", Fields: map[string]string{"note": "x"}})
	if collisionCode(err) == "template.collision" {
		t.Errorf("an unknown name is not a collision: %v", err)
	}
	cfg2 := cfg.Raw.Claims.AllowedPackages
	if len(cfg2) != 2 {
		t.Fatalf("allowedPackages: %v", cfg2)
	}
	raw = cfg.Raw
	raw.Claims.AllowedPackages = cfg2[:1]
	r.WriteConfig(t, raw)
	if _, err := c.Say(ctx, SayRequest{Subject: "urn:example:x", Template: "triage-rule", Fields: map[string]string{"note": "x"}}); err != nil {
		t.Errorf("with one package removed, its template works: %v", err)
	}
	cfg, err = config.Load(ctx, ".")
	noErr(t, err)
	if _, err := runQuery(ctx, cfg, "open"); collisionCode(err) == "query.collision" || collisionCode(err) == "query.unknown" {
		t.Errorf("with one package removed, its query is known: %v", err)
	}
}
