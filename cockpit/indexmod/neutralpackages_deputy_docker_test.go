//go:build docker

package indexmod

import (
	"crypto/ed25519"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"

	nclaim "kton.dev/nekton/claim"
	nregistry "kton.dev/nekton/registry"

	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
)

// at signs one claim as who at the given time, as another checkout's claims arrive: say dates a claim to now, and these
// rules are about days. ns is the package, whose template of that name declares the predicate.
func (n *neutralRepo) at(t *testing.T, who, when, ns, template, subject string, fields map[string]string) string {
	t.Helper()
	file, id := filepath.Join(n.ring, who+"-claims.key"), map[string]string{"lead": n.lead, "peer": n.peer}[who]
	if who == "" {
		file, id = filepath.Join(n.r.Keys, testrepo.SessionID+"-claims.key"), n.own
	}
	raw, err := os.ReadFile(file)
	need(t, err)
	seed, err := hex.DecodeString(strings.TrimSpace(string(raw)))
	need(t, err)
	obj := map[string]any{}
	for k, v := range fields {
		obj[k] = v
	}
	sub := nclaim.SubjectSpec{URI: subject}
	if strings.HasPrefix(subject, "sha256:") {
		sub = nclaim.SubjectSpec{Hash: subject}
	}
	env, claim, err := nclaim.SignWith(nclaim.Spec{Subject: []nclaim.SubjectSpec{sub},
		Predicate: "https://kton.dev/v/" + ns + "/" + template, Object: obj, By: "key:" + id, When: when}, ed25519.NewKeyFromSeed(seed))
	need(t, err)
	reg, err := nregistry.OpenForWrite(n.r.Config(t).NektonDir)
	need(t, err)
	_, _, err = reg.Add(env)
	need(t, err)
	return claim
}

const deputyRole = "urn:kton:role:builder"

// deputy signs a deputy decision by who at when.
func (n *neutralRepo) deputy(t *testing.T, who, when, thread, del, title string, set ...string) string {
	t.Helper()
	f := map[string]string{"delegatedUnder": del, "kind": "fix", "title": title, "text": "x", "why": "y", "undo": "z", "reach": "internal"}
	for i := 0; i+1 < len(set); i += 2 {
		f[set[i]] = set[i+1]
	}
	return n.at(t, who, when, "deputy", "deputes", thread, f)
}

// byTitle is column col of each row under the row's title.
func byTitle(rows []map[string]string, col string) map[string]string {
	out := map[string]string{}
	for _, r := range rows {
		out[r["title"]] = r[col]
	}
	return out
}

