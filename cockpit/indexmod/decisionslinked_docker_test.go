//go:build docker

package indexmod

import (
	"slices"
	"strings"
	"testing"
)

// decisions@1 revision 3: a proposal that names its decider is decided by a decides of that key or of a key linked
// to it by member@1 (both keys signed the link, neither withdrew it); a one-sided link, a link the other way round,
// a withdrawn link and an unrelated key decide nothing, and decided's byDecider says the same.
func TestNeutralPackages_DecisionsLinkedKeysDecide(t *testing.T) {
	t.Setenv("COCKPIT_INDEX_DIR", t.TempDir())
	n := newNeutralRepo(t, oxigraphImage)
	// lead is the person; peer is its key, linked from both sides; lead also names own, which says it is peer's.
	n.say(t, "lead", "key", n.peerAg, map[string]string{"person": n.lead})
	n.say(t, "peer", "key", n.peerAg, map[string]string{"person": strings.ToUpper(n.lead)})
	n.say(t, "lead", "key", n.ownAgent, map[string]string{"person": n.lead})
	// own's own word names another person (peer): that is no back for lead's link.
	n.say(t, "", "key", n.ownAgent, map[string]string{"person": n.peer})

	root := n.say(t, "", "opens", publishOne(t, n.r).FotonID, map[string]string{"title": "which way", "area": "build"})
	propose := func(title, decider string) string {
		return n.say(t, "", "proposes", root, map[string]string{"title": title, "text": "x", "why": "y",
			"options": `[{"id":"a","label":"A"}]`, "decider": decider})
	}
	accept := map[string]string{"outcome": "https://schema.org/AcceptAction"}
	linked := propose("linked", strings.ToUpper(n.lead))
	oneSided := propose("one-sided", n.lead)
	reverse := propose("the other way round", n.peer) // peer is lead's key, lead is not peer's
	unrelated := propose("unrelated", n.own)
	own := propose("the decider's own", n.lead)
	byLinked := n.say(t, "peer", "decides", linked, accept)
	byOneSided := n.say(t, "", "decides", oneSided, accept)
	byReverse := n.say(t, "lead", "decides", reverse, accept)
	byUnrelated := n.say(t, "lead", "decides", unrelated, accept)
	byOwn := n.say(t, "lead", "decides", own, accept)
	// a proposal naming no decider, decided by the linked key: one row in decided, byDecider empty.
	free := n.say(t, "", "proposes", root, map[string]string{"title": "free", "text": "x", "why": "y", "options": `[{"id":"a","label":"A"}]`})
	byFree := n.say(t, "peer", "decides", free, accept)

	want(t, "open: the linked key and the decider's own decided", colOf(n.ask(t, "decisions/open", nil, nil), "msg"),
		sortedOf(iriOf(oneSided), iriOf(reverse), iriOf(unrelated)))
	want(t, "open for the tier peers: a decider's proposal is the decider's whatever the tier", colOf(n.ask(t, "decisions/open", map[string]string{"TIER": "peers"}, nil), "msg"),
		sortedOf(iriOf(oneSided), iriOf(reverse), iriOf(unrelated)))
	byDecider := func() map[string]string {
		out := map[string]string{}
		for _, d := range n.ask(t, "decided", nil, nil) {
			out[d["d"]] = d["byDecider"]
		}
		return out
	}
	got := byDecider()
	for d, exp := range map[string]string{byLinked: "true", byOneSided: "false", byReverse: "false", byUnrelated: "false", byOwn: "true", byFree: ""} {
		if got[iriOf(d)] != exp {
			t.Errorf("decided: byDecider of %s is %q, want %q (all: %v)", d, got[iriOf(d)], exp, got)
		}
	}
	if len(got) != 6 || len(n.ask(t, "decided", nil, nil)) != 6 {
		t.Errorf("decided: want one row per decides, got %v", got)
	}

	// the person withdraws the link: a later decides by peer decides nothing.
	n.say(t, "lead", "key", n.peerAg, map[string]string{"person": n.lead, "state": "withdrawn"})
	withdrawn := propose("after the withdrawal", n.lead)
	byWithdrawn := n.say(t, "peer", "decides", withdrawn, accept)
	if open := colOf(n.ask(t, "decisions/open", nil, nil), "msg"); !slices.Contains(open, iriOf(withdrawn)) {
		t.Errorf("open: a decides by a key whose link was withdrawn closed %s: %v", withdrawn, open)
	}
	if got := byDecider(); got[iriOf(byWithdrawn)] != "false" || got[iriOf(byOwn)] != "true" {
		t.Errorf("decided after the withdrawal: byDecider %v", got)
	}

	// lead links peer again, and now peer withdraws its side: a decides by peer after that decides nothing either.
	n.say(t, "lead", "key", n.peerAg, map[string]string{"person": n.lead})
	n.say(t, "peer", "key", n.peerAg, map[string]string{"person": n.lead, "state": "withdrawn"})
	backWithdrawn := propose("after the key's withdrawal", n.lead)
	byBackWithdrawn := n.say(t, "peer", "decides", backWithdrawn, accept)
	if open := colOf(n.ask(t, "decisions/open", nil, nil), "msg"); !slices.Contains(open, iriOf(backWithdrawn)) {
		t.Errorf("open: a decides by a key that withdrew its side closed %s: %v", backWithdrawn, open)
	}
	if got := byDecider(); got[iriOf(byBackWithdrawn)] != "false" {
		t.Errorf("decided after the key's withdrawal: byDecider %v", got)
	}
}

