package workflowmod

import (
	"strings"
	"testing"
	"unicode"
)

// kton-review round 11 G2: what an installed package says about itself is printed to a terminal.
func TestFormatInstall_EscapesTextFromThePackage(t *testing.T) {
	out := FormatInstall(&InstallResult{Name: "ev\x1b[2Jil", Label: "v1\u202e", Dir: ".kton/packages/x\nforged line",
		Package: "p\x1b[31m", Profile: "https://kton.dev/profile/templates", Seal: "sha256:" + strings.Repeat("a", 64),
		Head: "sha256:" + strings.Repeat("b", 64), Scope: "sha256:" + strings.Repeat("c", 64), Note: "n\u2028m"})
	for _, r := range out {
		if r != '\n' && !unicode.IsGraphic(r) {
			t.Fatalf("a raw %U in the install report:\n%q", r, out)
		}
	}
	for _, want := range []string{`ev\x1b[2Jil`, `v1\u202e`, `x\nforged line`, `n\u2028m`} {
		if !strings.Contains(out, want) {
			t.Errorf("the escaped form %q is not visible:\n%s", want, out)
		}
	}
}
