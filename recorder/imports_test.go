// Package recorder_test holds checks over the recorder module as a whole.
package recorder_test

import (
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// The recorder is a module of its own (refactor step 6) and reaches kton-cockpit only through
// cockpit/…. Go's internal/ rule goes by import path, and the recorder's path lies under
// kton-cockpit's, so the compiler would still let it import kton-cockpit/internal/…; this test does
// not. The copies' drift tests read kton-cockpit's internal/ files, they do not import them.
func TestNoKtonCockpitInternalImport(t *testing.T) {
	const forbidden = "github.com/kton-protocol/kton-cockpit/internal/"
	files := 0
	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if n := d.Name(); path != "." && (strings.HasPrefix(n, ".") || n == "testdata" || n == "node_modules") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") {
			return nil
		}
		f, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		files++
		for _, im := range f.Imports {
			if p, _ := strconv.Unquote(im.Path.Value); strings.HasPrefix(p, forbidden) {
				t.Errorf("%s imports %s: use cockpit/… or a copy under recorder/internal/", path, p)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if files < 50 {
		t.Fatalf("looked at only %d Go files: is the test run from recorder/?", files)
	}
}
