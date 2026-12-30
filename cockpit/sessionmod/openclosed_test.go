package sessionmod

import (
	"context"
	"os"
	"slices"
	"strings"
	"testing"
)

// openHost is sweepHost with session a running in tmux and its node taken by a window.
func openHost(t *testing.T) *Host {
	t.Helper()
	h, _ := sweepHost(t)
	delete(h.Config.Sessions, "a") // started adopts it again
	started(t, h)
	h.watched = func(string) int { return 0 }
	if _, _, err := h.TakeConversation("sa", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := h.RefreshTake("sa", "", 30); err != nil {
		t.Fatal(err)
	}
	return h
}

// lapse lets the take of session a lapse and sweeps.
func lapse(t *testing.T, h *Host) Swept {
	t.Helper()
	expire(t, h, "sa", 31)
	r, err := h.Sweep(context.Background())
	if err != nil || len(r.Released) != 1 || len(r.Released[0].Errors) != 0 {
		t.Fatalf("report %+v, %v", r, err)
	}
	return r.Released[0]
}

func up(h *Host, name string) bool { _, _, is := h.pane(name); return is }

// A window that closes while session open runs, or before its view started, leaves no marker (ui-dryrun 30.12.): the
// lane it stopped runs in tmux again when its take lapses.
func TestSweepHandsBackALaneOpenedForAWindowThatNeverShowedIt(t *testing.T) {
	h := openHost(t)
	if _, err := h.Open("a"); err != nil {
		t.Fatal(err)
	}
	if up(h, "a") {
		t.Fatal("open left the terminal program running")
	}
	if s := lapse(t, h); !slices.Equal(s.HandedBack, []string{"a"}) || len(s.Ended) != 0 {
		t.Fatalf("released %+v", s)
	}
	if !up(h, "a") {
		t.Fatal("the lane was not handed back")
	}
	if h.opening("a") {
		t.Error("the trace is left on a lane that runs again")
	}
}

// A lane that was stopped before the window opened it, and one a person stops afterwards, stay stopped.
func TestSweepLeavesAStoppedLaneStoppedAfterOpen(t *testing.T) {
	for _, tc := range []struct {
		name string
		do   func(h *Host) error
	}{
		{"before", func(h *Host) error {
			if _, err := h.Stop("a"); err != nil {
				return err
			}
			_, err := h.Open("a")
			return err
		}},
		{"after", func(h *Host) error {
			if _, err := h.Open("a"); err != nil {
				return err
			}
			_, err := h.Stop("a")
			return err
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := openHost(t)
			if err := tc.do(h); err != nil {
				t.Fatal(err)
			}
			if s := lapse(t, h); len(s.HandedBack) != 0 {
				t.Fatalf("released %+v", s)
			}
			if up(h, "a") {
				t.Fatal("a stopped lane was started")
			}
		})
	}
}

// The trace goes as soon as a program runs the session again, a view as well as a terminal: from then on the marker
// tells who holds it. An Open that is refused leaves none, since the lane still runs.
func TestTheTraceOfOpenGoesWhenTheSessionRunsAndWhenOpenIsRefused(t *testing.T) {
	h := openHost(t)
	if _, err := h.Open("a"); err != nil {
		t.Fatal(err)
	}
	if !h.opening("a") {
		t.Fatal("open left no trace")
	}
	hook(t, h, os.Getpid(), "", "SessionStart") // the view reports itself
	if h.opening("a") {
		t.Error("the trace is left beside the view's marker")
	}
	os.Remove(h.markerPath("a"))

	if err := h.Start("a", false); err != nil {
		t.Fatal(err)
	}
	pane, pid, _ := h.pane("a")
	hook(t, h, pid, pane, "SessionStart")
	hook(t, h, pid, pane, "UserPromptSubmit") // a turn runs
	if _, err := h.Open("a"); err == nil || !strings.Contains(err.Error(), "session.busy") {
		t.Fatalf("open in a turn: %v", err)
	}
	if h.opening("a") {
		t.Error("a refused open left its trace")
	}
}
