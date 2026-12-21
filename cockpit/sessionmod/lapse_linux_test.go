//go:build linux

package sessionmod

import (
	"context"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// A window on the host (bb3 FAULT 11 on v0.5.43): its conversation view is a process of the host's own machine,
// so its panel marker names no container. The window stopped refreshing its take when its last client went; the
// take lapsed, and the sweep left it held beside the live view ("open in a panel with no container: left held")
// until the window released it without ending the view: the lane stayed "running · conversation".

// viewProc starts a process of this machine whose command line resumes conversation id, as a panel's view does,
// and returns its pid; it is reaped as it ends, so a signalled one is gone at once.
func viewProc(t *testing.T, id string) (int, <-chan struct{}) {
	t.Helper()
	// sh stays the process (a lone command could be exec'd in its place) and takes its sleep with it on TERM
	cmd := exec.Command("sh", "-c", `trap 'kill $! 2>/dev/null; exit 143' TERM; sleep 60 & wait`, "claude", "--resume="+id)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { cmd.Wait(); close(done) }()
	t.Cleanup(func() { cmd.Process.Kill(); <-done })
	pid := cmd.Process.Pid
	// until the child has exec'd, /proc shows the command line it was forked with (this test's)
	for i := 0; i < 400; i++ {
		if line, _ := cmdline(pid); strings.Contains(line, "--resume="+id) {
			return pid, done
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("pid %d never showed its command line", pid)
	return 0, nil
}

// goneProc is a pid no process of this machine has now.
func goneProc(t *testing.T) int {
	t.Helper()
	cmd := exec.Command("true")
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	return cmd.Process.Pid
}

// conversationTake takes session node sb (session b) as a window's conversation view does, refreshed with a TTL of
// 300 s, and lets it lapse.
func conversationTake(t *testing.T, h *Host) {
	t.Helper()
	if _, _, err := h.takeNode("sb", "", true); err != nil {
		t.Fatal(err)
	}
	if _, err := h.refreshTake("sb", "", 300, true); err != nil {
		t.Fatal(err)
	}
	if x, _ := takeOf(t, h, "sb"); !x.Conversation {
		t.Fatalf("the take is not marked conversation: %+v", x)
	}
	expire(t, h, "sb", 301)
}

func panelOf(h *Host, pid int) {
	f := h.Adapter.(fake)
	f.panel = pid
	h.Adapter = f
}

// A lapsed conversation take whose view runs on this machine: the view's process ends, its marker goes, the take
// is released and the lane runs in host tmux again. The same for a marker from before Host was recorded (bb3's):
// its process is told by its command line.
func TestSweepEndsAHostViewOfALapsedConversationTake(t *testing.T) {
	for _, tc := range []struct {
		name string
		host bool
	}{{"host-marker", true}, {"marker-from-before", false}} {
		t.Run(tc.name, func(t *testing.T) {
			h, d := sweepHost(t)
			pid, done := viewProc(t, h.Config.Sessions["b"].ID)
			panelOf(h, pid)
			// the view here is this test's child: it counts as alive until reaped, which takes a moment
			h.sleep = func(float64) { time.Sleep(20 * time.Millisecond) }
			writeJSON(h.markerPath("b"), &Marker{Owner: "panel", PID: pid, Since: now(), Host: tc.host})
			conversationTake(t, h)
			if st, _ := h.who("b"); st.Status != "conversation" {
				t.Fatalf("before the sweep: %+v", st)
			}
			r, err := h.Sweep(context.Background())
			if err != nil || len(r.Released) != 1 || len(r.Skipped) != 0 {
				t.Fatalf("report %+v %v", r, err)
			}
			s := r.Released[0]
			want := []Ended{{Session: "b", PID: pid, How: "term"}}
			if s.Node != "sb" || s.TTL != 300 || !slices.Equal(s.Ended, want) || !slices.Equal(s.HandedBack, []string{"b"}) || len(s.Errors) != 0 {
				t.Fatalf("released %+v", s)
			}
			select {
			case <-done:
			case <-time.After(5 * time.Second):
				t.Fatal("the view's process still runs")
			}
			if len(d.calls) != 0 {
				t.Fatalf("docker for a process of this machine: %v", d.calls)
			}
			if m := h.marker("b"); m != nil && m.Owner == "panel" {
				t.Fatalf("the view's marker is left: %+v", m)
			}
			if _, ok := takeOf(t, h, "sb"); ok {
				t.Fatal("the take was not released")
			}
			if _, _, up := h.pane("b"); !up {
				t.Fatal("the lane was not handed back to host tmux")
			}
			if st, _ := h.who("b"); st.Status == "conversation" || st.Owner == "panel" {
				t.Fatalf("after the sweep: %+v", st)
			}
			if l := sweepLog(t, h); len(l) != 1 || !slices.Equal(l[0].HandedBack, []string{"b"}) {
				t.Fatalf("sweep.log %+v", l)
			}
		})
	}
}

// The view's process already gone, or its pid now another process's: nothing is signalled, the take is released
// and the lane handed back. A marker from before Host was recorded with a pid that is not this session's view may be a
// window's from before in another namespace: left held, as before.
func TestSweepHostViewAlreadyGone(t *testing.T) {
	for _, tc := range []struct {
		name string
		pid  func(t *testing.T) int
		host bool
		held bool
	}{
		{"gone", goneProc, true, false},
		{"pid-reused", func(*testing.T) int { return os.Getppid() }, true, false},
		{"gone-marker-from-before", goneProc, false, true},
		{"other-marker-from-before", func(*testing.T) int { return os.Getppid() }, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, d := sweepHost(t)
			pid := tc.pid(t)
			writeJSON(h.markerPath("b"), &Marker{Owner: "panel", PID: pid, Since: now(), Host: tc.host})
			conversationTake(t, h)
			r, err := h.Sweep(context.Background())
			if err != nil || len(d.calls) != 0 {
				t.Fatalf("report %+v %v, docker %v", r, err, d.calls)
			}
			if pid == os.Getppid() && !alive(pid) {
				t.Fatal("signalled a process that is not the view")
			}
			if tc.held {
				if len(r.Released) != 0 || len(r.Skipped) != 1 || !strings.Contains(r.Skipped[0].Reason, "no container") {
					t.Fatalf("report %+v", r)
				}
				if _, ok := takeOf(t, h, "sb"); !ok {
					t.Fatal("the take was released")
				}
				return
			}
			want := []Ended{{Session: "b", PID: pid, How: "gone"}}
			if len(r.Released) != 1 || !slices.Equal(r.Released[0].Ended, want) || !slices.Equal(r.Released[0].HandedBack, []string{"b"}) {
				t.Fatalf("report %+v", r)
			}
			if _, ok := takeOf(t, h, "sb"); ok {
				t.Fatal("the take was not released")
			}
			if _, _, up := h.pane("b"); !up {
				t.Fatal("the lane was not handed back to host tmux")
			}
		})
	}
}

// A live panel process of this machine that resumes another session's conversation is not this session's view:
// never signalled; a marker from before keeps its take held, a Host marker's view counts as gone.
func TestSweepHostViewOfAnotherSession(t *testing.T) {
	for _, host := range []bool{false, true} {
		t.Run(strconv.FormatBool(host), func(t *testing.T) {
			h, _ := sweepHost(t)
			pid, done := viewProc(t, h.Config.Sessions["a"].ID)
			panelOf(h, pid)
			writeJSON(h.markerPath("b"), &Marker{Owner: "panel", PID: pid, Since: now(), Host: host})
			conversationTake(t, h)
			r, err := h.Sweep(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			select {
			case <-done:
				t.Fatal("signalled another session's view")
			case <-time.After(500 * time.Millisecond):
			}
			_, held := takeOf(t, h, "sb")
			if held != !host || len(r.Released) != boolInt(host) {
				t.Fatalf("report %+v, held %v", r, held)
			}
			if host && (len(r.Released[0].Ended) != 1 || r.Released[0].Ended[0].How != "gone") {
				t.Fatalf("released %+v", r.Released[0])
			}
		})
	}
}

// A process that resumes this session's conversation but is not a panel (the lane's own terminal program, which
// may have reused a stale marker's pid) is never this session's view: never signalled.
func TestSweepHostViewNeverEndsANonPanelProcessOfTheSameSession(t *testing.T) {
	for _, host := range []bool{false, true} {
		t.Run(strconv.FormatBool(host), func(t *testing.T) {
			h, _ := sweepHost(t)
			pid, done := viewProc(t, h.Config.Sessions["b"].ID) // resumes b's conversation; no panelOf
			writeJSON(h.markerPath("b"), &Marker{Owner: "panel", PID: pid, Since: now(), Host: host})
			conversationTake(t, h)
			r, err := h.Sweep(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			for _, x := range r.Released {
				for _, e := range x.Ended {
					if e.How != "gone" {
						t.Fatalf("ended a process of the session that is not its panel view: %+v", e)
					}
				}
			}
			select {
			case <-done:
				t.Fatal("signalled a process of the session that is not its panel view")
			case <-time.After(500 * time.Millisecond):
			}
		})
	}
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// With no take, a host view whose process is gone (no SessionEnd) is handed back; a live one, and a marker from
// before Host was recorded, are left as they are.
func TestSweepGoneHandsBackAHostView(t *testing.T) {
	h, _ := sweepHost(t)
	live, _ := viewProc(t, h.Config.Sessions["b"].ID)
	panelOf(h, live)
	writeJSON(h.markerPath("b"), &Marker{Owner: "panel", PID: live, Since: now(), Host: true})
	writeJSON(h.markerPath("a"), &Marker{Owner: "panel", PID: goneProc(t), Since: now()})
	if r, err := h.Sweep(context.Background()); err != nil || len(r.Gone) != 0 {
		t.Fatalf("report %+v %v", r, err)
	}
	if h.marker("b") == nil || h.marker("a") == nil {
		t.Fatal("a marker went")
	}
	gone := goneProc(t)
	writeJSON(h.markerPath("b"), &Marker{Owner: "panel", PID: gone, Since: now(), Host: true})
	r, err := h.Sweep(context.Background())
	if err != nil || len(r.Gone) != 1 || r.Gone[0] != (GoneView{Session: "b", PID: gone, HandedBack: true}) {
		t.Fatalf("report %+v %v", r, err)
	}
	if _, _, up := h.pane("b"); !up {
		t.Fatal("the lane was not handed back to host tmux")
	}
	if m := h.marker("a"); m == nil || m.Owner != "panel" {
		t.Fatalf("a marker from before was touched: %+v", m)
	}
}

// The hook records Host for a panel's marker written on the host, never for a terminal's or a window's.
func TestMarkerRecordsAHostPanel(t *testing.T) {
	h := host(t, fake{panel: 4250})
	if err := h.Adopt("a", t.TempDir(), "11111111-2222-3333-4444-555555555555"); err != nil {
		t.Fatal(err)
	}
	t.Setenv(noStartEnv, "")
	hook(t, h, 4250, "", "SessionStart")
	if m := h.marker("a"); m == nil || m.Owner != "panel" || !m.Host || m.Container != "" {
		t.Fatalf("a host panel: %+v", m)
	}
	os.Remove(h.markerPath("a"))
	hook(t, h, 4251, "", "SessionStart")
	if m := h.marker("a"); m == nil || m.Owner != "terminal" || m.Host {
		t.Fatalf("a terminal: %+v", m)
	}
	os.Remove(h.markerPath("a"))
	t.Setenv(noStartEnv, "1")
	t.Setenv(containerEnv, "kton-wb-test")
	hook(t, h, 4250, "", "SessionStart")
	if m := h.marker("a"); m == nil || m.Host || m.Container != "kton-wb-test" {
		t.Fatalf("a window's panel: %+v", m)
	}
}

// A panel's marker without a take whose pid is gone is a stale view: stopped, in status and table (who reads no owner
// from a dead marker; the sweep hands it back). Only a take marked conversation says conversation while nothing runs
// (MH/bb3 21.12.).
func TestAPanelWithoutATakeAndADeadPidIsStopped(t *testing.T) {
	h, _ := sweepHost(t)
	writeJSON(h.markerPath("a"), &Marker{Owner: "panel", PID: goneProc(t), Since: now(), Host: true})
	st, err := h.Who("a")
	if err != nil {
		t.Fatal(err)
	}
	if _, row := kind(st); st.Status != "stopped" || row != "— not started" {
		t.Fatalf("a dead panel without a take: %q %q", st.Status, row)
	}
}