// deputy@1: the latest word of the person a decision was taken for is its state, by their key or one linked to it when it
// was said; nobody else's word counts, for the sign-off or for carrying a rewind out.
func TestNeutralPackages_DeputyDeputed(t *testing.T) {
	t.Setenv("COCKPIT_INDEX_DIR", t.TempDir())
	n := newDeputyRepo(t, oxigraphImage)
	type m = map[string]string
	root := n.say(t, "lead", "opens", publishOne(t, n.r).FotonID, m{"title": "q", "area": "build"})
	day := func(h string) string { return "2026-03-02T" + h + ":00:00Z" }
	n.at(t, "", day("01"), "deputy", "holds", n.peerAg, m{"role": deputyRole})
	del := n.at(t, "", day("01"), "deputy", "delegates", deputyRole, m{"may": "fix"})
	d := map[string]string{}
	for _, title := range []string{"waiting", "confirmed", "rewound", "undone", "tie", "stranger", "linked", "too early", "reconfirmed"} {
		d[title] = n.deputy(t, "peer", day("02"), root, del, title)
	}
	rewind := func(who, when, title string) string {
		return n.at(t, who, when, "deputy", "rewinds", d[title], m{"text": "back", "thread": root, "to": n.peer})
	}
	confirm := func(who, when, title string) { n.at(t, who, when, "deputy", "confirms", d[title], nil) }
	out := func(who, about string) {
		n.at(t, who, day("09"), "deputy", "carries-out", about, m{"text": "done"})
	}
	confirm("", day("03"), "confirmed")
	out("peer", d["confirmed"])
	out("lead", d["waiting"]) // lead holds no role: not done
	confirm("", day("03"), "rewound")
	out("lead", rewind("", day("04"), "rewound")) // carried out by a key without the role: still open
	out("peer", rewind("", day("04"), "undone"))
	confirm("", day("04"), "tie")
	rewind("", day("04"), "tie")
	confirm("lead", day("05"), "stranger")
	rewind("peer", day("05"), "stranger") // the decider's own word is not the person's
	rewind("", day("04"), "reconfirmed")
	confirm("", day("05"), "reconfirmed")
	// lead becomes a key of the person at 06: its word counts from then
	confirm("lead", day("05"), "too early")
	leadAg := "https://kton.dev/agent/" + n.lead
	n.at(t, "", day("06"), "member", "key", leadAg, m{"person": n.own})
	n.at(t, "lead", day("06"), "member", "key", leadAg, m{"person": n.own})
	confirm("lead", day("07"), "linked")

	rows := n.ask(t, "deputed", nil, nil)
	state, done := byTitle(rows, "state"), byTitle(rows, "done")
	for title, exp := range map[string]string{"waiting": "waiting", "confirmed": "confirmed", "rewound": "rewound", "undone": "undone",
		"tie": "rewound", "stranger": "waiting", "linked": "confirmed", "too early": "waiting", "reconfirmed": "confirmed"} {
		if state[title] != exp {
			t.Errorf("deputed %q is %q, want %q", title, state[title], exp)
		}
	}
	if len(rows) != len(d) || done["confirmed"] != "true" || done["waiting"] != "false" {
		t.Errorf("deputed: %d rows, want %d; done %v", len(rows), len(d), done)
	}
	if rows[0]["role"] != deputyRole || rows[0]["person"] != n.ownAgent {
		t.Errorf("deputed names role %q and person %q", rows[0]["role"], rows[0]["person"])
	}
}

// deputy@1's undelegated and outward: one good case and one bad case for each reason.
func TestNeutralPackages_DeputyUndelegatedAndOutward(t *testing.T) {
	t.Setenv("COCKPIT_INDEX_DIR", t.TempDir())
	n := newDeputyRepo(t, oxigraphImage)
	type m = map[string]string
	root := n.say(t, "lead", "opens", publishOne(t, n.r).FotonID, m{"title": "q", "area": "build"})
	day := func(h string) string { return "2026-03-02T" + h + ":00:00Z" }
	n.deputy(t, "peer", day("00"), root, "sha256:"+strings.Repeat("a", 64), "unseen")
	n.at(t, "", day("01"), "deputy", "holds", n.peerAg, m{"role": deputyRole})
	n.at(t, "", day("01"), "deputy", "holds", n.peerAg, m{"role": "urn:kton:role:other"}) // a second role ends no first
	del := n.at(t, "", day("01"), "deputy", "delegates", deputyRole, m{"may": "design , fix"})
	own := n.at(t, "peer", day("01"), "deputy", "delegates", deputyRole, m{"may": "fix"}) // a key delegating to itself
	n.at(t, "peer", day("01"), "deputy", "holds", n.peerAg, m{"role": deputyRole})
	n.deputy(t, "peer", day("02"), root, del, "good")
	n.deputy(t, "peer", day("00"), root, del, "before")
	n.deputy(t, "peer", day("02"), root, del, "kind", "kind", "sign")
	n.deputy(t, "peer", day("02"), root, del, "part of a kind", "kind", "sig")
	n.deputy(t, "lead", day("02"), root, del, "no role")
	n.deputy(t, "peer", day("02"), root, own, "self")
	n.deputy(t, "peer", day("02"), root, del, "outside", "reach", "outside")
	n.at(t, "", day("03"), "deputy", "holds", n.peerAg, m{"role": deputyRole, "state": "ended"})
	n.deputy(t, "peer", day("04"), root, del, "role ended")
	n.at(t, "", day("05"), "deputy", "holds", n.peerAg, m{"role": deputyRole})
	n.at(t, "", day("06"), "deputy", "delegates", deputyRole, m{"may": "fix", "state": "ended", "replaces": del})
	n.deputy(t, "peer", day("05"), root, del, "held again")
	n.deputy(t, "peer", day("07"), root, del, "delegation ended")

	titles := byTitleOf(n.ask(t, "deputed", nil, nil))
	got := m{}
	for _, r := range n.ask(t, "undelegated", m{"PERSON": strings.ToUpper(n.own)}, nil) {
		got[titles[r["claim"]]] = r["message"]
	}
	exp := m{"unseen": "the delegates it names is not in view", "before": "the delegation was not in force when it was signed",
		"kind": "the delegation does not list its kind", "part of a kind": "the delegation does not list its kind",
		"no role": "its signer did not hold the role when it was signed", "self": "the person did not sign the delegation it names",
		"role ended": "its signer did not hold the role when it was signed", "delegation ended": "the delegation was not in force when it was signed"}
	if !sameJSON(t, got, exp) {
		t.Errorf("undelegated:\n got  %v\n want %v", got, exp)
	}
	var out []string
	for _, r := range n.ask(t, "outward", nil, nil) {
		out = append(out, titles[r["claim"]])
	}
	want(t, "outward", out, []string{"outside"})
}

