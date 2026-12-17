package buildgen

import (
	"slices"
	"strings"
	"testing"
)

// The catalog names the configuration sections and verbs each unit owns, each once, a verb under its unit's
// name (ADR-033 section 1.2), so a binary can tell a section of a module it does not link from a typo.
func TestCatalog_SectionsAndVerbsHaveOneOwner(t *testing.T) {
	ok := `{"go":"1.25.0","modules":{"github.com/kton-protocol/kton-cockpit":""},
	  "units":{"git":{"path":"github.com/kton-protocol/kton-cockpit/cockpit/backend/git","port":"backend","sections":["a"],"verbs":["git.go"]},
	           "local":{"path":"github.com/kton-protocol/kton-cockpit/cockpit/backend/local","port":"backend","sections":["b"]}},
	  "presets":{"minimal":["git"]}}`
	c, err := Parse([]byte(ok))
	if err != nil {
		t.Fatalf("a good catalog: %v", err)
	}
	if u, found := c.SectionOwner("b"); !found || u.Name != "local" {
		t.Errorf("owner of b: %v %v", u.Name, found)
	}
	if u, found := c.VerbOwner("git.go"); !found || u.Name != "git" {
		t.Errorf("owner of git.go: %v %v", u.Name, found)
	}
	if _, found := c.SectionOwner("c"); found {
		t.Errorf("an unlisted section has an owner")
	}
	for name, bad := range map[string]string{
		"section twice":   strings.Replace(ok, `"sections":["b"]`, `"sections":["a"]`, 1),
		"verb unprefixed": strings.Replace(ok, `"verbs":["git.go"]`, `"verbs":["local.go"]`, 1),
		"verb twice":      strings.Replace(ok, `"sections":["b"]`, `"sections":["b"],"verbs":["git.go"]`, 1),
	} {
		if _, err := Parse([]byte(bad)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// module.absent's reason names the module, the presets that hold it (needs included) and the build that adds
// it (ADR-033 section 7, SPEC §8.1).
func TestNotInThisBuild_NamesThePresetsAndTheBuild(t *testing.T) {
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if got := c.PresetsHolding("vocab"); !slices.Equal(got, []string{"recorder", "lanes", "full"}) {
		t.Errorf("presets holding vocab = %v (lanes holds it as listen's need)", got)
	}
	if got := c.PresetsHolding("git"); !slices.Equal(got, []string{"minimal", "recorder", "lanes", "full"}) {
		t.Errorf("presets holding git = %v", got)
	}
	if got := c.PresetsHolding("ray"); len(got) != 0 {
		t.Errorf("presets holding ray = %v", got)
	}
	r := NotInThisBuild("listen")
	for _, want := range []string{"module listen is not in this build", "the presets lanes, full hold it", "cockpit build --with listen"} {
		if !strings.Contains(r, want) {
			t.Errorf("reason %q lacks %q", r, want)
		}
	}
	if r := NotInThisBuild("ray"); !strings.Contains(r, "no build can hold it yet") || strings.Contains(r, "--with") {
		t.Errorf("ray: %q", r)
	}
}
