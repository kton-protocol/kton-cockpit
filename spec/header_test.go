package spec_test

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

// The SPEC's header names the cockpit release it describes. A release adds a `## vX.Y.Z` heading to the
// CHANGELOG; the header must name the newest one, or the document claims to describe a release it does not.
func TestSpec_TheHeaderNamesTheNewestRelease(t *testing.T) {
	root := repoRoot(t)
	spec, err := os.ReadFile(filepath.Join(root, "spec", "SPEC.md"))
	if err != nil {
		t.Fatal(err)
	}
	changelog, err := os.ReadFile(filepath.Join(root, "CHANGELOG.md"))
	if err != nil {
		t.Fatal(err)
	}
	header := regexp.MustCompile(`(?m)^### Cockpit release: (v\d+\.\d+\.\d+)$`).FindSubmatch(spec)
	if header == nil {
		t.Fatal("spec/SPEC.md has no `### Cockpit release: vX.Y.Z` header line")
	}
	newest := regexp.MustCompile(`(?m)^## (v\d+\.\d+\.\d+)\b`).FindSubmatch(changelog)
	if newest == nil {
		t.Fatal("CHANGELOG.md has no `## vX.Y.Z` release heading")
	}
	if string(header[1]) != string(newest[1]) {
		t.Fatalf("spec/SPEC.md names release %s, but the newest release in CHANGELOG.md is %s: "+
			"set the header to the release when you cut it", header[1], newest[1])
	}
}
