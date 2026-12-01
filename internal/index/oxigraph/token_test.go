package oxigraph

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kton-protocol/kton-cockpit/internal/config"
)

// Every operation of the client sends the index directory's token: the server fails any request that
// lacks it, so a call site that builds its request by hand shows here.
func TestToken_EveryRequestCarriesTheBearerHeader(t *testing.T) {
	const token = "0123456789abcdef"
	var mu sync.Mutex
	seen := map[string]bool{}
	var bare []string // requests without the header, ping's included (it takes a 401 as "answering")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen[r.Method+" "+r.URL.Path] = true
		mu.Unlock()
		if r.Header.Get("Authorization") != "Bearer "+token {
			if r.Header.Get("X-Test-Bare") == "" {
				mu.Lock()
				bare = append(bare, r.Method+" "+r.URL.Path)
				mu.Unlock()
			}
			http.Error(w, "no token", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "text/csv")
		w.Write([]byte("s,any\n2,false\n"))
	}))
	defer srv.Close()
	d := &Daemon{URL: srv.URL, Dir: t.TempDir(), token: token}
	ctx := context.Background()

	if err := d.ping(ctx); err != nil {
		t.Fatalf("ping: %v", err)
	}
	if err := d.ping(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := d.request(ctx, "/query", "text/csv", "query", "SELECT * WHERE {?s ?p ?o}"); err != nil {
		t.Fatalf("query: %v", err)
	}
	if err := d.update(ctx, []byte("DROP ALL")); err != nil {
		t.Fatalf("update: %v", err)
	}
	if err := d.load(ctx, "application/n-triples", "<a:a> <a:b> <a:c> .\n"); err != nil {
		t.Fatalf("load (store): %v", err)
	}
	if err := d.stage(ctx, "urn:g", []Quad{{S: Term{Type: "iri", Value: "a:a"}, P: Term{Type: "iri", Value: "a:b"}, O: Term{Type: "iri", Value: "a:c"}}}); err != nil {
		t.Fatalf("stage: %v", err)
	}
	if err := d.schema(ctx, true); err != nil {
		t.Fatalf("schema: %v", err)
	}
	if _, err := d.Registries(ctx); err != nil {
		t.Fatalf("registries: %v", err)
	}
	if err := d.Clear(ctx); err != nil {
		t.Fatalf("clear: %v", err)
	}
	// LoadGraph's PUT: it ends in an error (the fake holds no triples), after the PUT went out.
	_, _ = d.LoadGraph(ctx, &config.Config{RepoRoot: t.TempDir()}, "ab12", []byte("<a:a> <a:b> <a:c> .\n"), "application/n-triples", "x", Description{})

	for _, want := range []string{"GET /", "POST /query", "POST /update", "POST /store", "PUT /store"} {
		if !seen[want] {
			t.Errorf("the test never drove %s (saw %v)", want, seen)
		}
	}
	if len(bare) > 0 {
		t.Errorf("requests went out without the token: %v", bare)
	}
	// And without a token, the server's refusal is explained by naming the file.
	nokey := &Daemon{URL: srv.URL}
	_, err := nokey.requestMarked(ctx)
	if err == nil || !strings.Contains(err.Error(), TokenFile) || strings.Contains(err.Error(), token) {
		t.Fatalf("a refused request names the token file, never the token: %v", err)
	}
}

func TestToken_CreatedOnceReusedAndPrivate(t *testing.T) {
	dir := t.TempDir()
	a, err := ensureToken(dir)
	if err != nil || len(a) != 64 {
		t.Fatalf("token %q: %v", a, err)
	}
	b, err := ensureToken(dir)
	if err != nil || a != b {
		t.Fatalf("the second call reuses it: %q vs %q (%v)", a, b, err)
	}
	if runtime.GOOS != "windows" {
		if fi, _ := os.Stat(filepath.Join(dir, TokenFile)); fi.Mode().Perm() != 0o600 {
			t.Fatalf("mode %v", fi.Mode().Perm())
		}
	}
}

func TestToken_WiderModeOrALinkIsNotUsedAndIsReplacedAtStart(t *testing.T) {
	if runtime.GOOS == "windows" {
		return // modes and links as on unix
	}
	dir := t.TempDir()
	path := filepath.Join(dir, TokenFile)
	os.WriteFile(path, []byte("shared-secret\n"), 0o644)
	os.Chmod(path, 0o644)
	if _, err := readToken(dir); err == nil || !strings.Contains(err.Error(), path) || strings.Contains(err.Error(), "shared-secret") {
		t.Fatalf("a world-readable token is refused, naming the file only: %v", err)
	}
	fresh, err := ensureToken(dir)
	if err != nil || fresh == "shared-secret" {
		t.Fatalf("replaced at start: %q %v", fresh, err)
	}

	os.Remove(path)
	target := filepath.Join(t.TempDir(), "elsewhere")
	os.WriteFile(target, []byte("linked-secret\n"), 0o600)
	os.Symlink(target, path)
	if _, err := readToken(dir); err == nil {
		t.Fatal("a symlink is refused")
	}
	if _, err := ensureToken(dir); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(target); string(b) != "linked-secret\n" {
		t.Fatal("the link's target was written through")
	}
	if fi, _ := os.Lstat(path); fi.Mode()&os.ModeSymlink != 0 {
		t.Fatal("the link is still there")
	}
}

