//go:build docker

package indexmod

import (
	"context"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/kton-protocol/kton-cockpit/cockpit"
)

// ask runs one of the packages' named queries with plain bindings (and IRI bindings in iris).
func (n *neutralRepo) ask(t *testing.T, name string, bind map[string]string, iris map[string]string) []map[string]string {
	t.Helper()
	req := cockpit.AskRequest{Query: "sparql", Name: name, Bind: bind}
	if len(iris) > 0 {
		req.BindTerms = map[string]cockpit.BoundTerm{}
		for k, v := range iris {
			req.BindTerms[k] = cockpit.BoundTerm{Type: "iri", Value: v}
		}
	}
	out, err := n.c.Ask(context.Background(), req)
	if err != nil {
		t.Fatalf("ask sparql --name %s %v %v: %v", name, bind, iris, err)
	}
	return out.Sparql.Rows
}

func iriOf(id string) string { return "https://kton.dev/o/" + hexOf(id) }

func want(t *testing.T, what string, got, exp []string) {
	t.Helper()
	if exp == nil {
		exp = []string{}
	}
	if got == nil {
		got = []string{}
	}
	if !reflect.DeepEqual(got, exp) {
		t.Errorf("%s:\n got  %v\n want %v", what, got, exp)
	}
}

func sortedOf(xs ...string) []string {
	out := append([]string(nil), xs...)
	sort.Strings(out)
	return out
}

// threads@1: messages lists a thread's root, its posts and waits with the thread's area and the signer's tier;
// answers lists the closing claims with what they close; threads and thread read the same thread.
func TestNeutralPackages_ThreadsMessagesAndAnswers(t *testing.T) {
	t.Setenv("COCKPIT_INDEX_DIR", t.TempDir())
	n := newNeutralRepo(t, oxigraphImage)
	subject := publishOne(t, n.r).FotonID
	root := n.say(t, "lead", "opens", subject, map[string]string{"title": "a question", "area": "review", "text": "why is it so", "why": "it blocks"})
	post := n.say(t, "", "posts", root, map[string]string{"text": "because", "kind": "answer", "to": "lead-claims", "cites": subject})
	wait := n.say(t, "", "waits", root, map[string]string{"on": "lead"})
	closed := n.say(t, "lead", "closes", root, map[string]string{"outcome": "done", "text": "thanks"})

	msgs := n.ask(t, "messages", nil, nil)
	want(t, "messages: the root, the post and the wait", colOf(msgs, "msg"), sortedOf(iriOf(root), iriOf(post), iriOf(wait)))
	for _, m := range msgs {
		if m["thread"] != iriOf(root) || m["area"] != "review" || m["closes"] != iriOf(closed) {
			t.Errorf("every message on the thread, with its area and its closing claim: %v", m)
		}
		switch m["msg"] {
		case iriOf(root):
			if m["kind"] != "https://kton.dev/v/threads/opens" || m["fromTier"] != "leads" || m["title"] != "a question" || m["why"] != "it blocks" {
				t.Errorf("the root: %v", m)
			}
		case iriOf(post):
			if m["kind"] != "https://kton.dev/v/threads/posts" || m["fromTier"] != "self" || m["postKind"] != "answer" ||
				m["answers"] != iriOf(root) || m["evidence"] != iriOf(subject) || m["to"] != "lead-claims" {
				t.Errorf("the post of kind answer: %v", m)
			}
		case iriOf(wait):
			if m["answers"] != "" {
				t.Errorf("a wait answers nothing: %v", m)
			}
		}
	}
	ans := n.ask(t, "answers", nil, nil)
	if len(ans) != 1 || ans[0]["d"] != iriOf(closed) || ans[0]["answers"] != iriOf(root) || ans[0]["outcome"] != "done" || ans[0]["byTier"] != "leads" {
		t.Errorf("answers: want the one closes, answering the root: %v", ans)
	}
	ths := n.ask(t, "threads", nil, nil)
	if len(ths) != 1 || ths[0]["thread"] != iriOf(root) || ths[0]["closed"] != "true" || ths[0]["window"] != "" {
		t.Errorf("threads: want the one closed thread, opened without a window: %v", ths)
	}
	one := n.ask(t, "thread", nil, map[string]string{"THREAD": iriOf(root)})
	want(t, "thread: the root and every claim about it", colOf(one, "c"), sortedOf(iriOf(root), iriOf(post), iriOf(wait), iriOf(closed)))
	none := n.ask(t, "thread", nil, map[string]string{"THREAD": iriOf(post)})
	if len(none) != 1 || none[0]["kind"] != "no-such-thread" {
		t.Errorf("thread on a claim that opens no thread: want one no-such-thread row: %v", none)
	}
}

