package sessionmod

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// tableStates is a fixed list as List answers it: one session of each kind the table tells apart.
func tableStates() []State {
	return []State{
		{Name: "zeta", Dir: "/w/zeta", ID: "c-zeta", State: "stopped", Pending: 2, Waiting: true, Wakes: "2 waiting"},
		{Name: "beta", Dir: "/w/beta", ID: "c-beta", Running: true, Owner: "terminal", PID: 41, State: "idle"},
		{Name: "alpha", Dir: "/w/alpha", ID: "c-alpha", Running: true, Owner: "terminal", PID: 42, Busy: true, State: "busy", Pending: 1, Waiting: true, Wakes: "1 waiting"},
		{Name: "gamma", Dir: "/w/gamma", ID: "c-gamma", Running: true, Owner: "panel", PID: 43, State: "held", Protect: true},
		{Name: "delta", Dir: "/w/delta", ID: "c-delta", Running: true, Attached: 1, State: "prompt", Pending: 3, Waiting: true, Wakes: "3 waiting"},
		{Name: "epsilon", Dir: "/w/epsilon", ID: "c-epsilon", Running: true, Attached: 2, Busy: true, State: "attached"},
		{Name: "a-very-long-session-name-that-does-not-fit-the-column", Running: true, State: "idle", Seen: "2026-12-16T09:30:00"},
		{Name: "eta", State: "stopped"},
	}
}

func tableAt() time.Time { return time.Date(2026, 12, 16, 9, 41, 7, 0, time.FixedZone("here", 3600)) }

