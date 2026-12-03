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

	"github.com/kton-protocol/kton-cockpit/cockpit"
)

// listen run --as NAME signs the listener's own claims (listen-ran here) with that keyring key, not with
// the checkout's identity, which may be a person's (cockpit-runtime e5cf1f64); a name it cannot sign as
// is refused before the first pass, as say --as refuses it (SPEC §8.7, SPEC §12.7).
func TestListen_AsSignsTheListenersClaimsWithThatKey(t *testing.T) {
	f := newFixture(t)
	ring := t.TempDir()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pubHex := hex.EncodeToString(pub)
	os.WriteFile(filepath.Join(ring, "agent-claims.key"), []byte(hex.EncodeToString(priv.Seed())+"\n"), 0o600)
	os.WriteFile(filepath.Join(ring, "agent-claims.pub"), []byte(pubHex+"\n"), 0o644)
	f.r.Write(t, ".kton/keys/lanes/agent-claims.pub", pubHex+"\n")
	raw := f.r.Config(t).Raw
	raw.Trust.Tiers = append(raw.Trust.Tiers, "lanes")
	f.r.WriteConfig(t, raw)
	f.r.SetKeyring(t, ring)

	ctx := context.Background()
	var ref *cockpit.Refusal
	err = Listen(ctx, f.c, ListenRequest{Once: true, As: "nobody"}, func(*PassResult, error) { t.Error("a pass ran for an unknown --as") })
	if !errors.As(err, &ref) || ref.Code != "identity.as" {
		t.Fatalf("--as nobody: want identity.as before any pass, got %v", err)
	}

	f.rule(t, map[string]string{"on": "describes", "workflow": "greet", "hole": "name", "value": "id"})
	start := f.now(t)
	claim := f.describe(t, "data/ada.txt")
	l := New(f.c, start)
	l.As = "agent"
	res, err := l.Pass(ctx, start)
	if err != nil || len(res.Ran) != 1 || res.Ran[0].Linked == "" {
		t.Fatalf("want one run linked by listen-ran, got %+v, %v", res, err)
	}
	signed := func(keyID string) int {
		req := cockpit.AskRequest{Query: "about", Ref: f.step}
		if keyID != "" {
			req.Filter = &cockpit.AskFilter{Signer: keyID}
		}
		about, err := f.c.Ask(ctx, req)
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		for _, cl := range about.Claims {
			if o, _ := cl.Object.(map[string]any); cl.Predicate == ranPred && o["claim"] == claim {
				n++
			}
		}
		return n
	}
	if n := signed(core.KeyIDHex(pub)); n != 1 {
		t.Errorf("want the listen-ran signed by the agent key, found %d", n)
	}
	if n := signed(""); n != 1 {
		t.Errorf("want exactly one listen-ran, the agent's, found %d", n)
	}
}