// decisions@1: proposals leaves out a proposal its own signer withdrew, not one another key withdrew; decides
// returns what each decision answers; open is decided by nobody, or by nobody of $TIER; decided pairs each
// decision with its proposal.
func TestNeutralPackages_DecisionsProposalsDecidesOpenDecided(t *testing.T) {
	t.Setenv("COCKPIT_INDEX_DIR", t.TempDir())
	n := newNeutralRepo(t, oxigraphImage)
	root := n.say(t, "", "opens", publishOne(t, n.r).FotonID, map[string]string{"title": "which way", "area": "build"})
	propose := func(title string) string {
		return n.say(t, "", "proposes", root, map[string]string{"title": title, "text": "x", "why": "y",
			"options": `[{"id":"a","label":"A","consequence":"c"},{"id":"b","label":"B","consequence":"d"}]`, "recommended": "a"})
	}
	p1, p2, p3, p4 := propose("one"), propose("two"), propose("three"), propose("four")
	d1 := n.say(t, "lead", "decides", p1, map[string]string{"outcome": "https://schema.org/AcceptAction", "choice": "a", "thread": root, "via": "cli"})
	n.say(t, "", "withdraws", p2, map[string]string{"text": "moot", "thread": root})
	n.say(t, "lead", "withdraws", p3, map[string]string{"text": "not mine to withdraw"})
	d3 := n.say(t, "peer", "decides", p3, map[string]string{"outcome": "https://kton.dev/v/decisions/Modified", "text": "with a change"})

	props := n.ask(t, "proposals", nil, nil)
	want(t, "proposals: all but the one its signer withdrew", colOf(props, "msg"), sortedOf(iriOf(p1), iriOf(p3), iriOf(p4)))
	for _, p := range props {
		if p["thread"] != iriOf(root) || p["area"] != "build" || p["fromTier"] != "self" || p["recommended"] != "a" || !strings.HasPrefix(p["options"], "[") {
			t.Errorf("a proposal with its thread, the thread's area and its options: %v", p)
		}
	}
	ds := n.ask(t, "decides", nil, nil)
	want(t, "decides: what each decision answers", colOf(ds, "answers"), sortedOf(iriOf(p1), iriOf(p3)))
	for _, d := range ds {
		switch d["d"] {
		case iriOf(d1):
			if d["outcome"] != "https://schema.org/AcceptAction" || d["choice"] != "a" || d["byTier"] != "leads" || d["thread"] != iriOf(root) || d["via"] != "cli" {
				t.Errorf("the lead's decision: %v", d)
			}
		case iriOf(d3):
			if d["outcome"] != "https://kton.dev/v/decisions/Modified" || d["byTier"] != "peers" {
				t.Errorf("the peer's decision: %v", d)
			}
		default:
			t.Errorf("a decision nobody signed: %v", d)
		}
	}
	want(t, "open: decided by nobody", colOf(n.ask(t, "decisions/open", nil, nil), "msg"), sortedOf(iriOf(p4)))
	want(t, "open for the tier leads", colOf(n.ask(t, "decisions/open", map[string]string{"TIER": "leads"}, nil), "msg"), sortedOf(iriOf(p3), iriOf(p4)))
	want(t, "open for the tier peers", colOf(n.ask(t, "decisions/open", map[string]string{"TIER": "peers"}, nil), "msg"), sortedOf(iriOf(p1), iriOf(p4)))
	decided := n.ask(t, "decided", nil, nil)
	want(t, "decided: each decision", colOf(decided, "d"), sortedOf(iriOf(d1), iriOf(d3)))
	for _, d := range decided {
		if (d["d"] == iriOf(d1) && (d["answers"] != iriOf(p1) || d["title"] != "one")) || (d["d"] == iriOf(d3) && (d["answers"] != iriOf(p3) || d["title"] != "three")) ||
			d["thread"] != iriOf(root) || d["area"] != "build" {
			t.Errorf("a decision with its proposal: %v", d)
		}
	}
}

