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

	"github.com/gitmick/ktonpkg/scope"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	_ "github.com/kton-protocol/kton-cockpit/cockpit/indexmod" // ask sparql
	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
	"github.com/kton-protocol/kton-cockpit/cockpit/workflowmod"
)

const oxigraphImage = "oci://ghcr.io/oxigraph/oxigraph@sha256:7532c1f9aa5f28c0dc6a4243198f7f6144017fab7429bf6c164a89fec9411767"

// The session module reads real lane@1 claims through the cockpit's ask: a repository with the shipped, sealed
// lane@1 installed and allowed, a lead key in tier leads, and a peer key whose public half is then taken out of
// the trust tiers. Session a's lane is signed by the lead; session b's only by the peer, which no trusted key
// verifies any more: b is ignored, reported, and runs from config.json as before. A member key in tier members
// stays trusted, but only the lead tier counts (config.json's lanesTier, MH 16.12.): its claim for a is no second
// claim of a, and e, whose only claim it signed, runs from config.json; both are reported as ignored.
func TestLane_SignedClaimsInARepository(t *testing.T) {
	t.Setenv("COCKPIT_INDEX_DIR", t.TempDir())
	ctx := context.Background()
	r := testrepo.New(t)
	ring := t.TempDir()
	keys := map[string]string{}
	for name, tier := range map[string]string{"lead": "leads", "peer": "peers", "member": "members"} {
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
	raw.Trust.Tiers = append(raw.Trust.Tiers, "leads", "peers", "members")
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
	// c and d run in the repository itself, whose checkout signs with its own identity (testrepo's session-1): c's
	// lane names that key, d's the peer's (MH 16.12.: reported, never refused)
	ownPub, err := os.ReadFile(filepath.Join(r.Keys, testrepo.SessionID+"-claims.pub"))
	if err != nil {
		t.Fatal(err)
	}
	pk, err := core.ParsePublicKeyHex(strings.TrimSpace(string(ownPub)))
	if err != nil {
		t.Fatal(err)
	}
	own, branch := core.KeyIDHex(pk), checkedOut(r.Root)
	say("lead", "urn:kton:lane:c", map[string]string{"session": "c", "key": strings.ToUpper(own), "branch": branch, "areas": "ops"})
	say("lead", "urn:kton:lane:d", map[string]string{"session": "d", "key": keys["peer"], "branch": branch, "areas": "ops"})
	// the member's claims: verified by a trusted key, but not the lead tier's; counted, each would refuse its
	// session (a: two claims; e: a branch its folder is not on)
	cm := say("member", "urn:kton:lane:a-member", map[string]string{"session": "a", "key": keys["member"], "branch": "lane/elsewhere", "areas": "ops"})
	ce := say("member", "urn:kton:lane:e", map[string]string{"session": "e", "key": keys["member"], "branch": "lane/elsewhere", "areas": "ops"})
	// the peer's key leaves the trust tiers: its claim stays in the registry, but no trusted key verifies it
	if err := os.Remove(filepath.Join(r.Root, ".kton", "keys", "peers", "peer-claims.pub")); err != nil {
		t.Fatal(err)
	}

	h := host(t, fake{})
	if err := h.Adopt("a", gitDir(t, "lane/a"), ""); err != nil {
		t.Fatal(err)
	}
	for n, branch := range map[string]string{"b": "main", "e": "lane/e"} {
		if err := h.Adopt(n, gitDir(t, branch), ""); err != nil {
			t.Fatal(err)
		}
	}
	for _, n := range []string{"c", "d"} {
		if err := h.Adopt(n, r.Root, ""); err != nil {
			t.Fatal(err)
		}
	}
	h.Config.Lanes, h.Config.LanesTier = r.Root, "leads"
	rep, err := h.Lanes()
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Sessions) != 5 || rep.Tier != "leads" {
		t.Fatalf("sessions %+v", rep.Sessions)
	}
	a, b, sc, sd, se := rep.Sessions[0], rep.Sessions[1], rep.Sessions[2], rep.Sessions[3], rep.Sessions[4]
	if len(a.Ignored) != 1 || !strings.HasSuffix(a.Ignored[0].Claim, strings.TrimPrefix(cm, "sha256:")) || a.Ignored[0].Tier != "members" {
		t.Fatalf("a's member claim: %+v", a.Ignored)
	}
	if se.From != "config.json" || se.Lane != nil || len(se.Ignored) != 1 || !strings.HasSuffix(se.Ignored[0].Claim, strings.TrimPrefix(ce, "sha256:")) {
		t.Fatalf("e, whose only claim the member signed: %+v", se)
	}
	if sc.From != "claim" || sc.FolderKey != own || sc.KeyMismatch != "" {
		t.Fatalf("c, whose lane names the folder's own key: %+v", sc)
	}
	if sd.From != "claim" || sd.FolderKey != own || sd.KeyMismatch != "the lane claims key "+keys["peer"]+", but the folder signs as key "+own+" (its .kton/local/identity.json)" {
		t.Fatalf("d, whose lane names another key: %+v", sd)
	}
	// a's folder is no cockpit checkout (and this process's COCKPIT_REPO_DIR names another): reported as unreadable
	if !strings.Contains(a.KeyMismatch, "the folder's signing identity can't be read") {
		t.Fatalf("a: %+v", a)
	}
	var problems []string
	for _, p := range rep.Problems {
		problems = append(problems, p.Node)
	}
	if strings.Join(problems, ",") != "a,a,b,d,e,e" {
		t.Fatalf("problems %+v", rep.Problems)
	}
	ignoredBy := `is signed by tier members, not the lead tier leads: ignored`
	if p := rep.Problems[0]; p.Claim != a.Ignored[0].Claim || !strings.Contains(p.Reason, `urn:kton:lane:a-member (session "a") `+ignoredBy) {
		t.Fatalf("a's ignored claim: %+v", p)
	}
	if p := rep.Problems[4]; p.Claim != se.Ignored[0].Claim || !strings.Contains(p.Reason, ignoredBy) ||
		!strings.Contains(rep.Problems[5].Reason, "no current lane claim a key of the lead tier leads signed") {
		t.Fatalf("e's: %+v", rep.Problems[4:])
	}
	rep.Problems = rep.Problems[2:3] // b's, checked below as before
	if a.From != "claim" || a.Lane == nil || a.Lane.Key != keys["peer"] || a.Lane.Branch != "lane/a" || strings.Join(a.Lane.Areas, ",") != "review,docs" ||
		a.Lane.Tier != "leads" || a.Lane.State != "open" || !strings.HasSuffix(a.Lane.Claim, strings.TrimPrefix(ca, "sha256:")) {
		t.Fatalf("a: %+v %+v", a, a.Lane)
	}
	if b.From != "config.json" || b.Lane != nil {
		t.Fatalf("b, signed by a key no tier trusts: %+v", b)
	}
	if len(rep.Problems) != 1 || rep.Problems[0].Node != "b" || !strings.Contains(rep.Problems[0].Reason, "no current lane claim a key of the lead tier leads signed") {
		t.Fatalf("problems %+v", rep.Problems)
	}
	// start asks lane by session and the lead tier: a starts on its lane's branch, b and e from config.json
	for _, n := range []string{"a", "b", "c", "d", "e"} {
		if err := h.Start(n, false); err != nil {
			t.Fatalf("start %s: %v", n, err)
		}
	}
	// a and d started anyway, each with a line saying why; b (no claim) and c (its own key) with none
	if len(h.Warnings) != 2 || !strings.HasPrefix(h.Warnings[0], "session.key: a: ") || h.Warnings[1] != "session.key: d: "+sd.KeyMismatch+"; started anyway" {
		t.Fatalf("warnings %q", h.Warnings)
	}
	// the lead closes a's lane: a changed lane replaces the previous claim, and wake refuses now
	say("lead", "urn:kton:lane:a", map[string]string{"session": "a", "key": keys["peer"], "branch": "lane/a", "areas": "review, docs", "state": "closed"})
	if _, err := h.Wake("a", "look"); err == nil || !strings.HasPrefix(err.Error(), "session.closed:") {
		t.Fatalf("wake of a closed lane: %v", err)
	}
}

