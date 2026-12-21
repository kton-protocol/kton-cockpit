package sessionmod

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit/module"
)

// MH 19.12.: a lane's row in the workbench's Sessions pane says idle, running, attached, conversation open, held, or
// stopped, and how many wakes wait. Status is that word, from the fields List already has; State keeps its words.
func TestStatusIsTheWordAPaneRenders(t *testing.T) {
	for _, c := range []struct {
		st   State
		want string
	}{
		{State{State: "stopped"}, "stopped"},
		{State{Running: false, Owner: "panel", State: "held"}, "stopped"},
		{State{Running: true, Owner: "panel", State: "held"}, "conversation"},
		{State{Running: true, Owner: "panel", State: "held", Taken: "t1"}, "conversation"},
		{State{Running: true, Owner: "terminal", State: "idle", Taken: "t1"}, "held"},
		{State{Running: true, Owner: "terminal", Attached: 1, State: "attached", Taken: "t1"}, "held"},
		// MH 21.12.: a take a window's conversation view holds (take --conversation) is conversation, not held, and before
		// attached as a panel's is: the wakes are kept either way, and the pane must show the view
		{State{Running: true, Owner: "terminal", State: "idle", Taken: "t1", TakenConversation: true}, "conversation"},
		{State{Running: true, Owner: "terminal", Attached: 1, State: "attached", Taken: "t1", TakenConversation: true}, "conversation"},
		{State{Running: true, Busy: true, State: "busy", Taken: "t1", TakenConversation: true}, "conversation"},
		// MH/bb3 21.12. (v0.5.44): a marked take says conversation also while nothing runs (Open conversation has
		// ended the tmux pane and the view is not up yet), until its release or lapse; was stopped (#933)
		{State{Running: false, Taken: "t1", TakenConversation: true}, "conversation"},
		{State{Running: false, State: "stopped", Taken: "t1", TakenConversation: true}, "conversation"},
		{State{Running: false, State: "stopped", Taken: "t1"}, "stopped"},               // a plain take: stopped, as before
		{State{Running: false, State: "stopped", TakenConversation: true}, "stopped"},   // the mark without a take: released
		{State{Running: false, Owner: "panel", PID: 4242, State: "stopped"}, "stopped"}, // a panel without a take, its pid dead
		{State{Running: true, State: "idle", TakenConversation: true}, "idle"},          // the mark says nothing without a take
		{State{Running: true, Attached: 1, State: "attached"}, "attached"},
		{State{Running: true, Attached: 1, State: "prompt"}, "attached"},
		{State{Running: true, Busy: true, State: "busy"}, "running"},
		{State{Running: true, State: "prompt"}, "running"},
		{State{Running: true, State: "idle"}, "idle"},
	} {
		got := statusOf(c.st)
		if got != c.want {
			t.Errorf("%+v: status %q, want %q", c.st, got, c.want)
		}
		if !slices.Contains(statusWords, got) {
			t.Errorf("%q is not a status word", got)
		}
	}
}

// session list --json adds status and newest; pending counts the kept wakes; newest is what the newest kept wake
// says it is about, left out when it says nothing; the host's list for a read-only reader carries both.
func TestListCarriesStatusPendingAndNewest(t *testing.T) {
	h := host(t, fake{})
	if err := h.Adopt("a", t.TempDir(), "s-a"); err != nil {
		t.Fatal(err)
	}
	st, _ := h.Who("a")
	if st.Status != "stopped" || st.Pending != 0 || st.Newest != nil {
		t.Fatalf("stopped, nothing kept: %+v", st)
	}
	h.keepPending("a", Pending{Text: "look", Why: whyRule, At: now(), ID: "w1"})
	if st, _ := h.Who("a"); st.Pending != 1 || st.Newest != nil {
		t.Fatalf("a wake that says nothing of itself: %+v", st)
	}
	h.keepPending("a", Pending{Text: "look", Why: whyBusy, At: now(), Area: "runtime", Subject: "lane states", Thread: "6cdb793c"})
	l, err := h.List()
	if err != nil || len(l) != 1 {
		t.Fatal(l, err)
	}
	if want := (Newest{Area: "runtime", Subject: "lane states", Thread: "6cdb793c"}); l[0].Pending != 2 || l[0].Newest == nil || *l[0].Newest != want {
		t.Fatalf("newest: %+v", l[0])
	}
	var b bytes.Buffer
	if err := writeList(&b, l, true, tableAt()); err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{`"pending": 2`, `"state": "stopped"`, `"status": "stopped"`,
		`"newest": {` + "\n" + `      "area": "runtime",` + "\n" + `      "subject": "lane states",` + "\n" + `      "thread": "6cdb793c"` + "\n" + `    }`} {
		if !strings.Contains(b.String(), s) {
			t.Fatalf("--json lacks %s:\n%s", s, b.String())
		}
	}
	h.canWrite = func() bool { return false }
	r, err := h.List()
	if err != nil || len(r) != 1 || r[0].Status != "stopped" || r[0].Newest == nil || r[0].Newest.Thread != "6cdb793c" {
		t.Fatalf("the reader's list: %+v %v", r, err)
	}
}