// lane@1: lanes lists the current claims, a changed lane replacing its previous claim; lane finds one by
// session or key; routes matches whole area names, shows a clash as two rows and a gap as none, and leaves a
// closed lane out. $TIER narrows each to one tier's signers.
func TestNeutralPackages_LaneLanesLaneRoutes(t *testing.T) {
	t.Setenv("COCKPIT_INDEX_DIR", t.TempDir())
	n := newNeutralRepo(t, oxigraphImage)
	const alpha, beta, gamma, delta = "urn:kton:lane:alpha", "urn:kton:lane:beta", "urn:kton:lane:gamma", "urn:kton:lane:delta"
	lane := func(who, subject, session, key, areas string, more ...string) string {
		f := map[string]string{"session": session, "key": key, "branch": "lane/" + session, "areas": areas}
		for i := 0; i+1 < len(more); i += 2 {
			f[more[i]] = more[i+1]
		}
		return n.say(t, who, "lane", subject, f)
	}
	old := lane("lead", alpha, "alpha", n.own, "review-ui, docs")
	lane("lead", beta, "beta", n.peer, " review ,ops")
	lane("lead", gamma, "gamma", n.lead, "ops")
	lane("", delta, "delta", n.own, "self-made")
	now := lane("lead", alpha, "alpha", n.own, "review-ui,docs,build", "note", "takes builds too")

	all := n.ask(t, "lanes", nil, nil)
	want(t, "lanes: one current claim per lane", colOf(all, "lane"), sortedOf(alpha, beta, delta, gamma))
	for _, l := range all {
		if l["lane"] == alpha && (l["c"] != iriOf(now) || l["areas"] != "review-ui,docs,build" || l["state"] != "open" || l["byTier"] != "leads") {
			t.Errorf("alpha: want the claim that replaced %s: %v", old, l)
		}
	}
	want(t, "lanes the lead signed", colOf(n.ask(t, "lanes", map[string]string{"TIER": "leads"}, nil), "lane"), sortedOf(alpha, beta, gamma))
	want(t, "lanes of the tier peers", colOf(n.ask(t, "lanes", map[string]string{"TIER": "peers"}, nil), "lane"), nil)

	if got := n.ask(t, "lane", map[string]string{"SESSION": "alpha"}, nil); len(got) != 1 || got[0]["c"] != iriOf(now) || got[0]["branch"] != "lane/alpha" || got[0]["key"] != n.own {
		t.Errorf("lane SESSION=alpha: want the current claim: %v", got)
	}
	want(t, "lane KEY of beta's key", colOf(n.ask(t, "lane", map[string]string{"KEY": strings.ToUpper(n.peer)}, nil), "lane"), sortedOf(beta))
	want(t, "lane KEY of a key two lanes name", colOf(n.ask(t, "lane", map[string]string{"KEY": n.own}, nil), "lane"), sortedOf(alpha, delta))
	want(t, "lane KEY narrowed to the lead's tier", colOf(n.ask(t, "lane", map[string]string{"KEY": n.own, "TIER": "leads"}, nil), "lane"), sortedOf(alpha))
	want(t, "lane with nothing bound", colOf(n.ask(t, "lane", nil, nil), "lane"), nil)

	routes := func(area string, more ...string) []string {
		b := map[string]string{"AREA": area}
		for i := 0; i+1 < len(more); i += 2 {
			b[more[i]] = more[i+1]
		}
		return colOf(n.ask(t, "routes", b, nil), "lane")
	}
	want(t, "routes review: a whole name, not review-ui", routes("review"), sortedOf(beta))
	want(t, "routes review-ui", routes("review-ui"), sortedOf(alpha))
	want(t, "routes build: from the claim that replaced the first", routes("build"), sortedOf(alpha))
	want(t, "routes ops: a clash is two rows", routes("ops"), sortedOf(beta, gamma))
	want(t, "routes view: a gap is no row", routes("view"), nil)
	want(t, "routes rev: no prefix match", routes("rev"), nil)
	want(t, "routes self-made for the lead's tier", routes("self-made", "TIER", "leads"), nil)
	want(t, "routes self-made", routes("self-made"), sortedOf(delta))

	lane("lead", gamma, "gamma", n.lead, "ops", "state", "closed")
	want(t, "routes ops once gamma is closed", routes("ops"), sortedOf(beta))
	for _, l := range n.ask(t, "lanes", nil, nil) {
		if l["lane"] == gamma && l["state"] != "closed" {
			t.Errorf("lanes shows a closed lane as closed: %v", l)
		}
	}
}

