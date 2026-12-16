//go:build docker

package sessionmod

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kton.dev/plankton/core"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	_ "github.com/kton-protocol/kton-cockpit/cockpit/indexmod" // ask sparql
	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
	"github.com/kton-protocol/kton-cockpit/cockpit/workflowmod"
)

const oxigraphImage = "oci://ghcr.io/oxigraph/oxigraph@sha256:7532c1f9aa5f28c0dc6a4243198f7f6144017fab7429bf6c164a89fec9411767"

// The session module reads real lane@1 claims through the cockpit's ask: a repository with the shipped, sealed
// lane@1 installed and allowed, a lead key in tier leads, and a peer key whose public half is then taken out of
// the trust tiers. Session a's lane is signed by the lead; session b's only by the peer, which no trusted key
// verifies any more: b is ignored, reported, and runs from config.json as before.
func TestLane_SignedClaimsInARepository(t *testing.T) {
	t.Setenv("COCKPIT_INDEX_DIR", t.TempDir())
	ctx := context.Background()
	r := testrepo.New(t)
	ring := t.TempDir()
	keys := map[string]string{}
	for name, tier := range map[string]string{"lead": "leads", "peer": "peers"} {
		pub, priv, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		for file, v := range map[string]string{name + "-claims.key": hex.EncodeToString(priv.Seed()), name + "-claims.pub": hex.EncodeToString(pub)} {
			if err := os.WriteFile(filepath.Join(ring, file), []byte(v+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		r.Write(t, filepath.Join(".kton", "keys", tier, name+"-claims.pub"), hex.EncodeToString(pub)+"\n")
		keys[name] = core.KeyIDHex(pub)
	}
	raw := testrepo.DefaultConfig()
	raw.Trust.Tiers = append(raw.Trust.Tiers, "leads", "peers")
	raw.Query.Image = oxigraphImage
	r.SetKeyring(t, ring)
	r.WriteConfig(t, raw)
	r.Use(t)
	c := cockpit.New(cockpit.Start{})
	lane, err := filepath.Abs(filepath.Join("..", "..", "packages", "lane@1"))
	if err != nil {
		t.Fatal(err)
	}
	if inst, err := workflowmod.Install(ctx, c, workflowmod.InstallRequest{Path: lane, Allow: true}); err != nil || !inst.Allowed {
		t.Fatalf("install lane@1 --allow: %+v %v", inst, err)
	}
	say := func(as, subject string, f map[string]string) string {
		t.Helper()
		res, err := c.Say(ctx, cockpit.SayRequest{Subject: subject, Template: "lane", As: as, Fields: f})
		if err != nil {
			t.Fatalf("say lane %s as %s: %v", subject, as, err)
		}
		return res.ClaimID
	}
	ca := say("lead", "urn:kton:lane:a", map[string]string{"session": "a", "key": keys["peer"], "branch": "lane/a", "areas": "review, docs"})
	say("peer", "urn:kton:lane:b", map[string]string{"session": "b", "key": keys["peer"], "branch": "lane/b", "areas": "ops"})
	// the peer's key leaves the trust tiers: its claim stays in the registry, but no trusted key verifies it
	if err := os.Remove(filepath.Join(r.Root, ".kton", "keys", "peers", "peer-claims.pub")); err != nil {
		t.Fatal(err)
	}

	h := host(t, fake{})
	if err := h.Adopt("a", gitDir(t, "lane/a"), ""); err != nil {
		t.Fatal(err)
	}
	if err := h.Adopt("b", gitDir(t, "main"), ""); err != nil {
		t.Fatal(err)
	}
	h.Config.Lanes = r.Root
	rep, err := h.Lanes()
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Sessions) != 2 {
		t.Fatalf("sessions %+v", rep.Sessions)
	}
	a, b := rep.Sessions[0], rep.Sessions[1]
	if a.From != "claim" || a.Lane == nil || a.Lane.Key != keys["peer"] || a.Lane.Branch != "lane/a" || strings.Join(a.Lane.Areas, ",") != "review,docs" ||
		a.Lane.Tier != "leads" || a.Lane.State != "open" || !strings.HasSuffix(a.Lane.Claim, strings.TrimPrefix(ca, "sha256:")) {
		t.Fatalf("a: %+v %+v", a, a.Lane)
	}
	if b.From != "config.json" || b.Lane != nil {
		t.Fatalf("b, signed by a key no tier trusts: %+v", b)
	}
	if len(rep.Problems) != 1 || rep.Problems[0].Node != "b" || !strings.Contains(rep.Problems[0].Reason, "no current lane claim a trusted key signed") {
		t.Fatalf("problems %+v", rep.Problems)
	}
	// start asks lane by session: a starts on its lane's branch, b from config.json
	for _, n := range []string{"a", "b"} {
		if err := h.Start(n, false); err != nil {
			t.Fatalf("start %s: %v", n, err)
		}
	}
	// the lead closes a's lane: a changed lane replaces the previous claim, and wake refuses now
	say("lead", "urn:kton:lane:a", map[string]string{"session": "a", "key": keys["peer"], "branch": "lane/a", "areas": "review, docs", "state": "closed"})
	if _, err := h.Wake("a", "look"); err == nil || !strings.HasPrefix(err.Error(), "session.closed:") {
		t.Fatalf("wake of a closed lane: %v", err)
	}
}
