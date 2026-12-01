package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Setting one value leaves every other key where it was, including one this build does not know.
func TestEditConfig_KeepsWhatItDoesNotSet(t *testing.T) {
	p := filepath.Join(t.TempDir(), "cockpit.config.json")
	mustEdit(t, os.WriteFile(p, []byte(`{"zeta":1,"trust":{"tiers":{"peer":["a.pub"]},"x-note":"mine"},"alpha":{"b":true}}`), 0o644))
	mustEdit(t, EditFile(p, Set([]string{"trust", "tiers", "self"}, []string{"s.pub"}), Set([]string{"execution", "image"}, "oci://i@sha256:00")))
	b, _ := os.ReadFile(p)
	got := strings.Join(strings.Fields(string(b)), "")
	want := `{"zeta":1,"trust":{"tiers":{"peer":["a.pub"],"self":["s.pub"]},"x-note":"mine"},"alpha":{"b":true},"execution":{"image":"oci://i@sha256:00"}}`
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// An existing member is replaced in place, not appended a second time.
func TestEditConfig_ReplacesInPlace(t *testing.T) {
	p := filepath.Join(t.TempDir(), "cockpit.config.json")
	mustEdit(t, os.WriteFile(p, []byte(`{"identity":{"session_id":"session-1"},"z":0}`), 0o644))
	mustEdit(t, EditFile(p, Set([]string{"identity"}, map[string]string{"session_id": "alice"})))
	b, _ := os.ReadFile(p)
	if got := strings.Join(strings.Fields(string(b)), ""); got != `{"identity":{"session_id":"alice"},"z":0}` {
		t.Errorf("got %s", got)
	}
}

func mustEdit(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// Unset removes one member and leaves the rest, in their order; a path that is not there changes nothing.
func TestEditFile_UnsetRemovesOneMember(t *testing.T) {
	p := filepath.Join(t.TempDir(), "cockpit.config.json")
	mustEdit(t, os.WriteFile(p, []byte(`{"a":1,"b":{"c":2,"d":3},"e":4}`), 0o644))
	mustEdit(t, EditFile(p, Unset([]string{"b", "c"}), Unset([]string{"nothing", "here"})))
	b, _ := os.ReadFile(p)
	if got := strings.Join(strings.Fields(string(b)), ""); got != `{"a":1,"b":{"d":3},"e":4}` {
		t.Errorf("got %s", got)
	}
}

// GetPath reads a nested member as the document holds it.
func TestGetPath(t *testing.T) {
	doc := []byte(`{"a":{"b":[1,2]},"c":true}`)
	if v, ok := GetPath(doc, []string{"a", "b"}); !ok || string(v) != "[1,2]" {
		t.Errorf("a.b: %s %v", v, ok)
	}
	if _, ok := GetPath(doc, []string{"a", "x"}); ok {
		t.Error("a.x should not be there")
	}
}

// A file that is not a JSON object, or a missing one, is an error and is not rewritten.
func TestEditFile_RefusesWhatIsNotAnObject(t *testing.T) {
	p := filepath.Join(t.TempDir(), "cockpit.config.json")
	mustEdit(t, os.WriteFile(p, []byte(`[1]`), 0o644))
	if err := EditFile(p, Set([]string{"a"}, 1)); err == nil {
		t.Error("an array was edited")
	}
	if b, _ := os.ReadFile(p); string(b) != `[1]` {
		t.Errorf("file changed: %s", b)
	}
	if err := EditFile(filepath.Join(t.TempDir(), "none.json"), Set([]string{"a"}, 1)); err == nil {
		t.Error("a missing file was edited")
	}
}