// member@1: members lists each signer's current member claim, a later one replacing the earlier; member finds
// one by key; $TIER narrows both.
func TestNeutralPackages_MemberMembersAndMember(t *testing.T) {
	t.Setenv("COCKPIT_INDEX_DIR", t.TempDir())
	n := newNeutralRepo(t, oxigraphImage)
	n.say(t, "", "member", n.ownAgent, map[string]string{"branch": "member/own"})
	n.say(t, "peer", "member", n.peerAg, map[string]string{"branch": "member/peer"})
	left := n.say(t, "peer", "member", n.peerAg, map[string]string{"branch": "member/peer", "state": "left", "note": "moved on"})

	all := n.ask(t, "members", nil, nil)
	want(t, "members: one current claim per signer", colOf(all, "signer"), sortedOf(n.ownAgent, n.peerAg))
	for _, m := range all {
		switch m["signer"] {
		case n.ownAgent:
			if m["branch"] != "member/own" || m["state"] != "active" || m["tier"] != "self" || m["member"] != n.ownAgent {
				t.Errorf("own member claim: %v", m)
			}
		case n.peerAg:
			if m["c"] != iriOf(left) || m["state"] != "left" || m["tier"] != "peers" {
				t.Errorf("the peer's claim that replaced the earlier one: %v", m)
			}
		}
	}
	want(t, "members of the tier peers", colOf(n.ask(t, "members", map[string]string{"TIER": "peers"}, nil), "signer"), sortedOf(n.peerAg))
	if got := n.ask(t, "member", map[string]string{"KEY": n.own}, nil); len(got) != 1 || got[0]["branch"] != "member/own" {
		t.Errorf("member KEY=own: %v", got)
	}
	want(t, "member KEY=own in the tier peers", colOf(n.ask(t, "member", map[string]string{"KEY": n.own, "TIER": "peers"}, nil), "signer"), nil)
	want(t, "member with no key", colOf(n.ask(t, "member", nil, nil), "signer"), nil)
}

// decisions@1: a proposal that names its decider stays open until that key decides, whatever other keys and
// tiers say; decided says of each decision whether it is the decider's.
func TestNeutralPackages_DecisionsHonourTheDecider(t *testing.T) {
	t.Setenv("COCKPIT_INDEX_DIR", t.TempDir())
	n := newNeutralRepo(t, oxigraphImage)
	root := n.say(t, "", "opens", publishOne(t, n.r).FotonID, map[string]string{"title": "which way", "area": "build"})
	propose := func(title string, more ...string) string {
		f := map[string]string{"title": title, "text": "x", "why": "y", "options": `[{"id":"a","label":"A","consequence":"c"}]`}
		for i := 0; i+1 < len(more); i += 2 {
			f[more[i]] = more[i+1]
		}
		return n.say(t, "", "proposes", root, f)
	}
	named := propose("named", "decider", strings.ToUpper(n.lead))
	free := propose("free")
	accept := map[string]string{"outcome": "https://schema.org/AcceptAction"}
	byPeer := n.say(t, "peer", "decides", named, accept)
	n.say(t, "peer", "decides", free, accept)
	want(t, "open: the decider has not decided", colOf(n.ask(t, "decisions/open", nil, nil), "msg"), sortedOf(iriOf(named)))
	want(t, "open for the tier peers: still the decider's", colOf(n.ask(t, "decisions/open", map[string]string{"TIER": "peers"}, nil), "msg"), sortedOf(iriOf(named)))
	want(t, "open for the tier leads: the free one too", colOf(n.ask(t, "decisions/open", map[string]string{"TIER": "leads"}, nil), "msg"), sortedOf(iriOf(free), iriOf(named)))
	byLead := n.say(t, "lead", "decides", named, accept)
	want(t, "open once the decider decided", colOf(n.ask(t, "decisions/open", nil, nil), "msg"), nil)
	for _, d := range n.ask(t, "decided", nil, nil) {
		exp := map[string]string{iriOf(byPeer): "false", iriOf(byLead): "true"}[d["d"]]
		if d["byDecider"] != exp {
			t.Errorf("decided: byDecider of %s (answers %s) is %q, want %q", d["d"], d["answers"], d["byDecider"], exp)
		}
	}
}

