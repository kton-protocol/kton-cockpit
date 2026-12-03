package cockpit

import (
	"context"
	"errors"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
)

// A scope name that reads as a flag is refused in the Go API too, before anything is signed
// (userinterface da39fdd8); seed --as signs with that key of the keyring and names it, like say --as
// (userinterface d7df2da7, SPEC §8.7).
func TestScopeSeed_RefusesAFlagNameAndSignsAsTheNamedKey(t *testing.T) {
	r := testrepo.New(t)
	ring := t.TempDir()
	lane := keyringKey(t, ring, "lane-a")
	keyringKey(t, ring, "stranger")
	r.Write(t, ".kton/keys/lanes/lane-a-claims.pub", lane+"\n")
	raw := testrepo.DefaultConfig()
	r.SetKeyring(t, ring)
	raw.Trust.Tiers = append(raw.Trust.Tiers, "lanes")
	r.WriteConfig(t, raw)
	r.Use(t)
	ctx := context.Background()
	c := New(Start{})

	code := func(err error) string {
		var ref *Refusal
		if errors.As(err, &ref) {
			return ref.Code
		}
		return ""
	}
	if _, err := c.ScopeSeed(ctx, ScopeSeedRequest{Name: "--help"}); code(err) != "scope.name" {
		t.Errorf("--help as a name: want scope.name, got %v", err)
	}
	if _, err := c.ScopeSeed(ctx, ScopeSeedRequest{Name: "s", As: "stranger"}); code(err) != "identity.as" {
		t.Errorf("--as a key no tier holds: want identity.as, got %v", err)
	}
	res, err := c.ScopeSeed(ctx, ScopeSeedRequest{Name: "lane-scope", As: "lane-a"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Key != "lane-a-claims" || len(res.KeyID) < 16 {
		t.Errorf("want the seed signed by lane-a-claims with its keyid, got key %q keyid %q", res.Key, res.KeyID)
	}
	own, err := c.ScopeSeed(ctx, ScopeSeedRequest{Name: "own-scope"})
	if err != nil {
		t.Fatal(err)
	}
	if own.KeyID == "" || own.KeyID == res.KeyID {
		t.Errorf("without --as the seed is signed by the checkout's key: keyid %q (lane-a: %q)", own.KeyID, res.KeyID)
	}
}