// deputy@1's overdue: a standing rewind is carried out by the last second of the next day, in the days of ZONE, by a key
// with the role; told in time that it needs longer it is asked, not late; what was signed after ASOF does not count.
func TestNeutralPackages_DeputyOverdue(t *testing.T) {
	t.Setenv("COCKPIT_INDEX_DIR", t.TempDir())
	n := newDeputyRepo(t, oxigraphImage)
	type m = map[string]string
	root := n.say(t, "lead", "opens", publishOne(t, n.r).FotonID, m{"title": "q", "area": "build"})
	n.at(t, "", "2026-01-01T00:00:00Z", "deputy", "holds", n.peerAg, m{"role": deputyRole})
	del := n.at(t, "", "2026-01-01T00:00:00Z", "deputy", "delegates", deputyRole, m{"may": "fix"})
	d := m{}
	rewind := func(who, when, title string) string {
		if d[title] == "" {
			d[title] = n.deputy(t, "peer", "2026-03-01T00:00:00Z", root, del, title)
		}
		return n.at(t, who, when, "deputy", "rewinds", d[title], m{"text": "back", "thread": root, "to": n.peer})
	}
	out := func(who, when, about string) {
		n.at(t, who, when, "deputy", "carries-out", about, m{"text": "done"})
	}
	call := func(who, when, about, person string) {
		n.at(t, who, when, "briefing", "calls", about, m{"for": person, "title": "t", "why": "y", "otherwise": "z"})
	}
	const noon, first, next, after = "2026-03-02T12:00:00Z", "2026-03-02T00:00:00Z", "2026-03-03T23:59:59Z", "2026-03-04T00:00:00Z"
	out("peer", next, rewind("", first, "last second"))
	out("peer", after, rewind("", "2026-03-02T23:59:59Z", "too late"))
	rewind("", noon, "never")
	out("lead", noon, rewind("", noon, "by another key"))
	rewind("peer", noon, "not the person's word")
	rewind("", noon, "confirmed after")
	n.at(t, "", "2026-03-05T12:00:00Z", "deputy", "confirms", d["confirmed after"], nil)
	n.at(t, "", "2026-03-02T11:00:00Z", "deputy", "confirms", n.deputy(t, "peer", "2026-03-01T00:00:00Z", root, del, "only confirmed"), nil)
	call("peer", next, rewind("", noon, "asked"), n.ownAgent)
	call("peer", after, rewind("", noon, "asked too late"), n.ownAgent)
	call("lead", noon, rewind("", noon, "asked by another key"), n.ownAgent)
	call("peer", noon, rewind("", noon, "asked somebody else"), n.peerAg)
	r := rewind("", noon, "asked and done")
	call("peer", noon, r, n.ownAgent)
	out("peer", "2026-03-06T12:00:00Z", r)
	out("peer", noon, rewind("", noon, "said again")) // the later rewind is a new word, with a day of its own
	rewind("", "2026-03-05T12:00:00Z", "said again")
	// Vienna turns its clocks on 29.03.2026: said on the 28th at 00:30 there, due by the end of the 29th there, 22:00 UTC
	out("peer", "2026-03-29T21:59:59Z", rewind("", "2026-03-27T23:30:00Z", "summer in time"))
	out("peer", "2026-03-29T22:00:00Z", rewind("", "2026-03-27T23:30:00Z", "summer late"))

	titles := byTitleOf(n.ask(t, "deputed", nil, nil))
	find := func(bind m, col string) m {
		got := m{}
		for _, r := range n.ask(t, "overdue", bind, nil) {
			if got[titles[r["d"]]] = r[col]; r["focus"] == "" || r["claim"] == "" || r["rule"] != "overdue" {
				t.Errorf("overdue's row lacks a column: %v", r)
			}
		}
		return got
	}
	same := func(what string, got, exp m) {
		if !sameJSON(t, got, exp) {
			t.Errorf("%s:\n got  %v\n want %v", what, got, exp)
		}
	}
	const april = "2026-04-10T00:00:00Z"
	late := m{"too late": "late", "never": "late", "by another key": "late", "asked": "asked", "asked too late": "late",
		"asked by another key": "late", "asked somebody else": "late", "said again": "late"}
	with := func(more m, drop ...string) m {
		x := m{}
		for k, v := range late {
			x[k] = v
		}
		for k, v := range more {
			x[k] = v
		}
		for _, k := range drop {
			delete(x, k)
		}
		return x
	}
	same("overdue, days in UTC", find(m{"ASOF": april}, "state"), with(m{"summer in time": "late", "summer late": "late"}))
	// in Vienna 'last second' was said at 01:00 on the 2nd and done at 00:59:59 on the 4th; 'too late' was said on the 3rd;
	// 'asked' was told at 00:59:59 on the 4th
	vienna := m{"ASOF": april, "ZONE": "Europe/Vienna"}
	same("overdue, days in Vienna", find(vienna, "state"), with(m{"last second": "late", "summer late": "late", "asked": "late"}, "too late"))
	if due := find(vienna, "due"); due["never"] != "2026-03-03T23:00:00Z" || due["summer late"] != "2026-03-29T22:00:00Z" {
		t.Errorf("due in Vienna: %v", due)
	}
	said := find(m{"ASOF": april}, "message")
	if said["too late"] != "the rewind was carried out too late" || said["never"] != "the rewind is not carried out" || !strings.Contains(said["asked"], "needs longer") {
		t.Errorf("overdue's messages: %v", said)
	}
	same("overdue as of the last second in time", find(m{"ASOF": next}, "state"), m{})
	same("overdue before the later words", find(m{"ASOF": "2026-03-04T12:00:00Z"}, "state"), with(m{"confirmed after": "late", "asked and done": "asked"}, "said again"))
	if g := find(m{"ASOF": april, "ZONE": "Mars/Base"}, "message"); len(g) != 12 || !strings.Contains(g["last second"], "Mars/Base") {
		t.Errorf("an unknown zone: want every standing rewind a finding, got %d %v", len(g), g)
	}
}