// member@1: a member claim counts only about its own signer: another key cannot file someone's branch.
func TestNeutralPackages_MemberOnlyAboutItself(t *testing.T) {
	t.Setenv("COCKPIT_INDEX_DIR", t.TempDir())
	n := newNeutralRepo(t, oxigraphImage)
	n.say(t, "lead", "member", n.peerAg, map[string]string{"branch": "chosen/by-lead"})
	n.say(t, "peer", "member", n.peerAg, map[string]string{"branch": "member/peer"})
	all := n.ask(t, "members", nil, nil)
	if len(all) != 1 || all[0]["signer"] != n.peerAg || all[0]["branch"] != "member/peer" {
		t.Errorf("members: want only the peer's own claim: %v", all)
	}
	want(t, "member KEY=lead: lead said nothing about itself", colOf(n.ask(t, "member", map[string]string{"KEY": n.lead}, nil), "signer"), nil)
}

// member@1 revision 2: keys lists a person's keys, the person's key first and then every key both keys linked
// with a current key claim about it (the person's key: "it is one of mine"; the key: "I am the person's"). A
// one-sided claim, in either direction, is no link, and a withdrawal by either side ends it.
func TestNeutralPackages_MemberKeysOfOnePerson(t *testing.T) {
	t.Setenv("COCKPIT_INDEX_DIR", t.TempDir())
	n := newNeutralRepo(t, oxigraphImage)
	leadAg := "https://kton.dev/agent/" + n.lead
	keys := func(person string) []map[string]string {
		var b map[string]string
		if person != "" {
			b = map[string]string{"PERSON": person}
		}
		return n.ask(t, "keys", b, nil)
	}
	keyOf := func(rows []map[string]string) []string { return colOf(rows, "key") }

	// own is the person; peer is its agent key, linked from both sides.
	link := n.say(t, "", "key", n.peerAg, map[string]string{"person": n.own, "note": "agent key"})
	back := n.say(t, "peer", "key", n.peerAg, map[string]string{"person": strings.ToUpper(n.own)})
	// one-sided: own says lead is one of its keys, lead never says so; lead says it is peer's, peer never says so.
	n.say(t, "", "key", leadAg, map[string]string{"person": n.own})
	n.say(t, "lead", "key", leadAg, map[string]string{"person": n.peer})

	rows := keys(n.own)
	want(t, "keys of own: itself and the mutually linked peer", keyOf(rows), sortedOf(n.ownAgent, n.peerAg))
	if len(rows) != 2 || rows[0]["key"] != n.ownAgent || rows[0]["via"] != "self" || rows[0]["link"] != "" {
		t.Errorf("keys of own: want the person's own key first, via self: %v", rows)
	}
	for _, r := range rows {
		if r["person"] != n.ownAgent {
			t.Errorf("keys of own: a row for another person: %v", r)
		}
		if r["key"] == n.peerAg && (r["via"] != "link" || r["keyid"] != n.peer || r["tier"] != "peers" ||
			r["link"] != iriOf(link) || r["back"] != iriOf(back) || r["note"] != "agent key") {
			t.Errorf("keys of own: the peer's row: %v", r)
		}
	}
	want(t, "keys of own, its key id in capitals", keyOf(keys(strings.ToUpper(n.own))), sortedOf(n.ownAgent, n.peerAg))
	want(t, "keys of peer: lead's one-sided word is no link", keyOf(keys(n.peer)), sortedOf(n.peerAg))
	want(t, "keys of lead: nobody linked it", keyOf(keys(n.lead)), sortedOf(leadAg))
	want(t, "keys unbound: every link, no self rows", keyOf(keys("")), sortedOf(n.peerAg))

	// the person withdraws the link: peer is no longer its key, though peer's word stands.
	n.say(t, "", "key", n.peerAg, map[string]string{"person": n.own, "state": "withdrawn"})
	want(t, "keys of own once own withdrew the link", keyOf(keys(n.own)), sortedOf(n.ownAgent))
	// own links it again; now the key withdraws its side.
	n.say(t, "", "key", n.peerAg, map[string]string{"person": n.own})
	want(t, "keys of own once own linked it again", keyOf(keys(n.own)), sortedOf(n.ownAgent, n.peerAg))
	n.say(t, "peer", "key", n.peerAg, map[string]string{"person": n.own, "state": "withdrawn"})
	want(t, "keys of own once peer withdrew its side", keyOf(keys(n.own)), sortedOf(n.ownAgent))
	want(t, "keys unbound once withdrawn", keyOf(keys("")), nil)
}

