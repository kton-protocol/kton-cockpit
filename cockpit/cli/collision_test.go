package cli

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/internal/testrepo"
)

// Two allowed packages bringing one template name: doctor, say's overview and ui list name the
// collision, say refuses the plain name as template.collision, and removing one package from
// claims.allowedPackages gives the other its name back.
func TestCollision_IsNamedWhereAPersonLooks(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	_, key, _ := ed25519.GenerateKey(rand.Reader)
	buildPkg(t, filepath.Join(t.TempDir(), "dryrun1.triage"), "dryrun1.triage", "rul2", key, map[string]string{"triage-rule": tmpl("triage-rule", "https://example.org/one/triage-rule")})
	buildPkg(t, filepath.Join(t.TempDir(), "dryrun2.triage"), "dryrun2.triage", "642dc76", key, map[string]string{"triage-rule": tmpl("triage-rule", "https://example.org/two/triage-rule")})
	both := "dryrun1.triage@rul2 and dryrun2.triage@642dc76"

	if out, _ := r.Cockpit(t, "doctor"); !strings.Contains(out, `the template "triage-rule" is brought by `+both) {
		t.Errorf("doctor does not list the collision:\n%s", out)
	}
	if out, _ := r.Cockpit(t, "say"); !strings.Contains(out, "not offered: template triage-rule is brought by "+both) {
		t.Errorf("say's overview does not list the collision:\n%s", out)
	}
	out, code := r.Cockpit(t, "say", "triage-rule", "urn:example:x", "note=x")
	if code == 0 || !strings.Contains(out, "template triage-rule is brought by "+both) || strings.Contains(out, "no template") {
		t.Errorf("say triage-rule (exit %d): want the collision named, both packages:\n%s", code, out)
	}

	stdout, stderr, code := r.CockpitSplit(t, "ui", "list", "--json")
	var l UIListing
	if code != 0 || json.Unmarshal([]byte(stdout), &l) != nil {
		t.Fatalf("ui list --json (exit %d):\n%s\n%s", code, stdout, stderr)
	}
	with := map[string]string{}
	for _, p := range l.Packages {
		for _, c := range p.Collisions {
			if c.Kind != "template" || c.Name != "triage-rule" {
				t.Errorf("collision of %s: %+v", p.Name, c)
			}
			with[p.Name] = c.With
		}
	}
	if with["dryrun1.triage"] != "dryrun2.triage@642dc76" || with["dryrun2.triage"] != "dryrun1.triage@rul2" {
		t.Errorf("ui list --json collisions: %v\n%s", with, stdout)
	}
	if out, _ := r.Cockpit(t, "ui", "list"); !strings.Contains(out, "collides with dryrun2.triage@642dc76 on the template triage-rule") {
		t.Errorf("ui list text does not say so:\n%s", out)
	}

	// Without a collision the field is absent.
	cfg := r.Config(t)
	raw := cfg.Raw
	raw.Claims.AllowedPackages = raw.Claims.AllowedPackages[:1]
	r.WriteConfig(t, raw)
	stdout, _, _ = r.CockpitSplit(t, "ui", "list", "--json")
	if strings.Contains(stdout, `"collisions"`) {
		t.Errorf("no collision, yet ui list --json carries one:\n%s", stdout)
	}
	if out, code := r.Cockpit(t, "say", "triage-rule", "urn:example:x", "note=x"); code != 0 {
		t.Errorf("with one package removed its template works (exit %d):\n%s", code, out)
	}
}
