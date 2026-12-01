package cockpit

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kton.dev/plankton/core"
)

// A record's path is relative to the base its publish ran in; the bytes are found under that base by
// their hash, and only by their hash (qualification, workflow extract on a publish --base).
func TestReadRecorded_FindsAFileUnderTheBaseItWasPublishedIn(t *testing.T) {
	root := t.TempDir()
	write := func(rel, body string) {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("iq/dry2/S00/config-items.json", `{"a":1}`)
	write("other/S00/config-items.json", `{"a":2}`) // the same path, other bytes: never taken
	write("top.txt", "top")
	hash := core.HashBytes([]byte(`{"a":1}`))

	got, err := readRecorded(root, "S00/config-items.json", hash)
	if err != nil || string(got) != `{"a":1}` {
		t.Fatalf("want the bytes under the base, got %q, %v", got, err)
	}
	if got, err := readRecorded(root, "top.txt", core.HashBytes([]byte("top"))); err != nil || string(got) != "top" {
		t.Fatalf("want a file at the root as before, got %q, %v", got, err)
	}
	_, err = readRecorded(root, "S00/config-items.json", core.HashBytes([]byte("nowhere")))
	if err == nil || !strings.Contains(err.Error(), "--base") {
		t.Fatalf("want a refusal that names the base, got %v", err)
	}
	if _, err := readRecorded(root, "S00/config-items.json", core.HashBytes([]byte(`{"a":2}`))); err != nil {
		t.Fatalf("the other file is found by its own hash: %v", err)
	}
}