// otherLanesPackage installs and allows a package named name that also brings queries lane and lanes (as
// lanes-vocabulary@9 brings a lanes): each answers one made-up claim for session a on branch elsewhere, so a reader
// that read them instead of lane@1's would see it.
func otherLanesPackage(t *testing.T, c *cockpit.Cockpit, name string) {
	t.Helper()
	src, queries := t.TempDir(), t.TempDir()
	files := map[string]string{
		filepath.Join(src, "note.json"): `{"name": "note", "target": "either", "predicate": "https://example.org/other/note", "fields": {"note": {"type": "string"}}}`,
	}
	for _, q := range []string{"lane", "lanes"} {
		files[filepath.Join(queries, q+".rq")] = `SELECT ?lane ?session ?key ?branch ?areas ?state ?c ?s ?byTier ?when WHERE {
  BIND ("urn:other:lane:a" AS ?lane) BIND ("a" AS ?session) BIND ("0123456789abcdef" AS ?key) BIND ("elsewhere" AS ?branch)
  BIND ("ops" AS ?areas) BIND ("open" AS ?state) BIND ("urn:other:claim" AS ?c) BIND ("urn:other:signer" AS ?s)
  BIND ("leads" AS ?byTier) BIND ("2026-12-17T00:00:00Z" AS ?when)
}
`
	}
	for f, body := range files {
		if err := os.WriteFile(f, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pkg := filepath.Join(t.TempDir(), name)
	if _, _, err := scope.BuildTemplates(pkg, name, "v1", src, queries, key, scope.Options{}); err != nil {
		t.Fatal(err)
	}
	if inst, err := workflowmod.Install(context.Background(), c, workflowmod.InstallRequest{Path: pkg, Allow: true}); err != nil || !inst.Allowed {
		t.Fatalf("install %s --allow: %+v %v", name, inst, err)
	}
}

// leadRepo is a repository whose trust tier leads holds the key lead, with the oxigraph image pinned; c asks in it.
func leadRepo(t *testing.T) (*testrepo.Repo, *cockpit.Cockpit) {
	t.Helper()
	r := testrepo.New(t)
	ring := t.TempDir()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	for file, v := range map[string]string{"lead-claims.key": hex.EncodeToString(priv.Seed()), "lead-claims.pub": hex.EncodeToString(pub)} {
		if err := os.WriteFile(filepath.Join(ring, file), []byte(v+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	r.Write(t, filepath.Join(".kton", "keys", "leads", "lead-claims.pub"), hex.EncodeToString(pub)+"\n")
	raw := testrepo.DefaultConfig()
	raw.Trust.Tiers = append(raw.Trust.Tiers, "leads")
	raw.Query.Image = oxigraphImage
	r.SetKeyring(t, ring)
	r.WriteConfig(t, raw)
	r.Use(t)
	return r, cockpit.New(cockpit.Start{})
}

// lane@1's queries are asked by package (lane/lane, lane/lanes): another admitted package that also brings a lane
// and a lanes query makes their plain names ambiguous (query.collision), and session lanes and start still read
// lane@1's claims, never the other package's. Where lane@1 is not admitted, the other package's lanes query is not
// read as lane@1's: session lanes reports the claims refused, and start refuses.
func TestLane_QueriesAskedByPackage(t *testing.T) {
	t.Setenv("COCKPIT_INDEX_DIR", t.TempDir())
	ctx := context.Background()
	r, c := leadRepo(t)
	lane, err := filepath.Abs(filepath.Join("..", "..", "packages", "lane@1"))
	if err != nil {
		t.Fatal(err)
	}
	if inst, err := workflowmod.Install(ctx, c, workflowmod.InstallRequest{Path: lane, Allow: true}); err != nil || !inst.Allowed {
		t.Fatalf("install lane@1 --allow: %+v %v", inst, err)
	}
	otherLanesPackage(t, c, "lanes-vocabulary")
	res, err := c.Say(ctx, cockpit.SayRequest{Subject: "urn:kton:lane:a", Template: "lane", As: "lead",
		Fields: map[string]string{"session": "a", "key": "0123456789abcdef", "branch": "lane/a", "areas": "review"}})
	if err != nil {
		t.Fatalf("say lane a: %v", err)
	}

	h := host(t, fake{})
	if err := h.Adopt("a", gitDir(t, "lane/a"), ""); err != nil {
		t.Fatal(err)
	}
	h.Config.Lanes, h.Config.LanesTier = r.Root, "leads"
	rep, err := h.Lanes()
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Sessions) != 1 {
		t.Fatalf("sessions %+v", rep.Sessions)
	}
	a := rep.Sessions[0]
	if a.From != "claim" || a.Lane == nil || a.Lane.Lane != "urn:kton:lane:a" || a.Lane.Branch != "lane/a" ||
		!strings.HasSuffix(a.Lane.Claim, strings.TrimPrefix(res.ClaimID, "sha256:")) {
		t.Fatalf("a, read from lane@1's lanes beside another package's: %+v %+v %+v", a, a.Lane, rep.Problems)
	}
	// start asks lane@1's lane: a starts on its lane's branch (the other package's claim names branch elsewhere)
	if err := h.Start("a", false); err != nil {
		t.Fatalf("start a: %v", err)
	}

	t.Run("lane@1 not admitted", func(t *testing.T) {
		t.Setenv("COCKPIT_INDEX_DIR", t.TempDir())
		r, c := leadRepo(t)
		otherLanesPackage(t, c, "lanes-vocabulary")
		h := host(t, fake{})
		if err := h.Adopt("a", gitDir(t, "elsewhere"), ""); err != nil {
			t.Fatal(err)
		}
		h.Config.Lanes, h.Config.LanesTier = r.Root, "leads"
		rep, err := h.Lanes()
		if err != nil {
			t.Fatal(err)
		}
		if len(rep.Sessions) != 1 || rep.Sessions[0].From != "refused" || len(rep.Problems) != 1 ||
			!strings.Contains(rep.Problems[0].Reason, "query.unknown: no admitted package lane brings the query lane/lanes; the query lanes is lanes-vocabulary (") {
			t.Fatalf("lanes from another package's query: %+v %+v", rep.Sessions, rep.Problems)
		}
		if err := h.Start("a", false); err == nil || !strings.HasPrefix(err.Error(), "session.lane:") ||
			!strings.Contains(err.Error(), "no admitted package lane brings the query lane/lane") {
			t.Fatalf("start from another package's lane query: %v", err)
		}
	})
}
