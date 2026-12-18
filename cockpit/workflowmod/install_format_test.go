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

// A verticle brings templates and queries as a templates package does, and claims.allowedPackages admits it the same
// way, so its install report says whether it is allowed too (threads@1 printed no allowed line, cockpit-runtime's
// fresh container, 18.12.). A workflow package brings no vocabulary of its own and says nothing about it.
func TestFormatInstall_SaysAllowedForEveryPackageThatBringsVocabulary(t *testing.T) {
	id := "sha256:" + strings.Repeat("a", 64)
	for _, c := range []struct {
		profile          string
		allowed, now     bool
		want, wantAbsent string
	}{
		{"https://kton.dev/profile/templates", true, true, "allowed   yes, added to claims.allowedPackages", ""},
		{"https://kton.dev/profile/verticle", true, true, "allowed   yes, added to claims.allowedPackages", ""},
		{"https://kton.dev/profile/verticle", true, false, "allowed   yes — its templates", ""},
		{"https://kton.dev/profile/verticle", false, false, "allowed   no — its templates and queries are not in use", ""},
		{"https://kton.dev/profile/workflow", false, false, "", "allowed"},
	} {
		out := FormatInstall(&InstallResult{Name: "p", Label: "1", Dir: ".kton/packages/p@1", Package: id, Profile: c.profile,
			Seal: id, Head: id, Scope: id, Allowed: c.allowed, AllowedNow: c.now})
		if c.want != "" && !strings.Contains(out, c.want) {
			t.Errorf("%s allowed=%v now=%v: want %q in\n%s", c.profile, c.allowed, c.now, c.want, out)
		}
		if c.wantAbsent != "" && strings.Contains(out, c.wantAbsent) {
			t.Errorf("%s: want no %q in\n%s", c.profile, c.wantAbsent, out)
		}
	}
}
