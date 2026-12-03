package oxigraph

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/kton-protocol/kton-cockpit/internal/config"
)

// A daemon v0.5.17 started (its daemon.json has "token", "guarded" and store schema 2, its directory a token
// file) is found but not used: the lock parses, Up does not take it, Ensure refuses it with ErrMismatch
// (cockpit index stop, then the next query starts the right one), and no request carries an Authorization
// header (kton-review N2 on #345).
func TestOxigraph_ADaemonFromV0517IsRefusedForItsSchema(t *testing.T) {
	var withHeader atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			withHeader.Add(1)
		}
		w.Header().Set("Content-Type", "text/csv")
		w.Write([]byte("s\n"))
	}))
	defer srv.Close()
	dir := t.TempDir()
	t.Setenv("COCKPIT_INDEX_DIR", dir)
	const img = "ghcr.io/oxigraph/oxigraph@sha256:0"
	old := `{"container":"kton-cockpit-index-0","url":"` + srv.URL + `","image":"` + img + `","schema":2` +
		`,"memory":"4g","token":true,"guarded":false}`
	os.WriteFile(filepath.Join(dir, "daemon.json"), []byte(old), 0o644)
	os.WriteFile(filepath.Join(dir, "token"), []byte("0123\n"), 0o600)

	ctx := context.Background()
	d, l, err := Running(ctx)
	if err != nil || d == nil || l == nil || d.URL != srv.URL || l.Image != img || l.Schema != 2 {
		t.Fatalf("the v0.5.17 lock does not parse: %+v %+v %v", d, l, err)
	}
	cfg := &config.Config{}
	cfg.Raw.Query.Image = "oci://" + img
	if Up(ctx, cfg) != nil {
		t.Fatal("Up takes a daemon of store schema 2")
	}
	if _, err := Ensure(ctx, cfg); !errors.Is(err, ErrMismatch) {
		t.Fatalf("Ensure on a daemon of store schema 2: %v, want ErrMismatch", err)
	}
	if n := withHeader.Load(); n != 0 {
		t.Fatalf("%d requests carried an Authorization header", n)
	}
}

// A daemon that refuses every request (401 or 403, as one a v0.5.17 cockpit started on an image that wanted
// its token does now) is not up, so it is started again on its store rather than adopted and failing every
// request (cockpit-runtime N1 on #335).
func TestOxigraph_ADaemonThatRefusesEveryRequestIsNotUp(t *testing.T) {
	for _, code := range []int{http.StatusUnauthorized, http.StatusForbidden} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(code) }))
		if err := (&Daemon{URL: srv.URL}).ping(context.Background()); err == nil {
			t.Errorf("a daemon answering %d counted as up", code)
		}
		srv.Close()
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNotFound) }))
	defer srv.Close()
	if err := (&Daemon{URL: srv.URL}).ping(context.Background()); err != nil {
		t.Errorf("a daemon answering 404 is a server that is there: %v", err)
	}
}
