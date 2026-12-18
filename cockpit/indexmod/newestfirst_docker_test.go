//go:build docker

package indexmod

import (
	"context"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit"
)

// askCut runs one of the packages' named queries with no bindings, cut at limit rows.
func (n *neutralRepo) askCut(t *testing.T, name string, limit int) *cockpit.SparqlAnswer {
	t.Helper()
	out, err := n.c.Ask(context.Background(), cockpit.AskRequest{Query: "sparql", Name: name, Limit: limit})
	if err != nil {
		t.Fatalf("ask sparql --name %s --limit %d: %v", name, limit, err)
	}
	return out.Sparql
}

// threads@1 revision 4 and decisions@1 revision 5: every query that lists claims by time lists the newest first, so
// an ask cut at its limit (default 1000) keeps the newest rows and leaves out the oldest. Three rounds, each in a
// second of its own (claim times are whole seconds), sign one row of each query; asked with a limit of 2, each query
// keeps the last round's row and then the one before, and says it was cut. Built from the sources, so it checks
// what the next sealed revision holds.
func TestNeutralPackages_ACutKeepsTheNewest(t *testing.T) {
	t.Setenv("COCKPIT_INDEX_DIR", t.TempDir())
	n := newNeutralRepoWith(t, oxigraphImage, []string{builtNeutral(t, "threads"), builtNeutral(t, "decisions")})
	subject := publishOne(t, n.r).FotonID
	type round struct{ opens, proposes, decides, withdraws, closes string }
	var rounds []round
	for i, title := range []string{"first", "second", "third"} {
		if i > 0 {
			waitASecond()
		}
		var r round
		r.opens = n.say(t, "", "opens", subject, map[string]string{"title": title, "area": "build"})
		r.proposes = n.say(t, "", "proposes", r.opens, map[string]string{"title": title, "text": "x", "why": "y",
			"options": `[{"id":"a","label":"A"}]`})
		// decides and withdraws by another key, about the thread root: no proposal leaves proposals or open.
		r.decides = n.say(t, "lead", "decides", r.opens, map[string]string{"outcome": "https://schema.org/AcceptAction"})
		r.withdraws = n.say(t, "lead", "withdraws", r.opens, map[string]string{"text": "not mine"})
		r.closes = n.say(t, "lead", "closes", r.opens, map[string]string{"outcome": "done"})
		rounds = append(rounds, r)
	}
	newest := func(f func(round) string) []string { return []string{iriOf(f(rounds[2])), iriOf(f(rounds[1]))} }
	for _, q := range []struct {
		name, col string
		want      []string
	}{
		{"messages", "msg", newest(func(r round) string { return r.opens })},
		{"answers", "d", newest(func(r round) string { return r.closes })},
		{"threads", "thread", newest(func(r round) string { return r.opens })},
		{"proposals", "msg", newest(func(r round) string { return r.proposes })},
		{"decisions/open", "msg", newest(func(r round) string { return r.proposes })},
		{"decides", "d", newest(func(r round) string { return r.decides })},
		{"withdrawals", "d", newest(func(r round) string { return r.withdraws })},
	} {
		res := n.askCut(t, q.name, 2)
		var got []string
		for _, row := range res.Rows {
			got = append(got, row[q.col])
		}
		want(t, q.name+" cut at 2: the newest two, newest first", got, q.want)
		if !res.Truncated {
			t.Errorf("%s cut at 2 of 3 rows does not say it was cut", q.name)
		}
	}
}
