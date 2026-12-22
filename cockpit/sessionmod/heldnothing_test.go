package sessionmod

import (
	"bufio"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"
)

// rc2 FAULT 5.9 (ui-dryrun bb7 on v0.5.45-rc2): Open conversation over Remote-SSH took lane-a with take
// --conversation and no TTL; the window closed, the view's SessionEnd hook handed lane-a back to tmux (a live
// terminal marker, its pane up, an idle prompt), but the window's release never ran. A take without a TTL never
// lapses: lane-a said conversation for 15 min and more, and every wake was kept. The sweep releases a conversation
// take that holds nothing any more.

// heldNothingHost is session a, running in its tmux pane with its terminal marker (the view handed it back), under
// node sa, which a window's view took with --conversation and no TTL, as bb7's takes.json had it.
func heldNothingHost(t *testing.T) *Host {
	t.Helper()
	h := host(t, fake{})
	started(t, h)
	h.Config.Tree = &TreeConfig{Root: "mh", Machine: "m1", Nodes: []NodeConfig{{Node: "sa", Session: "a"}}}
	if err := h.save(); err != nil {
		t.Fatal(err)
	}
	x, _, err := h.TakeConversation("sa", "lane-a")
	if err != nil {
		t.Fatal(err)
	}
	if !x.Conversation || x.RefreshedAt != "" || x.TTL != 0 {
		t.Fatalf("take %+v: want a conversation take without refresh or TTL", x)
	}
	return h
}

// later sets h's clock secs after now.
func later(h *Host, secs int) {
	at := time.Now().Add(time.Duration(secs) * time.Second)
	h.clock = func() time.Time { return at }
}

