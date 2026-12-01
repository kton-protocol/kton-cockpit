package testrepo

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/internal/config"
)

// ClosableScopes sets this repository up for closing scopes (ADR-023): a parent scope "commons" and a
// scope "dryrun" under it, both configured, and this repository's own claim key moved out of the "self"
// tier into a "close" tier, so what it signs is trusted and may close a scope. It returns the two seeds.
// Everything else (more keys, a lead, federation sources) a test adds on top.
func (r *Repo) ClosableScopes(t *testing.T) (parent, child string) {
	t.Helper()
	parent = r.SeedScope(t, "commons")
	child = r.SeedScopeUnder(t, "dryrun", parent)
	from := filepath.Join(r.Root, config.Dir, "keys", "self", SessionID+"-claims.pub")
	to := filepath.Join(r.Root, config.Dir, "keys", config.CloseTier, SessionID+"-claims.pub")
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(from, to); err != nil {
		t.Fatal(err)
	}
	raw := DefaultConfig()
	raw.Claims.Scopes = map[string]string{"commons": parent, "dryrun": child}
	raw.Trust.Tiers = []string{"self", config.CloseTier}
	r.WriteConfig(t, raw)
	r.Use(t)
	return parent, child
}

// NewKey makes another signing key outside the repository (nekton keygen) and returns the path of its
// private half; its public half sits beside it, as .pub.
func (r *Repo) NewKey(t *testing.T, name string) string {
	t.Helper()
	runNekton(t, r, "keygen", filepath.Join(r.Keys, name))
	return filepath.Join(r.Keys, name+".key")
}

// TrustKey puts the public half of a key made by NewKey into tier's folder.
func (r *Repo) TrustKey(t *testing.T, tier, name string) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(r.Keys, name+".pub"))
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(r.Root, config.Dir, "keys", tier)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name+".pub"), b, 0o644); err != nil {
		t.Fatal(err)
	}
}

// ScopeClose runs the operator's `cockpit scope close` and returns the close claim's id.
func (r *Repo) ScopeClose(t *testing.T, name string) string {
	t.Helper()
	return r.scopeEvent(t, "close", name)
}

// ScopeReopen runs `cockpit scope reopen` and returns the reopen claim's id.
func (r *Repo) ScopeReopen(t *testing.T, name string) string {
	t.Helper()
	return r.scopeEvent(t, "reopen", name)
}

func (r *Repo) scopeEvent(t *testing.T, verb, name string) string {
	t.Helper()
	out := runCockpit(t, r, "scope", verb, name)
	for _, line := range strings.Split(out, "\n") {
		if i := strings.Index(line, "as sha256:"); i >= 0 {
			return strings.TrimSpace(line[i+len("as "):])
		}
	}
	t.Fatalf("`cockpit scope %s %s` reported no claim id:\n%s", verb, name, out)
	return ""
}