// lane@1 new-for: what is new for a lane, found from its lane claim: messages on threads in its areas (whole
// names) and messages addressed to its key (by key id or by the key's label), until the lane's key says something
// on the thread; the lane's own messages, other areas, and a closed lane give nothing.
func TestNeutralPackages_LaneNewFor(t *testing.T) {
	t.Setenv("COCKPIT_INDEX_DIR", t.TempDir())
	n := newNeutralRepo(t, oxigraphImage)
	// the lane alpha signs with the peer key; the lead sets it up.
	n.say(t, "lead", "lane", "urn:kton:lane:alpha", map[string]string{"session": "alpha", "key": n.peer, "branch": "lane/alpha", "areas": "review, docs"})
	subject := publishOne(t, n.r).FotonID
	inArea := n.say(t, "lead", "opens", subject, map[string]string{"title": "in review", "area": "review"})
	other := n.say(t, "lead", "opens", subject, map[string]string{"title": "in review-ui", "area": "review-ui"})
	// an area name inside one of the lane's (doc in docs): a substring match would make it the lane's
	inDoc := n.say(t, "lead", "opens", subject, map[string]string{"title": "in doc", "area": "doc"})
	n.say(t, "", "posts", inDoc, map[string]string{"text": "about doc"})
	toKey := n.say(t, "", "posts", other, map[string]string{"text": "for alpha by key id", "to": strings.ToUpper(n.peer)})
	toLabel := n.say(t, "", "posts", other, map[string]string{"text": "for alpha by label", "to": "peer-claims"})
	n.say(t, "", "posts", other, map[string]string{"text": "for someone else", "to": "lead-claims"})
	waitASecond() // claim times are whole seconds: what is handled is what the lane's key said later
	n.say(t, "peer", "posts", inArea, map[string]string{"text": "alpha speaks"})

	newFor := func(b map[string]string) []map[string]string { return n.ask(t, "new-for", b, nil) }
	rows := newFor(map[string]string{"SESSION": "alpha"})
	// alpha's own post is after the root, so the root is handled already; the two addressed posts are new.
	want(t, "new-for alpha", colOf(rows, "c"), sortedOf(iriOf(toKey), iriOf(toLabel)))
	for _, r := range rows {
		if r["via"] != "to" || r["thread"] != iriOf(other) || r["key"] != n.peer {
			t.Errorf("an addressed message on another area's thread: %v", r)
		}
	}
	want(t, "new-for by the lane's key", colOf(newFor(map[string]string{"KEY": n.peer}), "c"), sortedOf(iriOf(toKey), iriOf(toLabel)))

	waitASecond()
	time1 := n.say(t, "", "posts", inArea, map[string]string{"text": "a reply alpha has not seen"})
	rows = newFor(map[string]string{"SESSION": "alpha"})
	want(t, "new-for alpha after a post on its area's thread", colOf(rows, "c"), sortedOf(iriOf(time1), iriOf(toKey), iriOf(toLabel)))
	for _, r := range rows {
		if r["c"] == iriOf(time1) && (r["via"] != "area" || r["area"] != "review" || r["closed"] != "false") {
			t.Errorf("a message routed by area: %v", r)
		}
	}
	waitASecond()
	n.say(t, "peer", "posts", other, map[string]string{"text": "seen both"})
	want(t, "new-for alpha once its key answered on the other thread", colOf(newFor(map[string]string{"SESSION": "alpha"}), "c"), sortedOf(iriOf(time1)))
	n.say(t, "lead", "closes", inArea, map[string]string{"outcome": "done"})
	for _, r := range newFor(map[string]string{"SESSION": "alpha"}) {
		if r["closed"] != "true" {
			t.Errorf("a message on a closed thread says so: %v", r)
		}
	}
	want(t, "new-for with nothing bound", colOf(newFor(nil), "c"), nil)
	want(t, "new-for of the lead's tier only", colOf(newFor(map[string]string{"SESSION": "alpha", "TIER": "peers"}), "c"), nil)
	n.say(t, "lead", "lane", "urn:kton:lane:alpha", map[string]string{"session": "alpha", "key": n.peer, "branch": "lane/alpha", "areas": "review, docs", "state": "closed"})
	want(t, "new-for a closed lane", colOf(newFor(map[string]string{"SESSION": "alpha"}), "c"), nil)
}