// deputy@1's overdue at its edges: due itself is late; the first carries-out and the first calls count, not the last; a
// rewind said after ASOF moves no day; in the same second a rewind outdoes a confirms; a key linked to the person's counts.
func TestNeutralPackages_DeputyOverdueEdges(t *testing.T) {
	t.Setenv("COCKPIT_INDEX_DIR", t.TempDir())
	n := newDeputyRepo(t, oxigraphImage)
	type m = map[string]string
	root := n.say(t, "lead", "opens", publishOne(t, n.r).FotonID, m{"title": "q", "area": "build"})
	const start, noon, late = "2026-01-01T00:00:00Z", "2026-03-02T12:00:00Z", "2026-03-05T12:00:00Z"
	n.at(t, "", start, "deputy", "holds", n.peerAg, m{"role": deputyRole})
	del := n.at(t, "", start, "deputy", "delegates", deputyRole, m{"may": "fix"})
	// lead is a second key of the person
	leadAg := "https://kton.dev/agent/" + n.lead
	n.at(t, "", start, "member", "key", leadAg, m{"person": n.own})
	n.at(t, "lead", start, "member", "key", leadAg, m{"person": n.own})
	d := m{}
	rewind := func(who, when, title string) string {
		if d[title] == "" {
			d[title] = n.deputy(t, "peer", "2026-03-01T00:00:00Z", root, del, title)
		}
		return n.at(t, who, when, "deputy", "rewinds", d[title], m{"text": "back", "thread": root, "to": n.peer})
	}
	twice := rewind("", noon, "done twice")
	first := rewind("", noon, "said again later")
	rewind("", late, "said again later")
	told := rewind("", noon, "told twice")
	for _, when := range []string{noon, late} {
		n.at(t, "peer", when, "deputy", "carries-out", twice, m{"text": "done"})
		n.at(t, "peer", when, "briefing", "calls", told, m{"for": n.ownAgent, "title": "t", "why": "y", "otherwise": "z"})
	}
	rewind("", noon, "same second")
	n.at(t, "", noon, "deputy", "confirms", d["same second"], nil)
	rewind("lead", noon, "linked key")

	titles := byTitleOf(n.ask(t, "deputed", nil, nil))
	find := func(asof string) m {
		got := m{}
		for _, r := range n.ask(t, "overdue", m{"ASOF": asof}, nil) {
			got[titles[r["d"]]] = r["state"]
			if titles[r["d"]] == "said again later" && r["claim"] != "https://kton.dev/o/"+strings.TrimPrefix(first, "sha256:") {
				t.Errorf("as of %s the rewind is %s, want the first, %s", asof, r["claim"], first)
			}
		}
		return got
	}
	if got := find("2026-03-03T23:59:59Z"); len(got) != 0 {
		t.Errorf("overdue a second before the day ends: %v", got)
	}
	exp := m{"said again later": "late", "told twice": "asked", "same second": "late", "linked key": "late"}
	if got := find("2026-03-04T00:00:00Z"); !sameJSON(t, got, exp) {
		t.Errorf("overdue at the moment it is due:\n got  %v\n want %v", got, exp)
	}
	delete(exp, "said again later") // its later word is not due yet
	if got := find("2026-03-06T00:00:00Z"); !sameJSON(t, got, exp) {
		t.Errorf("overdue after the second words:\n got  %v\n want %v", got, exp)
	}
}

