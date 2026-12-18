package oxibin

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
)

// fakePlatform pins body as the binary of a platform of its own, with the cache in a directory of the test's, and
// gives the cockpit's release and upstream as one httptest server whose answers the test sets.
type fakePlatform struct {
	pin Pin
	mu  sync.Mutex
	// serve says what a path answers: the bytes, or nil for 404.
	serve map[string][]byte
	asked []string
	srv   *httptest.Server
}

func newFake(t *testing.T, body []byte) *fakePlatform {
	t.Helper()
	sum := sha256.Sum256(body)
	f := &fakePlatform{pin: Pin{OS: "testos", Arch: "testarch", Upstream: "oxigraph_test_bin", SHA256: hex.EncodeToString(sum[:])}, serve: map[string][]byte{}}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.asked = append(f.asked, r.URL.Path)
		b, ok := f.serve[r.URL.Path]
		f.mu.Unlock()
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Write(b)
	}))
	t.Cleanup(f.srv.Close)
	oldPins, oldOS, oldArch, oldRel, oldUp := pins, goos, goarch, releaseBase, upstreamBase
	t.Cleanup(func() { pins, goos, goarch, releaseBase, upstreamBase = oldPins, oldOS, oldArch, oldRel, oldUp })
	pins = append(pins, f.pin)
	goos, goarch = f.pin.OS, f.pin.Arch
	releaseBase = f.srv.URL + "/release/"
	upstreamBase = f.srv.URL + "/upstream/"
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	t.Setenv("LocalAppData", t.TempDir())
	return f
}

func (f *fakePlatform) releasePath(tag string) string { return "/release/" + tag + "/" + f.pin.Asset() }
func (f *fakePlatform) upstreamPath() string          { return "/upstream/" + f.pin.Upstream }

