package sessionmod

import (
	"context"
	"encoding/json"

	"bytes"
	"fmt"
	"github.com/kton-protocol/kton-cockpit/cockpit/module"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fake runs a shell loop that appends every line typed into it to its transcript file.
type fake struct {
	home          string
	conversations []string
	untrusted     bool
	panel         int        // this pid counts as a panel
	keeps         bool       // the program asks whether to stop background tasks
	exit          [][]string // keys that end it; nil = C-d
	deaf          bool       // the program reads but never writes its transcript
	shows         *string    // what the screen says: "working", "idle" or "" (can't tell)
	elsewhere     bool       // Transcript names a wrong path (the caller's HOME is not the program's)
}

// real is where the program writes its transcript; the hook reports it.
func (f fake) real(s Session) string { return filepath.Join(f.home, "t-"+s.ID+".txt") }

func (f fake) Command(s Session, resume bool) []string {
	if f.deaf {
		return []string{"sh", "-c", `while IFS= read -r l; do :; done`}
	}
	return []string{"sh", "-c", `while IFS= read -r l; do printf '%s\n' "$l" >> "$0"; done`, f.real(s)}
}
func (f fake) Transcript(s Session) string {
	if f.elsewhere {
		return filepath.Join(f.home, "other-home", "t-"+s.ID+".txt")
	}
	return f.real(s)
}
func (f fake) Conversations(string) []string { return f.conversations }
func (f fake) Trusted(string) bool           { return !f.untrusted }
func (f fake) Trust(string) error            { return nil }
func (f fake) Process() string               { return "sh" }
func (f fake) Panel(pid int) bool            { return f.panel != 0 && pid == f.panel }
func (f fake) Exit() [][]string {
	if f.exit != nil {
		return f.exit
	}
	return [][]string{{"C-d"}}
}

// InputEmpty: the last line of the pane (the input line) holds no typed text.
func (f fake) InputEmpty(screen string) bool {
	if f.shows != nil && (*f.shows == "typed" || *f.shows == "dialog") { // a dialog draws its choice with ❯
		return false
	}
	lines := strings.Split(strings.TrimRight(screen, "\n"), "\n")
	return !strings.Contains(lines[len(lines)-1], "TYPED")
}
func (f fake) KeepsTasks(string) bool { return f.keeps }
func (f fake) Working(string) bool    { return f.shows != nil && *f.shows == "working" }
func (f fake) Idle(string) bool       { return f.shows != nil && *f.shows == "idle" }
func (f fake) Dialog(string) bool     { return f.shows != nil && *f.shows == "dialog" }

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
		// the test's tmux server and its socket go too (kton-coordination 15.12.: thousands were left in
		// /tmp/tmux-<uid> on a test machine)
		h.tmux("kill-server")
		os.Remove(testSocket(h.Config.Tmux))
	})
	return h
}

// testSocket is where tmux puts the socket of server -L name: $TMUX_TMPDIR (else /tmp)/tmux-<uid>/name.
func testSocket(name string) string {
	dir := os.Getenv("TMUX_TMPDIR")
	if dir == "" {
		dir = "/tmp"
	}
	return filepath.Join(dir, fmt.Sprintf("tmux-%d", os.Getuid()), name)
}

