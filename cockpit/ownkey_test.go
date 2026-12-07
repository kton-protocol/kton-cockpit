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

	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
)

// UntrustOwnKeys leaves tier self holding only a stranger's key, as in the clone that trusted only
// another lane's keys (userinterface W3): the checkout still signs, but nothing it signs verifies here.
func untrustOwnKeys(t *testing.T, r *testrepo.Repo) {
	t.Helper()
	dir := r.Config(t).TierDir("self")
	for _, base := range []string{testrepo.SessionID, testrepo.SessionID + "-claims"} {
		if err := os.Remove(filepath.Join(dir, base+".pub")); err != nil {
			t.Fatal(err)
		}
	}
	pub, _, _ := ed25519.GenerateKey(rand.Reader)
	if err := os.WriteFile(filepath.Join(dir, "stranger.pub"), []byte(hex.EncodeToString(pub)), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestAsk_WarnsWhenTheOwnKeyIsInNoTier(t *testing.T) {
	r := testrepo.New(t)
	ctx := context.Background()
	c := New(Start{Dir: r.Root})

	out, err := c.Ask(ctx, AskRequest{Query: "about", Ref: unknownHash})
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Warnings) != 0 {
		t.Fatalf("own keys trusted: want no warning, got %q", out.Warnings)
	}

	untrustOwnKeys(t, r)
	for _, in := range []AskRequest{{Query: "about", Ref: unknownHash}, {Query: "feed"}} {
		out, err := c.Ask(ctx, in)
		if err != nil {
			t.Fatalf("ask %s with its own keys in no tier is answered, not refused: %v", in.Query, err)
		}
		joined := strings.Join(out.Warnings, "\n")
		if len(out.Warnings) != 2 || !strings.Contains(joined, "own claims") || !strings.Contains(joined, "own fotons") ||
			!strings.Contains(joined, "no trust tier holds") {
			t.Errorf("ask %s: want a warning for each own key no tier holds, got %q", in.Query, out.Warnings)
		}
	}
}