// Without member@1 the decisions queries still answer: no key is linked, and the decider's own decides decides.
func TestNeutralPackages_DecisionsWithoutMember(t *testing.T) {
	t.Setenv("COCKPIT_INDEX_DIR", t.TempDir())
	n := newNeutralRepoOf(t, oxigraphImage, []string{"threads", "decisions"})
	root := n.say(t, "", "opens", publishOne(t, n.r).FotonID, map[string]string{"title": "which way", "area": "build"})
	propose := func(title string) string {
		return n.say(t, "", "proposes", root, map[string]string{"title": title, "text": "x", "why": "y",
			"options": `[{"id":"a","label":"A"}]`, "decider": n.lead})
	}
	accept := map[string]string{"outcome": "https://schema.org/AcceptAction"}
	byPeer, byLead := propose("peer decides"), propose("lead decides")
	n.say(t, "peer", "decides", byPeer, accept)
	n.say(t, "lead", "decides", byLead, accept)
	want(t, "open without member@1", colOf(n.ask(t, "decisions/open", nil, nil), "msg"), sortedOf(iriOf(byPeer)))
	want(t, "decided without member@1: byDecider", colOf(n.ask(t, "decided", nil, nil), "byDecider"), sortedOf("false", "true"))
}

// decisions@1 revision 4: a link counts as it stood when the decides was made. A decides by a linked key stays the
// decider's after either side withdraws the link; a link withdrawn before the decides (by the person or by the key)
// or made after it (by either side) decides nothing; open and decided's byDecider say the same. Claim times are whole
// seconds, so each step that must come later waits a second; a claim said right before a decides, at times in the
// same second, counts as made before it (a link and a withdrawal alike).
func TestNeutralPackages_DecisionsDecidedWhileLinked(t *testing.T) {
	t.Setenv("COCKPIT_INDEX_DIR", t.TempDir())
	n := newNeutralRepo(t, oxigraphImage)
	root := n.say(t, "", "opens", publishOne(t, n.r).FotonID, map[string]string{"title": "which way", "area": "build"})
	propose := func(title string) string {
		return n.say(t, "", "proposes", root, map[string]string{"title": title, "text": "x", "why": "y",
			"options": `[{"id":"a","label":"A"}]`, "decider": n.lead})
	}
	accept := map[string]string{"outcome": "https://schema.org/AcceptAction"}
	check := func(when string, open []string, byDecider map[string]string) {
		t.Helper()
		want(t, "open "+when, colOf(n.ask(t, "decisions/open", nil, nil), "msg"), sortedOf(open...))
		got := map[string]string{}
		for _, d := range n.ask(t, "decided", nil, nil) {
			got[d["d"]] = d["byDecider"]
		}
		for d, exp := range byDecider {
			if got[iriOf(d)] != exp {
				t.Errorf("decided %s: byDecider of %s is %q, want %q (all: %v)", when, d, got[iriOf(d)], exp, got)
			}
		}
	}

	// own says it is lead's key before lead does: at own's first decides only the back exists.
	n.say(t, "", "key", n.ownAgent, map[string]string{"person": n.lead})
	early := propose("decided before the person's word")
	byEarly := n.say(t, "", "decides", early, accept)
	// peer is linked from both sides, then decides.
	n.say(t, "lead", "key", n.peerAg, map[string]string{"person": n.lead})
	n.say(t, "peer", "key", n.peerAg, map[string]string{"person": n.lead})
	waitASecond()
	linked := propose("decided while linked")
	byLinked := n.say(t, "peer", "decides", linked, accept)
	waitASecond()
	// lead links own now: own's earlier decides stays another key's.
	n.say(t, "lead", "key", n.ownAgent, map[string]string{"person": n.lead})
	// the person withdraws peer's link: the decision taken while it stood stays closed, one right after decides nothing.
	afterLink := propose("decided after the person withdrew")
	n.say(t, "lead", "key", n.peerAg, map[string]string{"person": n.lead, "state": "withdrawn"})
	byAfterLink := n.say(t, "peer", "decides", afterLink, accept)
	waitASecond()
	check("after the person's withdrawal", []string{iriOf(early), iriOf(afterLink)},
		map[string]string{byEarly: "false", byLinked: "true", byAfterLink: "false"})

	// linked again, later: the decides before it stays undecided, one right after it decides.
	again := propose("decided linked again")
	n.say(t, "lead", "key", n.peerAg, map[string]string{"person": n.lead})
	byAgain := n.say(t, "peer", "decides", again, accept)
	waitASecond()
	// now the key withdraws its side: the decisions taken while linked stay closed, one right after decides nothing.
	afterBack := propose("decided after the key withdrew")
	n.say(t, "peer", "key", n.peerAg, map[string]string{"person": n.lead, "state": "withdrawn"})
	byAfterBack := n.say(t, "peer", "decides", afterBack, accept)
	// own, linked from both sides before this decides, decides for lead.
	ownLinked := propose("decided by own, linked")
	byOwnLinked := n.say(t, "", "decides", ownLinked, accept)
	waitASecond()
	check("after the key's withdrawal", []string{iriOf(early), iriOf(afterLink), iriOf(afterBack)},
		map[string]string{byEarly: "false", byLinked: "true", byAfterLink: "false", byAgain: "true", byAfterBack: "false", byOwnLinked: "true"})

	// the key says its side again, later: the decides taken while it was withdrawn stays undecided, one right
	// after it decides.
	backAgain := propose("decided after the key's word again")
	n.say(t, "peer", "key", n.peerAg, map[string]string{"person": n.lead})
	byBackAgain := n.say(t, "peer", "decides", backAgain, accept)
	check("after the key's word again", []string{iriOf(early), iriOf(afterLink), iriOf(afterBack)},
		map[string]string{byEarly: "false", byLinked: "true", byAfterLink: "false", byAgain: "true", byAfterBack: "false",
			byOwnLinked: "true", byBackAgain: "true"})
}
