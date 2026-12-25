//go:build docker

package indexmod

import (
	"slices"
	"testing"
)

// lane@1 revision 2 new-for: a listener's listen-ran about a thread's root is its record that it ran a rule for the
// message, not a message: it is never new for the lane. Revision 1 listed one such row per wake (cockpit-runtime's
// fresh container, 18.12.). Built from the sources, so it checks what the next sealed revision holds.
func TestNeutralPackages_LaneNewForLeavesOutListenRan(t *testing.T) {
	t.Setenv("COCKPIT_INDEX_DIR", t.TempDir())
	n := newNeutralRepoWith(t, oxigraphImage, []string{builtNeutral(t, "lane"), sealedNeutral(t, "threads"), sealedNeutral(t, "listen")})
	// the lane alpha signs with the peer key; the lead sets it up; this repository's own key is the listener's.
	n.say(t, "lead", "lane", "urn:kton:lane:alpha", map[string]string{"session": "alpha", "key": n.peer, "branch": "lane/alpha", "areas": "review"})
	root := n.say(t, "lead", "opens", publishOne(t, n.r).FotonID, map[string]string{"title": "in review", "area": "review"})
	n.say(t, "", "listen-ran", root, map[string]string{"rule": root, "claim": root, "action": "session.wake", "state": "queued"})
	post := n.say(t, "lead", "posts", root, map[string]string{"text": "and more"})
	n.say(t, "", "listen-ran", post, map[string]string{"rule": root, "claim": post, "action": "session.wake", "state": "queued"})

	rows := n.ask(t, "new-for", map[string]string{"SESSION": "alpha"}, nil)
	want(t, "new-for alpha: the root and the post, no listen-ran", colOf(rows, "c"), sortedOf(iriOf(root), iriOf(post)))
}

// lane@1 revision 3 new-for: a listen-ran the lane's own key signs (a listener signing as the lane, say --as) is
// the listener's bookkeeping, not the lane answering, so it does not hide the root; a real answer by the lane's key
// still does. kton-review's N1 on #867 (probe TestKR867_ListenRanByTheLaneKeyIsNoAnswer).
func TestNeutralPackages_LaneNewForListenRanByTheLaneKeyIsNoAnswer(t *testing.T) {
	t.Setenv("COCKPIT_INDEX_DIR", t.TempDir())
	n := newNeutralRepoWith(t, oxigraphImage, []string{builtNeutral(t, "lane"), sealedNeutral(t, "threads"), sealedNeutral(t, "listen")})
	// the lane alpha signs with the peer key; the lead sets it up and opens the thread.
	n.say(t, "lead", "lane", "urn:kton:lane:alpha", map[string]string{"session": "alpha", "key": n.peer, "branch": "lane/alpha", "areas": "review"})
	root := n.say(t, "lead", "opens", publishOne(t, n.r).FotonID, map[string]string{"title": "in review", "area": "review"})
	waitASecond() // claim times are whole seconds: what is handled is what the lane's key said later
	n.say(t, "peer", "listen-ran", root, map[string]string{"rule": root, "claim": root, "action": "session.wake", "state": "queued"})

	newFor := func() []map[string]string { return n.ask(t, "new-for", map[string]string{"SESSION": "alpha"}, nil) }
	want(t, "new-for alpha: the root, still unanswered", colOf(newFor(), "c"), sortedOf(iriOf(root)))

	waitASecond()
	n.say(t, "peer", "posts", root, map[string]string{"text": "alpha answers"})
	want(t, "new-for alpha once its key answered", colOf(newFor(), "c"), nil)
}

