package oxigraph

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// Oxigraph answered a right query with 500 "Resource temporarily unavailable (os error 11)" on a busy CI machine
// (28.12.2026). A query is asked once more then, with the same text; a second such answer is given as it is, another
// failure is not asked again, and a write never is.
func TestQuery_AnEngineShortOfAResourceIsAskedOnceMore(t *testing.T) {
	defer func(was time.Duration) { againAfter = was }(againAfter)
	againAfter = 10 * time.Millisecond
	const short = "Resource temporarily unavailable (os error 11)"
	for _, c := range []struct {
		what, path string
		fails      int64 // how many requests fail before one is answered
		answer     string
		asked      int64
		wantErr    bool
	}{
		{"short once", "/query", 1, short, 2, false},
		{"short twice", "/query", 2, short, 2, true},
		{"another failure", "/query", 1, "something else", 1, true},
		{"a write", "/update", 1, short, 1, true},
	} {
		var n atomic.Int64
		bodies := make(chan string, 4)
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			b, _ := io.ReadAll(r.Body)
			bodies <- string(b)
			if n.Add(1) <= c.fails {
				http.Error(w, c.answer, http.StatusInternalServerError)
				return
			}
			_, _ = w.Write([]byte("fine"))
		}))
		d := &Daemon{URL: srv.URL, Dir: t.TempDir()}
		body, err := d.request(context.Background(), c.path, "", "query", "ASK {}")
		srv.Close()
		if n.Load() != c.asked {
			t.Errorf("%s: asked %d times, want %d", c.what, n.Load(), c.asked)
		}
		if (err != nil) != c.wantErr || (err == nil && string(body) != "fine") {
			t.Errorf("%s: answered %q, %v", c.what, body, err)
		}
		if err != nil && !strings.Contains(err.Error(), "POST "+c.path+": 500 Internal Server Error: "+c.answer) {
			t.Errorf("%s: the engine's own words are lost: %v", c.what, err)
		}
		close(bodies)
		first := <-bodies
		for b := range bodies {
			if b != first {
				t.Errorf("%s: asked again with %q, first with %q", c.what, b, first)
			}
		}
	}

	// A caller that gives up during the pause is not kept waiting for the second try.
	againAfter = time.Minute
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, short, http.StatusInternalServerError)
	}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	began := time.Now()
	if _, err := (&Daemon{URL: srv.URL, Dir: t.TempDir()}).request(ctx, "/query", "", "query", "ASK {}"); err == nil || time.Since(began) > 10*time.Second {
		t.Errorf("want the first answer once the caller gave up, got %v after %s", err, time.Since(began))
	}
}