func tableOf(t *testing.T, l []State) string {
	t.Helper()
	var b bytes.Buffer
	if err := writeList(&b, l, false, tableAt()); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

// The table: a first line with the time and the counts, then one line per session, those waiting for a person
// first, then busy, running (a conversation among them), held and stopped, each kind by name; one word per state
// (ui-design 21.12.); a long name is cut with "…".
func TestListTableShapeAndOrder(t *testing.T) {
	want := "2026-12-16 09:41 · 8 sessions · 1 waiting for you\n" +
		"delta                         ● running · waiting for you  attached  3 open\n" +
		"alpha                         ● running · busy                       1 open\n" +
		"epsilon                       ● running · busy             attached\n" +
		"a-very-long-session-name-th…  ● running\n" +
		"beta                          ● running\n" +
		"gamma                         ● conversation\n" +
		"eta                           — stopped\n" +
		"zeta                          — stopped                              2 open\n"
	in := tableStates()
	if got := tableOf(t, in); got != want {
		t.Fatalf("table:\n%s\nwant:\n%s", got, want)
	}
	if in[0].Name != "zeta" {
		t.Fatalf("the table sorted the caller's list: %+v", in[0])
	}
}

// Every kind of session the order tells apart, each placed by its kind before its name: a session named to sort
// first by name in each kind is still below every kind before it. Swapping two ranks fails this. A conversation (f)
// goes with running, by name (ui-design 21.12.): after c, before the held b.
func TestListTableOrderIsByKindFirst(t *testing.T) {
	l := []State{
		{Name: "a", State: "stopped"},
		{Name: "b", Running: true, Owner: "terminal", Busy: true, State: "busy", Taken: "t1"},
		{Name: "c", Running: true, State: "idle"},
		{Name: "d", Running: true, Busy: true, State: "busy"},
		{Name: "e", Running: true, Busy: true, State: "prompt"},
		{Name: "f", Running: true, Owner: "panel", Busy: true, State: "held"},
	}
	lines := strings.Split(strings.TrimSuffix(tableOf(t, l), "\n"), "\n")[1:]
	var names []string
	for _, ln := range lines {
		names = append(names, strings.Fields(ln)[0])
	}
	if got := strings.Join(names, ""); got != "edcfba" {
		t.Fatalf("order %q, want edcfba:\n%s", got, strings.Join(lines, "\n"))
	}
}

// No line is wider than 80 columns: not with the longest name, the longest state and a large open count.
func TestListTableFits80Columns(t *testing.T) {
	l := append(tableStates(), State{Name: strings.Repeat("ü", 200) + "\x1b[2J", Running: true, Busy: true, Attached: 9, State: "prompt", Pending: 99999})
	out := tableOf(t, l)
	for _, ln := range strings.Split(strings.TrimSuffix(out, "\n"), "\n") {
		if n := utf8.RuneCountInString(ln); n > 80 {
			t.Fatalf("%d columns: %q", n, ln)
		}
	}
	if strings.Contains(out, "\x1b") {
		t.Fatalf("a control character in a name reached the terminal:\n%q", out)
	}
	if !strings.Contains(out, "9 sessions · 2 waiting for you") {
		t.Fatalf("counts:\n%s", out)
	}
}

func TestListTableEmpty(t *testing.T) {
	if got, want := tableOf(t, nil), "2026-12-16 09:41 · 0 sessions · 0 waiting for you\n"; got != want {
		t.Fatalf("%q, want %q", got, want)
	}
	if got := tableOf(t, []State{{Name: "x", State: "stopped"}}); !strings.HasPrefix(got, "2026-12-16 09:41 · 1 session · 0 waiting for you\n") {
		t.Fatalf("%q", got)
	}
}

// --json is List's answer byte for byte as session list printed it before the table (testdata/list.json was
// written by that code), and [] for no sessions.
func TestListJSONUnchanged(t *testing.T) {
	want, err := os.ReadFile(filepath.Join("testdata", "list.json"))
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	if err := writeList(&b, tableStates(), true, tableAt()); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(b.Bytes(), want) {
		t.Fatalf("--json changed:\n%s\nwant:\n%s", b.Bytes(), want)
	}
	b.Reset()
	if err := writeList(&b, nil, true, tableAt()); err != nil || b.String() != "[]\n" {
		t.Fatalf("no sessions: %q %v", b.String(), err)
	}
}

// The command: the table by default, the JSON with --json, the flag anywhere among the others.
func TestCmdListTableByDefaultJSONWithFlag(t *testing.T) {
	home := t.TempDir()
	run := func(args ...string) string {
		t.Helper()
		r, w, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		old := os.Stdout
		os.Stdout = w
		err = cmdList(t.Context(), args)
		w.Close()
		os.Stdout = old
		out, _ := io.ReadAll(r)
		if err != nil {
			t.Fatal(err)
		}
		return string(out)
	}
	if got := run("--home", home); !strings.HasSuffix(got, " · 0 sessions · 0 waiting for you\n") {
		t.Fatalf("default: %q", got)
	}
	for _, args := range [][]string{{"--json", "--home", home}, {"--home", home, "--json"}} {
		if got := run(args...); got != "[]\n" {
			t.Fatalf("%v: %q", args, got)
		}
	}
}

// A take holds a session as a panel does: session list's table shows a running session below a taken node as
// held, and running again once released; a stopped one stays stopped. --json is List's answer as before (the
// take is session tree's to say).
func TestListTableShowsATakenSessionAsHeld(t *testing.T) {
	h := treeHost(t)
	h.spawn = func(...string) error { return nil }
	for _, n := range []string{"a", "b"} { // a and b run (a live owner each); c does not
		if err := writeJSON(h.markerPath(n), Marker{Owner: "terminal", PID: os.Getpid(), Since: now()}); err != nil {
			t.Fatal(err)
		}
	}
	list := func(args ...string) string {
		t.Helper()
		r, w, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		old := os.Stdout
		os.Stdout = w
		err = cmdList(t.Context(), append(args, "--home", h.Home))
		w.Close()
		os.Stdout = old
		out, _ := io.ReadAll(r)
		if err != nil {
			t.Fatal(err)
		}
		return string(out)
	}
	rows := func() map[string]string {
		t.Helper()
		m := map[string]string{}
		for _, line := range strings.Split(strings.TrimSuffix(list(), "\n"), "\n")[1:] {
			name, rest, _ := strings.Cut(line, " ")
			m[name] = strings.TrimSpace(rest)
		}
		return m
	}
	before := list("--json")
	if _, _, err := h.TakeNode("h", "mh-window"); err != nil { // h holds b; a is in g, above h; c is under the root
		t.Fatal(err)
	}
	if got := rows(); got["b"] != "● running · held" || got["a"] != "● running" || got["c"] != "— stopped" {
		t.Fatalf("taken: %q", got)
	}
	// --json: only status says the take (b held); every other field, state included, is as before
	got := list("--json")
	if strings.Count(got, `"status": "held"`) != 1 || strings.Replace(got, `"status": "held"`, `"status": "idle"`, 1) != before {
		t.Fatalf("--json changed by a take beyond b's status:\n%s\nbefore:\n%s", got, before)
	}
	if _, _, err := h.TakeNode("mh", "mh-window"); err != nil { // the root: every session, c stopped
		t.Fatal(err)
	}
	if got := rows(); got["a"] != "● running · held" || got["b"] != "● running · held" || got["c"] != "— stopped" {
		t.Fatalf("root taken: %q", got)
	}
	if _, _, err := h.Release("mh"); err != nil {
		t.Fatal(err)
	}
	if got := rows(); got["a"] != "● running" || got["b"] != "● running" {
		t.Fatalf("released: %q", got)
	}
}

// MH 21.12.: the table says conversation where status is conversation (a panel, or a take marked conversation, also
// with a terminal attached), held only where status is held. ui-design 21.12.: one word, "● conversation" (nothing
// may run yet), in running's place in the order; "— stopped" where status is stopped.
func TestListTableSaysConversationWhereStatusIsConversation(t *testing.T) {
	l := []State{
		{Name: "a", Running: true, Owner: "panel", State: "held"},
		{Name: "b", Running: true, Owner: "terminal", State: "idle", Taken: "t1", TakenConversation: true},
		{Name: "c", Running: true, Owner: "terminal", Attached: 1, State: "attached", Taken: "t2", TakenConversation: true},
		{Name: "d", Running: true, Owner: "terminal", State: "idle", Taken: "t3"},
		{Name: "e", Running: true, Owner: "terminal", Attached: 1, State: "attached", Taken: "t4"},
		// MH/bb3 21.12. (v0.5.44): a marked take whose view is not up yet says conversation, as its status does; was
		// "not started" (#933), then "running · conversation"
		{Name: "f", Owner: "panel", State: "stopped", Taken: "t5", TakenConversation: true},
		{Name: "g", Running: true, State: "idle", TakenConversation: true},
		{Name: "h", State: "stopped", Taken: "t6"},               // a plain take, not running: stopped
		{Name: "i", State: "stopped", TakenConversation: true},   // the mark without a take (released): stopped
		{Name: "j", Owner: "panel", PID: 4242, State: "stopped"}, // a panel without a take, its pid dead
	}
	want := "2026-12-16 09:41 · 10 sessions · 0 waiting for you\n" +
		"a  ● conversation\n" +
		"b  ● conversation\n" +
		"c  ● conversation               attached\n" +
		"f  ● conversation\n" +
		"g  ● running\n" +
		"d  ● running · held\n" +
		"e  ● running · held             attached\n" +
		"h  — stopped\n" +
		"i  — stopped\n" +
		"j  — stopped\n"
	if got := tableOf(t, l); got != want {
		t.Fatalf("table:\n%s\nwant:\n%s", got, want)
	}
	for _, st := range l { // the table and status agree, row by row
		_, word := kind(st)
		if conv := statusOf(st) == "conversation"; conv != (word == "● conversation") {
			t.Errorf("%s: status %q, table %q", st.Name, statusOf(st), word)
		}
		if stopped := statusOf(st) == "stopped"; stopped != (word == "— stopped") {
			t.Errorf("%s: status %q, table %q", st.Name, statusOf(st), word)
		}
	}
}
