package sessionmod

import (
	"context"
	"os"
	"strings"
	"testing"
)

// draws is drawing (it draws its prompt after delay) that also appends every line typed into it to its transcript,
// as the fake does.
type draws struct{ drawing }

func (d draws) Command(s Session, resume bool) []string {
	return []string{"sh", "-c", `sleep "$1"; printf '\n%s' "$2"; while IFS= read -r l; do printf '%s\n' "$l" >> "$3"; done`,
		"sh", d.delay, placeholder, d.real(s)}
}

func spawns(h *Host) *[][]string {
	var spawned [][]string
	h.spawn = func(args ...string) error { spawned = append(spawned, args); return nil }
	return &spawned
}

func wakeState(t *testing.T, h *Host, id string) WakeState {
	t.Helper()
	ws, err := h.Wakes(id)
	if err != nil || len(ws) != 1 {
		t.Fatalf("wake %s: %+v %v", id, ws, err)
	}
	return ws[0]
}

// ui-dryrun bb2 on v0.5.40: a wake kept while a take held the session (a window ran the program outside tmux) was
// handed to the restarted program as SessionStart context and marked delivered; that starts no turn, so the
// session sat at its prompt and the wake went unanswered and unseen. At a restart in tmux the wake is typed, once
// the program shows its empty prompt, and recorded as typed.
func TestAWakeKeptDuringATakeIsTypedOnceTheRestartedPromptIsDrawn(t *testing.T) {
	h := drawingHost(t, "1")
	h.Adapter = draws{h.Adapter.(drawing)}
	spawned := spawns(h)
	const look = "look: new messages"
	if err := h.keepPending("a", Pending{Text: look, Why: whyHeld + "terminal", At: now(), ID: "w-bb2"}); err != nil {
		t.Fatal(err)
	}
	// the window's process ended; the module starts the session again in tmux and its SessionStart hook runs at
	// once, before the program has drawn its prompt
	if err := h.Start("a", false); err != nil {
		t.Fatal(err)
	}
	pane, pid, up := h.pane("a")
	if !up {
		t.Fatal("not running after start")
	}
	if out := hook(t, h, pid, pane, "SessionStart"); strings.Contains(out, look) {
		t.Fatalf("handed over as SessionStart context, where no turn follows: %q", out)
	}
	if w := wakeState(t, h, "w-bb2"); w.State != "kept" {
		t.Fatalf("marked %s (%s) before it reached the session", w.State, w.How)
	}
	want := "session flush a --settle --home " + h.Home
	if len(*spawned) != 1 || strings.Join((*spawned)[0], " ") != want {
		t.Fatalf("spawned %q, want one %q", *spawned, want)
	}
	// what that flush runs
	if r, err := h.flush("a", true); err != nil || r != "arrived" {
		t.Fatalf("flush --settle = %q, %v", r, err)
	}
	if w := wakeState(t, h, "w-bb2"); w.State != "delivered" || w.How != "typed" || w.DeliveredAt == "" {
		t.Fatalf("wake %+v, want delivered, typed", w)
	}
	scr := plain(h.screen("a"))
	if i, j := strings.Index(scr, "❯"), strings.Index(scr, look); i < 0 || j < i {
		t.Fatalf("the look line was not typed into the drawn prompt: %q", scr)
	}
	if st, _ := h.Who("a"); st.Pending != 0 || st.Waiting {
		t.Fatalf("still kept after it arrived: %+v", st)
	}
}

