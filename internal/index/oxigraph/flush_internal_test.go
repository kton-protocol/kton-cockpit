package oxigraph

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
)

// A request the daemon dropped is sent once more, with its body, unless it was made under the daemon lock (it
// would wait for itself) or its own deadline passed.
func TestAfterRestart_ResendsADroppedRequestButNotOneUnderTheLock(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	srv.Close() // a daemon that is gone: every request fails at the connection
	d := &Daemon{URL: srv.URL, Dir: t.TempDir()}
	send := func(ctx context.Context) (*http.Request, error) {
		req, err := d.newRequest(ctx, http.MethodPost, "/update", "application/sparql-update", strings.NewReader("INSERT DATA {}"))
		if err != nil {
			t.Fatal(err)
		}
		_, err = client.Do(req)
		if err == nil {
			t.Fatal("want the request to fail")
		}
		return req, err
	}
	req, err := send(context.Background())
	again := d.afterRestart(req, err)
	if again == nil {
		t.Fatal("want a dropped request sent once more")
	}
	if b, _ := io.ReadAll(again.Body); string(b) != "INSERT DATA {}" {
		t.Fatalf("want its body again, got %q", b)
	}
	locked, unlock, _, lerr := lockDaemon(context.Background(), d.Dir, false)
	if lerr != nil {
		t.Fatal(lerr)
	}
	defer unlock()
	if req, err := send(locked); d.afterRestart(req, err) != nil {
		t.Fatal("want a request made under the daemon lock not sent again")
	}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if req, err := send(cancelled); d.afterRestart(req, err) != nil {
		t.Fatal("want a request whose context ended not sent again")
	}
}

// A write the daemon may have applied before it went is not sent again: a second MOVE empties its target, a
// second DROP ALL empties the store under the epoch it set (kton-review F1 on #346). A query is.
func TestAfterRestart_AWriteDroppedAfterSendingIsNotSentAgain(t *testing.T) {
	var mu sync.Mutex
	got := map[string]int{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		mu.Lock()
		got[r.URL.Path]++
		first := got[r.URL.Path] == 1
		mu.Unlock()
		if first { // applied, then the container goes
			c, _, _ := w.(http.Hijacker).Hijack()
			c.Close()
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	d := &Daemon{URL: srv.URL, Dir: t.TempDir()}
	ctx := context.Background()
	if _, err := d.post(ctx, "/update", "", url.Values{"update": {"MOVE SILENT <urn:g> TO <urn:t>"}}); !errors.Is(err, errDropped) {
		t.Fatalf("want the dropped update to fail as dropped (its build is done again), got %v", err)
	}
	if _, err := d.post(ctx, "/query", "text/csv", url.Values{"query": {"ASK {}"}}); err != nil {
		t.Fatalf("want the dropped query sent again and answered: %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if got["/update"] != 1 || got["/query"] != 2 {
		t.Fatalf("want the update run once and the query twice, got %v", got)
	}
}
