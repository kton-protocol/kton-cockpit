package listenmod

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"kton.dev/plankton/core"
	"kton.dev/plankton/keys"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/module"
	"github.com/kton-protocol/kton-cockpit/internal/keyload"
)

// agentKey puts a key "agent" in a keyring of the checkout's identity and in a trust tier, the way
// say --as needs it, and returns its keyid. With pass, the key is stored encrypted under it.
func agentKey(t *testing.T, f *fixture, pass string) string {
	t.Helper()
	ring := t.TempDir()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pubHex := hex.EncodeToString(pub)
	key := []byte(hex.EncodeToString(priv.Seed()) + "\n")
	if pass != "" {
		if key, err = keys.MarshalEncrypted(priv, []byte(pass)); err != nil {
			t.Fatal(err)
		}
	}
	os.WriteFile(filepath.Join(ring, "agent-claims.key"), key, 0o600)
	os.WriteFile(filepath.Join(ring, "agent-claims.pub"), []byte(pubHex+"\n"), 0o644)
	f.r.Write(t, ".kton/keys/lanes/agent-claims.pub", pubHex+"\n")
	raw := f.r.Config(t).Raw
	raw.Trust.Tiers = append(raw.Trust.Tiers, "lanes")
	f.r.WriteConfig(t, raw)
	f.r.SetKeyring(t, ring)
	return core.KeyIDHex(pub)
}

