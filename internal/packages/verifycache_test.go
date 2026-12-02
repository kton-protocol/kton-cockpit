package packages

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/gitmick/ktonpkg/scope"

	"github.com/kton-protocol/kton-cockpit/internal/filestamp"
)

// settleNow lets a test count checks of a package it has just written (filestamp.Settle).
func settleNow(t testing.TB) {
	old := filestamp.Settle
	filestamp.Settle = 0
	t.Cleanup(func() { filestamp.Settle = old })
}

// A package written moments ago is checked on every read until it has settled.
func TestVerify_AFreshlyWrittenPackageIsCheckedEveryTime(t *testing.T) {
	root, id := installedVocabulary(t, 1)
	start := verifyRuns.Load()
	for i := 0; i < 2; i++ {
		if _, err := Allowed(root, []string{id}, nil); err != nil {
			t.Fatal(err)
		}
	}
	if n := verifyRuns.Load() - start; n != 2 {
		t.Fatalf("a package written just now was checked %d times over two reads, want 2", n)
	}
}

// installedVocabulary builds a templates package with n templates and n queries straight into a
// repository's .kton/packages, as install leaves it, and returns the repository root and the package id.
func installedVocabulary(t testing.TB, n int) (root, id string) {
	t.Helper()
	root = t.TempDir()
	src := t.TempDir()
	for i := 0; i < n; i++ {
		put(t, filepath.Join(src, "templates", fmt.Sprintf("t%d.json", i)), fmt.Sprintf(`{"name": "t%d", "target": "either",
  "predicate": "https://example.org/v/t%d", "fields": {"lane": {"type": "string", "required": true}}}`, i, i))
		put(t, filepath.Join(src, "queries", fmt.Sprintf("q%d.rq", i)), fmt.Sprintf(`PREFIX nk: <https://kton.dev/v/>
SELECT ?m WHERE { ?m nk:predicate <https://example.org/v/t%d> }`, i))
	}
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	p, _, err := scope.BuildTemplates(filepath.Join(root, Dir, "vocab@v1"), "vocab", "v1",
		filepath.Join(src, "templates"), filepath.Join(src, "queries"), key, scope.Options{})
	if err != nil {
		t.Fatal(err)
	}
	return root, p.ID
}

func put(t testing.TB, p, s string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

// One ask reads the vocabulary three times (ask sparql --name, the projection's templates, its row
// templates; scale test 02.12., finding 11): the package is checked once. A change to any file of the
// package directory checks it again.
func TestVerify_OnceForAnUnchangedPackageAgainAfterAChange(t *testing.T) {
	settleNow(t)
	root, id := installedVocabulary(t, 3)
	// The very first read of a freshly built package opens its registries, which creates
	// plankton/objects: a change of position like any other, so that read's check is not kept.
	if _, err := Allowed(root, []string{id}, nil); err != nil {
		t.Fatal(err)
	}
	start := verifyRuns.Load()
	for i := 0; i < 3; i++ {
		voc, err := Allowed(root, []string{id}, nil)
		if err != nil || len(voc.Refused) > 0 || len(voc.Templates) != 3 || len(voc.Queries) != 3 {
			t.Fatalf("Allowed: %+v %v", voc, err)
		}
	}
	if n := verifyRuns.Load() - start; n != 1 {
		t.Fatalf("three reads of an unchanged package checked it %d times, want 1", n)
	}
	// A file added anywhere in the package directory is a new position.
	put(t, filepath.Join(root, Dir, "vocab@v1", "blobs", "extra"), "x")
	if _, err := Allowed(root, []string{id}, nil); err != nil {
		t.Fatal(err)
	}
	if n := verifyRuns.Load() - start; n != 2 {
		t.Fatalf("after a change the package was checked %d times in all, want 2", n)
	}
}

// A package that passed its check and is then tampered with is refused on the next read: the remembered
// check belongs to the position it ran at. Here a blob is rewritten to the same size with its
// modification time put back, which only the change time reveals.
func TestVerify_ATamperedPackageIsRefusedAfterAGoodCheck(t *testing.T) {
	settleNow(t)
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("no change time on this system: a same-size rewrite with the mtime put back is not seen")
	}
	root, id := installedVocabulary(t, 2)
	if voc, err := Allowed(root, []string{id}, nil); err != nil || len(voc.Refused) > 0 {
		t.Fatalf("the untouched package: %+v %v", voc, err)
	}
	var blob string
	filepath.WalkDir(filepath.Join(root, Dir, "vocab@v1", scope.BlobDir), func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && blob == "" {
			if b, _ := os.ReadFile(p); bytes.Contains(b, []byte("example.org")) {
				blob = p
			}
		}
		return nil
	})
	if blob == "" {
		t.Fatal("no template blob in the package")
	}
	fi, err := os.Stat(blob)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(blob)
	time.Sleep(10 * time.Millisecond)
	if err := os.WriteFile(blob, bytes.Replace(b, []byte("example.org"), []byte("evilxxx.org"), 1), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(blob, fi.ModTime(), fi.ModTime()); err != nil {
		t.Fatal(err)
	}
	voc, err := Allowed(root, []string{id}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(voc.Refused) != 1 || len(voc.Templates)+len(voc.Queries) != 0 {
		t.Fatalf("a tampered package after a good check: refused %+v, templates %d, queries %d", voc.Refused, len(voc.Templates), len(voc.Queries))
	}
	// And a failure is not remembered: the same tampered state is checked again.
	start := verifyRuns.Load()
	if voc, _ := Allowed(root, []string{id}, nil); len(voc.Refused) != 1 || verifyRuns.Load() == start {
		t.Fatalf("the tampered package again: refused %+v, checked again: %v", voc.Refused, verifyRuns.Load() != start)
	}
	// Put back, it passes again.
	if err := os.WriteFile(blob, b, 0o644); err != nil {
		t.Fatal(err)
	}
	if voc, _ := Allowed(root, []string{id}, nil); len(voc.Refused) != 0 || len(voc.Templates) != 2 {
		t.Fatalf("the repaired package: %+v", voc)
	}
}

// BenchmarkAllowed is the vocabulary read one ask does three times, with the check remembered (cached)
// and with it run every time (uncached, as before).
func BenchmarkAllowed(b *testing.B) {
	settleNow(b)
	root, id := installedVocabulary(b, 20)
	for _, mode := range []string{"uncached", "cached"} {
		b.Run(mode, func(b *testing.B) {
			for i := 0; i < b.N; i++ {
				if mode == "uncached" {
					verifiedMu.Lock()
					clear(verified)
					verifiedMu.Unlock()
				}
				if _, err := Allowed(root, []string{id}, nil); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