// (3) A lane whose conversation is open (its conversation view, the panel) gets nothing typed: a wake is kept, counted, and
// its row says conversation; the person's next prompt in the view carries it as context, once.
func TestAWakeToAnOpenViewIsKeptAndGivenAtTheNextPromptOnce(t *testing.T) {
	h := host(t, fake{panel: os.Getpid()})
	if err := h.Adopt("a", t.TempDir(), "s-view"); err != nil {
		t.Fatal(err)
	}
	hook(t, h, os.Getpid(), "", "SessionStart") // the view resumes the conversation
	if st, _ := h.Who("a"); st.Status != "conversation" || st.Owner != "panel" {
		t.Fatalf("open in the view: %+v", st)
	}
	if r, err := h.Wake("a", "look at thread 77aa"); err != nil || r != "queued: held by the panel" {
		t.Fatalf("wake = %q, %v", r, err)
	}
	if st, _ := h.Who("a"); st.Status != "conversation" || st.Pending != 1 || !st.Waiting {
		t.Fatalf("after the wake: %+v", st)
	}
	out := hook(t, h, os.Getpid(), "", "UserPromptSubmit")
	if !strings.Contains(out, "look at thread 77aa") || !strings.Contains(out, `"hookEventName":"UserPromptSubmit"`) {
		t.Fatalf("the prompt did not carry the kept wake: %q", out)
	}
	if st, _ := h.Who("a"); st.Pending != 0 {
		t.Fatalf("still kept after its prompt: %+v", st)
	}
	hook(t, h, os.Getpid(), "", "Stop")
	if out := hook(t, h, os.Getpid(), "", "UserPromptSubmit"); strings.Contains(out, "77aa") {
		t.Fatalf("given twice: %q", out)
	}
}