// byTitleOf is each deputed row's title under its claim.
func byTitleOf(rows []map[string]string) map[string]string {
	out := map[string]string{}
	for _, r := range rows {
		out[r["d"]] = r["title"]
	}
	return out
}

// brief delivers a briefing by who at when for the person, naming claims, each item signed in the same second.
func (n *neutralRepo) brief(t *testing.T, who, when, iri string, claims ...string) string {
	t.Helper()
	for _, c := range claims {
		n.at(t, who, when, "briefing", "item", iri, map[string]string{"section": "sign-off", "claim": c})
	}
	return n.at(t, who, when, "briefing", "briefs", iri, map[string]string{"for": n.ownAgent, "title": iri, "area": "major"})
}

// briefing@1's unbriefed: the last second of the next day is in time and the next is late, in UTC and in a zone, across
// a change to summer time; an item under another, added after the delivery, or in another reader's or another key's
// briefing does not count; the same moment asked for gives the same answer; an unknown zone is a finding.
func TestNeutralPackages_BriefingUnbriefed(t *testing.T) {
	t.Setenv("COCKPIT_INDEX_DIR", t.TempDir())
	n := newDeputyRepo(t, oxigraphImage)
	type m = map[string]string
	root := n.say(t, "lead", "opens", publishOne(t, n.r).FotonID, m{"title": "q", "area": "build"})
	del := n.at(t, "", "2026-01-01T00:00:00Z", "deputy", "delegates", deputyRole, m{"may": "fix"})
	dep := func(when, title string) string { return n.deputy(t, "peer", when, root, del, title) }
	n.brief(t, "lead", "2026-03-03T23:59:59Z", "urn:kton:briefing:a", dep("2026-03-02T00:00:00Z", "last second"))
	n.brief(t, "lead", "2026-03-04T00:00:00Z", "urn:kton:briefing:b", dep("2026-03-02T23:59:59Z", "late"))
	dep("2026-03-02T10:00:00Z", "never")
	dep("2026-05-01T10:00:00Z", "not due")
	n.brief(t, "peer", "2026-03-02T11:00:00Z", "urn:kton:briefing:c", dep("2026-03-02T10:00:00Z", "another key's"))
	after := dep("2026-03-02T10:00:00Z", "added after")
	n.brief(t, "lead", "2026-03-02T11:00:00Z", "urn:kton:briefing:d")
	n.at(t, "lead", "2026-03-02T11:00:01Z", "briefing", "item", "urn:kton:briefing:d", m{"section": "s", "claim": after})
	under := dep("2026-03-02T10:00:00Z", "only backing")
	top := n.at(t, "lead", "2026-03-02T11:00:00Z", "briefing", "item", "urn:kton:briefing:e", m{"section": "s", "text": "t"})
	n.at(t, "lead", "2026-03-02T11:00:00Z", "briefing", "item", "urn:kton:briefing:e", m{"section": "s", "claim": under, "under": top})
	n.brief(t, "lead", "2026-03-02T11:00:00Z", "urn:kton:briefing:e")
	other := dep("2026-03-02T10:00:00Z", "for another")
	n.at(t, "lead", "2026-03-02T11:00:00Z", "briefing", "item", "urn:kton:briefing:f", m{"section": "s", "claim": other})
	n.at(t, "lead", "2026-03-02T11:00:00Z", "briefing", "briefs", "urn:kton:briefing:f", m{"for": n.peerAg, "title": "f"})
	// Vienna turns its clocks on 29.03.2026: signed on the 28th at 00:30 there (27th in UTC), due by the end of the 29th there, 22:00 UTC
	n.brief(t, "lead", "2026-03-29T21:59:59Z", "urn:kton:briefing:g", dep("2026-03-27T23:30:00Z", "summer in time"))
	n.brief(t, "lead", "2026-03-29T22:00:00Z", "urn:kton:briefing:h", dep("2026-03-27T23:30:01Z", "summer late"))

	titles := byTitleOf(n.ask(t, "deputed", nil, nil))
	find := func(bind m, col string) m {
		got := m{}
		for _, r := range n.ask(t, "unbriefed", bind, nil) {
			got[titles[r["claim"]]] = r[col]
		}
		return got
	}
	keys := func(x m) []string {
		var out []string
		for k := range x {
			out = append(out, k)
		}
		return sortedOf(out...)
	}
	april := "2026-04-10T00:00:00Z"
	utc := []string{"late", "never", "another key's", "added after", "only backing", "for another", "summer in time", "summer late"}
	got := find(m{"ASOF": april, "KEY": n.lead}, "message")
	want(t, "unbriefed, days in UTC", keys(got), sortedOf(utc...))
	if got["late"] != "the briefing that names it came too late" || got["never"] != "no briefing names it" {
		t.Errorf("unbriefed's messages: %v", got)
	}
	vienna := find(m{"ASOF": april, "KEY": n.lead, "ZONE": "Europe/Vienna"}, "due")
	// in Vienna 'last second' was signed at 01:00 on the 2nd and briefed at 00:59:59 on the 4th; 'late' was signed on the 3rd
	want(t, "unbriefed, days in Vienna", keys(vienna), sortedOf("last second", "never", "another key's", "added after", "only backing", "for another", "summer late"))
	if vienna["never"] != "2026-03-03T23:00:00Z" || vienna["summer late"] != "2026-03-29T22:00:00Z" {
		t.Errorf("due in Vienna: %v", vienna)
	}
	want(t, "unbriefed as of a day before any is due", keys(find(m{"ASOF": "2026-03-03T23:59:59Z"}, "message")), nil)
	if g := find(m{"ASOF": april}, "message"); g["another key's"] != "" {
		t.Errorf("without KEY any key's briefing counts: %v", g)
	}
	if g := find(m{"ASOF": april, "ZONE": "Mars/Base"}, "message"); len(g) != 9 || !strings.Contains(g["last second"], "Mars/Base") {
		t.Errorf("an unknown zone: want every decision signed by then a finding, got %v", g)
	}
}

