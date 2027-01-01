//go:build docker

package indexmod

import (
	"strings"
	"testing"
)

// newestFirst fails when the rows' col (an xsd:dateTime) is not newest first.
func newestFirst(t *testing.T, what string, rows []map[string]string, col string) {
	t.Helper()
	for i := 1; i < len(rows); i++ {
		if rows[i][col] > rows[i-1][col] {
			t.Errorf("%s: row %d (%s) is newer than the row before it (%s)", what, i, rows[i][col], rows[i-1][col])
		}
	}
}

// threads@1 revision 5: open lists messages' rows for the messages no closes ends (none about the message, none
// about its thread's root), newest first, narrowed to one area with AREA. With decisions@1 admitted too it is asked
// as threads/open. Built from the sources, so it checks what the next sealed revision holds.
func TestNeutralPackages_ThreadsOpen(t *testing.T) {
	t.Setenv("COCKPIT_INDEX_DIR", t.TempDir())
	n := newNeutralRepoWith(t, oxigraphImage, []string{builtNeutral(t, "threads"), builtNeutral(t, "decisions")})
	subject := publishOne(t, n.r).FotonID
	a := n.say(t, "", "opens", subject, map[string]string{"title": "a", "area": "build", "text": "why"})
	a1 := n.say(t, "lead", "posts", a, map[string]string{"text": "because", "kind": "answer", "cites": subject})
	a2 := n.say(t, "", "waits", a, map[string]string{"on": "lead"})
	// closed: the thread and every message on it
	c := n.say(t, "", "opens", subject, map[string]string{"title": "c", "area": "build"})
	c1 := n.say(t, "lead", "posts", c, map[string]string{"text": "x"})
	n.say(t, "lead", "closes", c, map[string]string{"outcome": "done"})
	// a closes about one message ends that message, not its thread
	d := n.say(t, "", "opens", subject, map[string]string{"title": "d", "area": "build"})
	d1 := n.say(t, "lead", "posts", d, map[string]string{"text": "y"})
	n.say(t, "", "closes", d1, map[string]string{"outcome": "seen"})
	waitASecond()
	b := n.say(t, "lead", "opens", subject, map[string]string{"title": "b", "area": "docs"})
	b1 := n.say(t, "", "posts", b, map[string]string{"text": "z", "to": "lead-claims"})

	rows := n.ask(t, "threads/open", nil, nil)
	want(t, "threads/open: every message no closes ended", colOf(rows, "msg"),
		sortedOf(iriOf(a), iriOf(a1), iriOf(a2), iriOf(d), iriOf(b), iriOf(b1)))
	newestFirst(t, "threads/open", rows, "when")
	if len(rows) > 0 && rows[0]["area"] != "docs" {
		t.Errorf("threads/open: the newest thread's messages come first: %v", rows[0])
	}
	for _, r := range rows {
		if r["msg"] == iriOf(c) || r["msg"] == iriOf(c1) || r["msg"] == iriOf(d1) || r["closes"] != "" {
			t.Errorf("threads/open: a closed message: %v", r)
		}
		if r["msg"] == iriOf(a1) && (r["thread"] != iriOf(a) || r["answers"] != iriOf(a) || r["postKind"] != "answer" ||
			r["evidence"] != iriOf(subject) || r["about"] != iriOf(a) || r["fromTier"] != "leads" ||
			r["kind"] != "https://kton.dev/v/threads/posts" || r["type"] != r["kind"]) {
			t.Errorf("threads/open: the answer, with messages' columns: %v", r)
		}
		if r["msg"] == iriOf(a) && (r["title"] != "a" || r["text"] != "why" || r["area"] != "build" || r["fromTier"] != "self") {
			t.Errorf("threads/open: the root: %v", r)
		}
	}
	// messages' columns, so a reader takes these rows where it took messages'
	msgs := n.ask(t, "messages", nil, nil)
	for _, m := range msgs {
		for _, r := range rows {
			if r["msg"] == m["msg"] {
				for k, v := range m {
					if k != "closes" && r[k] != v {
						t.Errorf("threads/open: %s of %s is %q, messages says %q", k, r["msg"], r[k], v)
					}
				}
			}
		}
	}
	want(t, "threads/open AREA=build", colOf(n.ask(t, "threads/open", map[string]string{"AREA": "build"}, nil), "msg"),
		sortedOf(iriOf(a), iriOf(a1), iriOf(a2), iriOf(d)))
	want(t, "threads/open AREA=none", colOf(n.ask(t, "threads/open", map[string]string{"AREA": "none"}, nil), "msg"), nil)
}

