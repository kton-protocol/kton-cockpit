package cockpit

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/internal/config"
	"github.com/kton-protocol/kton-cockpit/internal/testrepo"
)

func trustPeer(t *testing.T, name string) string {
	t.Helper()
	dir := t.TempDir()
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, ".kton", "keys", "self"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".kton", "keys", "self", name+".pub"), []byte(hex.EncodeToString(pub)+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func trustFiles(root, tier string) []string {
	m, _ := filepath.Glob(filepath.Join(root, ".kton", "keys", tier, "*.pub"))
	var out []string
	for _, p := range m {
		out = append(out, filepath.Base(p))
	}
	return out
}

// Without Yes nothing is written; with it the key lands in the tier's folder — never over this
// repository's own key of the same name — and the configuration names the tier. List sees it.
func TestTrust_AddPreviewsThenWritesThenLists(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	c := New(Start{})
	peer := trustPeer(t, testrepo.SessionID)
	cfgBefore, _ := os.ReadFile(config.ConfigPath(r.Root))

	res, err := c.TrustAdd(context.Background(), TrustAddRequest{Tier: "peer", Source: peer})
	if err != nil {
		t.Fatal(err)
	}
	if res.Written || len(res.Keys) != 1 || res.Keys[0].Status != TrustKeyNew {
		t.Fatalf("preview %+v", res)
	}
	if cfgAfter, _ := os.ReadFile(config.ConfigPath(r.Root)); string(cfgAfter) != string(cfgBefore) || len(trustFiles(r.Root, "peer")) != 0 {
		t.Fatal("a preview changed something")
	}

	res, err = c.TrustAdd(context.Background(), TrustAddRequest{Tier: "peer", Source: peer, Yes: true})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Written || res.Added != 1 {
		t.Fatalf("result %+v", res)
	}
	if got := trustFiles(r.Root, "peer"); len(got) != 1 || got[0] != testrepo.SessionID+".pub" {
		t.Fatalf("tier peer holds %v", got)
	}
	own, _ := os.ReadFile(filepath.Join(r.Root, ".kton", "keys", "self", testrepo.SessionID+".pub"))
	theirs, _ := os.ReadFile(filepath.Join(peer, ".kton", "keys", "self", testrepo.SessionID+".pub"))
	if string(own) == string(theirs) {
		t.Error("the peer's key landed on this repository's own")
	}

	tiers, err := c.TrustList(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, ti := range tiers {
		if ti.Name == "peer" && len(ti.Keys) == 1 && ti.Keys[0].KeyID != "" {
			found = true
		}
	}
	if !found {
		t.Errorf("list does not show tier peer with its key: %+v", tiers)
	}

	// The same key under a second tier stays where it is.
	res, err = c.TrustAdd(context.Background(), TrustAddRequest{Tier: "other", Source: peer, Yes: true})
	if err != nil {
		t.Fatal(err)
	}
	if res.Written || res.Keys[0].Status != TrustKeyElsewhere || res.Keys[0].Tier != "peer" || len(trustFiles(r.Root, "other")) != 0 {
		t.Errorf("a key already in tier peer was added to tier other: %+v", res)
	}
}

func TestTrust_Refusals(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	c := New(Start{})
	_, err := c.TrustAdd(context.Background(), TrustAddRequest{Tier: "self", Source: trustPeer(t, "x"), Yes: true})
	wantScopeRefusal(t, err, "trust.self")
	_, err = c.TrustAdd(context.Background(), TrustAddRequest{Tier: "", Source: "x"})
	wantScopeRefusal(t, err, "argument")
	_, err = c.TrustRemove(context.Background(), "self")
	wantScopeRefusal(t, err, "trust.self")
	_, err = c.TrustRemove(context.Background(), "nobody")
	wantScopeRefusal(t, err, "trust.unknown")
	if len(trustFiles(r.Root, "self")) == 0 {
		t.Error("tier self lost its keys")
	}
}

func TestTrust_RemoveDropsTheTierAndKeepsTheFolder(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	c := New(Start{})
	if _, err := c.TrustAdd(context.Background(), TrustAddRequest{Tier: "peer", Source: trustPeer(t, "p"), Yes: true}); err != nil {
		t.Fatal(err)
	}
	res, err := c.TrustRemove(context.Background(), "peer")
	if err != nil || res.Tier != "peer" {
		t.Fatalf("%+v %v", res, err)
	}
	if b, _ := os.ReadFile(config.ConfigPath(r.Root)); strings.Contains(string(b), `"peer"`) {
		t.Error("the configuration still names tier peer")
	}
	if len(trustFiles(r.Root, "peer")) != 1 {
		t.Error("the tier's folder was touched")
	}
}

// A tier name the configuration would refuse is refused before any key is written: the folder
// .kton/keys/<tier>/ is made before the configuration names the tier (kton-review on #297).
func TestTrust_AnInvalidTierNameWritesNothing(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	c := New(Start{})
	outside := filepath.Join(r.Root, "x")
	for _, tier := range []string{"../../x", "../x", "a/b", ".hidden", "a b"} {
		_, err := c.TrustAdd(context.Background(), TrustAddRequest{Tier: tier, Source: trustPeer(t, "p"), Yes: true})
		wantScopeRefusal(t, err, "trust.name")
	}
	if _, err := os.Stat(outside); !os.IsNotExist(err) {
		t.Fatalf("a refused tier name wrote %s", outside)
	}
	if _, err := os.Stat(filepath.Join(r.Root, ".kton", "x")); !os.IsNotExist(err) {
		t.Fatal("a refused tier name wrote under .kton")
	}
}