func waitASecond() { time.Sleep(1100 * time.Millisecond) }

// threads@1's controls, signed as their input asks: a reply is a message that answers the thread (messages
// sets answers on it, and on nothing else), and end is the closing claim answers lists.
func TestNeutralPackages_ThreadsControlsReadBack(t *testing.T) {
	t.Setenv("COCKPIT_INDEX_DIR", t.TempDir())
	n := newNeutralRepo(t, oxigraphImage)
	cs := sealedControls(t, "threads")
	root := n.say(t, "lead", "opens", publishOne(t, n.r).FotonID, map[string]string{"title": "a question", "area": "review"})
	info := n.say(t, "", "posts", root, map[string]string{"text": "for the record", "kind": "info"})
	reply := n.say(t, "", cs["reply"].Say.Template, root, controlFields(t, cs["reply"], map[string]string{"text": "because"}))
	end := n.say(t, "lead", cs["end"].Say.Template, root, controlFields(t, cs["end"], map[string]string{"outcome": "answered"}))

	for _, m := range n.ask(t, "messages", nil, nil) {
		exp := map[string]string{iriOf(reply): iriOf(root)}[m["msg"]]
		if m["answers"] != exp || m["closes"] != iriOf(end) {
			t.Errorf("messages: answers %q (want %q) and closes %q: %v", m["answers"], exp, m["closes"], m)
		}
		if m["msg"] == iriOf(reply) && (m["postKind"] != "answer" || m["text"] != "because") {
			t.Errorf("the reply: %v", m)
		}
		if m["msg"] == iriOf(info) && m["postKind"] != "info" {
			t.Errorf("the info post: %v", m)
		}
	}
	ans := n.ask(t, "answers", nil, nil)
	if len(ans) != 1 || ans[0]["d"] != iriOf(end) || ans[0]["answers"] != iriOf(root) || ans[0]["outcome"] != "answered" {
		t.Errorf("answers: want the end, closing the root: %v", ans)
	}
}

// decisions@1 withdrawals: every withdraws with the proposal it takes back and whether the proposal's own signer
// signed it; proposals still leaves out only the one its signer withdrew.
func TestNeutralPackages_DecisionsWithdrawals(t *testing.T) {
	t.Setenv("COCKPIT_INDEX_DIR", t.TempDir())
	n := newNeutralRepo(t, oxigraphImage)
	root := n.say(t, "", "opens", publishOne(t, n.r).FotonID, map[string]string{"title": "which way", "area": "build"})
	propose := func(title string) string {
		return n.say(t, "", "proposes", root, map[string]string{"title": title, "text": "x", "why": "y",
			"options": `[{"id":"a","label":"A","consequence":"c"}]`})
	}
	p1, p2, p3 := propose("one"), propose("two"), propose("three")
	own := n.say(t, "", "withdraws", p1, map[string]string{"text": "moot", "thread": root})
	other := n.say(t, "lead", "withdraws", p2, map[string]string{"text": "not mine to withdraw"})
	n.say(t, "lead", "decides", p3, map[string]string{"outcome": "https://schema.org/AcceptAction"})
	stray := n.say(t, "", "withdraws", root, map[string]string{"text": "not a proposal"})

	ws := n.ask(t, "withdrawals", nil, nil)
	want(t, "withdrawals: every withdraws", colOf(ws, "d"), sortedOf(iriOf(own), iriOf(other), iriOf(stray)))
	for _, w := range ws {
		switch w["d"] {
		case iriOf(own):
			if w["answers"] != iriOf(p1) || w["title"] != "one" || w["byProposer"] != "true" || w["thread"] != iriOf(root) || w["text"] != "moot" || w["byTier"] != "self" {
				t.Errorf("the proposer's withdrawal: %v", w)
			}
		case iriOf(other):
			if w["answers"] != iriOf(p2) || w["title"] != "two" || w["byProposer"] != "false" || w["byTier"] != "leads" {
				t.Errorf("another key's withdrawal: %v", w)
			}
		case iriOf(stray):
			if w["answers"] != iriOf(root) || w["byProposer"] != "" || w["title"] != "" {
				t.Errorf("a withdraws about no proposal: %v", w)
			}
		}
	}
	want(t, "proposals: all but the one its signer withdrew", colOf(n.ask(t, "proposals", nil, nil), "msg"), sortedOf(iriOf(p2), iriOf(p3)))
}

