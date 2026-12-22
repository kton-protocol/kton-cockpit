//go:build linux

package sessionmod

import (
	"context"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

// ui-dryrun bb3 on v0.5.45-rc1, item 11: the browser closed with lane-a open in a conversation view on the host. The
// sweep read the view's panel marker and sent its process TERM; while it waited for the process to go, the view's
// own SessionEnd hook handed lane-a back to tmux, whose SessionStart hook wrote a terminal marker. The sweep then
// removed the marker unread (the new terminal one) and its handover failed as session.running. lane-a ran in tmux
// with no marker, and the next wake was kept for ever: no flush and no sweep types to a session without one.

// transcriptHas is how often text is in session name's transcript.
func transcriptHas(h *Host, name, text string) int {
	b, _ := os.ReadFile(h.Adapter.Transcript(*h.Config.Sessions[name]))
	return strings.Count(string(b), text)
}

// The interleaving of bb3: the panel marker is read, the view is ended, and while the sweep waits for it to go the
// session is handed back to tmux and its SessionStart writes a terminal marker. The sweep keeps that marker, counts
// the session as handed back (not an error), and a wake kept afterwards is typed by the next sweep.
func TestTheSweepKeepsTheTerminalMarkerAHandoverWroteWhileTheViewEnded(t *testing.T) {
	h, _ := sweepHost(t)
	view, done := viewProc(t, h.Config.Sessions["b"].ID)
	panelOf(h, view)
	writeJSON(h.markerPath("b"), &Marker{Owner: "panel", PID: view, Since: now(), Host: true})
	conversationTake(t, h)
	var terminal *Marker
	raced := false
	h.sleep = func(float64) {
		time.Sleep(20 * time.Millisecond)
		if raced {
			return
		}
		raced = true // the sweep sent TERM and waits: the view's own SessionEnd runs now
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Error("the view did not end on TERM")
		}
		os.Remove(h.markerPath("b")) // its SessionEnd hook removes its own marker
		if err := h.Handover("b", view); err != nil {
			t.Errorf("the view's own handover: %v", err)
		}
		pane, pid, up := h.pane("b")
		if !up {
			t.Error("the handover started nothing")
		}
		terminal = &Marker{Owner: "terminal", PID: pid, Pane: pane, Since: now()} // its SessionStart hook
		writeJSON(h.markerPath("b"), terminal)
	}
	r, err := h.Sweep(context.Background())
	if err != nil || len(r.Released) != 1 || !raced {
		t.Fatalf("report %+v %v (raced %v)", r, err, raced)
	}
	s := r.Released[0]
	if !slices.Equal(s.Ended, []Ended{{Session: "b", PID: view, How: "term"}}) || !slices.Equal(s.HandedBack, []string{"b"}) || len(s.Errors) != 0 {
		t.Fatalf("released %+v", s)
	}
	if m := h.marker("b"); m == nil || *m != *terminal {
		t.Fatalf("the terminal marker the handover wrote went: %+v, want %+v", m, terminal)
	}
	if l := sweepLog(t, h); len(l) != 1 || !slices.Equal(l[0].HandedBack, []string{"b"}) || len(l[0].Errors) != 0 {
		t.Fatalf("sweep.log %+v", l)
	}
	// the next wake (a listen-rule's look, as bb3's 09:56:47) is kept and typed by the next sweep
	if err := h.keepPending("b", Pending{Text: "look now", Why: whyRule, At: now(), ID: "w-11"}); err != nil {
		t.Fatal(err)
	}
	r, err = h.Sweep(context.Background())
	if err != nil || !slices.Equal(r.Delivered, []string{"b"}) {
		t.Fatalf("the next sweep delivered %v, %v", r.Delivered, err)
	}
	if n := transcriptHas(h, "b", "look now"); n != 1 || len(h.pending("b")) != 0 {
		t.Fatalf("typed %d times, pending %d", n, len(h.pending("b")))
	}
	if w := wakeState(t, h, "w-11"); w.State != "delivered" || w.How != "typed" {
		t.Fatalf("wake w-11: %+v", w)
	}
}

// A view found gone while its session runs in tmux already (handed back by someone else, its SessionStart not yet
// run): counted as handed back, not an error.
func TestTheSweepCountsAViewGoneIntoTmuxAsHandedBack(t *testing.T) {
	h, _ := sweepHost(t)
	if err := h.Start("b", false); err != nil {
		t.Fatal(err)
	}
	gone := goneProc(t)
	writeJSON(h.markerPath("b"), &Marker{Owner: "panel", PID: gone, Since: now(), Host: true})
	r, err := h.Sweep(context.Background())
	if err != nil || len(r.Gone) != 1 || r.Gone[0] != (GoneView{Session: "b", PID: gone, HandedBack: true}) {
		t.Fatalf("report %+v %v", r, err)
	}
	if m := h.marker("b"); m != nil && m.Owner == "panel" {
		t.Fatalf("the view's marker is left: %+v", m)
	}
}