// A restart whose program never shows an empty prompt within the bound: the wake stays kept, nothing is typed,
// and session list shows it waiting.
func TestAWakeAtARestartThatNeverSettlesStaysKept(t *testing.T) {
	h := drawingHost(t, "") // never draws its prompt
	spawns(h)
	waited := 0.0
	h.sleep = func(s float64) { waited += s }
	const look = "look: new messages"
	h.keepPending("a", Pending{Text: look, Why: whyHeld + "terminal", At: now(), ID: "w-never"})
	if err := h.Start("a", false); err != nil {
		t.Fatal(err)
	}
	pane, pid, _ := h.pane("a")
	hook(t, h, pid, pane, "SessionStart")
	r, err := h.flush("a", true)
	if err != nil || !strings.HasPrefix(r, "kept: 1 pending, shows no empty prompt after 10s") {
		t.Fatalf("flush --settle = %q, %v", r, err)
	}
	if waited < handoverReady-0.5 || waited > handoverReady+0.5 {
		t.Fatalf("waited %gs, want about %gs", waited, handoverReady)
	}
	if strings.Contains(h.screen("a"), look) {
		t.Fatal("typed into a program that never showed its prompt")
	}
	if w := wakeState(t, h, "w-never"); w.State != "kept" || w.Why != whyHeld+"terminal" {
		t.Fatalf("wake %+v, want kept as it was", w)
	}
	l, err := h.List()
	if err != nil || len(l) != 1 || !l[0].Waiting || l[0].Wakes != "1 waiting" {
		t.Fatalf("session list does not show it waiting: %+v %v", l, err)
	}
}

// A session started outside tmux (no pane to type into) gets no flush and no SessionStart context: its kept wakes
// go as context with its first prompt, where a turn starts, once.
func TestAStartOutsideTmuxKeepsTheWakeForItsFirstPrompt(t *testing.T) {
	h := host(t, fake{})
	spawned := spawns(h)
	if err := h.Adopt("a", t.TempDir(), "s-outside"); err != nil {
		t.Fatal(err)
	}
	h.keepPending("a", Pending{Text: "look at thread 6cdb793c", Why: whyRule, At: now(), ID: "w-out"})
	if out := hook(t, h, os.Getpid(), "", "SessionStart"); strings.Contains(out, "6cdb793c") {
		t.Fatalf("handed over as SessionStart context: %q", out)
	}
	if len(*spawned) != 0 {
		t.Fatalf("a flush for a session with no pane: %q", *spawned)
	}
	if w := wakeState(t, h, "w-out"); w.State != "kept" {
		t.Fatalf("wake %+v, want kept", w)
	}
	out := hook(t, h, os.Getpid(), "", "UserPromptSubmit")
	if !strings.Contains(out, "look at thread 6cdb793c") || !strings.Contains(out, `"hookEventName":"UserPromptSubmit"`) {
		t.Fatalf("the first prompt did not carry the kept wake: %q", out)
	}
	if w := wakeState(t, h, "w-out"); w.State != "delivered" || w.How != "context" {
		t.Fatalf("wake %+v, want delivered as context", w)
	}
	hook(t, h, os.Getpid(), "", "Stop")
	if out := hook(t, h, os.Getpid(), "", "UserPromptSubmit"); strings.Contains(out, "6cdb793c") {
		t.Fatalf("told twice: %q", out)
	}
}

// The command the SessionStart hook starts, `session flush <name> --settle`, waits for the drawn prompt too.
func TestTheFlushSettleCommandWaitsForThePrompt(t *testing.T) {
	h := drawingHost(t, "1")
	h.Adapter = draws{h.Adapter.(drawing)}
	spawns(h)
	const look = "look: new messages"
	h.keepPending("a", Pending{Text: look, Why: whyHeld + "terminal", At: now(), ID: "w-cmd"})
	if err := h.Start("a", false); err != nil {
		t.Fatal(err)
	}
	pane, pid, _ := h.pane("a")
	h.pid = func() int { return pid }
	t.Setenv("TMUX_PANE", pane)
	s := h.Config.Sessions["a"]
	if err := h.Hook(HookEvent{Event: "SessionStart", SessionID: s.ID, Transcript: h.Adapter.(draws).real(*s)}, &strings.Builder{}); err != nil {
		t.Fatal(err)
	}
	if err := cmdFlush(context.Background(), []string{"a", "--settle", "--home", h.Home}); err != nil {
		t.Fatal(err)
	}
	scr := plain(h.screen("a"))
	if i, j := strings.Index(scr, "❯"), strings.Index(scr, look); i < 0 || j < i {
		t.Fatalf("the look line was not typed into the drawn prompt: %q", scr)
	}
	if w := wakeState(t, h, "w-cmd"); w.State != "delivered" || w.How != "typed" {
		t.Fatalf("wake %+v, want delivered, typed", w)
	}
}
