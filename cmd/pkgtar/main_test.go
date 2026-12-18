package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The checked-in packages folder, from this test's folder (cmd/pkgtar).
const packagesDir = "../../packages"

func sumFile(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

// A release's package tarballs are reproducible: built twice from the same folders, every file has the same
// sha256, also when the files' times and modes differ between the two builds (a fresh clone, another umask).
func TestPack_TheSameFoldersGiveTheSameBytes(t *testing.T) {
	first, err := packAll(packagesDir, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	// The second build from a copy whose times and modes are not the checkout's.
	cp := filepath.Join(t.TempDir(), "packages")
	if err := os.CopyFS(cp, os.DirFS(packagesDir)); err != nil {
		t.Fatal(err)
	}
	later := time.Date(2031, 1, 2, 3, 4, 5, 0, time.UTC)
	if err := filepath.WalkDir(cp, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			if err := os.Chmod(p, 0o600); err != nil {
				return err
			}
		}
		return os.Chtimes(p, later, later)
	}); err != nil {
		t.Fatal(err)
	}
	second, err := packAll(cp, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if len(first) != len(second) {
		t.Fatalf("first build wrote %d tarballs, the second %d", len(first), len(second))
	}
	for i := range first {
		if filepath.Base(first[i]) != filepath.Base(second[i]) {
			t.Fatalf("tarball %d: %s and %s", i, filepath.Base(first[i]), filepath.Base(second[i]))
		}
		if a, b := sumFile(t, first[i]), sumFile(t, second[i]); a != b {
			t.Errorf("%s: sha256 %s, then %s", filepath.Base(first[i]), a, b)
		}
	}
}

// Every sealed folder in packages/ becomes one tarball, package-<name>-<n>.tar.gz, and extracting it gives
// back the folder <name>@<n>/ with every file's bytes: the folder `cockpit install` takes.
func TestPack_EverySealedFolderRoundTrips(t *testing.T) {
	ents, err := os.ReadDir(packagesDir)
	if err != nil {
		t.Fatal(err)
	}
	var want []string
	for _, e := range ents {
		if e.IsDir() && sealedFolder.MatchString(e.Name()) {
			want = append(want, e.Name())
		}
	}
	if len(want) < 6 { // threads, decisions, lane, steps, listen, member
		t.Fatalf("packages/ holds %d sealed folders: %v", len(want), want)
	}
	out := t.TempDir()
	wrote, err := packAll(packagesDir, out)
	if err != nil {
		t.Fatal(err)
	}
	if len(wrote) != len(want) {
		t.Fatalf("wrote %d tarballs for %d sealed folders", len(wrote), len(want))
	}
	for i, folder := range want {
		name, _ := assetName(folder)
		if filepath.Base(wrote[i]) != name {
			t.Errorf("%s packed as %s, want %s", folder, filepath.Base(wrote[i]), name)
		}
		if strings.Contains(name, "@") {
			t.Errorf("asset name %s holds '@', which GitHub renames", name)
		}
		got := readTarball(t, wrote[i])
		n := 0
		err := filepath.WalkDir(filepath.Join(packagesDir, folder), func(p string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			rel, _ := filepath.Rel(packagesDir, p)
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			if g, ok := got[filepath.ToSlash(rel)]; !ok {
				t.Errorf("%s: %s missing", name, rel)
			} else if !bytes.Equal(g, b) {
				t.Errorf("%s: %s differs", name, rel)
			}
			n++
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		if n != len(got) {
			t.Errorf("%s holds %d files, the folder %d", name, len(got), n)
		}
	}
}

// readTarball returns the regular files of a tarball by name, and fails on a header that is not fixed.
func readTarball(t *testing.T, p string) map[string][]byte {
	t.Helper()
	f, err := os.Open(p)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	if gz.Name != "" || !gz.ModTime.IsZero() {
		t.Errorf("%s: gzip header names %q at %v", p, gz.Name, gz.ModTime)
	}
	tr := tar.NewReader(gz)
	out := map[string][]byte{}
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if h.ModTime.Unix() != 0 || h.Uid != 0 || h.Gid != 0 || h.Uname != "" || h.Gname != "" {
			t.Errorf("%s: %s is not normalized: %v %d %d %q %q", p, h.Name, h.ModTime, h.Uid, h.Gid, h.Uname, h.Gname)
		}
		if h.Typeflag != tar.TypeReg {
			continue
		}
		b, err := io.ReadAll(tr)
		if err != nil {
			t.Fatal(err)
		}
		out[h.Name] = b
	}
	return out
}

// A symlink is refused, not packed: what it points at would depend on the machine that builds the tarball.
func TestPack_RefusesASymlink(t *testing.T) {
	src := t.TempDir()
	dir := filepath.Join(src, "x@1")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/etc/hostname", filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	if _, err := packAll(src, t.TempDir()); err == nil || !strings.Contains(err.Error(), "neither a folder nor a regular file") {
		t.Errorf("a symlink in a package folder: got %v", err)
	}
}
