package backend

import (
	"path/filepath"
	"slices"
	"testing"
)

// The relative form: "./" and the path percent-encoded, so a '#', '%', '?', space or a ':' in the first segment
// reads back as itself and never as a fragment, a query or a scheme; and it sorts before every absolute locator.
func TestInTree_IsTheEscapedPathBelowTheRoot(t *testing.T) {
	for p, want := range map[string]string{
		"out/result.txt":  "./out/result.txt",
		"a b/c#1%?.csv":   "./a%20b/c%231%25%3F.csv",
		"c:d/e.txt":       "./c:d/e.txt",
		"/lead/slash.txt": "./lead/slash.txt",
	} {
		got := InTree(p)
		if got != want {
			t.Errorf("InTree(%q) = %q, want %q", p, got, want)
		}
		if !IsInTree(got) {
			t.Errorf("InTree(%q) = %q does not read as relative", p, got)
		}
		root := t.TempDir()
		if r, ok := ResolveInTree(root, got); !ok || r != filepath.Join(root, filepath.FromSlash(trimLead(filepath.ToSlash(p)))) {
			t.Errorf("ResolveInTree(%q) = %q %v: not where it was written", got, r, ok)
		}
	}
	uris := []string{"https://raw.githubusercontent.com/o/n/0/a", "git+file:///tmp/x.git@0#a", InTree("zz/a"), "file:///a"}
	slices.Sort(uris)
	if uris[0] != InTree("zz/a") {
		t.Errorf("the relative locator does not sort first: %v", uris)
	}
}

func trimLead(p string) string {
	for len(p) > 0 && p[0] == '/' {
		p = p[1:]
	}
	return p
}

// Only a relative reference that stays inside the root resolves: no scheme, no authority, no absolute path, no
// query or fragment, nothing that leaves the root once cleaned (escaped or not), and never against no root.
func TestResolveInTree_OnlyInsideTheRoot(t *testing.T) {
	root := t.TempDir()
	for uri, want := range map[string]string{
		"./out/result.txt":             "out/result.txt",
		"out/result.txt":               "out/result.txt",
		"./a/../b.txt":                 "b.txt",
		"./a%20b/c%23d.csv":            "a b/c#d.csv",
		"./c:d/e.txt":                  "c:d/e.txt",
		"../x":                         "",
		"./a/../../x":                  "",
		"./%2e%2e/x":                   "",
		".":                            "",
		"./":                           "",
		"":                             "",
		"/etc/passwd":                  "",
		`\\host\share\x`:               "",
		"//host/x":                     "",
		"file:///etc/passwd":           "",
		"git+file:///tmp/x.git@0123#a": "",
		"https://example.test/a":       "",
		"./a?x=1":                      "",
		"./a#frag":                     "",
		"./%zz":                        "",
	} {
		got, ok := ResolveInTree(root, uri)
		if want == "" {
			if ok {
				t.Errorf("ResolveInTree(%q) = %q, want nothing", uri, got)
			}
			continue
		}
		if !ok || got != filepath.Join(root, filepath.FromSlash(want)) {
			t.Errorf("ResolveInTree(%q) = %q %v, want %s under the root", uri, got, ok, want)
		}
	}
	if got, ok := ResolveInTree("", "./out/result.txt"); ok {
		t.Errorf("resolved against no root: %q", got)
	}
	// Relative is what has neither a scheme nor a leading slash: an absolute path is no relative locator, even
	// where no root would resolve it.
	for uri, want := range map[string]bool{"./a": true, "a/b": true, "c:d": false, "/etc/passwd": false, "//host/x": false,
		`\host\x`: false, `\x`: false, "file:///a": false, "": false} {
		if got := IsInTree(uri); got != want {
			t.Errorf("IsInTree(%q) = %v, want %v", uri, got, want)
		}
	}
}

// A file: URL of a local path reads back as that path; any other URL, or one naming a host, is no local file.
func TestFileURL_ReadsBackAsThePath(t *testing.T) {
	p := filepath.Join(t.TempDir(), "a b#1", "c%d.csv")
	u := FileURL(p)
	if got, ok := FilePath(u); !ok || got != p {
		t.Errorf("FilePath(FileURL(%q)) = %q %v (via %s)", p, got, ok, u)
	}
	if got, ok := FilePath("file://localhost/tmp/x"); !ok || got != filepath.FromSlash("/tmp/x") {
		t.Errorf("localhost: %q %v", got, ok)
	}
	for _, u := range []string{"file://elsewhere/tmp/x", "https://example.test/x", "./x", "file:///tmp/x?q", "file:///tmp/x#f", "git+file:///tmp/x.git@0#a"} {
		if got, ok := FilePath(u); ok {
			t.Errorf("FilePath(%q) = %q, want no local file", u, got)
		}
	}
}
