package cli

import (
	"go/ast"
	"go/parser"
	"go/token"
	"strconv"
	"testing"
)

// The command line only parses, calls the Go API and prints (PRINCIPLES.md, principle 3). These
// files have been moved onto the Go API, so they must not grow the logic back: no kernel runner, no
// source kinds, no key generation, no file writing, no editing of the configuration. The list grows
// as the other commands move.
var thinFiles = []string{"scope.go", "keygen.go", "trust.go"}

var thinForbiddenImports = []string{
	"github.com/kton-protocol/kton-cockpit/internal/binaries",
	"github.com/kton-protocol/kton-cockpit/internal/source",
	"crypto/ed25519",
}

var thinForbiddenCalls = map[string]bool{
	"os.WriteFile": true, "os.MkdirAll": true, "os.RemoveAll": true,
	"config.EditFile": true, "config.Set": true, "config.Unset": true,
}

func TestCLI_ThinFilesDoNotHoldLogic(t *testing.T) {
	for _, f := range thinFiles {
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, f, nil, 0)
		if err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		for _, im := range file.Imports {
			path, _ := strconv.Unquote(im.Path.Value)
			for _, bad := range thinForbiddenImports {
				if path == bad {
					t.Errorf("%s imports %s: that is logic, and belongs in the Go API (PRINCIPLES.md, principle 3)", f, path)
				}
			}
		}
		ast.Inspect(file, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.SelectorExpr:
				if id, ok := x.X.(*ast.Ident); ok && thinForbiddenCalls[id.Name+"."+x.Sel.Name] {
					t.Errorf("%s: %s.%s at %s: file and configuration writes belong in the Go API", f, id.Name, x.Sel.Name, fset.Position(x.Pos()))
				}
			case *ast.Ident:
				if x.Name == "editConfig" {
					t.Errorf("%s: editConfig at %s: the config editor is config.EditFile, called from the Go API", f, fset.Position(x.Pos()))
				}
			}
			return true
		})
	}
}
