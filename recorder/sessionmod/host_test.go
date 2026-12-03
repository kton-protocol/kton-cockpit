package sessionmod

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// fake runs a shell loop that appends every line typed into it to its transcript file.
type fake struct {
	home          string
	conversations []string
	untrusted     bool
}

func (f fake) Command(s Session, resume bool) []string {
	return []string{"sh", "-c", `while IFS= read -r l; do printf '%s\n' "$l" >> "$0"; done`, f.Transcript(s)}
}
func (f fake) Transcript(s Session) string   { return filepath.Join(f.home, "t-"+s.ID+".txt") }
func (f fake) Conversations(string) []string { return f.conversations }
func (f fake) Trusted(string) bool           { return !f.untrusted }
func (f fake) Trust(string) error            { return nil }
func (f fake) Process() string               { return "sh" }
func (f fake) Panel(int) bool                { return false }
func (f fake) Exit() [][]string              { return [][]string{{"C-d"}} }

// InputEmpty: the last line of the pane (the input line) holds no typed text.
func (f fake) InputEmpty(screen string) bool {
	lines := strings.Split(strings.TrimRight(screen, "\n"), "\n")
	return !strings.Contains(lines[len(lines)-1], "TYPED")
}
func (f fake) KeepsTasks(screen string) bool { return false }

func host(t *testing.T, f fake) *Host {
	t.Helper()
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Fatal("the session module runs tmux: install tmux to run its tests")
	}
	home := t.TempDir()
	f.home = home
	h, err := Open(home, f)
	if err != nil {
		t.Fatal(err)
	}
	h.Config.Tmux = fmt.Sprintf("kton-session-test-%d-%s", os.Getpid(), strings.ReplaceAll(t.Name(), "/", "-"))
	h.Exe = "true"
	t.Cleanup(func() {
		for _, n := range h.Config.names() {
			h.tmux("kill-session", "-t", "="+n)
		}
	})
	return h
}

// started adopts and starts session a, and plays its SessionStart hook from inside its pane.
func started(t *testing.T, h *Host) (pane string, pid int) {
	t.Helper()
	dir := t.TempDir()
	if err := h.Adopt("a", dir, ""); err != nil {
		t.Fatal(err)
	}
	if err := h.Start("a", false); err != nil {
		t.Fatal(err)
	}
	pane, pid, up := h.pane("a")
	if !up {
		t.Fatal("not running after start")
	}
	hook(t, h, pid, pane, "SessionStart")
	return pane, pid
}

