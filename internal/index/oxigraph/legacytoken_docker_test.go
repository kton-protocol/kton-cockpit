//go:build docker

package oxigraph_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
	"github.com/kton-protocol/kton-cockpit/internal/index/oxigraph"
)

// A start removes the token file a v0.5.17 cockpit left in the index directory and mounts nothing in its place.
func TestOxigraph_AStartRemovesTheTokenFileOfV0517(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	t.Setenv("COCKPIT_INDEX_DIR", dir)
	os.WriteFile(filepath.Join(dir, "token"), []byte("0123\n"), 0o600)
	cfg := indexed(t, testrepo.New(t))
	if _, err := oxigraph.Ensure(ctx, cfg); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { oxigraph.Stop(context.Background(), cfg) })
	if _, err := os.Stat(filepath.Join(dir, "token")); !os.IsNotExist(err) {
		t.Fatalf("the token file is still there: %v", err)
	}
	_, l, _ := oxigraph.Running(ctx)
	if l == nil {
		t.Fatal("no daemon")
	}
	out, _ := exec.Command(cfg.Raw.Execution.EngineOrDefault(), "inspect", "--format", "{{json .Mounts}} {{json .Config.Env}}", l.Container).Output()
	if strings.Contains(string(out), "token") {
		t.Fatalf("the daemon still gets a token: %s", out)
	}
}
