//go:build docker

package oxigraph_test

import (
	"context"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/internal/index/oxigraph"
	"github.com/kton-protocol/kton-cockpit/internal/testrepo"
)

// The daemon is started with the index directory's token mounted and named, and the cockpit sends it:
// the pinned upstream image ignores both, so everything works as before.
func TestOxigraph_TheDaemonGetsTheTokenAndTheClientSendsIt(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	t.Setenv("COCKPIT_INDEX_DIR", dir)
	r := testrepo.New(t)
	cfg := indexed(t, r)
	d, err := oxigraph.Ensure(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { oxigraph.Stop(context.Background(), cfg) })
	fi, err := os.Stat(filepath.Join(dir, oxigraph.TokenFile))
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("token file: %v %v", fi, err)
	}
	first, _ := os.ReadFile(filepath.Join(dir, oxigraph.TokenFile))
	_, l, _ := oxigraph.Running(ctx)
	out, err := exec.Command("docker", "inspect", "--format", "{{json .Config.Env}} {{json .HostConfig.Binds}}", l.Container).Output()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), "QMS_SPARQL_TOKEN_FILE=/run/qms-sparql/token") || !strings.Contains(string(out), ":/run/qms-sparql/token:ro") {
		t.Fatalf("token mount and variable: %s", out)
	}
	if strings.Contains(string(out), strings.TrimSpace(string(first))) {
		t.Fatal("the token itself is in the container's configuration")
	}
	// The pinned upstream image ignores the token; the guarded image (the suite's image when
	// KTON_GUARDED_INDEX_IMAGE is set) enforces it.
	if want := guardedSuite(); l.Guarded == nil || *l.Guarded != want {
		t.Fatalf("guarded: want %v for this image, got %v", want, l.Guarded)
	}
	want := "index unguarded (its image ignores the token)"
	if guardedSuite() {
		want = ""
	}
	if n := oxigraph.UnguardedNote(); n != want {
		t.Fatalf("doctor's note: %q, want %q", n, want)
	}
	if n, err := d.Registries(ctx); err != nil || n != 0 {
		t.Fatalf("a request with the header: %d %v", n, err)
	}
	// Reused, not replaced, by the next cockpit.
	if _, err := oxigraph.Ensure(ctx, cfg); err != nil {
		t.Fatal(err)
	}
	if again, _ := os.ReadFile(filepath.Join(dir, oxigraph.TokenFile)); string(again) != string(first) {
		t.Fatal("the token changed on a second Ensure")
	}
}

// A daemon an older cockpit started (its lock says nothing of a token, there is no token file) is
// adopted as it is.
func TestOxigraph_ADaemonWithoutATokenFromAnOlderCockpitIsAdopted(t *testing.T) {
	if guardedSuite() {
		t.Skip("a daemon an older cockpit started took every request; the guarded image refuses a header-less client by design")
	}
	ctx := context.Background()
	dir := t.TempDir()
	t.Setenv("COCKPIT_INDEX_DIR", dir)
	r := testrepo.New(t)
	cfg := indexed(t, r)
	d, err := oxigraph.Ensure(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { oxigraph.Stop(context.Background(), cfg) })
	lock := filepath.Join(dir, "daemon.json")
	b, _ := os.ReadFile(lock)
	os.WriteFile(lock, []byte(strings.Replace(string(b), `"token": true`, `"token": false`, 1)), 0o644)
	os.Remove(filepath.Join(dir, oxigraph.TokenFile))
	d2, err := oxigraph.Ensure(ctx, cfg)
	if err != nil || d2.URL != d.URL {
		t.Fatalf("adopted: %v (%v)", d2, err)
	}
	if _, err := os.Stat(filepath.Join(dir, oxigraph.TokenFile)); err == nil {
		t.Fatal("adopting an older daemon created a token file it does not use")
	}
}

// qms-sparql 0.5.11-2 refuses a request without the token. Not pushed yet: this runs when
// KTON_GUARDED_INDEX_IMAGE names it (by digest), and says it did not otherwise.
func TestOxigraph_AGuardedImageAnswers401WithoutTheTokenAnd200With(t *testing.T) {
	img := os.Getenv("KTON_GUARDED_INDEX_IMAGE")
	if img == "" {
		t.Skip("KTON_GUARDED_INDEX_IMAGE (qms-sparql 0.5.11-2 by digest) is not set: the guarded image is not pushed yet")
	}
	ctx := context.Background()
	dir := t.TempDir()
	t.Setenv("COCKPIT_INDEX_DIR", dir)
	r := testrepo.New(t)
	cfg := indexed(t, r)
	cfg.Raw.Query.Image = img
	d, err := oxigraph.Ensure(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { oxigraph.Stop(context.Background(), cfg) })
	if _, err := d.Registries(ctx); err != nil {
		t.Fatalf("with the token: %v", err)
	}
	if _, l, _ := oxigraph.Running(ctx); l == nil || l.Guarded == nil || !*l.Guarded {
		t.Fatalf("the lock should say guarded: %+v", l)
	}
	if n := oxigraph.UnguardedNote(); n != "" {
		t.Fatalf("a guarded daemon is not accused: %q", n)
	}
	for _, path := range []string{"/query?query=ASK%7B%7D"} {
		resp, err := http.Get(d.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("GET %s without the token: %s", path, resp.Status)
		}
	}
	resp, err := http.Post(d.URL+"/update", "application/sparql-update", strings.NewReader("DROP ALL"))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("an update without the token: %s", resp.Status)
	}
	// Another cockpit finds it again with the token file.
	if _, err := oxigraph.Ensure(ctx, cfg); err != nil {
		t.Fatalf("second Ensure: %v", err)
	}
}