func installedBytes(t *testing.T) []byte {
	t.Helper()
	bin, _, err := Installed()
	if err != nil {
		t.Fatalf("Installed: %v", err)
	}
	b, err := os.ReadFile(bin)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// Every platform a cockpit is released for has a pin, each a sha256, with an asset name that has no '@' (GitHub
// renames such an asset).
func TestPins_EveryReleasedPlatformIsPinned(t *testing.T) {
	hex64 := regexp.MustCompile(`^[0-9a-f]{64}$`)
	for _, want := range []string{"linux/amd64", "linux/arm64", "darwin/amd64", "darwin/arm64", "windows/amd64"} {
		os, arch, _ := strings.Cut(want, "/")
		p, err := For(os, arch)
		if err != nil {
			t.Fatalf("%s: %v", want, err)
		}
		if !hex64.MatchString(p.SHA256) || strings.Contains(p.Asset(), "@") || !strings.Contains(p.Upstream, Version) {
			t.Errorf("%s: %+v (asset %s)", want, p, p.Asset())
		}
	}
	if len(Licences()) != 2 {
		t.Errorf("licences: %+v", Licences())
	}
}

// Without --from, the asset of the running cockpit's release is tried first, and placed when it is the pinned bytes.
func TestInstall_TheReleaseAssetFirst(t *testing.T) {
	body := []byte("the pinned oxigraph")
	f := newFake(t, body)
	f.serve[f.releasePath("v9.9.9")] = body
	f.serve[f.upstreamPath()] = body
	res, err := Install(context.Background(), Options{CockpitVersion: "v9.9.9"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Source != f.srv.URL+f.releasePath("v9.9.9") || len(f.asked) != 1 {
		t.Fatalf("source %q, asked %v", res.Source, f.asked)
	}
	if string(installedBytes(t)) != string(body) {
		t.Fatal("placed other bytes")
	}
	if fi, _ := os.Stat(res.Path); fi.Mode().Perm()&0o100 == 0 {
		t.Errorf("not executable: %v", fi.Mode())
	}
	// Once there, nothing is fetched again.
	res, err = Install(context.Background(), Options{CockpitVersion: "v9.9.9"})
	if err != nil || !res.Already || len(f.asked) != 1 {
		t.Fatalf("second install: %+v %v, asked %v", res, err, f.asked)
	}
}

// A release without the asset falls back to upstream; a cockpit that is no release goes to upstream at once.
func TestInstall_FallsBackToUpstream(t *testing.T) {
	body := []byte("the pinned oxigraph")
	f := newFake(t, body)
	f.serve[f.upstreamPath()] = body
	res, err := Install(context.Background(), Options{CockpitVersion: "v9.9.9"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Source != f.srv.URL+f.upstreamPath() || len(res.Tried) != 1 || !strings.Contains(res.Tried[0], "404") {
		t.Fatalf("%+v", res)
	}
	if want := []string{f.releasePath("v9.9.9"), f.upstreamPath()}; strings.Join(f.asked, " ") != strings.Join(want, " ") {
		t.Fatalf("asked %v, want %v", f.asked, want)
	}

	g := newFake(t, body)
	g.serve[g.upstreamPath()] = body
	if _, err := Install(context.Background(), Options{CockpitVersion: "(devel)"}); err != nil {
		t.Fatal(err)
	}
	if len(g.asked) != 1 || g.asked[0] != g.upstreamPath() {
		t.Fatalf("a devel cockpit asked %v", g.asked)
	}
}

// Bytes that are not the pinned ones are refused from any source, and the next source is not tried for them:
// only a source that cannot be fetched is gone past. Nothing is placed.
func TestInstall_AMismatchIsRefused(t *testing.T) {
	body := []byte("the pinned oxigraph")
	f := newFake(t, body)
	f.serve[f.releasePath("v9.9.9")] = []byte("something else")
	f.serve[f.upstreamPath()] = body
	_, err := Install(context.Background(), Options{CockpitVersion: "v9.9.9"})
	var mm *MismatchError
	if !errors.As(err, &mm) || !strings.Contains(err.Error(), "--from") {
		t.Fatalf("want a mismatch naming --from, got %v", err)
	}
	if len(f.asked) != 1 {
		t.Fatalf("went on to upstream after a mismatch: %v", f.asked)
	}
	if _, _, err := Installed(); !errors.Is(err, ErrNotInstalled) || !strings.Contains(err.Error(), "cockpit index install") {
		t.Fatalf("Installed after a refusal: %v", err)
	}

	g := newFake(t, body)
	g.serve[g.upstreamPath()] = []byte("upstream changed its asset")
	if _, err := Install(context.Background(), Options{}); !errors.As(err, &mm) {
		t.Fatalf("upstream's other bytes: %v", err)
	}
}

// --from takes a file, the pinned bytes only, and fetches nothing.
func TestInstall_FromAFile(t *testing.T) {
	body := []byte("the pinned oxigraph")
	f := newFake(t, body)
	dir := t.TempDir()
	wrong := filepath.Join(dir, "wrong")
	os.WriteFile(wrong, []byte("not it"), 0o644)
	_, err := Install(context.Background(), Options{From: wrong, CockpitVersion: "v9.9.9"})
	var mm *MismatchError
	if !errors.As(err, &mm) || mm.Source != wrong {
		t.Fatalf("a wrong file: %v", err)
	}
	if Present() {
		t.Fatal("a wrong file was placed")
	}
	right := filepath.Join(dir, f.pin.Asset())
	os.WriteFile(right, body, 0o644)
	res, err := Install(context.Background(), Options{From: right, CockpitVersion: "v9.9.9"})
	if err != nil || res.Source != right || res.Already {
		t.Fatalf("%+v %v", res, err)
	}
	if len(f.asked) != 0 {
		t.Fatalf("--from fetched %v", f.asked)
	}
	if string(installedBytes(t)) != string(body) {
		t.Fatal("placed other bytes")
	}
	if _, err := Install(context.Background(), Options{From: filepath.Join(dir, "missing")}); err != nil {
		t.Fatalf("an installed binary is kept whatever --from names: %v", err)
	}
}

// A binary in the cache whose bytes changed is not taken as installed; installing again replaces it.
func TestInstalled_ChecksTheBytes(t *testing.T) {
	body := []byte("the pinned oxigraph")
	f := newFake(t, body)
	f.serve[f.upstreamPath()] = body
	res, err := Install(context.Background(), Options{})
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(res.Path, []byte("changed"), 0o755)
	var mm *MismatchError
	if _, _, err := Installed(); !errors.As(err, &mm) {
		t.Fatalf("changed bytes: %v", err)
	}
	if res, err = Install(context.Background(), Options{}); err != nil || res.Already {
		t.Fatalf("%+v %v", res, err)
	}
	installedBytes(t)
}

// A platform without a pin is refused, and the refusal says what to do instead.
func TestInstall_AnUnknownPlatformIsRefused(t *testing.T) {
	old1, old2 := goos, goarch
	t.Cleanup(func() { goos, goarch = old1, old2 })
	goos, goarch = "plan9", "mips"
	_, err := Install(context.Background(), Options{})
	var up *UnknownPlatformError
	if !errors.As(err, &up) || !strings.Contains(err.Error(), "index.url") || !strings.Contains(err.Error(), "linux/amd64") {
		t.Fatalf("%v", err)
	}
	if _, _, err := Installed(); !errors.As(err, &up) {
		t.Fatalf("Installed: %v", err)
	}
}
