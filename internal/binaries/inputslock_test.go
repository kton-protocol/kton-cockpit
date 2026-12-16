package binaries_test

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kton-protocol/kton-cockpit/cockpit/source"
	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
	"github.com/kton-protocol/kton-cockpit/internal/binaries"
	"github.com/kton-protocol/kton-cockpit/internal/config"
)

// gitSource is a git repository holding an empty registry layout, as a federation source of a repository.
func gitSource(t *testing.T, name string) source.Spec {
	t.Helper()
	work := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		if out, err := exec.Command("git", append([]string{"-C", work, "-c", "user.name=t", "-c", "user.email=t@t"}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run("init", "-q", "-b", "main")
	for _, d := range []string{".kton/plankton", ".kton/nekton"} {
		if err := os.MkdirAll(filepath.Join(work, d), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(work, d, ".keep"), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	run("add", "-A")
	run("commit", "-qm", "x")
	b, _ := json.Marshal(map[string]string{"name": name, "remote": work, "branch": "main"})
	var s source.Spec
	if err := json.Unmarshal(b, &s); err != nil {
		t.Fatal(err)
	}
	return s
}

func inputsIn(ctx context.Context, cfg *config.Config) <-chan error {
	done := make(chan error, 1)
	go func() { _, err := binaries.Inputs(ctx, cfg); done <- err }()
	return done
}

// The window's four asks at once on one repository queued at fetch.lock, each read taking it exclusively though
// the clone was there and nothing was fetched (ai1, 16.12.). Two reads of a cache that
// holds every source hold the sources' lock at once; a fetch (a first clone, a source not cloned yet) still
// takes it alone, and waits for the readers.
func TestInputs_ReadsOfAClonedSourceShareTheLockAndAFetchExcludes(t *testing.T) {
	ctx := context.Background()
	own := testrepo.New(t)
	cfg := own.Config(t)
	cfg.Raw.Federation.Sources = []source.Spec{gitSource(t, "hub")}

	var exclusive atomic.Int64
	binaries.InputsExclusive = func() { exclusive.Add(1) }
	t.Cleanup(func() { binaries.InputsExclusive, binaries.InputsShared = nil, nil })

	// The first read clones: exclusively.
	ins, err := binaries.Inputs(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if exclusive.Load() != 1 || len(ins) != 2 {
		t.Fatalf("the first read: %d exclusive takes, %d inputs; want 1 and 2", exclusive.Load(), len(ins))
	}

	// Two reads of the clone: both inside at once.
	var in atomic.Int64
	both := make(chan struct{})
	binaries.InputsShared = func() {
		if in.Add(1) == 2 {
			close(both)
		}
		select {
		case <-both:
		case <-time.After(10 * time.Second):
		}
	}
	a, b := inputsIn(ctx, cfg), inputsIn(ctx, cfg)
	select {
	case <-both:
	case <-time.After(10 * time.Second):
		t.Fatal("two reads of a cloned source never held the sources' lock at once: they queue")
	}
	for _, c := range []<-chan error{a, b} {
		if err := <-c; err != nil {
			t.Fatal(err)
		}
	}
	if exclusive.Load() != 1 {
		t.Errorf("a read of the clone took the lock exclusively (%d takes)", exclusive.Load())
	}
	binaries.InputsShared = nil

	// A reader holds the sources; a read of the clone goes ahead, a read that has to clone a new source waits.
	release, err := binaries.ReadSources(cfg)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-inputsIn(ctx, cfg):
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		release()
		t.Fatal("a read of the clone waited for another reader")
	}
	cfg.Raw.Federation.Sources = append(cfg.Raw.Federation.Sources, gitSource(t, "second"))
	fetch := inputsIn(ctx, cfg)
	select {
	case err := <-fetch:
		release()
		t.Fatalf("a read that clones went ahead while another reader held the sources (%v)", err)
	case <-time.After(300 * time.Millisecond):
	}
	release()
	if err := <-fetch; err != nil {
		t.Fatal(err)
	}
	if exclusive.Load() != 2 {
		t.Errorf("the clone of the new source: %d exclusive takes, want 2", exclusive.Load())
	}

	// And a fetch under way holds every read off.
	unlock, err := binaries.LockSources(cfg)
	if err != nil {
		t.Fatal(err)
	}
	read := inputsIn(ctx, cfg)
	select {
	case <-read:
		unlock()
		t.Fatal("a read went ahead while a fetch held the sources")
	case <-time.After(300 * time.Millisecond):
	}
	unlock()
	if err := <-read; err != nil {
		t.Fatal(err)
	}
}