// Every query of threads@1 and decisions@1 whose rows are claims returns ?type, the claim's predicate, which a
// slot entry's when.type matches (a proposal row is of type decisions:proposes).
func TestNeutralPackages_ClaimRowsSayTheirType(t *testing.T) {
	t.Setenv("COCKPIT_INDEX_DIR", t.TempDir())
	n := newNeutralRepo(t, oxigraphImage)
	const th, dc = "https://kton.dev/v/threads/", "https://kton.dev/v/decisions/"
	root := n.say(t, "lead", "opens", publishOne(t, n.r).FotonID, map[string]string{"title": "which way", "area": "build"})
	post := n.say(t, "", "posts", root, map[string]string{"text": "see", "kind": "answer", "to": "lead-claims"})
	prop := n.say(t, "", "proposes", root, map[string]string{"title": "t", "text": "x", "why": "y", "options": `[{"id":"a","label":"A","consequence":"c"}]`})
	open := n.say(t, "", "proposes", root, map[string]string{"title": "u", "text": "x", "why": "y", "options": `[{"id":"a","label":"A","consequence":"c"}]`})
	n.say(t, "", "proposes", root, map[string]string{"title": "still open", "text": "x", "why": "y", "options": `[{"id":"a","label":"A","consequence":"c"}]`})
	n.say(t, "lead", "decides", prop, map[string]string{"outcome": "https://schema.org/AcceptAction", "thread": root})
	n.say(t, "lead", "withdraws", open, map[string]string{"thread": root})
	n.say(t, "lead", "closes", root, map[string]string{"outcome": "done"})

	for _, c := range []struct {
		query, col string
		bind, iris map[string]string
		types      map[string]string // the row's claim -> its type; "" for every row
	}{
		{"proposals", "msg", nil, nil, map[string]string{"": dc + "proposes"}},
		{"decisions/open", "msg", nil, nil, map[string]string{"": dc + "proposes"}},
		{"decides", "d", nil, nil, map[string]string{"": dc + "decides"}},
		{"decided", "d", nil, nil, map[string]string{"": dc + "decides"}},
		{"withdrawals", "d", nil, nil, map[string]string{"": dc + "withdraws"}},
		{"answers", "d", nil, nil, map[string]string{"": th + "closes"}},
		{"threads", "thread", nil, nil, map[string]string{"": th + "opens"}},
		{"messages", "msg", nil, nil, map[string]string{iriOf(root): th + "opens", iriOf(post): th + "posts"}},
		{"addressed", "c", map[string]string{"TO": "lead-claims"}, nil, map[string]string{"": th + "posts"}},
		{"thread", "c", nil, map[string]string{"THREAD": iriOf(root)}, map[string]string{iriOf(root): th + "opens", iriOf(post): th + "posts", iriOf(prop): dc + "proposes"}},
	} {
		rows := n.ask(t, c.query, c.bind, c.iris)
		if len(rows) == 0 {
			t.Errorf("%s: no rows", c.query)
		}
		for _, r := range rows {
			exp, ok := c.types[r[c.col]]
			if !ok {
				exp, ok = c.types[""]
			}
			if ok && r["type"] != exp {
				t.Errorf("%s: row %s has the type %q, want %q", c.query, r[c.col], r["type"], exp)
			}
			if r["type"] == "" {
				t.Errorf("%s: row %s has no type", c.query, r[c.col])
			}
		}
	}
}
