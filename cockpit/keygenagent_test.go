package cockpit

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
	"github.com/kton-protocol/kton-cockpit/internal/config"
	"kton.dev/plankton/core"
)

// An agent key needs no checkout: both halves are made in the keyring, nothing is bound, and the result
// names each key's id, the id of the .pub beside it (SPEC §8.7).
func TestKeygenAgent_NeedsNoCheckout(t *testing.T) {
	ring := filepath.Join(t.TempDir(), "ring")
	dir := t.TempDir()
	res, err := Keygen(context.Background(), KeygenRequest{Name: "lanes-listener", Agent: true, Ring: ring, Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	if res.Repo != nil || res.Agent == nil || res.Agent.IdentityFile != "" || len(res.Keys) != 2 {
		t.Fatalf("result %+v %+v", res, res.Agent)
	}
	for i, f := range []string{"lanes-listener", "lanes-listener-claims"} {
		for _, ext := range []string{".key", ".pub"} {
			if _, err := os.Stat(filepath.Join(ring, f+ext)); err != nil {
				t.Errorf("%s%s: %v", f, ext, err)
			}
		}
		b, _ := os.ReadFile(filepath.Join(ring, f+".pub"))
		pub, err := core.ParsePublicKeyHex(strings.TrimSpace(string(b)))
		if err != nil || res.Keys[i].KeyID != core.KeyIDHex(pub) {
			t.Errorf("%s: key id %q, the .pub's is %v %v", f, res.Keys[i].KeyID, pub, err)
		}
	}
	if ents, _ := os.ReadDir(dir); len(ents) != 0 {
		t.Errorf("keygen --agent wrote into the directory it ran in: %v", ents)
	}
}

// A name the keyring holds already is refused with keygen.exists and its keys are left as they are: an
// agent's own key, and a checkout's identity of the same name made by plain keygen.
func TestKeygenAgent_RefusesATakenName(t *testing.T) {
	ring := t.TempDir()
	req := KeygenRequest{Name: "lane-a", Agent: true, Ring: ring, Dir: t.TempDir()}
	if _, err := Keygen(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(filepath.Join(ring, "lane-a-claims.key"))
	_, err := Keygen(context.Background(), req)
	ref := wantScopeRefusal(t, err, "keygen.exists")
	if !strings.Contains(ref.Reason, "lane-a") || !strings.Contains(ref.Reason, "taken") {
		t.Errorf("the refusal does not say the name is taken: %s", ref.Reason)
	}
	if after, _ := os.ReadFile(filepath.Join(ring, "lane-a-claims.key")); string(after) != string(before) {
		t.Error("a refused keygen --agent replaced the key")
	}

	if _, err := Keygen(context.Background(), KeygenRequest{Name: "alice", Ring: ring, Dir: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	_, err = Keygen(context.Background(), KeygenRequest{Name: "alice", Agent: true, Ring: ring, Dir: t.TempDir()})
	wantScopeRefusal(t, err, "keygen.exists")
}

// In the repository that trusts it, keygen --agent --tier makes the key, names the keyring in the checkout's
// identity, puts the public halves into the tier and names the tier in trust.tiers. The checkout still signs
// as itself, and say --as signs with the agent's key, attributed to that tier: no throwaway checkout, no hand
// edit (cockpit-runtime's fresh-container run, finding 4).
func TestKeygenAgent_ThenSaySignsAsIt(t *testing.T) {
	r := testrepo.New(t)
	ring := t.TempDir()
	res, err := Keygen(context.Background(), KeygenRequest{Name: "lanes-listener", Agent: true, Tier: "agents", Ring: ring, Dir: r.Root})
	if err != nil {
		t.Fatal(err)
	}
	a := res.Agent
	if !a.KeyringSet || a.Tier != "agents" || len(a.PublicKeys) != 2 || res.Repo != nil {
		t.Fatalf("result %+v %+v", res, a)
	}
	cfg := r.Config(t)
	if cfg.Identity.SessionID != testrepo.SessionID || cfg.Identity.Keyring != ring {
		t.Errorf("identity %+v: want the checkout's own, with the keyring %s", cfg.Identity, ring)
	}
	if !slices.Contains(cfg.Raw.Trust.Tiers, "agents") {
		t.Errorf("trust.tiers %v has no agents", cfg.Raw.Trust.Tiers)
	}
	for _, f := range []string{"lanes-listener.pub", "lanes-listener-claims.pub"} {
		if _, err := os.Stat(filepath.Join(r.Root, ".kton", "keys", "agents", f)); err != nil {
			t.Errorf("%s not in tier agents: %v", f, err)
		}
	}

	r.Use(t)
	subject := publishOne(t, r).FotonID
	sres, out, err := Say(context.Background(), nil, SayRequest{Subject: subject, Template: "working-on", As: "lanes-listener",
		Fields: map[string]string{"step": "analysis", "by-session": testrepo.SessionID}})
	if err != nil || sres.IsError {
		t.Fatalf("say --as lanes-listener: %v %s", err, errText(sres))
	}
	var found bool
	for _, rec := range feedAsk(t, AskRequest{}).Records {
		if rec.ID == out.ClaimID {
			found = true
			if len(rec.Signers) != 1 || rec.Signers[0].Tier != "agents" || rec.Signers[0].KeyID != res.Keys[1].KeyID {
				t.Errorf("want the claim signed by the agent's claim key %s in tier agents: %+v", res.Keys[1].KeyID, rec.Signers)
			}
		}
	}
	if !found {
		t.Fatalf("the claim %s is not among the trusted records", out.ClaimID)
	}

	// The negative control: a second agent key goes into the keyring the identity names now, even when the
	// request names none, and the identity is not written again.
	res, err = Keygen(context.Background(), KeygenRequest{Name: "lane-b", Agent: true, Dir: r.Root})
	if err != nil {
		t.Fatal(err)
	}
	if res.Ring != ring || res.Agent.KeyringSet || res.Agent.IdentityFile == "" {
		t.Errorf("second agent key: ring %s (want %s), %+v", res.Ring, ring, res.Agent)
	}
}

// What keygen --agent refuses, each before a key is written.
func TestKeygenAgent_Refusals(t *testing.T) {
	r := testrepo.New(t)
	ring := t.TempDir()
	for _, c := range []struct {
		req  KeygenRequest
		code string
	}{
		{KeygenRequest{Name: "x", Agent: true, Tier: "self", Ring: ring, Dir: r.Root}, "keygen.tier"},
		{KeygenRequest{Name: "x", Agent: true, Tier: "../up", Ring: ring, Dir: r.Root}, "keygen.tier"},
		{KeygenRequest{Name: "x", Agent: true, Tier: "agents", Ring: ring, Dir: t.TempDir()}, "keygen.tier"},
		{KeygenRequest{Name: "x", Agent: true, Ring: filepath.Join(r.Root, "keys"), Dir: r.Root}, "keygen.ring"},
		{KeygenRequest{Name: ".hidden", Agent: true, Ring: ring, Dir: r.Root}, "keygen.name"},
		{KeygenRequest{Name: "x", Tier: "agents", Ring: ring, Dir: r.Root}, "argument"},
	} {
		_, err := Keygen(context.Background(), c.req)
		wantScopeRefusal(t, err, c.code)
	}
	// A ring other than the one the identity names would make a key say --as does not find.
	r.SetKeyring(t, ring)
	_, err := Keygen(context.Background(), KeygenRequest{Name: "x", Agent: true, Ring: t.TempDir(), Dir: r.Root})
	wantScopeRefusal(t, err, "keygen.ring")
	if ents, _ := os.ReadDir(ring); len(ents) != 0 {
		t.Errorf("a refused keygen --agent wrote keys: %v", ents)
	}
	var id config.Identity
	b, _ := os.ReadFile(config.IdentityPath(r.Root))
	if err := json.Unmarshal(b, &id); err != nil || id.SessionID != testrepo.SessionID {
		t.Errorf("identity changed: %s", b)
	}
}

// A tier that holds a public key of the name already is refused with keygen.pubkey before a key is made, so the
// keyring holds nothing of the name afterwards and a retry under another name is not blocked by keygen.exists.
func TestKeygenAgent_ATakenTierFileIsRefusedBeforeAKeyIsMade(t *testing.T) {
	for _, f := range []string{"bob.pub", "bob-claims.pub"} {
		r := testrepo.New(t)
		ring := t.TempDir()
		other := keyringKey(t, t.TempDir(), "other")
		r.Write(t, ".kton/keys/agents/"+f, other+"\n")
		_, err := Keygen(context.Background(), KeygenRequest{Name: "bob", Agent: true, Tier: "agents", Ring: ring, Dir: r.Root})
		ref := wantScopeRefusal(t, err, "keygen.pubkey")
		if !strings.Contains(ref.Reason, f) {
			t.Errorf("%s: the refusal does not name the file: %s", f, ref.Reason)
		}
		if m, _ := filepath.Glob(filepath.Join(ring, "bob*")); len(m) != 0 {
			t.Errorf("%s: the refused keygen --agent left keys in the keyring: %v", f, m)
		}
	}
}

// In a checkout with no identity yet (a second machine's lanes, MH 23.12.), keygen --agent --tier writes an
// identity.json that names the keyring alone: the checkout loads, signs as no one of its own, and say --as finds
// the agent's key, with no hand edit. A person's keygen there later binds the person and keeps the keyring.
func TestKeygenAgent_InACheckoutWithNoIdentityNamesTheKeyring(t *testing.T) {
	r := testrepo.New(t)
	if err := os.Remove(config.IdentityPath(r.Root)); err != nil {
		t.Fatal(err)
	}
	ring := t.TempDir()
	res, err := Keygen(context.Background(), KeygenRequest{Name: "lane-x", Agent: true, Tier: "agents", Ring: ring, Dir: r.Root})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Agent.KeyringSet || res.Agent.IdentityFile == "" {
		t.Fatalf("want the keyring named in identity.json: %+v", res.Agent)
	}
	cfg := r.Config(t)
	if cfg.Identity.SessionID != "" || cfg.NektonKey != "" || cfg.Identity.Keyring != ring {
		t.Fatalf("identity %+v: want no identity of its own and the keyring %s", cfg.Identity, ring)
	}
	if err := CheckIdentity(cfg, "lane-x"); err != nil {
		t.Fatalf("say --as lane-x: %v", err)
	}

	if _, err := Keygen(context.Background(), KeygenRequest{Name: "person-p", Ring: ring, Dir: r.Root}); err != nil {
		t.Fatal(err)
	}
	cfg = r.Config(t)
	if cfg.Identity.SessionID != "person-p" || cfg.Identity.Keyring != ring {
		t.Fatalf("after the person's keygen: identity %+v, want person-p with the keyring %s", cfg.Identity, ring)
	}
	if err := CheckIdentity(cfg, "lane-x"); err != nil {
		t.Fatalf("say --as lane-x after the person's keygen: %v", err)
	}
}

// A checkout whose identity names only a keyring has no key of its own: say, scope seed and install without --as
// are refused before anything is written, naming --as, and --as signs (kton-review, v0.5.46: install failed as
// "open .pub" after it had copied the package, leaving the checkout dirty).
func TestKeyringOnly_WithoutAsIsRefusedBeforeAnythingIsWritten(t *testing.T) {
	r := testrepo.New(t)
	if err := os.Remove(config.IdentityPath(r.Root)); err != nil {
		t.Fatal(err)
	}
	ring := t.TempDir()
	if _, err := Keygen(context.Background(), KeygenRequest{Name: "lane-x", Agent: true, Tier: "agents", Ring: ring, Dir: r.Root}); err != nil {
		t.Fatal(err)
	}
	r.Use(t)
	cfg := r.Config(t)
	ctx := context.Background()
	refusedAs := func(what string, err error) {
		t.Helper()
		var ref *Refusal
		if !errors.As(err, &ref) || ref.Code != "identity.as" || !strings.Contains(ref.Reason, "--as") {
			t.Fatalf("%s without --as: want an identity.as refusal naming --as, got %v", what, err)
		}
	}
	_, err := KeyAs(cfg, "")
	refusedAs("install", err)
	before := gitStatus(t, r.Root)
	c := New(Start{})
	_, err = c.Say(ctx, SayRequest{Subject: "sha256:" + strings.Repeat("a", 64), Template: "working-on", Fields: map[string]string{"step": "x"}})
	refusedAs("say", err)
	_, err = c.ScopeSeed(ctx, ScopeSeedRequest{Name: "s"})
	refusedAs("scope seed", err)
	if after := gitStatus(t, r.Root); after != before {
		t.Fatalf("a refused request wrote: before %q, after %q", before, after)
	}
	if _, err := c.Say(ctx, SayRequest{Subject: "sha256:" + strings.Repeat("a", 64), Template: "working-on",
		Fields: map[string]string{"step": "x"}, As: "lane-x"}); err != nil {
		t.Fatalf("say --as lane-x: %v", err)
	}
}

func gitStatus(t *testing.T, dir string) string {
	t.Helper()
	out, err := exec.Command("git", "-C", dir, "status", "--porcelain").CombinedOutput()
	if err != nil {
		t.Fatalf("git status: %v %s", err, out)
	}
	return string(out)
}
