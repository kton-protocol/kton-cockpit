package indexmod

import (
	"context"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/workflowmod"
)

// deputyPackages are deputy@1, briefing@1 and risk@1 (SPEC §8.14): sealed like the other neutral packages, but not
// among neutralPackages, which every neutral repository installs.
var deputyPackages = []string{"deputy", "briefing", "risk"}

// newDeputyRepo is a neutral repository with deputyPackages, built from their sources, installed and allowed as well.
func newDeputyRepo(t *testing.T, image string) *neutralRepo {
	t.Helper()
	n := newNeutralRepo(t, image)
	for _, name := range deputyPackages {
		inst, err := workflowmod.Install(context.Background(), n.c, workflowmod.InstallRequest{Path: builtNeutral(t, name), Allow: true})
		if err != nil || !inst.Allowed {
			t.Fatalf("install %s@1 --allow: %+v %v", name, inst, err)
		}
	}
	return n
}

// Every template of deputy@1, briefing@1 and risk@1 signs with its required fields; a required field missing or a value
// outside an enum is refused.
func TestNeutralPackages_DeputyBriefingRiskSignWithEveryTemplate(t *testing.T) {
	n := newDeputyRepo(t, "")
	root := n.say(t, "lead", "opens", publishOne(t, n.r).FotonID, map[string]string{"title": "a question", "area": "build"})
	const role, brief = "urn:kton:role:builder", "urn:kton:briefing:1"
	type m = map[string]string
	n.say(t, "", "holds", n.peerAg, m{"role": role})
	del := n.say(t, "", "delegates", role, m{"may": "design, fix"})
	deputes := m{"delegatedUnder": del, "kind": "fix", "title": "t", "text": "x", "why": "y", "undo": "z", "reach": "internal"}
	dep := n.say(t, "peer", "deputes", root, deputes)
	n.say(t, "", "confirms", dep, nil)
	rew := n.say(t, "", "rewinds", dep, m{"text": "undo it", "thread": root, "to": n.peer})
	n.say(t, "peer", "carries-out", rew, m{"text": "undone"})
	item := n.say(t, "lead", "item", brief, m{"section": "plan", "text": "an item without a claim"})
	n.say(t, "lead", "item", brief, m{"section": "plan", "claim": dep, "under": item, "order": "1", "topic": "build"})
	n.say(t, "lead", "briefs", brief, m{"for": n.ownAgent, "title": "today"})
	call := n.say(t, "lead", "calls", dep, m{"for": n.ownAgent, "title": "t", "why": "y", "otherwise": "z"})
	n.say(t, "", "hears", call, m{"outcome": "later"})
	assesses := m{"ref": "repo@" + strings.Repeat("a", 40), "severity": "critical", "likelihood": "low", "mitigation": "m", "verdict": "escalate"}
	as := n.say(t, "peer", "assesses", root, assesses)
	n.say(t, "peer", "risk", as, m{"title": "t", "severity": "low", "likelihood": "low", "mitigation": "m"})

	without := func(from m, drop, set, to string) m {
		out := m{}
		for k, v := range from {
			if k != drop {
				out[k] = v
			}
		}
		if set != "" {
			out[set] = to
		}
		return out
	}
	for _, c := range []struct {
		template, subject string
		fields            m
	}{
		{"holds", n.peerAg, nil},
		{"holds", n.peerAg, m{"role": role, "state": "maybe"}},
		{"delegates", role, nil},
		{"deputes", root, without(deputes, "delegatedUnder", "", "")},
		{"deputes", root, without(deputes, "undo", "", "")},
		{"deputes", root, without(deputes, "", "reach", "everywhere")},
		{"rewinds", dep, m{"text": "no thread", "to": n.peer}},
		{"item", brief, m{"claim": dep}},
		{"briefs", brief, m{"title": "for nobody"}},
		{"calls", dep, m{"for": n.ownAgent, "title": "t", "why": "y"}},
		{"hears", call, m{"outcome": "never"}},
		{"assesses", root, without(assesses, "mitigation", "", "")},
		{"assesses", root, without(assesses, "", "verdict", "changes")},
		{"assesses", root, without(assesses, "", "likelihood", "critical")},
	} {
		if _, err := n.c.Say(context.Background(), cockpit.SayRequest{Subject: c.subject, Template: c.template, Fields: c.fields}); err == nil {
			t.Errorf("say %s %v: want a missing required field or a value outside the enum refused", c.template, c.fields)
		}
	}
}
