//go:build unix

package indexmod

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
)

// The flush a command line ask leaves behind is its own process: in a session of its own, with nothing of the
// ask's input or output, so a caller that waits for the ask to end and its output to close (a script, the
// extension's execFile, scale.py) does not wait for it; it flushes the index the build wrote, read in the build's
// repository.
func TestIndexFlush_TheCommandAnAskLeavesIsDetached(t *testing.T) {
	cmd := flushCommand("/bin/cockpit", "/idx", "/repo")
	if !slices.Equal(cmd.Args, []string{"/bin/cockpit", "index", "flush"}) || cmd.Dir != "/repo" {
		t.Fatalf("want `cockpit index flush` in the repository: %v in %q", cmd.Args, cmd.Dir)
	}
	if cmd.SysProcAttr == nil || !cmd.SysProcAttr.Setsid {
		t.Fatal("want the flush in a session of its own")
	}
	if cmd.Stdin != nil || cmd.Stdout != nil || cmd.Stderr != nil {
		t.Fatal("want none of the ask's input or output passed on")
	}
	if cmd.Env[len(cmd.Env)-1] != "COCKPIT_INDEX_DIR=/idx" {
		t.Fatalf("want the index directory the build wrote, last in the environment: %v", cmd.Env[len(cmd.Env)-1])
	}
}

// `cockpit index flush` in a repository whose index is not oxigraph does nothing.
func TestIndexFlush_DoesNothingWithoutAnOxigraphIndex(t *testing.T) {
	r := testrepo.New(t)
	dir := t.TempDir()
	t.Setenv("COCKPIT_INDEX_DIR", dir)
	t.Chdir(r.Root)
	if err := runIndexFlush(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "idleflush.lock")); err == nil {
		t.Fatal("want no wait for an idle index where index.kind is not oxigraph")
	}
}
