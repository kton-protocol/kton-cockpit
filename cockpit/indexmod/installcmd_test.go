package indexmod

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/internal/index/oxibin"
)

// `cockpit index install --from` with a file that is not the pinned binary refuses it, says what to do, places
// nothing and fetches nothing (the file is read only).
func TestIndexInstall_AWrongFileIsRefused(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	t.Setenv("LocalAppData", t.TempDir())
	if _, err := oxibin.Here(); err != nil {
		t.Skipf("no pin for this platform: %v", err)
	}
	wrong := filepath.Join(t.TempDir(), "oxigraph")
	os.WriteFile(wrong, []byte("not oxigraph"), 0o755)
	err := runIndexInstall(context.Background(), []string{"--from", wrong})
	var mm *oxibin.MismatchError
	if !errors.As(err, &mm) || !strings.Contains(err.Error(), "SHA256SUMS") {
		t.Fatalf("want the mismatch refused, got %v", err)
	}
	if _, _, err := oxibin.Installed(); !errors.Is(err, oxibin.ErrNotInstalled) {
		t.Fatalf("something was placed: %v", err)
	}
	if err := runIndexInstall(context.Background(), []string{"--from"}); err == nil || !strings.Contains(err.Error(), "usage") {
		t.Fatalf("--from without a file: %v", err)
	}
}
