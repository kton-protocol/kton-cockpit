package cockpit

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/kton-protocol/kton-cockpit/cockpit/source"
	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
	"github.com/kton-protocol/kton-cockpit/internal/binaries"
)

// The feed reads the sources' clones in place: while it reads them, a pull (which resets them) waits
// (kton-review, follow-up on #328). Without the shared hold the hook never runs and the test fails.
func TestFeed_APullWaitsForTheFeed(t *testing.T) {
	theirs := testrepo.New(t)
	tc := theirs.Config(t)
	cfg := testrepo.New(t).Config(t)
	var spec source.Spec
	b, _ := json.Marshal(map[string]string{"name": "theirs", "kind": "dir", "path": tc.RepoRoot})
	if err := json.Unmarshal(b, &spec); err != nil {
		t.Fatal(err)
	}
	cfg.Raw.Federation.Sources = []source.Spec{spec}
	if _, err := binaries.Inputs(context.Background(), cfg); err != nil {
		t.Fatal(err)
	}
	inside, release := make(chan struct{}), make(chan struct{})
	binaries.SourcesHeld = func() { close(inside); <-release }
	defer func() { binaries.SourcesHeld = nil }()
	done := make(chan error, 1)
	go func() { _, err := askFeed(context.Background(), cfg, AskRequest{Query: "feed"}); done <- err }()
	select {
	case <-inside:
	case <-time.After(30 * time.Second):
		t.Fatal("the feed never held the sources")
	}
	binaries.SourcesHeld = nil
	pulled := make(chan func(), 1)
	go func() {
		unlock, err := binaries.LockSources(cfg)
		if err != nil {
			t.Error(err)
			unlock = func() {}
		}
		pulled <- unlock
	}()
	select {
	case <-pulled:
		t.Fatal("a pull went ahead while the feed had the sources open")
	case <-time.After(300 * time.Millisecond):
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	(<-pulled)()
}