// lane@1 revision 4 new-for: an answer by another key on a thread the lane's key opened is new for the lane (via
// "opened"), whatever the thread's area and without to, and whether the answer names the thread by its id or by its
// node in the projection (the thread column's form). The lane's own post on it is not new, and a post on a thread
// another key opened in an area not the lane's, without to, is not the lane's. v0.5.45-rc1 run bb6 (#960): lane-a
// opened a thread to area-b, lane-b answered, the listener woke lane-a, and lane-a's new-for listed nothing.
func TestNeutralPackages_LaneNewForListsAnswersOnThreadsTheLaneOpened(t *testing.T) {
	t.Setenv("COCKPIT_INDEX_DIR", t.TempDir())
	n := newNeutralRepoWith(t, oxigraphImage, []string{builtNeutral(t, "lane"), sealedNeutral(t, "threads"), sealedNeutral(t, "listen")})
	// the lane alpha signs with the peer key and lists area review; it opens a thread to another lane's area.
	n.say(t, "lead", "lane", "urn:kton:lane:alpha", map[string]string{"session": "alpha", "key": n.peer, "branch": "lane/alpha", "areas": "review"})
	root := n.say(t, "peer", "opens", publishOne(t, n.r).FotonID, map[string]string{"title": "a question", "area": "area-b"})
	other := n.say(t, "lead", "opens", publishOne(t, n.r).FotonID, map[string]string{"title": "not alpha's", "area": "area-b"})
	newFor := func() []map[string]string { return n.ask(t, "new-for", map[string]string{"SESSION": "alpha"}, nil) }
	want(t, "new-for alpha: its own thread, unanswered", colOf(newFor(), "c"), nil)

	waitASecond()
	byID := n.say(t, "lead", "posts", root, map[string]string{"text": "an answer", "kind": "answer"})
	byNode := n.say(t, "lead", "closes", iriOf(root), map[string]string{"outcome": "done"})
	n.say(t, "lead", "posts", other, map[string]string{"text": "on a thread alpha did not open"})
	rows := newFor()
	want(t, "new-for alpha: the answers on the thread it opened", colOf(rows, "c"), sortedOf(iriOf(byID), iriOf(byNode)))
	want(t, "new-for alpha: via opened", colOf(rows, "via"), []string{"opened", "opened"})

	waitASecond()
	n.say(t, "peer", "posts", root, map[string]string{"text": "alpha's own post"})
	want(t, "new-for alpha once its key posted on its thread", colOf(newFor(), "c"), nil)
}

// lane@1 revision 5 new-for: a message's title is a column, so a question asked only in an opens's title reaches the
// lane in new-for's rows; a post has no title and its text stays where it was. v0.5.46 in real use: a person asked
// only in an opens's title, text came back empty, and the lane had to read the claim itself.
func TestNeutralPackages_LaneNewForListsTheTitle(t *testing.T) {
	t.Setenv("COCKPIT_INDEX_DIR", t.TempDir())
	n := newNeutralRepoWith(t, oxigraphImage, []string{builtNeutral(t, "lane"), sealedNeutral(t, "threads"), sealedNeutral(t, "listen")})
	n.say(t, "lead", "lane", "urn:kton:lane:alpha", map[string]string{"session": "alpha", "key": n.peer, "branch": "lane/alpha", "areas": "review"})
	root := n.say(t, "lead", "opens", publishOne(t, n.r).FotonID, map[string]string{"title": "what is 2 + 2", "area": "review"})
	post := n.say(t, "lead", "posts", root, map[string]string{"text": "and more"})

	rows := n.ask(t, "new-for", map[string]string{"SESSION": "alpha"}, nil)
	byC := map[string]map[string]string{}
	for _, r := range rows {
		byC[r["c"]] = r
	}
	if r := byC[iriOf(root)]; r == nil || r["title"] != "what is 2 + 2" || r["text"] != "" {
		t.Fatalf("new-for alpha: the opens's row has title %q and text %q, want the title and no text (rows %v)", r["title"], r["text"], rows)
	}
	if r := byC[iriOf(post)]; r == nil || r["title"] != "" || r["text"] != "and more" {
		t.Fatalf("new-for alpha: the post's row has title %q and text %q, want no title and its text (rows %v)", r["title"], r["text"], rows)
	}
}

