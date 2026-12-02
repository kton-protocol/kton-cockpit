package dirfiles

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

// This package is a copy of kton-cockpit's internal/dirfiles (refactor step 6). As long as both exist in this
// checkout, they must not drift: everything below the package comment is the same (kton-review on #317).
func TestTheCopyEqualsKtonCockpits(t *testing.T) {
	for _, f := range []string{"dirfiles.go", "dirfiles_test.go"} {
		orig, err := os.ReadFile(filepath.Join("..", "..", "..", "internal", "dirfiles", f))
		if os.IsNotExist(err) {
			t.Skipf("kton-cockpit's internal/dirfiles/%s is gone: this copy stands alone", f)
		}
		if err != nil {
			t.Fatal(err)
		}
		mine, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		// The copy's own test imports the copy.
		mine = bytes.ReplaceAll(mine, []byte("kton-cockpit/recorder/internal/"), []byte("kton-cockpit/internal/"))
		if !bytes.Equal(body(orig), body(mine)) {
			t.Errorf("%s differs from kton-cockpit's internal/dirfiles/%s below the package comment; bring them in step", f, f)
		}
	}
}

// body is a Go file from its package clause on.
func body(b []byte) []byte {
	if i := bytes.Index(b, []byte("\npackage ")); i >= 0 {
		return b[i:]
	}
	return b
}
