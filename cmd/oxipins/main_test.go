package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/internal/index/oxibin"
)

// print lists every pin and licence file with its release asset name and sha256: the list release.yml mirrors.
func TestOxipins_PrintsEveryPin(t *testing.T) {
	var out bytes.Buffer
	if err := run([]string{"print"}, &out); err != nil {
		t.Fatal(err)
	}
	for _, p := range oxibin.All() {
		if !strings.Contains(out.String(), p.Asset()+"\t"+p.SHA256+"\t"+p.URL()) {
			t.Errorf("%s missing:\n%s", p.Asset(), out.String())
		}
	}
	for _, l := range oxibin.Licences() {
		if !strings.Contains(out.String(), l.Asset()+"\t"+l.SHA256) {
			t.Errorf("%s missing", l.Asset())
		}
	}
}

// fetch writes a file under its asset name only when its bytes are the pinned ones, and verify says which files of
// a folder are not.
func TestOxipins_FetchAndVerifyCheckThePins(t *testing.T) {
	right := []byte("pinned bytes")
	s := sha256.Sum256(right)
	pinned := hex.EncodeToString(s[:])
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/right":
			w.Write(right)
		case "/wrong":
			w.Write([]byte("other bytes"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	dir := t.TempDir()
	ctx := context.Background()
	good := file{Asset: "oxigraph-x-linux-amd64", SHA256: pinned, URL: srv.URL + "/right"}
	if err := fetch(ctx, srv.Client(), good, dir); err != nil {
		t.Fatal(err)
	}
	bad := file{Asset: "oxigraph-x-darwin-arm64", SHA256: pinned, URL: srv.URL + "/wrong"}
	if err := fetch(ctx, srv.Client(), bad, dir); err == nil || !strings.Contains(err.Error(), "refused") {
		t.Fatalf("other bytes: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, bad.Asset)); err == nil {
		t.Fatal("other bytes were written")
	}
	if err := fetch(ctx, srv.Client(), file{Asset: "gone", SHA256: pinned, URL: srv.URL + "/gone"}, dir); err == nil {
		t.Fatal("a 404 was taken")
	}
	var out bytes.Buffer
	if err := verify(dir, []file{good}, &out); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	os.WriteFile(filepath.Join(dir, bad.Asset), []byte("other bytes"), 0o644)
	out.Reset()
	if err := verify(dir, []file{good, bad, {Asset: "missing", SHA256: pinned}}, &out); err == nil ||
		!strings.Contains(out.String(), bad.Asset+": sha256") || !strings.Contains(out.String(), "missing:") {
		t.Fatalf("%v\n%s", err, out.String())
	}
	if err := run([]string{"fetch"}, &out); err == nil {
		t.Fatal("fetch without -o")
	}
}