// (4) Closing the view (SessionEnd) hands the lane back to its tmux session with its history, and the wakes kept
// while it was open are typed once the resumed program shows its empty prompt.
func TestClosingTheViewHandsBackAndTypesTheKeptWakes(t *testing.T) {
	h := drawingHost(t, "1")
	d := h.Adapter.(drawing)
	d.fake.panel = os.Getpid()
	h.Adapter = draws{d}
	spawned := spawns(h)
	s := h.Config.Sessions["a"]
	tr := filepath.Join(t.TempDir(), "view.jsonl")
	if err := os.WriteFile(tr, []byte(`{"type":"user","message":"hello"}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ev := func(event string) {
		t.Helper()
		if err := h.Hook(HookEvent{Event: event, SessionID: s.ID, Transcript: tr, Reason: "prompt_input_exit"}, &strings.Builder{}); err != nil {
			t.Fatal(err)
		}
	}
	h.pid = func() int { return os.Getpid() }
	t.Setenv("TMUX_PANE", "")
	ev("SessionStart")
	const look = "look: new messages"
	if r, _ := h.Wake("a", look); r != "queued: held by the panel" {
		t.Fatalf("wake = %q", r)
	}
	ev("SessionEnd")
	if h.marker("a") != nil {
		t.Fatal("the view's marker is left")
	}
	want := "session handover a --wait-pid " + strconv.Itoa(os.Getpid()) + " --home " + h.Home
	if len(*spawned) != 1 || strings.Join((*spawned)[0], " ") != want {
		t.Fatalf("spawned %q, want %q", *spawned, want)
	}
	*spawned = nil
	// what that command runs, once the view's process is gone
	if err := h.Handover("a", 0); err != nil {
		t.Fatal(err)
	}
	pane, pid, up := h.pane("a")
	if !up {
		t.Fatal("not handed back to tmux")
	}
	// the resumed program's SessionStart hook, from its pane
	h.pid = func() int { return pid }
	t.Setenv("TMUX_PANE", pane)
	if err := h.Hook(HookEvent{Event: "SessionStart", SessionID: s.ID, Transcript: d.real(*s)}, &strings.Builder{}); err != nil {
		t.Fatal(err)
	}
	if want := "session flush a --settle --home " + h.Home; len(*spawned) != 1 || strings.Join((*spawned)[0], " ") != want {
		t.Fatalf("spawned %q, want %q", *spawned, want)
	}
	if r, err := h.flush("a", true); err != nil || r != "arrived" {
		t.Fatalf("flush --settle = %q, %v", r, err)
	}
	scr := plain(h.screen("a"))
	if i, j := strings.Index(scr, "❯"), strings.Index(scr, look); i < 0 || j < i {
		t.Fatalf("the kept wake was not typed into the drawn prompt: %q", scr)
	}
	if st, _ := h.Who("a"); st.Pending != 0 || st.Status != "idle" {
		t.Fatalf("after the hand-back: %+v", st)
	}
}

// A hand-back never runs a second process beside a view that still runs: Handover waits for the view's process
// it is given (up to 30 s), and refuses with session.held while a live panel holds the session; no tmux side starts.
func TestHandoverNeverStartsBesideALiveView(t *testing.T) {
	h := host(t, fake{})
	if err := h.Adopt("a", t.TempDir(), "s-live"); err != nil {
		t.Fatal(err)
	}
	waited := 0.0
	h.sleep = func(s float64) { waited += s }
	writeJSON(h.markerPath("a"), &Marker{Owner: "panel", PID: os.Getpid(), Since: now()})
	if err := h.Handover("a", 0); err == nil || !strings.Contains(err.Error(), "session.held") {
		t.Fatalf("handover beside a live view: %v", err)
	}
	if err := h.Handover("a", os.Getpid()); err == nil || !strings.Contains(err.Error(), "session.held") {
		t.Fatalf("handover waiting for a view that stays: %v", err)
	}
	if waited < 29 || waited > 31 {
		t.Fatalf("waited %gs for the view's process, want 30s", waited)
	}
	if _, _, up := h.pane("a"); up {
		t.Fatal("a tmux side started beside the live view")
	}
}

// typedAfterHandback plays the resumed program's SessionStart hook in session a's pane and runs the flush it
// starts: the kept wake with id is typed and recorded as typed.
func typedAfterHandback(t *testing.T, h *Host, spawned *[][]string, id string) {
	t.Helper()
	pane, pid, up := h.pane("a")
	if !up {
		t.Fatal("a was not handed back to tmux")
	}
	*spawned = nil
	hook(t, h, pid, pane, "SessionStart")
	if want := "session flush a --settle --home " + h.Home; !slices.ContainsFunc(*spawned, func(a []string) bool { return strings.Join(a, " ") == want }) {
		t.Fatalf("spawned %q, want %q", *spawned, want)
	}
	if r, err := h.flush("a", true); err != nil || r != "arrived" {
		t.Fatalf("flush --settle = %q, %v", r, err)
	}
	if w := wakeState(t, h, id); w.State != "delivered" || w.How != "typed" {
		t.Fatalf("wake %+v, want delivered, typed", w)
	}
}

// A view whose process is gone without a SessionEnd (ended, or its window removed): the host's sweep finds it by
// its container, removes its marker and hands the lane back; the kept wakes are typed once settled. A view still
// running, one with no container, and one a take holds are left as they are.
func TestTheSweepHandsBackAViewWhoseProcessIsGone(t *testing.T) {
	h, d := sweepHost(t)
	spawned := spawns(h)
	d.procs["c0ffee"] = map[int]bool{4242: true}
	writeJSON(h.markerPath("a"), &Marker{Owner: "panel", PID: 4242, Since: now(), Container: "c0ffee"})
	h.keepPending("a", Pending{Text: "look", Why: whyHeld + "panel", At: now(), ID: "w-gone"})
	r, err := h.Sweep(context.Background())
	if err != nil || len(r.Gone) != 0 || h.marker("a") == nil {
		t.Fatalf("a running view: %+v %v", r, err)
	}
	delete(d.procs["c0ffee"], 4242) // the view's process ends with no SessionEnd
	// a take holds the session: its lapse or release decides
	h.TakeNode("sa", "")
	if r, _ := h.Sweep(context.Background()); len(r.Gone) != 0 || h.marker("a") == nil {
		t.Fatalf("under a take: %+v", r)
	}
	h.Release("sa")
	r, err = h.Sweep(context.Background())
	if err != nil || len(r.Gone) != 1 || r.Gone[0] != (GoneView{Session: "a", Container: "c0ffee", PID: 4242, HandedBack: true}) {
		t.Fatalf("report %+v %v", r, err)
	}
	if res := sweepSummary(r); res != "released 0, left held 0, views gone 1, handed back 1" {
		t.Fatalf("summary %q", res)
	}
	if m := h.marker("a"); m != nil && m.Owner == "panel" {
		t.Fatalf("the gone view's marker is left: %+v", m)
	}
	typedAfterHandback(t, h, spawned, "w-gone")
	// a panel with no container can't be judged from the host: left as it is
	writeJSON(h.markerPath("b"), &Marker{Owner: "panel", PID: 4243, Since: now()})
	if r, _ := h.Sweep(context.Background()); len(r.Gone) != 0 || h.marker("b") == nil {
		t.Fatalf("a panel without container: %+v", r)
	}
	if _, _, up := h.pane("b"); up {
		t.Fatal("b was started")
	}
}

// ui-shell refreshes its view's take every 30 s with --ttl 300 while a person is at the window. take --ttl starts
// the lease with the take; a refresh by its owner extends it; once not refreshed for 300 s the sweep ends the view's
// process, releases the take, hands the lane back to tmux, and the kept wakes are typed once settled.
func TestATakeWithTTL300LapsesIntoAHandback(t *testing.T) {
	h, d := sweepHost(t)
	spawned := spawns(h)
	quiet := func(args ...string) {
		t.Helper()
		old := os.Stdout
		devnull, _ := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
		os.Stdout = devnull
		err := cmdTake(context.Background(), append(args, "--home", h.Home))
		os.Stdout = old
		devnull.Close()
		if err != nil {
			t.Fatal(err)
		}
	}
	quiet("sa", "--as", "win-user", "--ttl", "300")
	if x, ok := takeOf(t, h, "sa"); !ok || x.TTL != 300 || x.RefreshedAt == "" {
		t.Fatalf("take --ttl 300: %+v", x)
	}
	d.procs["c0ffee"] = map[int]bool{4242: true}
	writeJSON(h.markerPath("a"), &Marker{Owner: "panel", PID: 4242, Since: now(), Container: "c0ffee"})
	h.keepPending("a", Pending{Text: "look", Why: whyHeld + "panel", At: now(), ID: "w-lapse"})
	expire(t, h, "sa", 299)
	if r, _ := h.Sweep(context.Background()); len(r.Released) != 0 {
		t.Fatalf("released within its 300 s: %+v", r)
	}
	expire(t, h, "sa", 1000)
	quiet("sa", "--as", "win-user", "--refresh", "--ttl", "300") // the owner's refresh extends it, never refused
	if r, _ := h.Sweep(context.Background()); len(r.Released) != 0 {
		t.Fatalf("released right after a refresh: %+v", r)
	}
	if x, _ := takeOf(t, h, "sa"); x.TTL != 300 {
		t.Fatalf("refresh: %+v", x)
	}
	expire(t, h, "sa", 301)
	r, err := h.Sweep(context.Background())
	if err != nil || len(r.Released) != 1 || !slices.Equal(r.Released[0].HandedBack, []string{"a"}) ||
		len(r.Released[0].Ended) != 1 || r.Released[0].Ended[0].How != "term" {
		t.Fatalf("lapse: %+v %v", r, err)
	}
	if _, ok := takeOf(t, h, "sa"); ok {
		t.Fatal("the lapsed take is still held")
	}
	if d.procs["c0ffee"][4242] {
		t.Fatal("the view's process still runs: two processes on one conversation")
	}
	typedAfterHandback(t, h, spawned, "w-lapse")
	b, _ := json.Marshal(r)
	if !strings.Contains(string(b), `"gone":[]`) {
		t.Fatalf("sweep --json: %s", b)
	}
}

// take <child> --ttl S while a node above is taken: the child is held through that take, which is answered as it
// is; the lease is never started or changed on a take of another node.
func TestTakeTTLUnderATakeAboveAnswersThatTakeUnrefreshed(t *testing.T) {
	h, _ := sweepHost(t)
	above, _, err := h.TakeNode("g", "")
	if err != nil {
		t.Fatal(err)
	}
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdout
	os.Stdout = w
	err = cmdTake(context.Background(), []string{"h", "--ttl", "300", "--home", h.Home})
	w.Close()
	os.Stdout = old
	out, _ := io.ReadAll(r)
	if err != nil {
		t.Fatalf("take h --ttl 300 under g's take: %v", err)
	}
	var got Take
	if err := json.Unmarshal(out, &got); err != nil || got.ID != above.ID || got.Node != "g" || got.RefreshedAt != "" || got.TTL != 0 {
		t.Fatalf("answer %s (%v), want g's take %s unrefreshed", out, err, above.ID)
	}
	if x, _ := takeOf(t, h, "g"); x.RefreshedAt != "" || x.TTL != 0 {
		t.Fatalf("g's take was refreshed: %+v", x)
	}
	if _, ok := takeOf(t, h, "h"); ok {
		t.Fatal("a take of h was made")
	}
}

// takeCmd runs session take with args on h's home and answers what it printed.
func takeCmd(t *testing.T, h *Host, args ...string) (string, error) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdout
	os.Stdout = w
	err = cmdTake(context.Background(), append(args, "--home", h.Home))
	w.Close()
	os.Stdout = old
	out, _ := io.ReadAll(r)
	return string(out), err
}

// MH 21.12.: a lane the window opened with "Open conversation" says conversation, not held. The window
// takes it with take --conversation, which the take records and a refresh keeps; a plain take, a person's, says held.
// --conversation holds one session: a group is refused and nothing is taken; another person's take, or one through a
// node above, is answered as it is and never marked.
func TestATakeMarkedConversationSaysConversationAPlainTakeHeld(t *testing.T) {
	h, _ := sweepHost(t)
	h.spawn = func(...string) error { return nil }
	for _, n := range []string{"a", "b"} { // a and b run outside tmux (a terminal tab of the window, say)
		if err := writeJSON(h.markerPath(n), Marker{Owner: "terminal", PID: os.Getpid(), Since: now()}); err != nil {
			t.Fatal(err)
		}
	}
	status := func(name string) string {
		t.Helper()
		st, err := h.Who(name)
		if err != nil {
			t.Fatal(err)
		}
		return st.Status
	}
	out, err := takeCmd(t, h, "sa", "--as", "win-user", "--conversation", "--ttl", "300")
	if err != nil || !strings.Contains(out, `"conversation": true`) {
		t.Fatalf("take --conversation: %s %v", out, err)
	}
	if x, ok := takeOf(t, h, "sa"); !ok || !x.Conversation || x.TTL != 300 {
		t.Fatalf("the take does not record the mark: %+v", x)
	}
	if got := status("a"); got != "conversation" {
		t.Fatalf("a, held by the window's conversation view: %q, want conversation", got)
	}
	if _, err := takeCmd(t, h, "sa", "--as", "win-user", "--refresh", "--ttl", "300"); err != nil {
		t.Fatal(err)
	}
	if x, _ := takeOf(t, h, "sa"); !x.Conversation {
		t.Fatalf("a refresh dropped the mark: %+v", x)
	}
	if out, err := takeCmd(t, h, "sb", "--as", "mh"); err != nil || strings.Contains(out, "conversation") {
		t.Fatalf("plain take: %s %v", out, err)
	}
	if got := status("b"); got != "held" {
		t.Fatalf("b, held by a person's take: %q, want held", got)
	}
	l, err := h.List()
	if err != nil {
		t.Fatal(err)
	}
	h.markTakes(l)
	var b bytes.Buffer
	if err := writeList(&b, l, true, tableAt()); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(b.String(), `"status": "conversation"`) || !strings.Contains(b.String(), `"status": "held"`) || strings.Contains(b.String(), `"conversation": true`) {
		t.Fatalf("session list --json:\n%s", b.String())
	}
	var tb bytes.Buffer // the table a person reads: conversation for a, held for b
	if err := writeList(&tb, l, false, tableAt()); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(tb.String(), "\na  ● running · conversation\n") || !strings.Contains(tb.String(), "\nb  ● running · held\n") {
		t.Fatalf("session list:\n%s", tb.String())
	}
	h.canWrite = func() bool { return false } // the host's list a read-only reader shows says the same
	if r, err := h.List(); err != nil || len(r) < 2 || r[0].Name != "a" || r[0].Status != "conversation" || r[1].Status != "held" {
		t.Fatalf("the reader's list: %+v %v", r, err)
	}
	h.canWrite = nil

	// --conversation on another person's take, or on a group, marks nothing
	if out, err := takeCmd(t, h, "sb", "--as", "win-user", "--conversation"); err != nil || !strings.Contains(out, `"by": "mh"`) {
		t.Fatalf("take --conversation of a node another person holds: %s %v", out, err)
	}
	if x, _ := takeOf(t, h, "sb"); x.Conversation {
		t.Fatalf("another person's take was marked: %+v", x)
	}
	if _, err := takeCmd(t, h, "sb", "--as", "mh", "--refresh", "--conversation"); err != nil {
		t.Fatal(err)
	}
	if x, _ := takeOf(t, h, "sb"); !x.Conversation || status("b") != "conversation" {
		t.Fatalf("refresh --conversation by its owner: %+v %q", x, status("b"))
	}
	h.Release("sb")
	h.Release("sa")
	if _, err := takeCmd(t, h, "g", "--as", "win-user", "--conversation"); err == nil || !strings.HasPrefix(err.Error(), "session.not-session:") {
		t.Fatalf("take --conversation of a group: %v", err)
	}
	if _, ok := takeOf(t, h, "g"); ok {
		t.Fatal("a refused take --conversation took the group")
	}
	// a person's take of the group above: both sessions held, and --conversation below it is answered unmarked
	if _, err := takeCmd(t, h, "g", "--as", "win-user"); err != nil {
		t.Fatal(err)
	}
	if out, err := takeCmd(t, h, "sa", "--as", "win-user", "--conversation"); err != nil || !strings.Contains(out, `"node": "g"`) || strings.Contains(out, "conversation") {
		t.Fatalf("take --conversation under a take above: %s %v", out, err)
	}
	if status("a") != "held" || status("b") != "held" {
		t.Fatalf("under a person's take of g: a %q, b %q, want held", status("a"), status("b"))
	}
	if _, err := takeCmd(t, h, "g", "--as", "win-user", "--refresh", "--conversation"); err == nil || !strings.HasPrefix(err.Error(), "session.not-session:") {
		t.Fatalf("refresh --conversation of a group: %v", err)
	}
	if x, _ := takeOf(t, h, "g"); x.Conversation || x.RefreshedAt != "" {
		t.Fatalf("a refused refresh changed the take: %+v", x)
	}
	h.Release("g")
	// the window's own plain take of exactly the node, taken again with --conversation, is marked
	if _, err := takeCmd(t, h, "sa", "--as", "win-user"); err != nil {
		t.Fatal(err)
	}
	if status("a") != "held" {
		t.Fatalf("plain take: %q", status("a"))
	}
	if out, err := takeCmd(t, h, "sa", "--as", "win-user", "--conversation"); err != nil || !strings.Contains(out, `"conversation": true`) || status("a") != "conversation" {
		t.Fatalf("own take, --conversation: %s %v %q", out, err, status("a"))
	}
}

func TestTakeConversationIsAFeature(t *testing.T) {
	if !slices.Contains(module.Features(), "session.take-conversation") {
		t.Fatal("session.take-conversation is not among the session module's features")
	}
}

// MH/bb3 21.12. (v0.5.44): after Open conversation the row said idle, then stopped for about 10 s, then
// conversation: the take marked conversation holds the lane while its tmux pane has ended and the view is not up yet.
// A marked take says conversation from the take until its release or lapse, in status and in the table; a plain take
// of a session that does not run stays stopped, and a released or lapsed take falls back to stopped.
func TestAMarkedTakeSaysConversationBeforeTheViewRuns(t *testing.T) {
	h, _ := sweepHost(t)
	look := func(name string) (string, string) {
		t.Helper()
		st, err := h.Who(name)
		if err != nil {
			t.Fatal(err)
		}
		l, err := h.List()
		if err != nil {
			t.Fatal(err)
		}
		h.markTakes(l)
		var b bytes.Buffer
		if err := writeList(&b, l, false, tableAt()); err != nil {
			t.Fatal(err)
		}
		for _, line := range strings.Split(b.String(), "\n") {
			if f := strings.Fields(line); len(f) > 1 && f[0] == name {
				return st.Status, strings.TrimSpace(strings.TrimPrefix(line, name))
			}
		}
		t.Fatalf("%s is not in the table:\n%s", name, b.String())
		return "", ""
	}
	if s, row := look("a"); s != "stopped" || row != "— not started" {
		t.Fatalf("a, nothing runs, no take: %q %q", s, row)
	}
	if _, err := takeCmd(t, h, "sa", "--as", "win-user", "--conversation", "--ttl", "300"); err != nil {
		t.Fatal(err)
	}
	if s, row := look("a"); s != "conversation" || row != "● running · conversation" {
		t.Fatalf("a, a marked take, the view not up yet: %q %q, want conversation", s, row)
	}
	h.canWrite = func() bool { return false } // the host's list a read-only reader shows says the same
	if s, row := look("a"); s != "conversation" || row != "● running · conversation" {
		t.Fatalf("the reader: %q %q, want conversation", s, row)
	}
	h.canWrite = nil
	if _, err := takeCmd(t, h, "sb", "--as", "mh"); err != nil {
		t.Fatal(err)
	}
	if s, row := look("b"); s != "stopped" || row != "— not started" {
		t.Fatalf("b, a plain take, nothing runs: %q %q, want stopped", s, row)
	}
	if _, _, err := h.Release("sa"); err != nil {
		t.Fatal(err)
	}
	if s, row := look("a"); s != "stopped" || row != "— not started" {
		t.Fatalf("a, the take released: %q %q, want stopped", s, row)
	}
	// a lapse: the sweep releases a marked take not refreshed within its TTL; a lane whose view never came up
	if _, err := takeCmd(t, h, "sa", "--as", "win-user", "--conversation"); err != nil {
		t.Fatal(err)
	}
	if _, err := takeCmd(t, h, "sa", "--as", "win-user", "--refresh", "--ttl", "30"); err != nil {
		t.Fatal(err)
	}
	if s, _ := look("a"); s != "conversation" {
		t.Fatalf("a, taken again: %q", s)
	}
	expire(t, h, "sa", 31)
	if r, err := h.Sweep(context.Background()); err != nil || len(r.Released) != 1 {
		t.Fatalf("sweep: %+v %v", r, err)
	}
	if s, row := look("a"); s != "stopped" || row != "— not started" {
		t.Fatalf("a, the take lapsed: %q %q, want stopped", s, row)
	}
}
