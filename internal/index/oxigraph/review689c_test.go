package oxigraph

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/kton-protocol/kton-cockpit/internal/flock"
)

// kton-review #689 (Y4): a flush may restart the daemon under the caller's own build, which has nothing in
// flight while it asks, but not while another build of this same process runs (a second ask in the one
// cockpit server): that build's requests would be dropped.
func TestReview689_NoRestartWhileAnotherBuildOfThisProcessRuns(t *testing.T) {
	dir := t.TempDir()
	d := &Daemon{Dir: dir}
	mine := markBuilding(dir, "view-a", "repo")
	defer mine.done()
	unlock, ok := d.claimIdle(context.Background())
	if !ok {
		t.Fatal("with only the caller's own build running, the daemon is idle to it")
	}
	unlock()
	other := markBuilding(dir, "view-b", "repo")
	defer other.done()
	if unlock, ok := d.claimIdle(context.Background()); ok {
		unlock()
		t.Fatal("a second build of this process runs: the daemon is in use and must not be restarted")
	}
}

// kton-review #689 (Y3): a build of another process (another cockpit asking the same index) keeps the daemon
// in use, whatever this process runs.
func TestReview689_NoRestartWhileAnotherProcessBuilds(t *testing.T) {
	dir := t.TempDir()
	d := &Daemon{Dir: dir}
	if err := os.MkdirAll(buildingDir(dir), 0o755); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(buildingDir(dir), "view-x-1.json")
	b, _ := json.Marshal(Building{Slot: "view-x", Repo: "repo", Since: time.Now().UTC(), Phase: "writing the view", PID: os.Getpid() + 1})
	if err := os.WriteFile(p, b, 0o644); err != nil {
		t.Fatal(err)
	}
	held, err := flock.Lock(lockOf(p)) // the other process's build holds its marker's lock
	if err != nil {
		t.Fatal(err)
	}
	defer held()
	if unlock, ok := d.claimIdle(context.Background()); ok {
		unlock()
		t.Fatal("another process builds a view: the daemon is in use and must not be restarted")
	}
}