func hook(t *testing.T, h *Host, pid int, pane, event string) string {
	t.Helper()
	h.pid = func() int { return pid }
	t.Setenv("TMUX_PANE", pane)
	var out bytes.Buffer
	if err := h.Hook(HookEvent{Event: event, SessionID: h.Config.Sessions["a"].ID}, &out); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

func TestStartWakeArrives(t *testing.T) {
	h := host(t, fake{})
	started(t, h)
	st, _ := h.Who("a")
	if !st.Running || st.Owner != "terminal" || st.Busy || st.Attached != 0 {
		t.Fatalf("state %+v", st)
	}
	r, err := h.Wake("a", "look: new messages")
	if err != nil || r != "arrived" {
		t.Fatalf("wake = %q, %v", r, err)
	}
	b, _ := os.ReadFile(h.Adapter.Transcript(*h.Config.Sessions["a"]))
	if !strings.Contains(string(b), "look: new messages") {
		t.Fatalf("transcript %q", b)
	}
	if err := h.Start("a", false); err == nil || !strings.Contains(err.Error(), "session.running") {
		t.Fatalf("second start: %v", err)
	}
}

func TestBusyKeepsWakeUntilTurnOrFlush(t *testing.T) {
	h := host(t, fake{})
	pane, pid := started(t, h)
	hook(t, h, pid, pane, "UserPromptSubmit") // a turn runs
	if r, _ := h.Wake("a", "first"); r != "queued: busy" {
		t.Fatalf("wake while busy = %q", r)
	}
	// the next turn gets it as context, and it is gone from the queue
	if out := hook(t, h, pid, pane, "UserPromptSubmit"); !strings.Contains(out, "first") || !strings.Contains(out, "additionalContext") {
		t.Fatalf("next turn's context %q", out)
	}
	if p := h.pending("a"); len(p) != 0 {
		t.Fatalf("still pending %+v", p)
	}
	h.Wake("a", "second")
	if r, _ := h.Flush("a"); r != "kept: 1 pending" {
		t.Fatalf("flush while busy = %q", r)
	}
	hook(t, h, pid, pane, "Stop") // idle
	if r, err := h.Flush("a"); r != "arrived" || err != nil {
		t.Fatalf("flush when idle = %q, %v", r, err)
	}
	if st, _ := h.Who("a"); st.Pending != 0 {
		t.Fatalf("pending after flush %d", st.Pending)
	}
}

func TestStopRefusesAndStops(t *testing.T) {
	h := host(t, fake{})
	pane, pid := started(t, h)
	h.Config.Protected = []string{"a"}
	if _, err := h.Stop("a"); err == nil || !strings.Contains(err.Error(), "session.protected") {
		t.Fatalf("protected: %v", err)
	}
	if _, err := h.Fresh("a", ""); err == nil || !strings.Contains(err.Error(), "session.protected") {
		t.Fatalf("fresh protected: %v", err)
	}
	h.Config.Protected = nil
	hook(t, h, pid, pane, "UserPromptSubmit")
	if _, err := h.Stop("a"); err == nil || !strings.Contains(err.Error(), "session.busy") {
		t.Fatalf("busy: %v", err)
	}
	hook(t, h, pid, pane, "Stop")
	h.keys("a", "-l", "TYPED")
	h.wait(0.5)
	if _, err := h.Stop("a"); err == nil || !strings.Contains(err.Error(), "session.input") {
		t.Fatalf("typed input: %v", err)
	}
	h.keys("a", "Enter")
	h.keys("a", "-l", "sent") // the pane keeps the echo, so a later line stands for an empty input
	h.keys("a", "Enter")
	h.wait(0.5)
	if r, err := h.Stop("a"); r != "stopped" || err != nil {
		t.Fatalf("stop = %q, %v", r, err)
	}
	if st, _ := h.Who("a"); st.Running {
		t.Fatalf("still running %+v", st)
	}
}

func TestFreshKeepsOldID(t *testing.T) {
	h := host(t, fake{})
	started(t, h)
	old := h.Config.Sessions["a"].ID
	if r, err := h.Fresh("a", ""); r != "started fresh" || err != nil {
		t.Fatalf("fresh = %q, %v", r, err)
	}
	s := h.Config.Sessions["a"]
	if s.ID == old || len(s.Previous) != 1 || s.Previous[0] != old {
		t.Fatalf("after fresh %+v (old %s)", s, old)
	}
}

func TestStartRefusesUnknownConversationsAndUntrusted(t *testing.T) {
	h := host(t, fake{conversations: []string{"x1"}})
	dir := t.TempDir()
	h.Config.Sessions["a"] = &Session{Dir: dir} // known folder, no conversation picked
	if err := h.Start("a", false); err == nil || !strings.Contains(err.Error(), "session.conversations") {
		t.Fatalf("unknown conversations: %v", err)
	}
	if err := h.Adopt("b", dir, ""); err != nil || h.Config.Sessions["b"].ID != "x1" {
		t.Fatalf("adopt takes the newest: %v %+v", err, h.Config.Sessions["b"])
	}
	u := host(t, fake{untrusted: true})
	u.Config.Sessions["a"] = &Session{Dir: dir, ID: "y"}
	if err := u.Start("a", false); err == nil || !strings.Contains(err.Error(), "session.untrusted") {
		t.Fatalf("untrusted: %v", err)
	}
}

func TestHookConflictAndUnknown(t *testing.T) {
	h := host(t, fake{})
	dir := t.TempDir()
	h.Adopt("a", dir, "s1")
	// another live process holds it as a terminal; this one is a terminal too: warn, change nothing
	writeJSON(h.markerPath("a"), &Marker{Owner: "terminal", PID: os.Getppid(), Since: now()})
	out := hook(t, h, os.Getpid(), "", "SessionStart")
	if !strings.Contains(out, "WARNING") {
		t.Fatalf("no warning: %q", out)
	}
	if m := h.marker("a"); m.PID != os.Getppid() {
		t.Fatalf("marker changed: %+v", m)
	}
	var b bytes.Buffer
	if err := h.Hook(HookEvent{Event: "SessionStart", SessionID: "not-ours"}, &b); err != nil || b.Len() != 0 {
		t.Fatalf("unknown session: %v %q", err, b.String())
	}
}

func TestAttachArgv(t *testing.T) {
	h := host(t, fake{})
	h.Adopt("a", t.TempDir(), "")
	argv, err := h.Attach("a")
	if err != nil || strings.Join(argv, " ") != "tmux -L "+h.Config.Tmux+" attach -t =a" {
		t.Fatalf("attach %v %v", argv, err)
	}
	if _, err := h.Attach("nope"); err == nil || !strings.Contains(err.Error(), "session.unknown") {
		t.Fatalf("unknown: %v", err)
	}
}

func TestClaudeAdapter(t *testing.T) {
	home := t.TempDir()
	a := ClaudeAdapter{Home: home}
	if a.Trusted("/x/y") {
		t.Fatal("trusted without a file")
	}
	os.WriteFile(filepath.Join(home, ".claude.json"), []byte(`{"keep":1,"projects":{"/x/y":{"other":2}}}`), 0o600)
	if err := a.Trust("/x/y"); err != nil || !a.Trusted("/x/y") {
		t.Fatalf("trust: %v", err)
	}
	b, _ := os.ReadFile(filepath.Join(home, ".claude.json"))
	if !strings.Contains(string(b), `"keep": 1`) || !strings.Contains(string(b), `"other": 2`) {
		t.Fatalf("trust lost other settings: %s", b)
	}
	s := Session{Dir: "/x/y", ID: "abc"}
	if got := strings.Join(a.Command(s, true), " "); got != "claude --resume abc" {
		t.Fatalf("resume: %s", got)
	}
	if got := a.Transcript(s); got != filepath.Join(home, ".claude", "projects", "-x-y", "abc.jsonl") {
		t.Fatalf("transcript: %s", got)
	}
	if !a.InputEmpty("text\n❯ \n") || a.InputEmpty("❯ half typed") || a.InputEmpty("❯\nedit queued messages") {
		t.Fatal("InputEmpty")
	}
}
