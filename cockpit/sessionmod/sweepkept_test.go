package sessionmod

import (
	"context"
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"
)

// ui-dryrun bb3 on v0.5.42 (item 9): a wake kept while a person was attached with typed input waited for ever once
// they cleared the input (C-u runs no hook) and their terminal detached (detach runs none either). The host's sweep
// types the kept wakes of a session that is ready for them.

// sweepOnce runs one sweep of h and answers the sessions it typed kept wakes to.
func sweepOnce(t *testing.T, h *Host) []string {
	t.Helper()
	t.Setenv(noStartEnv, "")
	r, err := h.Sweep(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return r.Delivered
}

// typedTimes is how often text is in session a's transcript.
func typedTimes(t *testing.T, h *Host, text string) int {
	t.Helper()
	b, _ := os.ReadFile(h.Adapter.Transcript(*h.Config.Sessions["a"]))
	return strings.Count(string(b), text)
}

func TestTheSweepTypesAWakeKeptAtTypedInputOnceTheInputIsEmpty(t *testing.T) {
	h := host(t, fake{})
	started(t, h)
	attached := 1
	h.watched = func(string) int { return attached }
	h.keys("a", "-l", "TYPED")
	h.wait(0.5)
	if r, _ := h.Wake("a", "hello"); r != "queued: "+whyAttached {
		t.Fatalf("wake while attached with typed input = %q", r)
	}
	// still typed input, attached: kept
	if d := sweepOnce(t, h); len(d) != 0 || len(h.pending("a")) != 1 || typedTimes(t, h, "hello") != 0 {
		t.Fatalf("typed while attached with typed input: delivered %v, pending %d", d, len(h.pending("a")))
	}
	// the window closed, its terminal detached, the half-typed text still there: kept, never typed after it
	attached = 0
	if d := sweepOnce(t, h); len(d) != 0 || len(h.pending("a")) != 1 || typedTimes(t, h, "hello") != 0 {
		t.Fatalf("typed into a person's input after detach: delivered %v, pending %d", d, len(h.pending("a")))
	}
	if !strings.Contains(h.screen("a"), "TYPED") {
		t.Fatalf("the person's input changed: %q", h.screen("a"))
	}
	// the person clears the input line (C-u): no hook runs, the next sweep types the wake, once
	attached = 1
	h.keys("a", "C-u")
	h.wait(0.5)
	if strings.Contains(h.screen("a"), "TYPED") {
		t.Fatalf("the input line is not empty: %q", h.screen("a"))
	}
	if d := sweepOnce(t, h); !slices.Equal(d, []string{"a"}) {
		t.Fatalf("the sweep at an empty input line delivered %v", d)
	}
	if n := typedTimes(t, h, "hello"); n != 1 || len(h.pending("a")) != 0 {
		t.Fatalf("typed %d times, pending %d", n, len(h.pending("a")))
	}
	if d := sweepOnce(t, h); len(d) != 0 || typedTimes(t, h, "hello") != 1 {
		t.Fatalf("the next sweep delivered %v again", d)
	}
}

func TestTheSweepTypesAKeptWakeToADetachedIdleSession(t *testing.T) {
	h := host(t, fake{})
	started(t, h)
	h.watched = func(string) int { return 0 }
	if err := h.keepPending("a", Pending{Text: "look at this", Why: whyAttached, At: now(), ID: "w-1"}); err != nil {
		t.Fatal(err)
	}
	r, err := func() (SweepReport, error) { t.Setenv(noStartEnv, ""); return h.Sweep(context.Background()) }()
	if err != nil || !slices.Equal(r.Delivered, []string{"a"}) {
		t.Fatalf("sweep delivered %v, %v", r.Delivered, err)
	}
	if w := wakeState(t, h, "w-1"); w.State != "delivered" || w.How != "typed" {
		t.Fatalf("wake w-1: %+v, want delivered, typed", w)
	}
	if n := typedTimes(t, h, "look at this"); n != 1 || len(h.pending("a")) != 0 {
		t.Fatalf("typed %d times, pending %d", n, len(h.pending("a")))
	}
	b, _ := json.Marshal(r)
	if !strings.Contains(string(b), `"delivered":["a"]`) {
		t.Fatalf("sweep --json %s", b)
	}
	if s := sweepSummary(r); s != "released 0, left held 0, delivered kept wakes to a" {
		t.Fatalf("pass line %q", s)
	}
}

// A session a take holds, one a panel owns, one in a turn and one at a dialog keep their wakes at the sweep,
// untouched; so does a ready session whose kept wakes do not wait for a turn (they go as context at its next prompt).
func TestTheSweepKeepsWakesOfASessionNotReady(t *testing.T) {
	keptWhy := func(t *testing.T, h *Host, why string) {
		t.Helper()
		if err := h.keepPending("a", Pending{Text: "not now", Why: why, At: now()}); err != nil {
			t.Fatal(err)
		}
		if d := sweepOnce(t, h); len(d) != 0 {
			t.Fatalf("the sweep delivered %v", d)
		}
		p := h.pending("a")
		if n := typedTimes(t, h, "not now"); n != 0 || len(p) != 1 || p[0].Why != why {
			t.Fatalf("typed %d times, kept %+v", n, p)
		}
	}
	keptAfterSweep := func(t *testing.T, h *Host) { t.Helper(); keptWhy(t, h, whyAttached) }
	t.Run("not waiting for a turn", func(t *testing.T) {
		h := host(t, fake{})
		started(t, h)
		keptWhy(t, h, "typed but did not arrive")
	})
	t.Run("taken", func(t *testing.T) {
		h := host(t, fake{})
		started(t, h)
		h.Config.Tree = &TreeConfig{Root: "mh", Machine: "m1", Nodes: []NodeConfig{{Node: "sa", Session: "a"}}}
		if err := h.save(); err != nil {
			t.Fatal(err)
		}
		if _, _, err := h.TakeNode("sa", "someone"); err != nil {
			t.Fatal(err)
		}
		keptAfterSweep(t, h)
	})
	t.Run("panel", func(t *testing.T) {
		h := host(t, fake{})
		started(t, h)
		m := h.marker("a")
		m.Owner = "panel"
		if err := writeJSON(h.markerPath("a"), m); err != nil {
			t.Fatal(err)
		}
		keptAfterSweep(t, h)
	})
	t.Run("working", func(t *testing.T) {
		shows := "working"
		h := host(t, fake{shows: &shows})
		started(t, h)
		keptAfterSweep(t, h)
	})
	t.Run("busy marker", func(t *testing.T) {
		h := host(t, fake{})
		started(t, h)
		m := h.marker("a")
		m.Busy = true
		if err := writeJSON(h.markerPath("a"), m); err != nil {
			t.Fatal(err)
		}
		keptAfterSweep(t, h)
	})
	t.Run("dialog", func(t *testing.T) {
		shows := "dialog"
		h := host(t, fake{shows: &shows})
		started(t, h)
		keptAfterSweep(t, h)
	})
}
