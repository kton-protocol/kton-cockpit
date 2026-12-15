package cockpit

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit/source"
	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
	"github.com/kton-protocol/kton-cockpit/internal/binaries"
	"github.com/kton-protocol/kton-cockpit/internal/config"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// labelledSubject is what the claims of these tests are about: ask about takes a hash.
var labelledSubject = "sha256:" + strings.Repeat("ab", 32)

// labelSay says working-on about labelledSubject, as as, into scope (none: the default).
func labelSay(t *testing.T, step, as, scope string) *SayResult {
	t.Helper()
	out, err := New(Start{}).Say(context.Background(), SayRequest{Subject: labelledSubject, Template: "working-on", As: as,
		Scope: scope, Fields: map[string]string{"step": step}})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// askAboutX asks about labelledSubject through the Go API.
func askAboutX(t *testing.T) *AskResult {
	t.Helper()
	out, err := New(Start{}).Ask(context.Background(), AskRequest{Query: "about", Ref: labelledSubject})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// A claim the branch rule put into branch/main carries its scope's label beside its id, in the Go answer,
// on the MCP wire, and for ask scope's claims; ScopeLabel answers the same by id (SPEC §9.6).
func TestScopeLabel_AClaimInItsBranchScopeIsLabelled(t *testing.T) {
	r := branchScopeRepo(t, true)
	said := labelSay(t, "a", "", "")
	id := branchScopeBy(t, r, "branch/main", r.Key(testrepo.SessionID+"-claims"))
	out := askAboutX(t)
	if len(out.Claims) != 1 || out.Claims[0].ID != said.ClaimID || out.Claims[0].Scope != id || out.Claims[0].ScopeLabel != "branch/main" {
		t.Fatalf("want the claim in scope %s labelled branch/main, got %+v", id, out.Claims)
	}

	cs := newTestServerAndClient(t)
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{
		Name: "cockpit_ask", Arguments: map[string]any{"query": "about", "ref": labelledSubject},
	})
	if err != nil || res.IsError {
		t.Fatalf("cockpit_ask: %v %+v", err, res)
	}
	b, _ := json.Marshal(res.StructuredContent)
	var wire struct {
		Claims []struct {
			Scope      string `json:"scope"`
			ScopeLabel string `json:"scopeLabel"`
		} `json:"claims"`
	}
	if json.Unmarshal(b, &wire) != nil || len(wire.Claims) != 1 || wire.Claims[0].Scope != id || wire.Claims[0].ScopeLabel != "branch/main" {
		t.Errorf("MCP: want scopeLabel branch/main beside scope %s, got %s", id, b)
	}

	sc, err := New(Start{}).Ask(context.Background(), AskRequest{Query: "scope", Ref: id})
	if err != nil {
		t.Fatal(err)
	}
	if len(sc.Claims) != 1 || sc.Claims[0].ScopeLabel != "branch/main" {
		t.Errorf("ask scope: want its claim labelled branch/main, got %+v", sc.Claims)
	}

	if label, err := New(Start{}).ScopeLabel(context.Background(), id); err != nil || label != "branch/main" {
		t.Errorf("ScopeLabel(%s): want branch/main, got %q %v", id, label, err)
	}
	if label, err := New(Start{}).ScopeLabel(context.Background(), "sha256:"+strings.Repeat("0", 64)); err != nil || label != "" {
		t.Errorf("ScopeLabel of a scope no source holds: want \"\" and no error, got %q %v", label, err)
	}
}

// Two keys on one branch each have their own branch/main (ADR-031 item 2): their claims carry two scope ids
// and one label, so a reader groups them by the label. The keyring key says first; the other order joins the
// checkout key's scope (SPEC §8.5).
func TestScopeLabel_TwoKeysBranchScopesShareTheLabel(t *testing.T) {
	ring := t.TempDir()
	pub := keyringKey(t, ring, "user-b")
	r := branchScopeRepo(t, true, func(raw *config.Raw) { raw.Trust.Tiers = append(raw.Trust.Tiers, "peers") })
	r.Write(t, ".kton/keys/peers/user-b-claims.pub", pub+"\n")
	r.SetKeyring(t, ring)
	labelSay(t, "b", "user-b", "")
	labelSay(t, "a", "", "")
	idA := branchScopeBy(t, r, "branch/main", r.Key(testrepo.SessionID+"-claims"))
	idB := branchScopeBy(t, r, "branch/main", filepath.Join(ring, "user-b-claims.key"))
	out := askAboutX(t)
	scopes := map[string]string{}
	for _, c := range out.Claims {
		scopes[c.Scope] = c.ScopeLabel
	}
	if len(out.Claims) != 2 || idA == idB || scopes[idA] != "branch/main" || scopes[idB] != "branch/main" {
		t.Errorf("want two scopes %s and %s, both labelled branch/main, got %+v", idA, idB, out.Claims)
	}
}

// A claim that names no scope has no label, and its JSON no scopeLabel.
func TestScopeLabel_AnUnscopedClaimHasNone(t *testing.T) {
	branchScopeRepo(t, false)
	labelSay(t, "a", "", "")
	out := askAboutX(t)
	if len(out.Claims) != 1 || out.Claims[0].Scope != "" || out.Claims[0].ScopeLabel != "" {
		t.Fatalf("want one unscoped claim without a label, got %+v", out.Claims)
	}
	b, _ := json.Marshal(out)
	if strings.Contains(string(b), "scopeLabel") {
		t.Errorf("an unscoped claim's JSON names no scopeLabel: %s", b)
	}
}

// A seed no tier holds labels nothing: what an unverified seed says does not reach the answer (SPEC §9.6),
// though the claim chained into it is trusted and answered.
func TestScopeLabel_AnUntrustedSeedLabelsNothing(t *testing.T) {
	ring := t.TempDir()
	keyringKey(t, ring, "stranger")
	r := testrepo.New(t)
	id, err := binaries.New(r.Config(t)).SeedScope(context.Background(), "shared", filepath.Join(ring, "stranger-claims.key"), "")
	if err != nil {
		t.Fatal(err)
	}
	raw := testrepo.DefaultConfig()
	raw.Claims.Scopes = map[string]string{"shared": id}
	r.WriteConfig(t, raw)
	r.Use(t)
	labelSay(t, "a", "", "shared")
	out := askAboutX(t)
	if len(out.Claims) != 1 || out.Claims[0].Scope != id || out.Claims[0].ScopeLabel != "" {
		t.Errorf("want the claim in %s without a label (its seed is no tier's), got %+v", id, out.Claims)
	}
	if label, err := New(Start{}).ScopeLabel(context.Background(), id); err != nil || label != "" {
		t.Errorf("ScopeLabel of an untrusted seed: want \"\", got %q %v", label, err)
	}
}

// seedCounter counts the seeds a labelling reads.
type seedCounter struct {
	binaries.Reader
	seeds int
}

func (s *seedCounter) Seed(ctx context.Context, id string) (*binaries.ScopeSeed, error) {
	s.seeds++
	return s.Reader.Seed(ctx, id)
}

// An answer reads each scope's seed once, however many of its claims it labels, and none for an unscoped claim.
func TestScopeLabel_EachSeedIsReadOncePerAnswer(t *testing.T) {
	r := branchScopeRepo(t, true)
	for _, step := range []string{"a", "b", "c"} {
		labelSay(t, step, "", "")
	}
	cfg := r.Config(t)
	claims := askAboutX(t).Claims
	for i := range claims {
		claims[i].ScopeLabel = ""
	}
	claims = append(claims, binaries.ClaimAxis{ID: "an unscoped claim"})
	rd := &seedCounter{Reader: binaries.OpenReader(cfg)}
	if err := labelScopes(context.Background(), cfg, rd, claims); err != nil {
		t.Fatal(err)
	}
	if len(claims) != 4 || rd.seeds != 1 || claims[2].ScopeLabel != "branch/main" || claims[3].ScopeLabel != "" {
		t.Errorf("want three claims labelled from one seed read and the unscoped one read for nothing, got %d read(s): %+v", rd.seeds, claims)
	}
}

// A claim a federation source holds, in a scope seeded there, is labelled from that seed, verified against
// this repository's tiers.
func TestScopeLabel_ASourcesScopeIsLabelled(t *testing.T) {
	theirs := testrepo.New(t)
	study := theirs.SeedScope(t, "study-x")
	raw := testrepo.DefaultConfig()
	raw.Claims.Scopes = map[string]string{"study-x": study}
	theirs.WriteConfig(t, raw)
	theirs.Use(t)
	labelSay(t, "a", "", "study-x")

	ours := testrepo.New(t)
	raw = testrepo.DefaultConfig()
	var spec source.Spec
	b, _ := json.Marshal(map[string]string{"name": "theirs", "kind": "dir", "path": theirs.Root})
	if err := json.Unmarshal(b, &spec); err != nil {
		t.Fatal(err)
	}
	raw.Federation.Sources = []source.Spec{spec}
	pub, err := os.ReadFile(filepath.Join(theirs.Root, ".kton", "keys", "self", testrepo.SessionID+"-claims.pub"))
	if err != nil {
		t.Fatal(err)
	}
	ours.Write(t, ".kton/keys/peer/theirs-claims.pub", string(pub))
	raw.Trust.Tiers = append(raw.Trust.Tiers, "peer")
	ours.WriteConfig(t, raw)
	ours.Use(t)

	out := askAboutX(t)
	if len(out.Claims) != 1 || out.Claims[0].Scope != study || out.Claims[0].ScopeLabel != "study-x" {
		t.Errorf("want the source's claim in %s labelled study-x, got %+v", study, out.Claims)
	}
}
