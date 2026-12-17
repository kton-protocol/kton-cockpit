//go:build !windows

package cockpit

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"kton.dev/plankton/core"

	"github.com/kton-protocol/kton-cockpit/cockpit/backend"
)

// A FIFO where a relative locator resolves is passed over at once: opening it would wait for a writer that never
// comes, and a fetch has no deadline (kton-review on #815).
func TestFetchVerified_AFIFOUnderTheRootIsPassedOverAtOnce(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "data"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(filepath.Join(root, "data", "in.csv"), 0o644); err != nil {
		t.Skipf("no FIFO here: %v", err)
	}
	p, ok := backend.ResolveInTree(root, "./data/in.csv")
	if !ok {
		t.Fatal("the locator does not resolve")
	}
	done := make(chan error, 1)
	go func() {
		_, _, err := FetchVerified(context.Background(), core.HashBytes([]byte(fetchIn)), []string{backend.FileURL(p)})
		done <- err
	}()
	select {
	case err := <-done:
		if refusalCode(err) != "fetch.unverified" || !strings.Contains(err.Error(), "no locator yields the recorded bytes") ||
			!strings.Contains(err.Error(), "not a regular file") {
			t.Errorf("a FIFO: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the fetch waits on the FIFO")
	}
}
