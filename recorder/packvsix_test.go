package recorder_test

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// The extension's VSIX is byte-reproducible: packing the same source twice, with every file touched in between,
// gives the same bytes, so a VSIX rebuilt from the commit can be compared with the one shipped.
func TestTheVSIXIsByteReproducible(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("pack.py needs python3")
	}
	dir := filepath.Join(t.TempDir(), "positron")
	if err := os.CopyFS(dir, os.DirFS("positron")); err != nil {
		t.Fatal(err)
	}
	pack := func() []byte {
		t.Helper()
		out, err := exec.Command("python3", "-I", filepath.Join(dir, "pack.py")).Output()
		if err != nil {
			t.Fatalf("pack.py: %v", err)
		}
		b, err := os.ReadFile(string(bytes.TrimSpace(out)))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	first := pack()
	later := time.Now().Add(time.Hour)
	if err := filepath.WalkDir(dir, func(p string, _ os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		return os.Chtimes(p, later, later)
	}); err != nil {
		t.Fatal(err)
	}
	if second := pack(); !bytes.Equal(first, second) {
		t.Errorf("the VSIX differs after a touch (%d and %d bytes): a file's time goes into it", len(first), len(second))
	}
}
