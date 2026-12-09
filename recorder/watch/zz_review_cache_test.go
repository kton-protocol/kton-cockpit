package watch

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// kton-review on #565: a placement built from a partial answer is kept (Keep); a story within Keep that
// takes it from the cache must still say the answer behind it was partial.
func TestReview_ACachedPlacementStillSaysItWasPartial(t *testing.T) {
	repo := t.TempDir()
	os.MkdirAll(filepath.Dir(filepath.Join(repo, ConfigFile)), 0o755)
	if err := os.WriteFile(filepath.Join(repo, ConfigFile), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	pl := NewPlacer(func(ctx context.Context, dir string, q map[string]string) ([]byte, error) {
		return []byte(`{"query":"` + q["query"] + `","unreadSources":[{"name":"user-a","code":"source.unreadable"}]}`), nil
	})
	now := time.Date(2026, 12, 9, 20, 0, 0, 0, time.UTC)
	pl.Now = func() time.Time { return now }
	pl.Place(context.Background(), repo, "data/x.csv", "ab")
	now = now.Add(30 * time.Second) // a second story, within Keep
	story2 := now
	pl.Place(context.Background(), repo, "data/x.csv", "ab")
	if got := pl.unreadSince(repo, story2); len(got) == 0 {
		t.Errorf("a story within Keep took a placement built past user-a from the cache and names no unread source")
	}
}

// A scope's seed or chain not found while a source went unread is not kept as missing: the next story asks.
func TestAMissingSeedBehindAnUnreadSourceIsAskedAgain(t *testing.T) {
	asks := 0
	pl := NewPlacer(func(ctx context.Context, dir string, q map[string]string) ([]byte, error) {
		asks++
		return []byte(`{"query":"scope","unreadSources":[{"name":"user-a","code":"source.unreadable"}]}`), nil
	})
	now := time.Date(2026, 12, 9, 20, 0, 0, 0, time.UTC)
	pl.Now = func() time.Time { return now }
	srcs := [][2]string{{"self", "/repo"}}
	pl.sealOf(context.Background(), srcs, "sha256:s")
	pl.chainOf(context.Background(), "/repo", "sha256:s")
	first := asks
	now = now.Add(10 * time.Second)
	pl.sealOf(context.Background(), srcs, "sha256:s")
	pl.chainOf(context.Background(), "/repo", "sha256:s")
	if asks != 2*first {
		t.Errorf("asked %d then %d times: a miss behind an unread source was kept", first, asks-first)
	}
}