// lane@1 revision 6 new-for: an answer to one message does not hide another. Two messages arrive, the lane saw one and
// posts one answer: the other stays new until the lane cites it, says something about it, or marks it read. Up to
// revision 5 any post hid both (three messages lost to a working lane, 25.12.). A lane that never signed a read keeps
// the old rule, and taking read up brings back nothing handled before it.
func TestNeutralPackages_LaneNewForOneAnswerHidesOneMessage(t *testing.T) {
	t.Setenv("COCKPIT_INDEX_DIR", t.TempDir())
	n := newNeutralRepoWith(t, oxigraphImage, []string{builtNeutral(t, "lane"), sealedNeutral(t, "threads"), sealedNeutral(t, "listen"), sealedNeutral(t, "decisions")})
	// the lanes alpha (the peer key) and lead's both list the area
	alpha := n.say(t, "lead", "lane", "urn:kton:lane:alpha", map[string]string{"session": "alpha", "key": n.peer, "branch": "lane/alpha", "areas": "review"})
	n.say(t, "lead", "lane", "urn:kton:lane:beta", map[string]string{"session": "beta", "key": n.lead, "branch": "lane/beta", "areas": "review"})
	newFor := func(lane string) []string {
		return colOf(n.ask(t, "new-for", map[string]string{"SESSION": lane}, nil), "c")
	}
	post := func(who, about, text string, more ...string) string {
		f := map[string]string{"text": text}
		for i := 0; i+1 < len(more); i += 2 {
			f[more[i]] = more[i+1]
		}
		return n.say(t, who, "posts", about, f)
	}
	root := n.say(t, "", "opens", publishOne(t, n.r).FotonID, map[string]string{"title": "a question", "area": "review"})
	post("", root, "an old message")
	waitASecond()
	post("peer", root, "an answer by the old rule")
	want(t, "before the first read any later post hides them all", newFor("alpha"), nil)
	n.say(t, "peer", "read", alpha, nil) // alpha takes read up, about its own lane claim
	want(t, "taking read up brings no old message back", newFor("alpha"), nil)
	waitASecond()

	first, second, third, fourth := post("", root, "one"), post("", root, "two"), post("", root, "three"), post("", root, "four")
	prop := n.say(t, "", "proposes", root, map[string]string{"title": "t", "text": "x", "why": "y", "options": "[]"})
	waitASecond()
	post("peer", root, "an answer to one", "kind", "answer", "cites", first)
	want(t, "one answer hides the message it cites, and no old one is back", newFor("alpha"), sortedOf(iriOf(second), iriOf(third), iriOf(fourth), iriOf(prop)))
	post("peer", root, "an answer that cites the node", "cites", iriOf(second))
	n.say(t, "peer", "read", third, map[string]string{"note": "no answer needed"})
	n.say(t, "peer", "decides", prop, map[string]string{"outcome": "https://schema.org/AcceptAction"})
	n.say(t, "peer", "listen-ran", fourth, map[string]string{"rule": root, "claim": fourth, "action": "session.wake", "state": "queued"})
	want(t, "cited, read and decided are handled; a listen-ran handles nothing", newFor("alpha"), sortedOf(iriOf(fourth)))

	// a new thread's root is handled by anything alpha says on the thread; reading it is no message to beta
	root2 := n.say(t, "", "opens", publishOne(t, n.r).FotonID, map[string]string{"title": "another", "area": "review"})
	root3 := n.say(t, "", "opens", publishOne(t, n.r).FotonID, map[string]string{"title": "a third", "area": "review"})
	want(t, "new roots", newFor("alpha"), sortedOf(iriOf(fourth), iriOf(root2), iriOf(root3)))
	mine := post("peer", root2, "on it")
	read := n.say(t, "peer", "read", root3, nil)
	want(t, "roots answered or read", newFor("alpha"), sortedOf(iriOf(fourth)))
	beta := newFor("beta")
	if !slices.Contains(beta, iriOf(mine)) || !slices.Contains(beta, iriOf(root3)) || slices.Contains(beta, iriOf(read)) {
		t.Errorf("new-for beta: want alpha's post %s and the root %s, not alpha's read %s: %v", iriOf(mine), iriOf(root3), iriOf(read), beta)
	}

	// a claim that names a root as its thread handles the root, though it is about something else
	root4 := n.say(t, "", "opens", publishOne(t, n.r).FotonID, map[string]string{"title": "a fourth", "area": "review"})
	prop2 := n.say(t, "", "proposes", root2, map[string]string{"title": "t", "text": "x", "why": "y", "options": "[]"})
	want(t, "a new root and a proposal elsewhere", newFor("alpha"), sortedOf(iriOf(fourth), iriOf(root4), iriOf(prop2)))
	n.say(t, "peer", "decides", prop2, map[string]string{"outcome": "https://schema.org/AcceptAction", "thread": root4})
	want(t, "a root named as the thread", newFor("alpha"), sortedOf(iriOf(fourth)))

	// beta's first read is about a root: it hides that root, and none of the unseen messages on its thread
	waitASecond()
	beta = newFor("beta")
	n.say(t, "lead", "read", root, nil)
	want(t, "a first read about a root hides the root alone", newFor("beta"), slices.DeleteFunc(slices.Clone(beta), func(c string) bool { return c == iriOf(root) }))
	if !slices.Contains(beta, iriOf(root)) {
		t.Errorf("new-for beta before its read: want the root %s: %v", iriOf(root), beta)
	}
}