// A daemon an older cockpit started (no Token in its lock) is adopted as it is, without a header; one
// started with a token whose file is unusable is reported, so the caller starts it again.
func TestToken_AdoptedDaemonWithoutTokenKeepsWorking(t *testing.T) {
	dir := t.TempDir()
	d, err := fromLock(lock{URL: "http://x"}, dir)
	if err != nil || d.token != "" {
		t.Fatalf("older daemon: %+v %v", d, err)
	}
	if _, err := fromLock(lock{URL: "http://x", Token: true}, dir); err == nil {
		t.Fatal("a token-started daemon whose file is gone is not reachable")
	}
	tok, _ := ensureToken(dir)
	if d, err := fromLock(lock{URL: "http://x", Token: true}, dir); err != nil || d.token != tok {
		t.Fatalf("%+v %v", d, err)
	}
}

// requestMarked is a request without a token that the recording server does not count against the client.
func (d *Daemon) requestMarked(ctx context.Context) ([]byte, error) {
	req, err := d.newRequest(ctx, http.MethodPost, "/query", "application/x-www-form-urlencoded", strings.NewReader("query=ASK{}"))
	if err != nil {
		return nil, err
	}
	req.Header.Set("X-Test-Bare", "1")
	return do(req)
}

// A guard answers 401 at once, before the engine behind it is up: with a token in hand that is not "up".
// relocate takes a restarted daemon for ready only when the token is accepted.
func TestToken_AGuardsEarly401IsNotAReadyDaemon(t *testing.T) {
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if n.Add(1) <= 3 {
			http.Error(w, "starting", http.StatusUnauthorized)
			return
		}
		w.Write([]byte("ok"))
	}))
	defer srv.Close()
	d := &Daemon{URL: srv.URL, token: "t"}
	ctx := context.Background()
	if err := d.ping(ctx); err == nil || !strings.Contains(err.Error(), TokenFile) {
		t.Fatalf("a 401 to the token is an error naming the file: %v", err)
	}
	n.Store(0)
	if !d.waitUp(ctx, 5*time.Second, 5*time.Millisecond) {
		t.Fatal("it should come up once the guard lets the token through")
	}
	if got := n.Load(); got != 4 {
		t.Fatalf("it waited for the 200: %d requests", got)
	}
	// Without a token there is nothing to be refused for: any answer below 500 shows a server is there.
	n.Store(0)
	if err := (&Daemon{URL: srv.URL}).ping(ctx); err != nil {
		t.Fatalf("no token: %v", err)
	}
}

// Started with a token is not guarded: guarded is what the daemon answers to a request without one.
func TestToken_GuardedIsWhatTheDaemonAnswersWithoutTheHeader(t *testing.T) {
	for _, c := range []struct {
		code int
		want bool
	}{{http.StatusUnauthorized, true}, {http.StatusForbidden, true}, {http.StatusOK, false}} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "" {
				t.Error("the probe must go out without the header")
			}
			w.WriteHeader(c.code)
		}))
		d := &Daemon{URL: srv.URL, token: "t"}
		if got := d.refusesWithoutToken(context.Background()); got != c.want {
			t.Errorf("answer %d: guarded %v, want %v", c.code, got, c.want)
		}
		srv.Close()
	}
}

func TestToken_DoctorSaysUnguardedOnlyForADaemonThatServedWithoutIt(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("COCKPIT_INDEX_DIR", dir)
	for _, c := range []struct {
		lock string
		want bool
	}{
		{`{"url":"http://x","token":true,"guarded":false}`, true},
		{`{"url":"http://x","token":true,"guarded":true}`, false},
		{`{"url":"http://x","token":true}`, false}, // started before the check: unknown, not accused
		{`{"url":"http://x"}`, false},
	} {
		os.WriteFile(filepath.Join(dir, "daemon.json"), []byte(c.lock), 0o644)
		if got := UnguardedNote() != ""; got != c.want {
			t.Errorf("%s: note %v, want %v", c.lock, got, c.want)
		}
	}
}