// A lane that runs in its tmux pane with no marker (the state bb3 was left in) gets its terminal marker back from the
// sweep, and its kept wake is typed; never for a session with no kept wake waiting for a turn, a pane whose process
// is a panel, one that does not run this session's conversation, or one started within markerGrace (its
// SessionStart hook writes the marker as it gets ready).
func TestSweepRestoresAMissingTerminalMarker(t *testing.T) {
	setup := func(t *testing.T) (*Host, string, int) {
		h := host(t, fake{})
		pane, pid := started(t, h)
		h.sleep = func(float64) { time.Sleep(20 * time.Millisecond) }
		h.clock = func() time.Time { return time.Now().Add(markerGrace + time.Minute) } // it has run a while
		if err := os.Remove(h.markerPath("a")); err != nil {
			t.Fatal(err)
		}
		return h, pane, pid
	}
	keep := func(t *testing.T, h *Host) {
		t.Helper()
		if err := h.keepPending("a", Pending{Text: "look now", Why: whyRule, At: now(), ID: "w-1"}); err != nil {
			t.Fatal(err)
		}
	}
	t.Run("restored", func(t *testing.T) {
		h, pane, pid := setup(t)
		keep(t, h)
		if d := sweepOnce(t, h); !slices.Equal(d, []string{"a"}) {
			t.Fatalf("the sweep delivered %v", d)
		}
		if m := h.marker("a"); m == nil || m.Owner != "terminal" || m.PID != pid || m.Pane != pane {
			t.Fatalf("marker %+v, want the terminal's (pid %d, pane %s)", m, pid, pane)
		}
		if w := wakeState(t, h, "w-1"); w.State != "delivered" || w.How != "typed" || typedTimes(t, h, "look now") != 1 {
			t.Fatalf("wake w-1: %+v", w)
		}
	})
	t.Run("no-wake", func(t *testing.T) {
		h, _, _ := setup(t)
		if d := sweepOnce(t, h); len(d) != 0 || h.marker("a") != nil {
			t.Fatalf("delivered %v, marker %+v", d, h.marker("a"))
		}
	})
	t.Run("just-started", func(t *testing.T) {
		h, _, _ := setup(t)
		h.clock = nil
		keep(t, h)
		if d := sweepOnce(t, h); len(d) != 0 || h.marker("a") != nil || len(h.pending("a")) != 1 {
			t.Fatalf("delivered %v, marker %+v", d, h.marker("a"))
		}
	})
	t.Run("panel", func(t *testing.T) {
		h, _, pid := setup(t)
		panelOf(h, pid)
		keep(t, h)
		if d := sweepOnce(t, h); len(d) != 0 || h.marker("a") != nil || len(h.pending("a")) != 1 {
			t.Fatalf("delivered %v, marker %+v", d, h.marker("a"))
		}
	})
	t.Run("other-id", func(t *testing.T) {
		h, _, _ := setup(t)
		keep(t, h)
		h.Config.Sessions["a"].ID = newID()
		if d := sweepOnce(t, h); len(d) != 0 || h.marker("a") != nil || len(h.pending("a")) != 1 {
			t.Fatalf("delivered %v, marker %+v", d, h.marker("a"))
		}
	})
}

// restoreMarker never replaces a marker that is there, and removeMarker removes only the marker it was given.
func TestMarkersAreRemovedAndRestoredOnlyAsRead(t *testing.T) {
	h := host(t, fake{})
	_, pid := started(t, h)
	h.clock = func() time.Time { return time.Now().Add(markerGrace + time.Minute) }
	mine := h.marker("a")
	other := &Marker{Owner: "panel", PID: pid + 1, Since: now(), Host: true}
	if h.removeMarker("a", other) || h.marker("a") == nil {
		t.Fatal("removed a marker it was not given")
	}
	if m := h.restoreMarker("a"); m == nil || *m != *mine {
		t.Fatalf("restore over a marker answered %+v, want %+v", m, mine)
	}
	if m := h.marker("a"); m == nil || *m != *mine {
		t.Fatalf("restore replaced the marker: %+v", m)
	}
	if !h.removeMarker("a", mine) || h.marker("a") != nil {
		t.Fatal("did not remove the marker it was given")
	}
	entries, _ := os.ReadDir(h.Home + "/state")
	for _, e := range entries {
		if strings.Contains(e.Name(), "restore") {
			t.Fatalf("left %s", e.Name())
		}
	}
}

// A handover refused because a live panel owns the session, or one refused for a session that does not run in tmux,
// is not handed back: the error stays.
func TestHandBackCountsOnlyALaneInTmux(t *testing.T) {
	h := host(t, fake{})
	t.Setenv(noStartEnv, "")
	_, pid := started(t, h)
	if err := h.handBack("a"); err != nil {
		t.Fatalf("a lane its terminal runs in tmux: %v", err)
	}
	writeJSON(h.markerPath("a"), &Marker{Owner: "panel", PID: os.Getpid(), Since: now(), Host: true})
	if err := h.handBack("a"); err == nil || !strings.HasPrefix(err.Error(), "session.held") {
		t.Fatalf("a live panel owns it: %v", err)
	}
	h.tmux("kill-session", "-t", "=a")
	writeJSON(h.markerPath("a"), &Marker{Owner: "terminal", PID: os.Getpid(), Since: now()})
	if err := h.handBack("a"); err == nil || !strings.HasPrefix(err.Error(), "session.held") {
		t.Fatalf("not in tmux: %v (pid %d)", err, pid)
	}
}

// a marker that differs from the one the caller acted on in its owner, its pid or its container alone is another
// one, and stays
func TestRemoveMarkerComparesOwnerPIDAndContainerEach(t *testing.T) {
	h := host(t, fake{})
	started(t, h)
	mine := *h.marker("a")
	for name, was := range map[string]Marker{
		"owner":     func(m Marker) Marker { m.Owner += "-other"; return m }(mine),
		"pid":       func(m Marker) Marker { m.PID++; return m }(mine),
		"container": func(m Marker) Marker { m.Container += "c0ffee"; return m }(mine),
	} {
		if h.removeMarker("a", &was) || h.marker("a") == nil {
			t.Fatalf("removed the marker when only its %s differs from the one acted on", name)
		}
	}
	if !h.removeMarker("a", &mine) || h.marker("a") != nil {
		t.Fatal("did not remove the marker it was given")
	}
}
