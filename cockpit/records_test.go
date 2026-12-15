package cockpit

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"kton.dev/plankton/core"
)

// A blob whose bytes are not what its name says is never sent, and is named (kton-review N1 on #672).
func TestCopyRecordBlobs_ABlobWhoseBytesAreNotItsNameIsNotCopied(t *testing.T) {
	blobs, dir := t.TempDir(), t.TempDir()
	h := strings.TrimPrefix(core.HashBytes([]byte("the real bytes\n")), "sha256:")
	if err := os.MkdirAll(filepath.Join(blobs, h[:2]), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(blobs, h[:2], h), []byte("other bytes\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	added, skipped, err := CopyRecordBlobs(blobs, dir, &core.Foton{Outputs: []core.FileRef{{Path: "result.json", Hash: "sha256:" + h}}})
	if err != nil || added || !slices.Equal(skipped, []string{"sha256:" + h}) {
		t.Fatalf("added %v skipped %v err %v", added, skipped, err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".kton", "blobs", h[:2], h)); err == nil {
		t.Fatal("the planted bytes were copied")
	}
}
