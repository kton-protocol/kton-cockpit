package filestamp

import (
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Without a change time (Windows) a same-size rewrite with the modification time set back keeps the
// stamp, so no stamp is sound there and a cache checks every time (kton-review F1 on #323).
func TestFilestamp_WithoutAChangeTimeNothingIsSound(t *testing.T) {
	dir := t.TempDir()
	f := filepath.Join(dir, "a.pub")
	if err := os.WriteFile(f, []byte("aaaa"), 0o600); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(f, old, old); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(dir, old, old); err != nil {
		t.Fatal(err)
	}
	saved := changeTime
	changeTime = func(fs.FileInfo) int64 { return 0 }
	t.Cleanup(func() { changeTime = saved })
	st, err := Stat(f)
	if err != nil {
		t.Fatal(err)
	}
	if st.Sound() {
		t.Fatalf("a stamp without a change time is sound: %+v", st)
	}
	if _, ok := Tree(dir); ok {
		t.Fatal("Tree stamped a directory whose files have no change time")
	}
}
