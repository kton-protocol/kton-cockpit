package sessionmod

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit/module"
)

// wakeHost is a host with session a adopted, a look line and no flush started.
func wakeHost(t *testing.T) *Host {
	t.Helper()
	h := host(t, fake{})
	if err := h.Adopt("a", t.TempDir(), "s-a"); err != nil {
		t.Fatal(err)
	}
	h.Config.Look = "look"
	h.spawn = func(...string) error { return nil }
	return h
}

// wakeWith runs the action session.wake for session a with a matched claim's fields.
func wakeWith(t *testing.T, h *Host, claim string, fields map[string]any) module.ActionResult {
	t.Helper()
	r, err := h.wakeAction(module.ActionInput{Rule: "r1", Claim: claim, Hole: "a", Value: "x", Template: "message@1", Fields: fields})
	if err != nil || r.State != module.ActionQueued {
		t.Fatalf("session.wake: %+v %v", r, err)
	}
	return r
}

// listed is session a as session list --json writes it: its newest, and whether the line has newest at all.
func listed(t *testing.T, h *Host) (*Newest, bool) {
	t.Helper()
	l, err := h.List()
	if err != nil || len(l) != 1 {
		t.Fatal(l, err)
	}
	var b bytes.Buffer
	if err := writeList(&b, l, true, tableAt()); err != nil {
		t.Fatal(err)
	}
	var rows []map[string]json.RawMessage
	if err := json.Unmarshal(b.Bytes(), &rows); err != nil || len(rows) != 1 {
		t.Fatalf("session list --json: %v\n%s", err, b.String())
	}
	raw, has := rows[0]["newest"]
	if !has {
		return nil, false
	}
	var n Newest
	if err := json.Unmarshal(raw, &n); err != nil {
		t.Fatal(err)
	}
	return &n, true
}

// SPEC §12.9: session.wake fills newest from the matched claim's area, subject and thread.
func TestWakeActionFieldsAreTheNewest(t *testing.T) {
	h := wakeHost(t)
	wakeWith(t, h, "c1", map[string]any{"area": "runtime", "subject": "lane states", "thread": "6cdb793c", "body": "hello"})
	n, has := listed(t, h)
	if want := (Newest{Area: "runtime", Subject: "lane states", Thread: "6cdb793c"}); !has || *n != want {
		t.Fatalf("newest %+v (listed %v), want %+v", n, has, want)
	}
}

// Two wakes join one look (N2); newest is what the second, the latest call, says.
func TestTwoWakesNewestIsTheSecond(t *testing.T) {
	h := wakeHost(t)
	r1 := wakeWith(t, h, "c1", map[string]any{"area": "runtime", "subject": "first", "thread": "t1"})
	r2 := wakeWith(t, h, "c2", map[string]any{"area": "ui", "subject": "second", "thread": "t2"})
	if r1.Joined == "" || r2.Joined != r1.Joined {
		t.Fatalf("the second call must join the first: %q %q", r1.Joined, r2.Joined)
	}
	if p := h.pending("a"); len(p) != 1 || p[0].ID != r1.Joined || p[0].Text != "look" {
		t.Fatalf("one look kept: %+v", p)
	}
	n, has := listed(t, h)
	if want := (Newest{Area: "ui", Subject: "second", Thread: "t2"}); !has || *n != want {
		t.Fatalf("newest %+v (listed %v), want %+v", n, has, want)
	}
	// a third call that says nothing leaves the look saying nothing: newest is the latest call's
	wakeWith(t, h, "c3", map[string]any{"body": "no about"})
	if n, has := listed(t, h); has {
		t.Fatalf("newest after a call without them: %+v", n)
	}
	if p := h.pending("a"); len(p) != 1 || p[0].ID != r1.Joined {
		t.Fatalf("still one look: %+v", p)
	}
}

// Fields without area, subject and thread (or none at all): the wake is kept, newest is left out.
func TestWakeWithoutThemOmitsNewest(t *testing.T) {
	for _, fields := range []map[string]any{nil, {"body": "hello", "to": "a"}} {
		h := wakeHost(t)
		wakeWith(t, h, "c1", fields)
		if st, _ := h.Who("a"); st.Pending != 1 {
			t.Fatalf("not kept: %+v", st)
		}
		if n, has := listed(t, h); has {
			t.Fatalf("fields %v: newest %+v", fields, n)
		}
	}
}

// Only string values count: a number, a list or an object in those fields says nothing.
func TestWakeIgnoresNonStringFields(t *testing.T) {
	h := wakeHost(t)
	wakeWith(t, h, "c1", map[string]any{"area": 42.0, "subject": []any{"x"}, "thread": map[string]any{"id": "t"}})
	if n, has := listed(t, h); has {
		t.Fatalf("non-string fields gave newest %+v", n)
	}
	h2 := wakeHost(t)
	wakeWith(t, h2, "c1", map[string]any{"area": true, "subject": "only this", "thread": nil})
	if n, has := listed(t, h2); !has || *n != (Newest{Subject: "only this"}) {
		t.Fatalf("newest %+v (listed %v), want only the subject", n, has)
	}
}

// A flush that cannot type the wakes keeps them again as one: that one keeps what the newest was about.
func TestAFlushThatKeepsAgainKeepsTheNewest(t *testing.T) {
	shows := "idle"
	h := host(t, fake{shows: &shows})
	started(t, h)
	h.Config.Look = "look"
	h.spawn = func(...string) error { return nil }
	wakeWith(t, h, "c1", map[string]any{"area": "runtime", "subject": "kept again", "thread": "t9"})
	shows = "dialog" // the program asks the person something: nothing is typed, the wake is kept
	if r, err := h.Flush("a"); err != nil || r != "queued: "+whyDialog {
		t.Fatalf("flush = %q, %v", r, err)
	}
	p := h.pending("a")
	if len(p) != 1 || p[0].Why != whyDialog {
		t.Fatalf("kept again: %+v", p)
	}
	if n := newestOf(p); n == nil || *n != (Newest{Area: "runtime", Subject: "kept again", Thread: "t9"}) {
		t.Fatalf("newest after the flush kept them again: %+v", n)
	}
}
