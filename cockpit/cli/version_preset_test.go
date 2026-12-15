package cli

import (
	"encoding/json"
	"testing"
)

// versionPreset is version --json's preset and modules, from versionInfo with the build variables set as given.
func versionPreset(t *testing.T, preset, modules, revision string) (map[string]any, Build) {
	t.Helper()
	oldP, oldM, oldR := BuildPreset, BuildModules, BuildRevision
	BuildPreset, BuildModules, BuildRevision = preset, modules, revision
	t.Cleanup(func() { BuildPreset, BuildModules, BuildRevision = oldP, oldM, oldR })
	v := versionInfo()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	return m, v
}

// A generated main says its preset and the units it holds, sorted; a hand-written main (an embedder, this test
// binary) says neither, and features are what they were (SPEC §6, ADR-033 section 6).
func TestVersion_AGeneratedMainSaysItsPresetAndModules(t *testing.T) {
	m, _ := versionPreset(t, "", "", "")
	if _, ok := m["preset"]; ok {
		t.Errorf("a hand-written main says a preset: %v", m["preset"])
	}
	if _, ok := m["modules"]; ok {
		t.Errorf("a hand-written main lists modules: %v", m["modules"])
	}
	before := m["features"]

	m, v := versionPreset(t, "lanes", "local,git,container", "")
	if m["preset"] != "lanes" {
		t.Errorf("preset = %v, want lanes", m["preset"])
	}
	if got, _ := json.Marshal(m["modules"]); string(got) != `["container","git","local"]` {
		t.Errorf("modules = %s, want them sorted", got)
	}
	if a, b := mustJSON(t, before), mustJSON(t, m["features"]); a != b {
		t.Errorf("features changed with the preset: %s, then %s", a, b)
	}
	if v.Preset != "lanes" {
		t.Errorf("Build.Preset = %q", v.Preset)
	}
}

// A build generated outside the checkout has no vcs stamp; the revision it was generated from stands in, and
// +dirty says the checkout was modified (ADR-033 section 3).
func TestVersion_TheRevisionAGeneratedBuildWasMadeFrom(t *testing.T) {
	// A test binary has no vcs stamp of its own, as a build outside the checkout has none.
	_, v := versionPreset(t, "custom", "git", "0123abcd+dirty")
	if v.Revision != "0123abcd" || !v.Modified {
		t.Errorf("revision %q modified %v, want 0123abcd modified", v.Revision, v.Modified)
	}
	_, v = versionPreset(t, "custom", "git", "0123abcd")
	if v.Revision != "0123abcd" || v.Modified {
		t.Errorf("revision %q modified %v, want 0123abcd unmodified", v.Revision, v.Modified)
	}
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
