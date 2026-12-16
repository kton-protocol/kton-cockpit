package cockpit

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"kton.dev/plankton/core"

	"github.com/kton-protocol/kton-cockpit/cockpit/backend"
	"github.com/kton-protocol/kton-cockpit/cockpit/source"
	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
)

// archiveTo writes the files of HEAD in the repository at root under dir, as `git archive HEAD` gives them: what a
// store shares, copied somewhere else (examples-done is made so).
func archiveTo(t *testing.T, root, dir string) {
	t.Helper()
	out, err := exec.Command("git", "-C", root, "archive", "--format=tar", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	tr := tar.NewReader(bytes.NewReader(out))
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return
		}
		if err != nil {
			t.Fatal(err)
		}
		p := filepath.Join(dir, filepath.FromSlash(h.Name))
		switch h.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(p, 0o755); err != nil {
				t.Fatal(err)
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			b, err := io.ReadAll(tr)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, b, 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// A publish signs each file's locator relative to the repository's root beside its commit-pinned one, and a copy
// of the store put somewhere else, with the repository it came from gone, still yields every file: read as a
// federation source, each relative locator resolves under the copy's root, and only bytes that hash to the record
// are taken (SPEC §5.2, SPEC §12.3).
func TestPublish_ACopiedStoreStillYieldsItsFilesByItsRelativeLocators(t *testing.T) {
	theirs := testrepo.New(t)
	theirs.Use(t)
	theirs.Write(t, "data/in.csv", fetchIn)
	theirs.Write(t, "data/an alyse#1.py", fetchCode)
	theirs.Write(t, "data/out.csv", fetchOut)
	ctx := context.Background()
	pub, err := New(Start{}).Publish(ctx, PublishRequest{
		Inputs:  []string{"data/in.csv", "data/an alyse#1.py"},
		Outputs: []string{"data/out.csv"},
		Cmd:     "python 'data/an alyse#1.py' data/in.csv > data/out.csv",
	})
	if err != nil {
		t.Fatal(err)
	}
	// In the store it was published in: the relative locator first, resolved under its root, then the pinned one.
	f, err := New(Start{}).Foton(ctx, pub.FotonID)
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range f.Files {
		if len(file.Locators) != 2 || file.Locators[0] != backend.FileURL(filepath.Join(theirs.Root, filepath.FromSlash(file.Path))) ||
			!commitPinned.MatchString(file.Locators[1]) {
			t.Errorf("%s: want its file under the root, then its commit-pinned locator: %v", file.Path, file.Locators)
		}
	}

	// The store copied elsewhere, as its last commit holds it; where it came from is gone.
	copied := filepath.Join(t.TempDir(), "published", "store")
	archiveTo(t, theirs.Root, copied)
	for _, gone := range []string{theirs.Root, theirs.Origin} {
		if err := os.RemoveAll(gone); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("XDG_CACHE_HOME", t.TempDir())

	ours := testrepo.New(t)
	raw := testrepo.DefaultConfig()
	var spec source.Spec
	b, _ := json.Marshal(map[string]string{"name": "copy", "kind": "dir", "path": copied})
	if err := json.Unmarshal(b, &spec); err != nil {
		t.Fatal(err)
	}
	raw.Federation.Sources = []source.Spec{spec}
	ours.WriteConfig(t, raw)
	ours.Use(t)
	c := New(Start{})
	if _, err := c.TrustAdd(ctx, TrustAddRequest{Tier: "peer", Source: "copy", Yes: true}); err != nil {
		t.Fatal(err)
	}
	f, err = c.Foton(ctx, pub.FotonID)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Files) != 3 {
		t.Fatalf("files: %+v", f.Files)
	}
	for _, file := range f.Files {
		if want := backend.FileURL(filepath.Join(copied, filepath.FromSlash(file.Path))); len(file.Locators) == 0 || file.Locators[0] != want {
			t.Errorf("%s: want %s first, got %v", file.Path, want, file.Locators)
		}
	}
	dir := t.TempDir()
	got, err := c.FetchFoton(ctx, FetchFotonRequest{ID: pub.FotonID, Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	for p, want := range map[string]string{"data/in.csv": fetchIn, "data/an alyse#1.py": fetchCode, "data/out.csv": fetchOut} {
		if fileText(t, filepath.Join(dir, filepath.FromSlash(p))) != want {
			t.Errorf("%s is not the record's bytes", p)
		}
	}
	for _, g := range got.Files {
		if g.From != backend.FileURL(filepath.Join(copied, filepath.FromSlash(g.Path))) {
			t.Errorf("%s came from %s, not from the copy", g.Path, g.From)
		}
	}

	// Other bytes at the place a relative locator names are not the record's: passed over, and with no
	// other locator left the fetch is refused.
	if err := os.WriteFile(filepath.Join(copied, "data", "out.csv"), []byte("id,result\n1,85\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	f, err = c.Foton(ctx, pub.FotonID)
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range f.Files {
		local := slices.DeleteFunc(slices.Clone(file.Locators), func(u string) bool { return !strings.HasPrefix(u, "file:") })
		_, _, err := FetchVerified(ctx, file.Hash, local)
		if file.Path == "data/out.csv" {
			if refusalCode(err) != "fetch.unverified" || !strings.Contains(err.Error(), "do not match") {
				t.Errorf("a changed file in the copy: %v", err)
			}
		} else if err != nil {
			t.Errorf("%s: %v", file.Path, err)
		}
	}
}

// A relative locator no store root resolves, and a file: locator that names no regular file, are passed over
// saying why; a file: locator with the recorded bytes yields them.
func TestFetchVerified_RelativeAndFileLocators(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	p := filepath.Join(dir, "in.csv")
	if err := os.WriteFile(p, []byte(fetchIn), 0o644); err != nil {
		t.Fatal(err)
	}
	h := core.HashBytes([]byte(fetchIn))
	b, from, err := FetchVerified(ctx, h, []string{"./in.csv", backend.FileURL(dir), backend.FileURL(p)})
	if err != nil || string(b) != fetchIn || from != backend.FileURL(p) {
		t.Fatalf("got %q from %s: %v", b, from, err)
	}
	_, _, err = FetchVerified(ctx, h, []string{"./in.csv", backend.FileURL(dir)})
	if refusalCode(err) != "fetch.unverified" || !strings.Contains(err.Error(), "relative to its store") ||
		!strings.Contains(err.Error(), "not a regular file") {
		t.Errorf("unresolved and a directory: %v", err)
	}
}