// briefing@1's left-out, calling, latest and items, and what reaches a lane: a rewind and an answer to a briefing do, a
// sign-off does not.
func TestNeutralPackages_BriefingLeftOutCallsLatestItems(t *testing.T) {
	t.Setenv("COCKPIT_INDEX_DIR", t.TempDir())
	n := newDeputyRepo(t, oxigraphImage)
	type m = map[string]string
	root := n.say(t, "lead", "opens", publishOne(t, n.r).FotonID, m{"title": "q", "area": "build"})
	day := func(h string) string { return "2026-03-02T" + h + ":00:00Z" }
	n.at(t, "", day("01"), "deputy", "holds", n.peerAg, m{"role": deputyRole})
	del := n.at(t, "", day("01"), "deputy", "delegates", deputyRole, m{"may": "fix"})
	propose := func(title, decider string) string {
		return n.at(t, "peer", day("02"), "decisions", "proposes", root, m{"title": title, "text": "x", "why": "y", "options": "[]", "decider": decider})
	}
	call := func(who, about, title string) string {
		return n.at(t, who, day("02"), "briefing", "calls", about, m{"for": n.ownAgent, "title": title, "why": "y", "otherwise": "z"})
	}
	hear := func(who, when, c, outcome string) { n.at(t, who, when, "briefing", "hears", c, m{"outcome": outcome}) }
	named, open, decided := propose("p named", n.own), propose("p open", strings.ToUpper(n.own)), propose("p decided", n.own)
	propose("p another's", n.peer)
	n.at(t, "", day("03"), "decisions", "decides", decided, m{"outcome": "https://schema.org/AcceptAction"})
	n.at(t, "lead", day("03"), "decisions", "decides", open, m{"outcome": "https://schema.org/AcceptAction"}) // not the decider
	n.deputy(t, "peer", day("02"), root, del, "d open")
	signed := n.deputy(t, "peer", day("02"), root, del, "d confirmed")
	taken := n.deputy(t, "peer", day("02"), root, del, "d rewound")
	n.at(t, "", day("03"), "deputy", "confirms", signed, m{"text": "fine"})
	n.at(t, "", day("03"), "deputy", "rewinds", taken, m{"text": "undo it", "thread": root, "to": n.peer})
	unheard, opened, later := call("lead", root, "c unheard"), call("lead", root, "c opened"), call("lead", root, "c later")
	laterNamed, laterAbout := call("lead", root, "c later, named"), call("lead", named, "c later, its claim named")
	call("peer", root, "c noise")
	hear("", day("03"), opened, "opened")
	hear("lead", day("03"), unheard, "opened") // not the person
	// the first briefing comes before the answers later: naming the call there does not settle it
	n.brief(t, "lead", day("03"), "urn:kton:briefing:1", named, later)
	for _, c := range []string{later, laterNamed, laterAbout} {
		hear("", day("04"), c, "later")
	}
	P := m{"PERSON": strings.ToUpper(n.own), "KEY": strings.ToUpper(n.lead)}
	want(t, "calling", colOf(n.ask(t, "calling", P, nil), "title"), []string{"c unheard"})
	want(t, "calling without a key", colOf(n.ask(t, "calling", m{"PERSON": n.own}, nil), "title"), nil)
	want(t, "left out after the first briefing", colOf(n.ask(t, "left-out", P, nil), "title"),
		sortedOf("p open", "d open", "c later", "c later, named", "c later, its claim named"))
	second := n.brief(t, "lead", day("05"), "urn:kton:briefing:2", laterNamed, named)
	want(t, "left out after the second briefing", colOf(n.ask(t, "left-out", P, nil), "title"), sortedOf("p open", "d open", "c later"))
	want(t, "left out without a key", colOf(n.ask(t, "left-out", m{"PERSON": n.own}, nil), "title"), sortedOf("p open", "d open", "c later"))

	// latest: one row, the newest of the major's; items: in order, the backing under its item
	n.brief(t, "peer", day("06"), "urn:kton:briefing:other")
	rows := n.ask(t, "latest", P, nil)
	if len(rows) != 1 || rows[0]["c"] != iriOf(second) || rows[0]["briefing"] != "urn:kton:briefing:2" {
		t.Errorf("latest: %v, want only %s", rows, iriOf(second))
	}
	const iri = "urn:kton:briefing:3"
	item := func(who, when, order, text string, more ...string) string {
		f := m{"section": "s", "order": order, "text": text}
		for i := 0; i+1 < len(more); i += 2 {
			f[more[i]] = more[i+1]
		}
		return n.at(t, who, when, "briefing", "item", iri, f)
	}
	item("lead", day("07"), "10", "tenth")
	two := item("lead", day("07"), "2", "second", "claim", open, "topic", "build")
	item("lead", day("07"), "3", "backing", "under", two)
	item("peer", day("07"), "1", "another key's")
	item("lead", day("09"), "1", "after the delivery")
	third := n.brief(t, "lead", day("08"), iri)
	rows = n.ask(t, "items", m{"BRIEFS": iriOf(third)}, nil)
	var texts []string
	for _, r := range rows {
		texts = append(texts, r["text"])
	}
	want(t, "items", texts, []string{"second", "backing", "tenth"})
	if len(rows) == 3 && (rows[0]["title"] != "p open" || rows[0]["claim"] != iriOf(open) || rows[1]["under"] != iriOf(two)) {
		t.Errorf("items: %v", rows)
	}
	if r := n.ask(t, "items", m{"BRIEFS": third}, nil); len(r) != 3 {
		t.Errorf("items by the claim's id: %v", r)
	}

	n.say(t, "lead", "lane", "urn:kton:lane:decider", m{"session": "decider", "key": n.peer, "branch": "b", "areas": "elsewhere"})
	n.say(t, "lead", "lane", "urn:kton:lane:major", m{"session": "major", "key": n.lead, "branch": "b", "areas": "major"})
	want(t, "new for the decider's lane: the rewind, not the sign-off", textsOf(n.ask(t, "new-for", m{"SESSION": "decider"}, nil), n.ownAgent), []string{"undo it"})
	n.say(t, "", "posts", third, m{"text": "too long today"})
	want(t, "new for the major's lane: the answer to its briefing", textsOf(n.ask(t, "new-for", m{"SESSION": "major"}, nil), n.ownAgent), []string{"too long today"})
}

