package fetchmod

import (
	"testing"

	ntemplate "kton.dev/nekton/template"
)

// setOf builds a template set from template JSON, by name.
func setOf(t *testing.T, templates map[string]string) ntemplate.Set {
	t.Helper()
	raw := map[string][]byte{}
	for n, b := range templates {
		raw[n] = []byte(b)
	}
	set, err := ntemplate.New(raw, nil)
	if err != nil {
		t.Fatal(err)
	}
	return set
}

// TestFetch_AHashWithAStrayNewlineIsTheSameHash: a hash pasted with surrounding whitespace, a trailing newline
// from a file or a pipe, is the hash it spells, not a different one that matches nothing.
func TestFetch_AHashWithAStrayNewlineIsTheSameHash(t *testing.T) {
	want := "sha256:" + "ab" + "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcd"
	for _, in := range []string{want + "\n", "  " + want + "\t", "\n" + want[len("sha256:"):] + "\n"} {
		if got := normalizeHash(in); got != want {
			t.Errorf("normalizeHash(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestFetch_AURLFieldOfTypeFileIsNoLocation: a `file` field carries bytes (signed as their hash), not a place to
// fetch from, so a template whose `url` field is a file describes no location.
func TestFetch_AURLFieldOfTypeFileIsNoLocation(t *testing.T) {
	set := setOf(t, map[string]string{
		"attached": `{"name": "attached", "predicate": "https://example.org/v/attached", "fields": {"url": {"type": "file"}}}`,
	})
	if _, ok := set.Get("attached"); !ok {
		t.Fatalf("the premise is gone: the template was not loaded (refused: %v)", set.Refused())
	}
	if got := locationTemplates(set); len(got) != 0 {
		t.Fatalf("a url field of type file was read as a location: %+v", got)
	}
}

// TestFetch_ASeedTemplateIsNoLocation: a scope-genesis template produces a SEED, not a claim, so it says nowhere
// where bytes are, whatever fields it declares.
func TestFetch_ASeedTemplateIsNoLocation(t *testing.T) {
	set := setOf(t, map[string]string{
		"opens": `{"name": "opens", "kind": "scope-genesis", "predicate": "https://example.org/v/opens", "fields": {"url": {"type": "string"}}}`,
	})
	tm, ok := set.Get("opens")
	if !ok || !tm.IsSeed() {
		t.Fatalf("the premise is gone: no seed template was loaded (refused: %v)", set.Refused())
	}
	if got := locationTemplates(set); len(got) != 0 {
		t.Fatalf("a seed template was read as a location: %+v", got)
	}
}
