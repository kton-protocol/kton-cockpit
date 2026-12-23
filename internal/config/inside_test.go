package config

import "testing"

// A path relative to a folder stays in it unless it climbs out, with either platform's separator: on Windows
// filepath.Rel gives "..\keys" for a sibling, and keygen refused every key folder there (v0.5.45).
func TestRelInside_EitherSeparator(t *testing.T) {
	for _, c := range []struct {
		rel  string
		sep  byte
		want bool
	}{
		{".", '/', true}, {"keys", '/', true}, {"a/b", '/', true}, {"..keys", '/', true},
		{"..", '/', false}, {"../keys", '/', false}, {"../../x", '/', false},
		{".", '\\', true}, {`keys`, '\\', true}, {`a\b`, '\\', true}, {`..keys`, '\\', true},
		{"..", '\\', false}, {`..\keys`, '\\', false}, {`..\..\x`, '\\', false},
	} {
		if got := relInside(c.rel, c.sep); got != c.want {
			t.Errorf("relInside(%q, %q) = %v, want %v", c.rel, c.sep, got, c.want)
		}
	}
}
