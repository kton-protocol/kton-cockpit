package cli

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gitmick/ktonpkg/scope"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
	"github.com/kton-protocol/kton-cockpit/cockpit/workflowmod"
	"github.com/kton-protocol/kton-cockpit/internal/binaries"
	"github.com/kton-protocol/kton-cockpit/internal/config"
)

// ruleOnRepo is a repository with claims.defaultScope "branch" (ADR-031), used by the cockpit.
func ruleOnRepo(t *testing.T) *testrepo.Repo {
	t.Helper()
	r := testrepo.New(t)
	raw := testrepo.DefaultConfig()
	raw.Claims.DefaultScope = config.DefaultScopeBranch
	r.WriteConfig(t, raw)
	r.Use(t)
	return r
}

// mainScopeOf is the scope branch/main the checkout's key seeded in r, "" when none.
func mainScopeOf(t *testing.T, r *testrepo.Repo) string {
	t.Helper()
	id, err := binaries.New(r.Config(t)).OwnScope(context.Background(), "branch/main", r.Key(testrepo.SessionID+"-claims"))
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// The command line says on stderr, once, that a claim opened its branch's scope, in ui-design's words; the
// next claim says nothing of it. A batch says it once (ADR-031 item 3).
func TestShellSay_TheFirstClaimOnABranchSaysItsScopeStartedOnce(t *testing.T) {
	r := ruleOnRepo(t)
	const line = "claims on branch main go to its own scope (started now)"
	subj := "sha256:" + strings.Repeat("e", 64)
	stdout, stderr, code := r.CockpitSplit(t, "say", "working-on", subj, "step=a", "--json")
	var one struct {
		Chain struct {
			Scope  string `json:"scope"`
			Branch string `json:"branch"`
			Seeded bool   `json:"seeded"`
		} `json:"chain"`
	}
	if code != 0 || json.Unmarshal([]byte(stdout), &one) != nil || !one.Chain.Seeded || one.Chain.Branch != "main" || one.Chain.Scope != mainScopeOf(t, r) {
		t.Fatalf("the first say: want chain.seeded in branch main (exit %d): %s\n%s", code, stdout, stderr)
	}
	if strings.Count(stderr, line) != 1 {
		t.Errorf("want the line once on stderr: %q", stderr)
	}
	stdout, stderr, code = r.CockpitSplit(t, "say", "working-on", subj, "step=b", "--json")
	if code != 0 || strings.Contains(stderr, "(started now)") || strings.Contains(stdout, `"seeded"`) {
		t.Errorf("the second say: want nothing said of a start (exit %d): %s\n%s", code, stdout, stderr)
	}

	// A batch on a new branch: two claims, one line.
	gitAt(t, r.Root, "checkout", "--quiet", "-b", "feature/x")
	file := filepath.Join(t.TempDir(), "claims.jsonl")
	l := func(step string) string {
		return `{"template": "working-on", "subject": "` + subj + `", "fields": {"step": "` + step + `"}}`
	}
	os.WriteFile(file, []byte(l("c")+"\n"+l("d")+"\n"), 0o644)
	stdout, stderr, code = r.CockpitSplit(t, "say", "--batch", file)
	if code != 0 || strings.Count(stderr, "claims on branch feature/x go to its own scope (started now)") != 1 {
		t.Errorf("a batch on feature/x: want the line once (exit %d): %s\n%s", code, stdout, stderr)
	}
	// Detached: refused, with the answer's words, exit 2.
	gitAt(t, r.Root, "checkout", "--quiet", "--detach")
	stdout, _, code = r.CockpitSplit(t, "say", "working-on", subj, "step=e", "--json")
	var ref struct{ Code, Reason string }
	if code != 2 || json.Unmarshal([]byte(stdout), &ref) != nil || ref.Code != "scope.nobranch" ||
		ref.Reason != "Not on a branch (detached HEAD): name a scope with --scope <name>, or check out a branch." {
		t.Errorf("a detached say: want exit 2 and scope.nobranch, got %d: %s", code, stdout)
	}
}

// serve's say and say/batch and MCP's cockpit_say are the same Go calls, so they take the default too.
func TestServeAndMCP_TakeTheBranchScope(t *testing.T) {
	r := ruleOnRepo(t)
	c := startServe(t)
	c.ok("initialize", map[string]any{"root": r.Root})
	claim := func(step string) map[string]any {
		return map[string]any{"template": "working-on", "subject": "urn:example:x", "fields": map[string]string{"step": step}}
	}
	var one cockpit.SayResult
	if err := json.Unmarshal(c.ok("say", claim("a")), &one); err != nil || one.Chain == nil || !one.Chain.Seeded || one.Chain.Branch != "main" {
		t.Fatalf("serve say: want the claim in branch main's new scope: %+v %v", one.Chain, err)
	}
	id := mainScopeOf(t, r)
	if one.Chain.Scope != id {
		t.Fatalf("serve say: the claim is in %s, not branch/main %s", one.Chain.Scope, id)
	}
	var batch cockpit.SayBatchResult
	if err := json.Unmarshal(c.ok("say/batch", map[string]any{"claims": []any{claim("b")}}), &batch); err != nil ||
		batch.Claims[0].Chain == nil || batch.Claims[0].Chain.Scope != id || batch.Claims[0].Chain.Prev != one.ClaimID || batch.Claims[0].Chain.Seeded {
		t.Fatalf("serve say/batch: want the claim chained onto the last in branch/main: %+v %v", batch, err)
	}

	cs := connect(t, mcpOptions{})
	out, why := callTool(t, cs, "cockpit_say", claim("c"))
	if why != "" {
		t.Fatalf("cockpit_say: %s", why)
	}
	ch, _ := out["chain"].(map[string]any)
	if ch == nil || ch["scope"] != id || ch["prev"] != batch.Claims[0].ClaimID || ch["branch"] != "main" || ch["seeded"] != nil {
		t.Errorf("cockpit_say: want the claim chained in branch/main: %v", out)
	}
}

// cockpit init writes the rule for a repository with branches (git), not for a local one (ui-design Q1).
func TestInit_WritesTheBranchRuleForAGitRepository(t *testing.T) {
	read := func(dir string) string {
		t.Helper()
		b, err := os.ReadFile(config.ConfigPath(dir))
		if err != nil {
			t.Fatal(err)
		}
		var c struct {
			Claims struct {
				DefaultScope string `json:"defaultScope"`
			} `json:"claims"`
		}
		if err := json.Unmarshal(b, &c); err != nil {
			t.Fatal(err)
		}
		return c.Claims.DefaultScope
	}
	gitDir := t.TempDir()
	gitAt(t, gitDir, "init", "--quiet")
	gitAt(t, gitDir, "remote", "add", "origin", "git@github.com:someone/somewhere.git")
	t.Chdir(gitDir)
	must(t, runInit(context.Background()))
	if got := read(gitDir); got != "branch" {
		t.Errorf("init in a git repository: want claims.defaultScope branch, got %q", got)
	}
	plain := t.TempDir()
	t.Chdir(plain)
	must(t, runInit(context.Background()))
	if got := read(plain); got != "" {
		t.Errorf("init in a plain folder (local): want no claims.defaultScope, got %q", got)
	}
}

// install opens its installation's own scope and writes its claim there: it takes no default, and opens no
// branch scope (ADR-031 item 6).
func TestInstall_TakesNoBranchScope(t *testing.T) {
	r := ruleOnRepo(t)
	ctx := context.Background()
	c := cockpit.New(cockpit.Start{})
	pkg := func(name string, templates map[string]string) string {
		src := t.TempDir()
		os.MkdirAll(filepath.Join(src, "templates"), 0o755)
		for f, body := range templates {
			os.WriteFile(filepath.Join(src, "templates", f+".json"), []byte(body), 0o644)
		}
		_, key, _ := ed25519.GenerateKey(rand.Reader)
		dir := filepath.Join(t.TempDir(), name)
		if _, _, err := scope.BuildTemplates(dir, name, "v1", filepath.Join(src, "templates"), "", key, scope.Options{}); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	str := `{"type": "string"}`
	words := pkg("words", map[string]string{"installed": `{"name": "installed", "target": "either",
  "predicate": "https://example.org/words/installed", "fields": {"package": ` + str + `, "seal": ` + str +
		`, "head": ` + str + `, "ray": ` + str + `, "name": ` + str + `, "label": ` + str + `}}`})
	if _, err := workflowmod.Install(ctx, c, workflowmod.InstallRequest{Path: words, Allow: true}); err != nil {
		t.Fatalf("install words: %v", err)
	}
	out, err := workflowmod.Install(ctx, c, workflowmod.InstallRequest{Path: pkg("other", map[string]string{"note": tmpl("note", "https://example.org/other/note")})})
	if err != nil || out.ClaimID == "" {
		t.Fatalf("install other: want an installed claim: %+v %v", out, err)
	}
	if tip, _, _ := r.ScopeHead(t, out.Scope); tip != out.ClaimID {
		t.Errorf("the installed claim is not the head of the installation's scope %s: %s", out.Scope, tip)
	}
	if id := mainScopeOf(t, r); id != "" {
		t.Errorf("install opened branch/main %s", id)
	}
}

// A batch whose claims two keys sign, the keyring key first, opens two scopes of the branch, and the line is said once all the same.
func TestShellSay_ABatchOfTwoKeysSaysTheStartOnce(t *testing.T) {
	ring := t.TempDir()
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	os.WriteFile(filepath.Join(ring, "user-b-claims.key"), []byte(hex.EncodeToString(priv.Seed())+"\n"), 0o600)
	os.WriteFile(filepath.Join(ring, "user-b-claims.pub"), []byte(hex.EncodeToString(pub)+"\n"), 0o644)
	r := testrepo.New(t)
	r.Write(t, ".kton/keys/peers/user-b-claims.pub", hex.EncodeToString(pub)+"\n")
	r.SetKeyring(t, ring)
	raw := testrepo.DefaultConfig()
	raw.Claims.DefaultScope = config.DefaultScopeBranch
	raw.Trust.Tiers = append(raw.Trust.Tiers, "peers")
	r.WriteConfig(t, raw)
	r.Use(t)
	subj := "sha256:" + strings.Repeat("d", 64)
	file := filepath.Join(t.TempDir(), "claims.jsonl")
	// user-b first: the checkout's key then finds no seed of its own and opens one (the other order joins the
	// checkout's, SPEC §8.7).
	os.WriteFile(file, []byte(`{"template": "working-on", "subject": "`+subj+`", "as": "user-b", "fields": {"step": "b"}}`+"\n"+
		`{"template": "working-on", "subject": "`+subj+`", "fields": {"step": "a"}}`+"\n"), 0o644)
	stdout, stderr, code := r.CockpitSplit(t, "say", "--batch", file)
	var out cockpit.SayBatchResult
	if code != 0 || json.Unmarshal([]byte(stdout), &out) != nil || len(out.Claims) != 2 {
		t.Fatalf("say --batch (exit %d): %s\n%s", code, stdout, stderr)
	}
	a, b := out.Claims[0].Chain, out.Claims[1].Chain
	if a == nil || b == nil || !a.Seeded || !b.Seeded || a.Scope == b.Scope {
		t.Errorf("want two scopes of branch main, each seeded: %+v %+v", a, b)
	}
	if n := strings.Count(stderr, "claims on branch main go to its own scope (started now)"); n != 1 {
		t.Errorf("want the line once, got %d: %s", n, stderr)
	}
}
