package main

import (
	"archive/zip"
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The extension's VSIX is byte-reproducible: packing the same source twice, with every file touched in between,
// gives the same bytes, so a VSIX rebuilt from the commit can be compared with the one shipped.
func TestTheVSIXIsByteReproducible(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "positron")
	if err := os.CopyFS(dir, os.DirFS(filepath.Join("..", "..", "positron"))); err != nil {
		t.Fatal(err)
	}
	packOnce := func() []byte {
		t.Helper()
		path, err := pack(dir, filepath.Join(dir, "..", ".build"))
		if err != nil {
			t.Fatalf("pack: %v", err)
		}
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	first := packOnce()
	later := time.Now().Add(time.Hour)
	if err := filepath.WalkDir(dir, func(p string, _ os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		return os.Chtimes(p, later, later)
	}); err != nil {
		t.Fatal(err)
	}
	if second := packOnce(); !bytes.Equal(first, second) {
		t.Errorf("the VSIX differs after a touch (%d and %d bytes): a file's time goes into it", len(first), len(second))
	}
}

// The VSIX carries the manifest, the extension's scripts and media, each as in the source, and no test.
func TestTheVSIXCarriesTheExtension(t *testing.T) {
	src := filepath.Join("..", "..", "positron")
	path, err := pack(src, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if want := "kton-recorder-"; !strings.HasPrefix(filepath.Base(path), want) {
		t.Errorf("named %s, want %s<version>.vsix", filepath.Base(path), want)
	}
	r, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	got := map[string][]byte{}
	var order []string
	for _, f := range r.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			t.Fatal(err)
		}
		got[f.Name] = b
		order = append(order, f.Name)
		if f.Mode().Perm() != 0o644 || f.ModifiedDate != 1<<5|1 || f.ModifiedTime != 0 {
			t.Errorf("%s: mode %v, date %d %d; want 0644 at 1980-01-01 00:00", f.Name, f.Mode(), f.ModifiedDate, f.ModifiedTime)
		}
	}
	if len(order) < 2 || order[0] != "[Content_Types].xml" || order[1] != "extension.vsixmanifest" {
		t.Errorf("the zip starts with %v", order)
	}
	if m := string(got["extension.vsixmanifest"]); !strings.Contains(m, `Id="kton-recorder"`) || !strings.Contains(m, `Publisher="kton"`) {
		t.Errorf("the manifest names no kton.kton-recorder:\n%s", m)
	}
	for _, f := range files {
		want, err := os.ReadFile(filepath.Join(src, f))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got["extension/"+f], want) {
			t.Errorf("extension/%s differs from the source", f)
		}
	}
	media, err := os.ReadDir(filepath.Join(src, "media"))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range media {
		if _, ok := got["extension/media/"+e.Name()]; !ok {
			t.Errorf("extension/media/%s is missing", e.Name())
		}
	}
	if want := 2 + len(files) + len(media); len(order) != want {
		t.Errorf("%d entries, want %d: %v", len(order), want, order)
	}
	for _, n := range order {
		if strings.HasSuffix(n, ".test.js") || strings.HasSuffix(n, "testvscode.js") {
			t.Errorf("a test went into the VSIX: %s", n)
		}
	}
}