// The tests leave no tmux socket behind.
func TestATestLeavesNoTmuxSocket(t *testing.T) {
	var sock string
	t.Run("a", func(t *testing.T) {
		h := host(t, fake{})
		started(t, h)
		sock = testSocket(h.Config.Tmux)
		if _, err := os.Stat(sock); err != nil {
			t.Fatalf("no socket while it runs at %s: %v", sock, err)
		}
	})
	if _, err := os.Stat(sock); !os.IsNotExist(err) {
		t.Fatalf("socket left after the test: %s (%v)", sock, err)
	}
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
	ev := HookEvent{Event: event, SessionID: h.Config.Sessions["a"].ID}
	if f, ok := h.Adapter.(fake); ok {
		ev.Transcript = f.real(*h.Config.Sessions["a"])
	}
	if err := h.Hook(ev, &out); err != nil {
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
	// both processes named, this one first (S8 D28)
	me, other := fmt.Sprintf("This one (you): pid %d", os.Getpid()), fmt.Sprintf("The other: pid %d", os.Getppid())
	if i, j := strings.Index(out, me), strings.Index(out, other); i < 0 || j < i {
		t.Fatalf("warning does not name this process before the other: %q", out)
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

// W2 (ui-dryrun bb2 S4; MH 19.12.): a closed editor window keeps its terminal attached, so an attached session
// whose program is idle at an empty prompt is typed into; typed input there is the person's and keeps the wake.
func TestWakeTypesIntoAnAttachedSessionAtAnEmptyPrompt(t *testing.T) {
	h := host(t, fake{})
	started(t, h)
	h.watched = func(string) int { return 1 }
	if r, err := h.Wake("a", "hello"); err != nil || r != "arrived" {
		t.Fatalf("wake while attached at an empty prompt = %q, %v", r, err)
	}
	if b, _ := os.ReadFile(h.Adapter.Transcript(*h.Config.Sessions["a"])); !strings.Contains(string(b), "hello") {
		t.Fatalf("transcript %q", b)
	}
}

func TestWakeKeptWhileAttachedWithTypedInput(t *testing.T) {
	h := host(t, fake{})
	started(t, h)
	h.watched = func(string) int { return 1 }
	h.keys("a", "-l", "TYPED")
	h.wait(0.5)
	if r, _ := h.Wake("a", "hello"); r != "queued: a person is attached" {
		t.Fatalf("wake while attached with typed input = %q", r)
	}
	tr := h.Adapter.Transcript(*h.Config.Sessions["a"])
	if b, _ := os.ReadFile(tr); strings.Contains(string(b), "hello") {
		t.Fatal("typed into a person's input")
	}
	if !strings.Contains(h.screen("a"), "TYPED") || strings.Contains(h.screen("a"), "hello") {
		t.Fatalf("the person's input changed: %q", h.screen("a"))
	}
	// the person sends their line; the prompt is empty again and the flush after their turn types the wake,
	// still attached
	h.keys("a", "Enter")
	h.wait(0.5)
	h.tmux("send-keys", "-R", "-t", "=a:") // the program redraws its prompt, empty (the fake's echo stays otherwise)
	h.wait(0.3)
	if strings.Contains(h.screen("a"), "TYPED") {
		t.Fatalf("the prompt is not empty again: %q", h.screen("a"))
	}
	if r, err := h.Flush("a"); err != nil || r != "arrived" {
		t.Fatalf("flush at the next empty prompt while attached = %q, %v", r, err)
	}
	if b, _ := os.ReadFile(tr); !strings.Contains(string(b), "hello") {
		t.Fatalf("transcript %q", b)
	}
}

func TestWakeKeptWhileAttachedInATurn(t *testing.T) {
	shows := "working"
	h := host(t, fake{shows: &shows})
	started(t, h)
	h.watched = func(string) int { return 1 }
	if r, _ := h.Wake("a", "hello"); r != "queued: busy" {
		t.Fatalf("wake while attached in a turn = %q", r)
	}
	if r, _ := h.Flush("a"); r != "kept: 1 pending" {
		t.Fatalf("flush while attached in a turn = %q", r)
	}
	if b, _ := os.ReadFile(h.Adapter.Transcript(*h.Config.Sessions["a"])); strings.Contains(string(b), "hello") {
		t.Fatal("typed into a turn")
	}
}

// W3: a session the panel holds, or one with no pane, is never typed into.
func TestWakeKeptWhenPanelOrNoPane(t *testing.T) {
	h := host(t, fake{})
	h.Adopt("a", t.TempDir(), "s1")
	writeJSON(h.markerPath("a"), &Marker{Owner: "panel", PID: os.Getpid(), Since: now()})
	if r, _ := h.Wake("a", "x"); r != "queued: held by the panel" {
		t.Fatalf("panel = %q", r)
	}
	writeJSON(h.markerPath("a"), &Marker{Owner: "terminal", PID: os.Getpid(), Since: now()})
	if r, _ := h.Wake("a", "y"); r != "queued: held by the terminal" {
		t.Fatalf("no pane = %q", r)
	}
	if n := len(h.pending("a")); n != 2 {
		t.Fatalf("pending %d", n)
	}
}

// W4: a wake that never shows in the transcript is kept, not reported as arrived (P3).
func TestWakeNotArrivedIsKept(t *testing.T) {
	h := host(t, fake{deaf: true})
	started(t, h)
	h.sleep = func(float64) {}
	if r, _ := h.Wake("a", "lost"); r != "queued: typed but did not arrive" {
		t.Fatalf("deaf = %q", r)
	}
}

// S3: a program that asks whether to stop background tasks is left running.
func TestStopLeavesBackgroundTasks(t *testing.T) {
	h := host(t, fake{keeps: true, exit: [][]string{{"-l", "x"}}})
	started(t, h)
	if _, err := h.Stop("a"); err == nil || !strings.Contains(err.Error(), "session.tasks") {
		t.Fatalf("tasks: %v", err)
	}
	if _, _, up := h.pane("a"); !up {
		t.Fatal("stopped although it keeps tasks")
	}
}

// H1: the panel opening a session that runs in the terminal ends the terminal side and owns it (P2).
func TestPanelTakesBack(t *testing.T) {
	h := host(t, fake{panel: os.Getpid()})
	pane, pid := started(t, h)
	_ = pane
	out := hook(t, h, os.Getpid(), "", "SessionStart")
	if strings.Contains(out, "WARNING") {
		t.Fatalf("warned instead of taking back: %q", out)
	}
	if alive(pid) {
		t.Fatal("terminal side still runs")
	}
	if m := h.marker("a"); m == nil || m.Owner != "panel" || m.PID != os.Getpid() {
		t.Fatalf("marker %+v", m)
	}
}

func TestPlainNamesAndFlatWakes(t *testing.T) {
	h := host(t, fake{})
	if err := h.Adopt("x$(id)", t.TempDir(), ""); err == nil || !strings.Contains(err.Error(), "session.name") {
		t.Fatalf("name: %v", err)
	}
	started(t, h)
	if r, _ := h.Wake("a", "one\ntwo"); r != "arrived" {
		t.Fatalf("wake = %q", r)
	}
	b, _ := os.ReadFile(h.Adapter.Transcript(*h.Config.Sessions["a"]))
	if !strings.Contains(string(b), "one two") {
		t.Fatalf("newline not flattened: %q", b)
	}
}

// session.wake (ADR-026 A1): one look per session, later calls join it, a flush starts in the background;
// errors only for a wake that can never be delivered.
func TestRuleWakeJoinsAndQueues(t *testing.T) {
	h := host(t, fake{})
	h.Adopt("a", t.TempDir(), "s1")
	var spawned [][]string
	h.spawn = func(args ...string) error { spawned = append(spawned, args); return nil }
	if _, err := h.RuleWake("a"); err == nil || !strings.Contains(err.Error(), "look") {
		t.Fatalf("no look line: %v", err)
	}
	h.Config.Look = "new messages for you"
	if _, err := h.RuleWake(""); err == nil {
		t.Fatal("a rule with no hole must fail")
	}
	if _, err := h.RuleWake("nobody"); err == nil {
		t.Fatal("an unknown session must fail")
	}
	j1, err := h.RuleWake("a")
	if err != nil {
		t.Fatal(err)
	}
	j2, err := h.RuleWake("a")
	if err != nil || j2 != j1 || len(j1) != 36 {
		t.Fatalf("second call: %q %v, want joined %q", j2, err, j1)
	}
	if p := h.pending("a"); len(p) != 1 || p[0].Text != "new messages for you" {
		t.Fatalf("pending: %+v", p)
	}
	if want := []string{"session", "flush", "a", "--home", h.Home}; len(spawned) != 1 || strings.Join(spawned[0], " ") != strings.Join(want, " ") {
		t.Fatalf("spawned %q, want one %q", spawned, want)
	}
	h.take("a") // delivered: the next call keeps a new look
	if j3, _ := h.RuleWake("a"); len(h.pending("a")) != 1 || len(spawned) != 2 || j3 == "" {
		t.Fatalf("after delivery: %q pending %d spawned %d", j3, len(h.pending("a")), len(spawned))
	}
}

// The Stop hook hands wakes kept during the turn to a flush once the prompt is back; with none kept it starts
// nothing.
func TestStopHookFlushesKept(t *testing.T) {
	h := host(t, fake{})
	pane, pid := started(t, h)
	var spawned [][]string
	h.spawn = func(args ...string) error { spawned = append(spawned, args); return nil }
	hook(t, h, pid, pane, "UserPromptSubmit")
	hook(t, h, pid, pane, "Stop")
	if len(spawned) != 0 {
		t.Fatalf("nothing kept, but spawned %q", spawned)
	}
	hook(t, h, pid, pane, "UserPromptSubmit")
	h.keep("a", "look", "busy")
	hook(t, h, pid, pane, "Stop")
	if len(spawned) != 1 || strings.Join(spawned[0], " ") != "session flush a --after 3 --home "+h.Home {
		t.Fatalf("spawned %q", spawned)
	}
}

// Flush keeps the wakes of a session that isn't running for its next start: no wake starts a session a person
// stopped (kton-review on #361).
func TestFlushKeepsForStopped(t *testing.T) {
	h := host(t, fake{})
	h.sleep = func(float64) {}
	h.Adopt("a", t.TempDir(), "s1")
	h.keep("a", "look", whyRule)
	r, err := h.Flush("a")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, up := h.pane("a"); up {
		t.Fatalf("flush started a stopped session: %s", r)
	}
	if p := h.pending("a"); len(p) != 1 || p[0].Text != "look" {
		t.Fatalf("pending: %+v (%s)", p, r)
	}
}

// F1 (kton-review on #361): a wake typed that did not arrive is not typed again at every Stop. The real order:
// the flush types the look, the turn it starts takes the pending wakes at UserPromptSubmit, the arrival check
// fails and keeps it, and the turn's Stop must not start another flush.
func TestNotArrivedIsNotRetypedEachTurn(t *testing.T) {
	h := host(t, fake{deaf: true})
	pane, pid := started(t, h)
	var spawned [][]string
	h.spawn = func(args ...string) error { spawned = append(spawned, args); return nil }
	h.keep("a", "look", whyRule)
	for turn := 0; turn < 3; turn++ {
		inTurn := false
		h.sleep = func(float64) {
			if !inTurn {
				inTurn = true
				hook(t, h, pid, pane, "UserPromptSubmit")
			}
		}
		if m := h.marker("a"); m.Busy {
			m.Busy = false
			writeJSON(h.markerPath("a"), m)
		}
		h.Flush("a")
		h.sleep = func(float64) {}
		hook(t, h, pid, pane, "Stop")
	}
	if len(spawned) != 0 {
		t.Fatalf("a wake that did not arrive was retyped from Stop hooks: %q", spawned)
	}
	if p := h.pending("a"); len(p) != 1 || p[0].Why != "typed but did not arrive" {
		t.Fatalf("pending: %+v", p)
	}
	// it goes as context at the next prompt
	if out := hook(t, h, pid, pane, "UserPromptSubmit"); !strings.Contains(out, "look") {
		t.Fatalf("not handed over at the next prompt: %q", out)
	}
}

// The listener finds the action through the port; it reads the instance at KTON_SESSION_HOME.
func TestWakeActionRegistered(t *testing.T) {
	a, m, ok := module.LookupAction("session.wake")
	if !ok || m.Name != "session" {
		t.Fatal("session.wake is not registered")
	}
	t.Setenv("KTON_SESSION_HOME", t.TempDir())
	if _, err := a.Run(context.Background(), "", module.ActionInput{Rule: "r", Claim: "c", Hole: "nobody"}); err == nil {
		t.Fatal("an unknown session must fail")
	}
}

// The detach hook passes paths with $, " and ` through tmux and sh unchanged (kton-review on #358).
func TestDetachHookQuoting(t *testing.T) {
	h := host(t, fake{})
	started(t, h)
	odd := filepath.Join(t.TempDir(), `a $HOME "b" `+"`c`")
	if err := os.MkdirAll(odd, 0o755); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "args")
	exe := filepath.Join(odd, "rec")
	os.WriteFile(exe, []byte("#!/bin/sh\nfor a in \"$@\"; do printf '%s\\n' \"$a\"; done > '"+out+"'\n"), 0o755)
	cmd, ok := detachHook(exe, "a", odd)
	if !ok {
		t.Fatal("no hook")
	}
	src := filepath.Join(t.TempDir(), "src.tmux")
	os.WriteFile(src, []byte(strings.Replace(cmd, "run-shell -b", "run-shell", 1)+"\n"), 0o644)
	if o, err := h.tmux("source-file", src); err != nil {
		t.Fatalf("source-file: %v %s", err, o)
	}
	b, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := string(b), "session\nflush\na\n--home\n"+odd+"\n"; got != want {
		t.Fatalf("args %q, want %q", got, want)
	}
	if _, ok := detachHook(exe, "a", "/x/it's"); ok {
		t.Fatal("a path with a single quote must get no hook")
	}
}

// Flush keeps the wakes again when delivering them fails.
func TestFlushKeepsWakesOnError(t *testing.T) {
	h := host(t, fake{})
	h.keep("ghost", "kept", "busy")
	writeJSON(h.markerPath("ghost"), &Marker{Owner: "terminal", PID: os.Getpid(), Pane: "%0", Since: now()})
	if _, err := h.Flush("ghost"); err == nil {
		t.Fatal("no error for a session the config doesn't have")
	}
	if p := h.pending("ghost"); len(p) != 1 || p[0].Text != "kept" {
		t.Fatalf("pending after a failed flush: %+v", p)
	}
}

// A rule's wake id says where the wake stands: kept, then delivered as context at the next prompt
// (userinterface 03.12.: the window must see which session a wake reached and when).
func TestWakesTraceContext(t *testing.T) {
	h := host(t, fake{})
	pane, pid := started(t, h)
	h.Config.Look = "look"
	h.spawn = func(...string) error { return nil }
	hook(t, h, pid, pane, "UserPromptSubmit") // busy: the look waits
	id, err := h.RuleWake("a")
	if err != nil {
		t.Fatal(err)
	}
	if w, err := h.Wakes(id); err != nil || len(w) != 1 || w[0].State != "kept" || w[0].Session != "a" {
		t.Fatalf("kept: %+v %v", w, err)
	}
	hook(t, h, pid, pane, "UserPromptSubmit")
	if w, err := h.Wakes(id); err != nil || len(w) != 1 || w[0].State != "delivered" || w[0].How != "context" || w[0].DeliveredAt == "" {
		t.Fatalf("delivered: %+v %v", w, err)
	}
	if _, err := h.Wakes("no-such-wake"); err == nil || !strings.Contains(err.Error(), "session.wake-unknown") {
		t.Fatalf("unknown id: %v", err)
	}
}

// A flush that types the look records it as typed.
func TestWakesTraceTyped(t *testing.T) {
	h := host(t, fake{})
	started(t, h)
	h.Config.Look = "look typed"
	h.spawn = func(...string) error { return nil }
	id, _ := h.RuleWake("a")
	if r, err := h.Flush("a"); err != nil || r != "arrived" {
		t.Fatalf("flush: %q %v", r, err)
	}
	if w, err := h.Wakes(id); err != nil || len(w) != 1 || w[0].State != "delivered" || w[0].How != "typed" {
		t.Fatalf("delivered: %+v %v", w, err)
	}
}

// A flush whose text did not arrive keeps the wake under its id.
func TestWakesKeepIDWhenNotArrived(t *testing.T) {
	h := host(t, fake{deaf: true})
	started(t, h)
	h.sleep = func(float64) {}
	h.Config.Look = "look deaf"
	h.spawn = func(...string) error { return nil }
	id, _ := h.RuleWake("a")
	h.Flush("a")
	if w, err := h.Wakes(id); err != nil || len(w) != 1 || w[0].State != "kept" || w[0].Why != "typed but did not arrive" {
		t.Fatalf("kept again: %+v %v", w, err)
	}
}

// E1 stall (03.12.): a turn interrupted with Escape runs no Stop hook, so its marker stays busy for good. An
// idle, empty prompt on screen overrides it: the kept wake goes out.
func TestStaleBusyIsNotBusy(t *testing.T) {
	shows := "idle"
	h := host(t, fake{shows: &shows})
	pane, pid := started(t, h)
	hook(t, h, pid, pane, "UserPromptSubmit") // the turn that was interrupted: no Stop follows
	if st, _ := h.Who("a"); st.Busy {
		t.Fatal("an idle screen with a busy marker is listed busy")
	}
	if r, _ := h.Wake("a", "after the interrupt"); r != "arrived" {
		t.Fatalf("wake = %q", r)
	}
	shows = "" // the screen can't tell: the marker stands
	hook(t, h, pid, pane, "UserPromptSubmit")
	if r, _ := h.Wake("a", "x"); r != "queued: "+whyBusy {
		t.Fatalf("busy marker, unknown screen: %q", r)
	}
}

// A turn showing on screen counts as busy before its hook marked it (another wake just started it).
func TestWorkingScreenIsBusy(t *testing.T) {
	shows := "working"
	h := host(t, fake{shows: &shows})
	started(t, h)
	if r, _ := h.Wake("a", "x"); r != "queued: "+whyBusy {
		t.Fatalf("wake into a working screen = %q", r)
	}
	if st, _ := h.Who("a"); !st.Busy {
		t.Fatal("a working screen is not listed busy")
	}
}

// E1 stall: the retry pressed Escape into the turn that had started meanwhile and interrupted it. Now a
// working screen at the retry keeps the wake and presses nothing.
func TestRetryNeverInterruptsATurn(t *testing.T) {
	shows := ""
	h := host(t, fake{deaf: true, shows: &shows})
	started(t, h)
	h.sleep = func(float64) { shows = "working" } // the first try's text started a turn
	if r, _ := h.Wake("a", "look"); r != typedUnconfirmed {
		t.Fatalf("wake = %q", r)
	}
	if strings.Contains(h.screen("a"), "^[") {
		t.Fatalf("Escape was pressed into the turn:\n%s", h.screen("a"))
	}
	// kton-review P1 on #376: not kept, so no later flush types it a second time
	if p := h.pending("a"); len(p) != 0 {
		t.Fatalf("kept for a second typing: %+v", p)
	}
}

// A kept wake flushed into a turn that starts without visible arrival is recorded, not kept again.
func TestFlushRecordsTypedUnconfirmed(t *testing.T) {
	shows := ""
	h := host(t, fake{deaf: true, shows: &shows})
	started(t, h)
	h.Config.Look = "look"
	h.spawn = func(...string) error { return nil } // the flush runs here, not in the background
	id, err := h.RuleWake("a")
	if err != nil {
		t.Fatal(err)
	}
	h.sleep = func(float64) { shows = "working" }
	if r, _ := h.Flush("a"); r != typedUnconfirmed {
		t.Fatalf("flush = %q", r)
	}
	if p := h.pending("a"); len(p) != 0 {
		t.Fatalf("kept: %+v", p)
	}
	w, err := h.Wakes(id)
	if err != nil || len(w) != 1 || w[0].How != "typed, unconfirmed" {
		t.Fatalf("trace %+v, %v", w, err)
	}
}

// Two wakes never type at once; a lock left by a dead process is taken over after two minutes.
func TestOneWakeTypesAtATime(t *testing.T) {
	h := host(t, fake{})
	started(t, h)
	lock := filepath.Join(h.Home, "state", "a.typing")
	os.WriteFile(lock, []byte("1 then\n"), 0o600)
	if r, _ := h.Wake("a", "x"); r != "queued: "+whyBusy {
		t.Fatalf("wake while another types = %q", r)
	}
	old := time.Now().Add(-3 * time.Minute)
	os.Chtimes(lock, old, old)
	if r, _ := h.Wake("a", "y"); r != "arrived" {
		t.Fatalf("wake after a stale lock = %q", r)
	}
	if _, err := os.Stat(lock); !os.IsNotExist(err) {
		t.Fatal("lock left behind")
	}
}

func TestClaudeWorkingIdle(t *testing.T) {
	var a ClaudeAdapter
	turn := "● Reading\n───\n❯ \n───\n  ⏵⏵ auto mode on · esc to interrupt\n"
	idle := "done\n───\n❯ \n───\n  ⏵⏵ auto mode on (shift+tab to cycle)\n"
	dialog := "Is this a directory you trust?\n ❯ No, exit\n   Yes, add it\n Enter to confirm · Esc to cancel\n"
	if !a.Working(turn) || a.Idle(turn) {
		t.Fatal("turn")
	}
	if a.Working(idle) || !a.Idle(idle) {
		t.Fatal("idle")
	}
	if a.Working(dialog) || a.Idle(dialog) {
		t.Fatal("a dialog is neither working nor idle")
	}
}

// Persona stalls (03.12.): the listener runs under the window's HOME, so the adapter's transcript path was not
// the program's; the arrival check never saw the wake, and the retry pressed Escape into the turn the wake had
// started. The path the program reported to its hook is used.
func TestArrivalUsesTheProgramsTranscript(t *testing.T) {
	h := host(t, fake{elsewhere: true})
	started(t, h)
	if r, _ := h.Wake("a", "look"); r != "arrived" {
		t.Fatalf("wake = %q", r)
	}
	if p := h.pending("a"); len(p) != 0 {
		t.Fatalf("kept although it arrived: %+v", p)
	}
}

// MH 03.12. (workbench MVP, a): one state word per session, and "prompt" when it waits at a dialog.
func TestListState(t *testing.T) {
	shows := ""
	h := host(t, fake{shows: &shows})
	if err := h.Adopt("a", t.TempDir(), ""); err != nil {
		t.Fatal(err)
	}
	if st, _ := h.Who("a"); st.State != "stopped" || st.Waiting || st.Wakes != "" {
		t.Fatalf("stopped: %+v", st)
	}
	h.keep("a", "look", whyRule)
	if st, _ := h.Who("a"); !st.Waiting || st.Pending != 1 || st.Wakes != "1 waiting" {
		t.Fatalf("waiting: %+v", st)
	}
	h.take("a")
	pane, pid, _ := func() (string, int, bool) { h.Start("a", false); return h.pane("a") }()
	hook(t, h, pid, pane, "SessionStart")
	for _, c := range []struct{ shows, want string }{
		{"", "idle"}, {"working", "busy"}, {"dialog", "prompt"},
	} {
		shows = c.shows
		if st, _ := h.Who("a"); st.State != c.want {
			t.Fatalf("screen %q: state %q, want %q", c.shows, st.State, c.want)
		}
	}
}

func TestClaudeDialog(t *testing.T) {
	var a ClaudeAdapter
	for _, d := range []string{
		" Is this a directory you trust?\n ❯ No, exit\n   Yes, add it\n Enter to confirm · Esc to cancel\n",
		"  You have 1 unsent feedback draft\n  Enter to review & send · Esc to discard and exit\n",
		"Do you trust the files in this folder?\n\n❯ 1. Yes, proceed\n  2. No, exit\n\nEnter to confirm · Esc to cancel\n",
		// seen on ai1 03.12. (an --add-dir trust prompt at resume)
		" ❯ No, exit\n   Yes, add it\n Esc to exit · To add it, press ↓ to Yes, then Enter (your text is kept)\n",
	} {
		if !a.Dialog(d) {
			t.Fatalf("not a dialog: %q", d)
		}
	}
	for _, n := range []string{
		"done\n───\n❯ \n───\n  ⏵⏵ auto mode on (shift+tab to cycle)\n",
		"● Reading\n❯ \n  ⏵⏵ auto mode on · esc to interrupt\n",
		"❯ press enter to send\n  ⏵⏵ auto mode on (shift+tab to cycle)\n",
	} {
		if a.Dialog(n) {
			t.Fatalf("not a dialog, read as one: %q", n)
		}
	}
}

// kton-review on #378: no turn, but the wake's text still in the input line (its Enter swallowed). One Enter
// sends it; no Escape, no second typing.
func TestUnsentTextGetsOneEnter(t *testing.T) {
	shows := ""
	h := host(t, fake{deaf: true, shows: &shows})
	started(t, h)
	n := 0
	h.sleep = func(float64) { // first try: the text stays in the input; the Enter of the retry starts a turn
		n++
		switch {
		case n == 2:
			shows = "typed"
		case n == 60:
			shows = "working"
		}
	}
	if r, _ := h.Wake("a", "look"); r != typedUnconfirmed {
		t.Fatalf("wake = %q", r)
	}
	if strings.Count(h.screen("a"), "look") != 1 || strings.Contains(h.screen("a"), "^[") {
		t.Fatalf("typed twice or Escape pressed:\n%s", h.screen("a"))
	}
	if len(h.pending("a")) != 0 {
		t.Fatalf("kept: %+v", h.pending("a"))
	}
}

// Still unsent after that Enter: kept as not sent, which no flush types again.
func TestStillUnsentIsKeptNotRetyped(t *testing.T) {
	shows := ""
	h := host(t, fake{deaf: true, shows: &shows})
	started(t, h)
	h.sleep = func(float64) { shows = "typed" }
	if r, _ := h.Wake("a", "look"); r != "queued: "+whyNotSent {
		t.Fatalf("wake = %q", r)
	}
	p := h.pending("a")
	if len(p) != 1 || retypable(p[0]) {
		t.Fatalf("pending: %+v", p)
	}
	if strings.Count(h.screen("a"), "look") != 1 {
		t.Fatalf("typed twice:\n%s", h.screen("a"))
	}
}

// kton-review F1 on #380: a dialog draws its choice with ❯ and looks like typed input; Enter would answer it
// for the person. A session at a dialog is typed nothing and pressed nothing; the wake waits (retypable).
func TestDialogGetsNothingTypedOrPressed(t *testing.T) {
	shows := "dialog"
	h := host(t, fake{deaf: true, shows: &shows})
	started(t, h)
	if r, _ := h.Wake("a", "look"); r != "queued: "+whyDialog {
		t.Fatalf("wake = %q", r)
	}
	if strings.Contains(h.screen("a"), "look") {
		t.Fatalf("typed into a dialog:\n%s", h.screen("a"))
	}
	if p := h.pending("a"); len(p) != 1 || !retypable(p[0]) {
		t.Fatalf("pending: %+v", p)
	}
}

// A dialog that appears after the first try: the retry presses nothing.
func TestRetryPressesNothingIntoADialog(t *testing.T) {
	shows := ""
	h := host(t, fake{deaf: true, shows: &shows})
	started(t, h)
	h.sleep = func(float64) { shows = "dialog" }
	if r, _ := h.Wake("a", "look"); r != "queued: "+whyDialog {
		t.Fatalf("wake = %q", r)
	}
	if strings.Count(h.screen("a"), "look") != 1 || strings.Contains(h.screen("a"), "^[") {
		t.Fatalf("typed twice or Escape:\n%s", h.screen("a"))
	}
}

// serve offers session/list, session/tree and session/wakes, read only, on the serve process's own instance (ui-shell 08.12.).
func TestServeMethods(t *testing.T) {
	m, ok := module.Lookup("session")
	if !ok {
		t.Fatal("the session module is not registered")
	}
	ms := m.Methods
	for _, name := range []string{"session/list", "session/tree", "session/wakes"} {
		if _, ok := ms[name]; !ok {
			t.Fatalf("%s is not offered", name)
		}
		for _, r := range module.ReservedMethods {
			if r == name {
				t.Fatalf("%s is a core method", name)
			}
		}
	}
	t.Setenv("KTON_SESSION_HOME", t.TempDir())
	ctx := context.Background()
	call := func(name string, p any) (any, error) { return ms[name].Call(ctx, nil, "", p) }
	if l, err := call("session/list", ms["session/list"].Params()); err != nil || len(l.([]State)) != 0 {
		t.Fatalf("empty instance: list %v, %v", l, err)
	} else if b, _ := json.Marshal(l); string(b) != "[]" {
		t.Fatalf("an empty list is [] as the command prints it, got %s", b)
	}
	if tr, err := call("session/tree", ms["session/tree"].Params()); err != nil {
		t.Fatal(err)
	} else if b, _ := json.Marshal(tr); string(b) != `{"root":"local","nodes":[{"node":"local","label":"local","kind":"group"}],"problems":[]}` {
		t.Fatalf("an empty instance's tree is its root alone, got %s", b)
	}
	if w, err := call("session/wakes", ms["session/wakes"].Params()); err != nil || len(w.([]WakeState)) != 0 {
		t.Fatalf("empty instance: wakes %v, %v", w, err)
	}
	if _, err := call("session/wakes", &WakesRequest{Wake: "nosuch"}); err == nil || !strings.Contains(err.Error(), "session.wake-unknown") {
		t.Fatalf("an unknown wake id must be session.wake-unknown, got %v", err)
	}
}

// What was kept for a stopped session reaches it as it starts, before any prompt (S8 D24).
func TestStartTellsWhatWasKept(t *testing.T) {
	h := host(t, fake{})
	if err := h.Adopt("a", t.TempDir(), ""); err != nil {
		t.Fatal(err)
	}
	h.keep("a", "look at thread 6cdb793c", whyRule) // kept while it was stopped
	h.Config.Sessions["a"].ID = "s-start"
	h.Start("a", false)
	pane, pid, up := h.pane("a")
	if !up {
		t.Fatal("not running")
	}
	out := hook(t, h, pid, pane, "SessionStart")
	if !strings.Contains(out, "look at thread 6cdb793c") || !strings.Contains(out, `"hookEventName":"SessionStart"`) {
		t.Fatalf("start did not tell the kept wake: %q", out)
	}
	if p := h.pending("a"); len(p) != 0 {
		t.Fatalf("still kept after start: %+v", p)
	}
	if out := hook(t, h, pid, pane, "UserPromptSubmit"); strings.Contains(out, "6cdb793c") {
		t.Fatalf("told twice: %q", out)
	}
}

// MH 11.12. (Claude tab): open hands a session's conversation to a window at a clean point, with the
// reason when it can't, and says how to resume it; a protected session can be opened (it goes on in the tab).
func TestOpenHandsTheConversationToAWindow(t *testing.T) {
	h := host(t, fake{})
	pane, pid := started(t, h)
	h.Config.Protected = []string{"a"}
	hook(t, h, pid, pane, "UserPromptSubmit")
	if _, err := h.Open("a"); err == nil || !strings.Contains(err.Error(), "session.busy") {
		t.Fatalf("busy: %v", err)
	}
	hook(t, h, pid, pane, "Stop")
	h.keys("a", "-l", "TYPED")
	h.wait(0.5)
	if _, err := h.Open("a"); err == nil || !strings.Contains(err.Error(), "session.input") {
		t.Fatalf("typed input: %v", err)
	}
	h.keys("a", "Enter")
	h.keys("a", "-l", "sent")
	h.keys("a", "Enter")
	h.wait(0.5)
	o, err := h.Open("a")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	s := h.Config.Sessions["a"]
	if o.ID != s.ID || o.Dir != s.Dir || o.Program == "" {
		t.Fatalf("opening %+v for %+v", o, s)
	}
	if want := h.Adapter.Command(*s, true); strings.Join(append([]string{o.Program}, o.Args...), " ") != strings.Join(want, " ") {
		t.Fatalf("command %s %v, want %v", o.Program, o.Args, want)
	}
	if st, _ := h.Who("a"); st.Running {
		t.Fatalf("still running in tmux after open: %+v", st)
	}
	// closing the tab hands it back: it runs in tmux again
	if err := h.Handover("a", 0); err != nil {
		t.Fatalf("handover: %v", err)
	}
	if _, _, up := h.pane("a"); !up {
		t.Fatal("not back in tmux after handover")
	}
}

// A turn that ends on an API error fires StopFailure, not Stop: the session is idle again and its kept wakes
// go in (a dry-run session, 14.12.: busy stayed set and the wakes waited).
func TestATurnEndingOnAnAPIErrorFreesTheSession(t *testing.T) {
	h := host(t, fake{})
	pane, pid := started(t, h)
	hook(t, h, pid, pane, "UserPromptSubmit")
	if r, _ := h.Wake("a", "kept"); r != "queued: busy" {
		t.Fatalf("wake while busy = %q", r)
	}
	hook(t, h, pid, pane, "StopFailure")
	if st, _ := h.Who("a"); st.Busy {
		t.Fatalf("busy after StopFailure: %+v", st)
	}
	if r, err := h.Flush("a"); r != "arrived" || err != nil {
		t.Fatalf("flush after StopFailure = %q, %v", r, err)
	}
	if !strings.Contains(string(HookSettings("hook")), "StopFailure") {
		t.Errorf("the hook settings do not ask for StopFailure")
	}
}

// A cockpit in a window never starts a session (ui-dryrun 15.12.: a hand-back started storytelling's tmux in
// the window's container): start refuses, and a wake through it is kept for the host's next start.
func TestAWindowNeverStartsASession(t *testing.T) {
	h := host(t, fake{})
	if err := h.Adopt("a", t.TempDir(), "11111111-2222-3333-4444-555555555555"); err != nil {
		t.Fatal(err)
	}
	t.Setenv("KTON_SESSION_NO_START", "1")
	if err := h.Start("a", false); err == nil || !strings.Contains(err.Error(), "session.nostart") {
		t.Fatalf("start in a window: %v", err)
	}
	if r, err := h.Wake("a", "look"); err != nil || !strings.HasPrefix(r, "queued: could not start: session.nostart") {
		t.Fatalf("wake in a window = %q, %v", r, err)
	}
	if st, _ := h.Who("a"); st.Running || st.Pending != 1 {
		t.Fatalf("after the wake: %+v, want not running, 1 kept", st)
	}
	// the panel's hand-back (SessionEnd's handover) starts nothing in a window either (ui-dryrun 15.12., 13:03Z)
	if err := h.Handover("a", 0); err == nil || !strings.Contains(err.Error(), "session.nostart") {
		t.Fatalf("handover in a window: %v", err)
	}
	if _, _, up := h.pane("a"); up {
		t.Fatal("handover in a window started the session")
	}
	t.Setenv("KTON_SESSION_NO_START", "0")
	if err := h.Start("a", false); err != nil {
		t.Fatalf("start on the host (0): %v", err)
	}
}
