package oxigraph

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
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
