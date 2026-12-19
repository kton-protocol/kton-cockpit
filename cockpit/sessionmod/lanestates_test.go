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