// textsOf is the text of each row that s signed.
func textsOf(rows []map[string]string, s string) []string {
	var out []string
	for _, r := range rows {
		if r["s"] == s {
			out = append(out, r["text"])
		}
	}
	return out
}

// risk@1: the latest verdict of a signer on a ref stands, only accept is ok, and a verdict can be read as it stood; an
// accept-with-conditions without conditions and an author's own assessment are findings.
func TestNeutralPackages_RiskVerdictsAndUnsound(t *testing.T) {
	t.Setenv("COCKPIT_INDEX_DIR", t.TempDir())
	n := newDeputyRepo(t, oxigraphImage)
	type m = map[string]string
	root := n.say(t, "lead", "opens", publishOne(t, n.r).FotonID, m{"title": "q", "area": "review"})
	ref := "repo@" + strings.Repeat("a", 40)
	assess := func(who, h, ref, verdict string, more ...string) string {
		f := m{"ref": ref, "severity": "low", "likelihood": "low", "mitigation": "m", "verdict": verdict}
		for i := 0; i+1 < len(more); i += 2 {
			f[more[i]] = more[i+1]
		}
		return n.at(t, who, "2026-03-02T"+h+":00:00Z", "risk", "assesses", root, f)
	}
	assess("peer", "01", ref, "accept-with-conditions", "conditions", "a test", "author", n.lead)
	assess("peer", "02", ref, "accept", "author", n.lead)
	assess("peer", "03", ref, "reject")
	other := "repo@" + strings.Repeat("b", 40)
	bare := assess("peer", "01", other, "accept-with-conditions")
	empty := assess("peer", "02", other, "accept-with-conditions", "conditions", "")
	self := assess("lead", "01", other, "accept", "author", strings.ToUpper(n.lead))
	verdict := func(asof string) string {
		b := m{"REF": ref}
		if asof != "" {
			b["ASOF"] = "2026-03-02T" + asof + ":00Z"
		}
		rows := n.ask(t, "verdicts", b, nil)
		if len(rows) != 1 {
			t.Fatalf("verdicts %v: %v, want one row", b, rows)
		}
		return rows[0]["verdict"] + " " + rows[0]["ok"]
	}
	want(t, "the verdict at 01:30, 02:30 and now", []string{verdict("01:30"), verdict("02:30"), verdict("")},
		[]string{"accept-with-conditions false", "accept true", "reject false"})
	if rows := n.ask(t, "verdicts", nil, nil); len(rows) != 3 {
		t.Errorf("verdicts of every ref and signer: %d rows, want 3", len(rows))
	}
	want(t, "unsound", colOf(n.ask(t, "unsound", nil, nil), "claim"), sortedOf(iriOf(bare), iriOf(empty), iriOf(self)))
}