// signedBy counts the trusted claims about ref that keyID verifies and that match.
func (f *fixture) signedBy(t *testing.T, ref, keyID string, match func(id string, o map[string]any) bool) int {
	t.Helper()
	req := cockpit.AskRequest{Query: "about", Ref: ref}
	if keyID != "" {
		req.Filter = &cockpit.AskFilter{Signer: keyID}
	}
	about, err := f.c.Ask(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, cl := range about.Claims {
		if o, _ := cl.Object.(map[string]any); match(cl.ID, o) {
			n++
		}
	}
	return n
}

// asPass is one pass of a listener that signs as "agent".
func (f *fixture) asPass(t *testing.T, cursor string) *PassResult {
	t.Helper()
	l := New(f.c, cursor)
	l.As = "agent"
	res, err := l.Pass(context.Background(), cursor)
	if err != nil {
		t.Fatalf("pass: %v", err)
	}
	return res
}

// listen run --as NAME signs the listener's own claims (listen-ran here) with that keyring key, not with
// the checkout's identity, which may be a person's (cockpit-runtime e5cf1f64); a name it cannot sign as
// is refused before the first pass, as say --as refuses it (SPEC §8.7, SPEC §12.7).
func TestListen_AsSignsTheListenersClaimsWithThatKey(t *testing.T) {
	f := newFixture(t)
	agent := agentKey(t, f, "")
	ctx := context.Background()
	var ref *cockpit.Refusal
	err := Listen(ctx, f.c, ListenRequest{Once: true, As: "nobody"}, func(*PassResult, error) { t.Error("a pass ran for an unknown --as") })
	if !errors.As(err, &ref) || ref.Code != "identity.as" {
		t.Fatalf("--as nobody: want identity.as before any pass, got %v", err)
	}

	f.rule(t, map[string]string{"on": "describes", "workflow": "greet", "hole": "name", "value": "id"})
	start := f.now(t)
	claim := f.describe(t, "data/ada.txt")
	res := f.asPass(t, start)
	if len(res.Ran) != 1 || res.Ran[0].Linked == "" {
		t.Fatalf("want one run linked by listen-ran, got %+v", res)
	}
	isRan := func(_ string, o map[string]any) bool { return o["claim"] == claim && o["state"] == "succeeded" }
	if n := f.signedBy(t, f.step, agent, isRan); n != 1 {
		t.Errorf("want the listen-ran signed by the agent key, found %d", n)
	}
	if n := f.signedBy(t, f.step, "", isRan); n != 1 {
		t.Errorf("want exactly one listen-ran, the agent's, found %d", n)
	}
}

// A workflow's declared result is the listener's claim too, and is signed as --as names (ADR-026 A2).
func TestListen_AsSignsAWorkflowsResult(t *testing.T) {
	f, body := resultFixture(t, ranWithResult, greetResult)
	agent := agentKey(t, f, "")
	f.rule(t, map[string]string{"on": "describes", "workflow": "greet", "hole": "name", "value": "id"})
	start := f.now(t)
	claim := f.describe(t, "please test")
	*body = `{"answers": "` + claim + `", "outcome": "passed", "summary": "3 of 3"}`
	res := f.asPass(t, start)
	if len(res.Ran) != 1 || res.Ran[0].Result == "" {
		t.Fatalf("want one run that said its result: %+v", res)
	}
	result := res.Ran[0].Result
	if n := f.signedBy(t, claim, agent, func(id string, _ map[string]any) bool { return id == result }); n != 1 {
		t.Errorf("want the result %s signed by the agent key", result)
	}
}

// The listen-ran that links an action's call is signed as --as names (ADR-026 A1).
func TestListen_AsSignsAnActionsListenRan(t *testing.T) {
	f := actionFixture(t)
	agent := agentKey(t, f, "")
	fakeAction.answer = module.ActionResult{State: module.ActionQueued, Joined: "delivery-1"}
	f.rule(t, map[string]string{"on": "describes", "action": "fakeact.poke", "value": "field:value"})
	start := f.now(t)
	claim := f.describe(t, "wake lane-a")
	res := f.asPass(t, start)
	if len(res.Ran) != 1 || res.Ran[0].Linked == "" {
		t.Fatalf("want one linked action call: %+v", res)
	}
	linked := res.Ran[0].Linked
	if n := f.signedBy(t, claim, agent, func(id string, _ map[string]any) bool { return id == linked }); n != 1 {
		t.Errorf("want the action's listen-ran %s signed by the agent key", linked)
	}
}

// An encrypted --as key this process takes no passphrase for is refused identity.locked before the first
// pass, so no workflow runs whose listen-ran the key then could not sign (kton-review F1 on #384, ADR-021
// section 4). With the passphrase the listener links its runs.
func TestListen_AsWithALockedKeyIsRefusedBeforeAnyRun(t *testing.T) {
	f := newFixture(t)
	keys.ForgetEnvPassphrase()
	keyload.SetOneShot(false)
	t.Cleanup(func() { keyload.Forget() })
	os.Unsetenv(keys.EnvPassphrase)
	const pass = "a passphrase for the agent 7731"
	agentKey(t, f, pass)
	f.rule(t, map[string]string{"on": "describes", "workflow": "greet", "hole": "name", "value": "id"})
	start := f.now(t)
	f.describe(t, "data/ada.txt")

	ctx := context.Background()
	var ref *cockpit.Refusal
	err := Listen(ctx, f.c, ListenRequest{Since: start, Once: true, As: "agent"}, func(*PassResult, error) { t.Error("a pass ran with a locked key") })
	if !errors.As(err, &ref) || ref.Code != "identity.locked" || len(f.runs) != 0 {
		t.Fatalf("want identity.locked before any run, got %v (runs %d)", err, len(f.runs))
	}

	t.Setenv(keys.EnvPassphrase, pass)
	var got *PassResult
	if err := Listen(ctx, f.c, ListenRequest{Since: start, Once: true, As: "agent"}, func(r *PassResult, _ error) { got = r }); err != nil {
		t.Fatal(err)
	}
	if got == nil || len(got.Ran) != 1 || got.Ran[0].Linked == "" {
		t.Errorf("with the passphrase: want the run linked, got %+v", got)
	}
}

// The command line hands --as to the listener.
func TestListenRun_TakesAs(t *testing.T) {
	in, err := parseListenRun([]string{"--once", "--as", "lane-a-agent", "--interval", "5s"})
	if err != nil || in.As != "lane-a-agent" || !in.Once || in.Interval.String() != "5s" {
		t.Errorf("want As lane-a-agent, once, 5s: %+v %v", in, err)
	}
}
