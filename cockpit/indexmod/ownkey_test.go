package indexmod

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

// index status warns when this checkout's own keys are in no trust tier: the views its queries read
// hold only what the tiers hold, so its own records are in none of them (userinterface W3). Asked of
// an empty index folder, with and without index.url: the warning does not depend on a daemon.
func TestIndexStatus_WarnsWhenTheOwnKeyIsInNoTier(t *testing.T) {
	t.Setenv("COCKPIT_INDEX_DIR", t.TempDir())
	r := testrepo.New(t)
	ctx := context.Background()

	st, err := indexStatus(ctx, r.Config(t))
	if err != nil {
		t.Fatal(err)
	}
	if len(st.Warnings) != 0 {
		t.Fatalf("own keys trusted: want no warning, got %q", st.Warnings)
	}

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
	for _, url := range []string{"", "http://127.0.0.1:1"} {
		cfg := r.Config(t)
		cfg.Raw.Index.URL = url
		st, err := indexStatus(ctx, cfg)
		if err != nil {
			t.Fatalf("index.url %q: %v", url, err)
		}
		joined := strings.Join(st.Warnings, "\n")
		if len(st.Warnings) != 2 || !strings.Contains(joined, "own claims") || !strings.Contains(joined, "own fotons") {
			t.Errorf("index.url %q: want a warning for each own key no tier holds, got %q", url, st.Warnings)
		}
	}
}
