package cli

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
)

func mcpToolNames(t *testing.T, o mcpOptions) []string {
	t.Helper()
	cs := connect(t, o)
	var names []string
	for tool, err := range cs.Tools(context.Background(), nil) {
		if err != nil {
			t.Fatal(err)
		}
		names = append(names, tool.Name)
	}
	return names
}

// The identity verb is one implementation on every transport (SPEC §12.8, SPEC §6): `cockpit identity
// --json`, serve's identity and the MCP tool cockpit_identity answer alike; off, the command line and
// serve refuse verb.disabled and MCP does not offer the tool; an identity a fact fails exits 3 with the
// answer; an empty as over serve and MCP is the connection's identity.
func TestIdentity_TheCommandLineServeAndMCPAnswerAlike(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	ring := t.TempDir()
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	os.WriteFile(filepath.Join(ring, "lane-a-claims.key"), []byte(hex.EncodeToString(priv.Seed())+"\n"), 0o600)
	os.WriteFile(filepath.Join(ring, "lane-a-claims.pub"), []byte(hex.EncodeToString(pub)+"\n"), 0o644)
	r.Write(t, ".kton/keys/lanes/lane-a-claims.pub", hex.EncodeToString(pub)+"\n")
	r.SetKeyring(t, ring)
	raw := testrepo.DefaultConfig()
	raw.Trust.Tiers = append(raw.Trust.Tiers, "lanes")
	r.WriteConfig(t, raw)

	// Off.
	stdout, _, code := r.CockpitSplit(t, "identity", "--json")
	if code != 2 || !strings.Contains(stdout, `"verb.disabled"`) {
		t.Errorf("off: want exit 2 verb.disabled, got %d %s", code, stdout)
	}
	if names := mcpToolNames(t, mcpOptions{}); slices.Contains(names, "cockpit_identity") {
		t.Errorf("off: MCP offers cockpit_identity: %v", names)
	}
	c := startServeBinary(t, r)
	c.ok("initialize", map[string]any{"root": r.Root})
	if rep := c.call("identity", nil); rep.refusalCode() != "verb.disabled" {
		t.Errorf("off: serve identity: %+v", rep)
	}

	// On.
	raw.Verbs.Identity = true
	r.WriteConfig(t, raw)
	stdout, stderr, code := r.CockpitSplit(t, "identity", "--json")
	var res cockpit.IdentityResult
	if err := json.Unmarshal([]byte(stdout), &res); err != nil || code != 0 || !res.Verified || res.Name != testrepo.SessionID || res.Tier != "self" {
		t.Fatalf("on: exit %d %v %s %s", code, err, stdout, stderr)
	}
	sameJSON(t, "identity", c.ok("identity", nil), []byte(stdout))
	stdoutAs, _, _ := r.CockpitSplit(t, "identity", "--as", "lane-a", "--json")
	sameJSON(t, "identity as lane-a", c.ok("identity", map[string]any{"as": "lane-a"}), []byte(stdoutAs))

	cs := connect(t, mcpOptions{})
	got, why := callTool(t, cs, "cockpit_identity", map[string]any{})
	if why != "" || got["verified"] != true || got["name"] != testrepo.SessionID {
		t.Errorf("MCP cockpit_identity: %v %s", got, why)
	}
	got, why = callTool(t, connect(t, mcpOptions{as: "lane-a"}), "cockpit_identity", map[string]any{})
	if why != "" || got["name"] != "lane-a" || got["own"] != false {
		t.Errorf("MCP --as lane-a, no as given: %v %s", got, why)
	}
	cAs := startServeBinary(t, r)
	cAs.ok("initialize", map[string]any{"root": r.Root, "as": "lane-a"})
	sameJSON(t, "identity over a connection as lane-a", cAs.ok("identity", nil), []byte(stdoutAs))

	// lane-a has no fotons key: the answer is given, not verified, and the command line exits 3.
	out, code := r.Cockpit(t, "identity", "--as", "lane-a")
	if code != 3 || !strings.Contains(out, "NOT verified") || !strings.Contains(out, "! key:") || !strings.Contains(out, "! one-tier:") {
		t.Errorf("--as lane-a without a fotons key: want exit 3 naming the failed facts, got %d\n%s", code, out)
	}
	out, code = r.Cockpit(t, "identity")
	if code != 0 || !strings.Contains(out, "verified, tier self") || !strings.Contains(out, "claims key") || !strings.Contains(out, "fotons key") {
		t.Errorf("text: %d\n%s", code, out)
	}
	if out, code := r.Cockpit(t, "identity", "--as"); code == 0 || !strings.Contains(out, "--as needs") {
		t.Errorf("--as without a name: %d %s", code, out)
	}
}
