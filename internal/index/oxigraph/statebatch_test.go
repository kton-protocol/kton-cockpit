//go:build docker

package oxigraph_test

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kton-protocol/kton-cockpit/internal/binaries"
	"github.com/kton-protocol/kton-cockpit/internal/index/oxigraph"
)

// seen is what a query sent to the daemon: the state requests (the registries each named) and the bodies
// of the requests that write.
type seen struct {
	mu     sync.Mutex
	states []int    // per state request, how many registries it named
	writes []string // per write (an update or a graph-store load), its body
}

// counting puts a proxy in front of d that records what goes through it, and returns a daemon that talks
// to the store through it.
func counting(t *testing.T, d *oxigraph.Daemon) (*oxigraph.Daemon, *seen) {
	t.Helper()
	target, err := url.Parse(d.URL)
	if err != nil {
		t.Fatal(err)
	}
	s := &seen{}
	proxy := httputil.NewSingleHostReverseProxy(target)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		r.Body = io.NopCloser(bytes.NewReader(body))
		s.mu.Lock()
		switch {
		case r.URL.Path == "/update" || r.URL.Path == "/store":
			s.writes = append(s.writes, string(body))
		case r.URL.Path == "/query":
			form, _ := url.ParseQuery(string(body))
			if q := form.Get("query"); strings.Contains(q, "<urn:kton:held>") && strings.Contains(q, "<urn:kton:cursor>") {
				s.states = append(s.states, strings.Count(q, "<urn:kton:reg:"))
			}
		}
		s.mu.Unlock()
		proxy.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	via := *d
	via.URL = srv.URL
	return &via, s
}

func (s *seen) reset() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.states, s.writes = nil, nil
}

// A query asks the index what it holds of all its registries in one request, and writes nothing for a
// registry that did not move: a warm ask sends no state request and writes nothing at all; after one of
// eight registries moved, one state request names all eight, the moved one alone is asked again under
// its lock, and the view's mark gets a new builtAt for it alone.
func TestOxigraph_OneStateRequestForAllRegistriesAndNoWritesForTheUnmoved(t *testing.T) {
	f := newFederation(t, 3, 2)
	at := time.Now().Truncate(time.Minute)
	t.Cleanup(oxigraph.SetReadClock(func() time.Time { return at })) // one minute: read notes are written once
	query(t, f.d, f.ac, activities)
	via, s := counting(t, f.d)

	if a := query(t, via, f.ac, activities); !a.Kept {
		t.Fatalf("nothing moved: want the kept dataset, got %+v", a)
	}
	if len(s.states) != 0 || len(s.writes) != 0 {
		t.Fatalf("a warm ask: want no state request and no write, got states %v, writes %q", s.states, s.writes)
	}

	s.reset()
	_, patchedBefore := oxigraph.Builds()
	id := f.move(1, "moved")
	if a := query(t, via, f.ac, activities); !holds(a, "a", id) {
		t.Fatalf("one source moved: want its new record, got %+v", a)
	}
	if _, patched := oxigraph.Builds(); patched != patchedBefore+1 {
		t.Fatalf("one source moved: want the view patched (%s)", oxigraph.LastFallback())
	}
	if len(s.states) != 2 || s.states[0] != 8 || s.states[1] != 1 {
		t.Fatalf("want one state request for all 8 registries and one for the moved one under its lock, got %v", s.states)
	}
	builtAt := 0
	for _, w := range s.writes {
		builtAt += strings.Count(w, "builtAt>")
	}
	if builtAt != 2 { // its old builtAt deleted, its new one inserted
		t.Fatalf("want the mark's builtAt rewritten for the moved registry alone (2 lines), got %d", builtAt)
	}
}

// The batched state request answers, for each registry, exactly what asking each registry on its own
// answers, also when it is cut into several requests.
func TestOxigraph_TheBatchedStateIsThePerRegistryState(t *testing.T) {
	f := newFederation(t, 3, 2)
	query(t, f.d, f.ac, activities)
	f.move(0, "moved")
	query(t, f.d, f.ac, activities)
	in, err := binaries.Inputs(context.Background(), f.ac)
	if err != nil {
		t.Fatal(err)
	}
	var regs []string
	for _, i := range in {
		regs = append(regs, oxigraph.RegIRI(i.PlanktonDir), oxigraph.RegIRI(i.NektonDir))
	}
	regs = append(regs, "urn:kton:reg:000000000000000000000000") // one the index never read
	for _, chunk := range []int{500, 3} {
		undo := oxigraph.SetStateChunk(chunk)
		before := oxigraph.StateRequests()
		batched, single, err := f.d.RegStates(context.Background(), regs)
		undo()
		if err != nil {
			t.Fatal(err)
		}
		if want := int64((len(regs) + chunk - 1) / chunk); oxigraph.StateRequests()-before != want {
			t.Errorf("chunk %d: want %d state requests, got %d", chunk, want, oxigraph.StateRequests()-before)
		}
		positions := 0
		for _, r := range regs {
			if batched[r] != single[r] {
				t.Errorf("chunk %d, %s: batched %s, alone %s", chunk, r, batched[r], single[r])
			}
			if strings.Contains(single[r], "position:{") {
				positions++
			}
		}
		if positions != len(regs)-1 {
			t.Errorf("chunk %d: want a position for every registry read (%d), got %d", chunk, len(regs)-1, positions)
		}
	}
}