// sweepReport runs one host sweep of h.
func sweepReport(t *testing.T, h *Host) SweepReport {
	t.Helper()
	t.Setenv(noStartEnv, "")
	r, err := h.Sweep(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// deadPID is a pid no process of this machine has now.
func deadPID(t *testing.T) int {
	t.Helper()
	cmd := exec.Command("true")
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	return cmd.Process.Pid
}

func TestSweepReleasesAnEmptyConversationTake(t *testing.T) {
	h := heldNothingHost(t)
	// a wake kept while the view held the lane, as bb7's were
	if err := h.keepPending("a", Pending{Text: "wake while in conversation", Why: whyHeld + "panel", At: now(), ID: "w-bb7"}); err != nil {
		t.Fatal(err)
	}
	if res, _ := h.flush("a", false); !strings.HasPrefix(res, "kept: 1 pending, held by take") {
		t.Fatalf("flush under the conversation take: %q", res)
	}
	if st, _ := h.who("a"); st.Status != "conversation" {
		t.Fatalf("status %q before the sweep, want conversation", st.Status)
	}
	later(h, 61) // past the grace
	r := sweepReport(t, h)
	if len(r.HeldNothing) != 1 || r.HeldNothing[0].Node != "sa" || r.HeldNothing[0].By != "lane-a" ||
		!strings.Contains(r.HeldNothing[0].Why, "held nothing") {
		t.Fatalf("heldNothing %+v", r.HeldNothing)
	}
	if len(r.Released) != 0 || len(r.Skipped) != 0 {
		t.Fatalf("released %+v, skipped %+v", r.Released, r.Skipped)
	}
	if _, held := takeOf(t, h, "sa"); held {
		t.Fatal("the conversation take is still held")
	}
	if st, _ := h.who("a"); st.Status == "conversation" || st.Taken != "" {
		t.Fatalf("status %q, taken %q after the sweep", st.Status, st.Taken)
	}
	// the kept wake is typed, once
	if !slices.Equal(r.Delivered, []string{"a"}) {
		t.Fatalf("delivered %v", r.Delivered)
	}
	if w := wakeState(t, h, "w-bb7"); w.State != "delivered" || w.How != "typed" {
		t.Fatalf("wake w-bb7: %+v, want delivered, typed", w)
	}
	if n := typedTimes(t, h, "wake while in conversation"); n != 1 || len(h.pending("a")) != 0 {
		t.Fatalf("typed %d times, pending %d", n, len(h.pending("a")))
	}
	// --json and the pass line say so
	b, _ := json.Marshal(r)
	if !strings.Contains(string(b), `"heldNothing":[{`) || !strings.Contains(string(b), `"why":"a conversation take that held nothing`) {
		t.Fatalf("sweep --json %s", b)
	}
	if s := sweepSummary(r); s != "released 0, left held 0, released a conversation take that held nothing: sa, delivered kept wakes to a" {
		t.Fatalf("pass line %q", s)
	}
	// state/sweep.log has its line
	f, err := os.Open(h.sweepLogPath())
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var lines []Swept
	for sc := bufio.NewScanner(f); sc.Scan(); {
		var s Swept
		if err := json.Unmarshal(sc.Bytes(), &s); err != nil {
			t.Fatal(err)
		}
		lines = append(lines, s)
	}
	if len(lines) != 1 || lines[0].Node != "sa" || !strings.Contains(lines[0].Why, "held nothing") {
		t.Fatalf("sweep.log %+v", lines)
	}
	// the next sweep has nothing to do
	if r := sweepReport(t, h); len(r.HeldNothing) != 0 || len(r.Delivered) != 0 {
		t.Fatalf("the next sweep: %+v", r)
	}
	if s := sweepSummary(SweepReport{}); s != "released 0, left held 0" {
		t.Fatalf("an empty pass line %q", s)
	}
}

// A conversation take is left held while its view may be live or about to be: within the grace (the switch from tmux
// to the view, or a window that refreshes), with a panel marker, a session not in its tmux pane or without a live
// terminal marker. A plain take is never released this way.
func TestSweepKeepsAConversationTake(t *testing.T) {
	kept := func(t *testing.T, h *Host) {
		t.Helper()
		r := sweepReport(t, h)
		if len(r.HeldNothing) != 0 {
			t.Fatalf("released %+v", r.HeldNothing)
		}
		if _, held := takeOf(t, h, "sa"); !held {
			t.Fatal("the take was released")
		}
	}
	t.Run("grace", func(t *testing.T) {
		h := heldNothingHost(t)
		later(h, 50)
		kept(t, h)
	})
	t.Run("refreshed", func(t *testing.T) {
		h := heldNothingHost(t)
		ts, _ := h.takes() // taken ten minutes ago ...
		ts[0].Since = time.Now().Add(-10 * time.Minute).Format("2006-01-02T15:04:05")
		if err := h.saveTakes(ts); err != nil {
			t.Fatal(err)
		}
		if _, err := h.refreshTake("sa", "lane-a", 300, true); err != nil { // ... refreshed now
			t.Fatal(err)
		}
		later(h, 30)
		kept(t, h)
	})
	t.Run("panel", func(t *testing.T) {
		h := heldNothingHost(t)
		m := h.marker("a")
		m.Owner = "panel"
		if err := writeJSON(h.markerPath("a"), m); err != nil {
			t.Fatal(err)
		}
		later(h, 61)
		kept(t, h)
	})
	t.Run("plain", func(t *testing.T) {
		h := heldNothingHost(t)
		if _, err := h.ReleaseNode("sa"); err != nil {
			t.Fatal(err)
		}
		if _, _, err := h.TakeNode("sa", "lane-a"); err != nil {
			t.Fatal(err)
		}
		later(h, 61)
		kept(t, h)
	})
	t.Run("nomarker", func(t *testing.T) {
		h := heldNothingHost(t)
		if err := os.Remove(h.markerPath("a")); err != nil {
			t.Fatal(err)
		}
		later(h, 61)
		kept(t, h)
	})
	t.Run("deadpid", func(t *testing.T) {
		h := heldNothingHost(t)
		m := h.marker("a")
		m.PID = deadPID(t)
		if err := writeJSON(h.markerPath("a"), m); err != nil {
			t.Fatal(err)
		}
		later(h, 61)
		kept(t, h)
	})
	t.Run("notmux", func(t *testing.T) {
		h := heldNothingHost(t)
		m := h.marker("a")
		m.Pane = ""
		if err := writeJSON(h.markerPath("a"), m); err != nil {
			t.Fatal(err)
		}
		later(h, 61)
		kept(t, h)
	})
	t.Run("panedown", func(t *testing.T) {
		h := heldNothingHost(t)
		m := h.marker("a")
		m.PID = os.Getpid() // a live pid: only the pane is gone
		if err := writeJSON(h.markerPath("a"), m); err != nil {
			t.Fatal(err)
		}
		h.tmux("kill-session", "-t", "=a")
		if _, _, up := h.pane("a"); up {
			t.Fatal("the pane is still up")
		}
		later(h, 61)
		kept(t, h)
	})
}
