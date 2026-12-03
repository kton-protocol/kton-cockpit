package oxigraph

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"
	"time"
)

// kton-review N1 on #356: a query whose answer is still streaming when the client's own timeout passes is cut off
// and NOT sent again, as a flush restart's cut-off answer is (SPEC §12.4: a request that ran past its own deadline
// stays cut off). The timeout must reach afterRestart as a timeout through the error send wraps, and afterRestart
// must leave a timeout alone; otherwise a runaway query would run twice.
func TestDo_AQueryPastTheClientTimeoutIsNotSentAgain(t *testing.T) {
	var n atomic.Int64
	done := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n.Add(1)
		w.Header().Set("Content-Length", "1000")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("a\nrow1\n"))
		w.(http.Flusher).Flush()
		select { // the rest of the rows never come
		case <-done:
		case <-time.After(5 * time.Second):
		}
	}))
	defer srv.Close()
	defer close(done)
	was := client.Timeout
	client.Timeout = 300 * time.Millisecond
	defer func() { client.Timeout = was }()
	d := &Daemon{URL: srv.URL, Dir: t.TempDir()}
	_, err := d.selectCSV(context.Background(), url.Values{"query": {"SELECT ?a {}"}})
	if err == nil {
		t.Fatal("a query cut off by the client's timeout answered")
	}
	if got := n.Load(); got != 1 {
		t.Errorf("the query was sent %d times, want once: a query past its own timeout is not sent again (%v)", got, err)
	}
}