// threads@1 revision 5: answers-since lists, for one key (ME, a key id or agent IRI, any case) and a time (SINCE),
// the replies on threads that key opened and the closes about messages it signed, made after SINCE, newest first.
func TestNeutralPackages_ThreadsAnswersSince(t *testing.T) {
	t.Setenv("COCKPIT_INDEX_DIR", t.TempDir())
	n := newNeutralRepoWith(t, oxigraphImage, []string{builtNeutral(t, "threads")})
	subject := publishOne(t, n.r).FotonID
	mine := n.say(t, "", "opens", subject, map[string]string{"title": "mine", "area": "build"})
	q := n.say(t, "", "posts", mine, map[string]string{"text": "and this?", "kind": "question"})
	wait := n.say(t, "", "waits", mine, map[string]string{"on": "lead"})
	old := n.say(t, "lead", "posts", mine, map[string]string{"text": "old answer", "kind": "answer"})
	theirs := n.say(t, "lead", "opens", subject, map[string]string{"title": "theirs", "area": "docs"})
	var since string
	for _, m := range n.ask(t, "messages", nil, nil) {
		if m["msg"] == iriOf(old) {
			since = m["when"]
		}
	}
	if since == "" {
		t.Fatal("messages has no time for the old answer")
	}
	waitASecond()
	fresh := n.say(t, "lead", "posts", mine, map[string]string{"text": "new answer", "kind": "answer"})
	n.say(t, "lead", "posts", mine, map[string]string{"text": "fyi", "kind": "info"}) // no answer
	closesQ := n.say(t, "peer", "closes", q, map[string]string{"outcome": "answered", "text": "see above"})
	closesWait := n.say(t, "lead", "closes", wait, map[string]string{"outcome": "here"})
	closesMine := n.say(t, "lead", "closes", mine, map[string]string{"outcome": "done"})
	closesOld := n.say(t, "peer", "closes", old, map[string]string{"outcome": "seen"})                        // about lead's message, not ME's
	toThem := n.say(t, "", "posts", theirs, map[string]string{"text": "my answer to them", "kind": "answer"}) // not to ME

	for _, me := range []string{strings.ToUpper(n.own), n.ownAgent} {
		rows := n.ask(t, "answers-since", map[string]string{"ME": me, "SINCE": since}, nil)
		want(t, "answers-since ME="+me, colOf(rows, "d"), sortedOf(iriOf(fresh), iriOf(closesQ), iriOf(closesWait), iriOf(closesMine)))
		newestFirst(t, "answers-since", rows, "when")
		for _, r := range rows {
			switch r["d"] {
			case iriOf(closesWait), iriOf(closesMine):
				about := map[string]string{iriOf(closesWait): iriOf(wait), iriOf(closesMine): iriOf(mine)}[r["d"]]
				if r["answers"] != about || r["closes"] != about || r["thread"] != iriOf(mine) || r["area"] != "build" {
					t.Errorf("answers-since: the closes of a wait or a root: %v", r)
				}
			case iriOf(fresh):
				if r["answers"] != iriOf(mine) || r["closes"] != "" || r["thread"] != iriOf(mine) || r["area"] != "build" ||
					r["text"] != "new answer" || r["fromTier"] != "leads" || r["kind"] != "https://kton.dev/v/threads/posts" {
					t.Errorf("answers-since: the reply: %v", r)
				}
			case iriOf(closesQ):
				if r["answers"] != iriOf(q) || r["closes"] != iriOf(q) || r["thread"] != iriOf(mine) || r["area"] != "build" ||
					r["text"] != "see above" || r["fromTier"] != "peers" || r["kind"] != "https://kton.dev/v/threads/closes" {
					t.Errorf("answers-since: the closes: %v", r)
				}
			}
		}
	}
	// the time before the old answer brings it too; lead's requests bring the reply to lead's thread and the closes about lead's post
	want(t, "answers-since from the start", colOf(n.ask(t, "answers-since", map[string]string{"ME": n.own, "SINCE": "2000-01-01T00:00:00Z"}, nil), "d"),
		sortedOf(iriOf(old), iriOf(fresh), iriOf(closesQ), iriOf(closesWait), iriOf(closesMine)))
	want(t, "answers-since for lead", colOf(n.ask(t, "answers-since", map[string]string{"ME": n.lead, "SINCE": since}, nil), "d"), sortedOf(iriOf(toThem), iriOf(closesOld)))
	want(t, "answers-since without SINCE", colOf(n.ask(t, "answers-since", map[string]string{"ME": n.own}, nil), "d"), nil)
}
