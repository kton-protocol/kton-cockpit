//go:build docker

package indexmod

import (
	"context"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit"
)

// kton-review #677: what another key says must not decide a reader's answer in its place.
func TestReview677_AnotherKeyDoesNotRetireListsDecideForTheDeciderOrFileMembers(t *testing.T) {
	t.Setenv("COCKPIT_INDEX_DIR", t.TempDir())
	n := newNeutralRepo(t, oxigraphImage)

	// lists: the finding was that any key retired anyone's list. lists has left the neutral packages (it is one
	// team's workflow and stays in that team's package), so no package here answers it at all.
	if _, err := n.c.Ask(context.Background(), cockpit.AskRequest{Query: "sparql", Name: "lists"}); err == nil {
		t.Error("lists: no neutral package brings this query any more")
	}

	// decider: a proposal names lead's key as its decider; peer's decides does not decide it.
	subject := publishOne(t, n.r).FotonID
	root := n.say(t, "lead", "opens", subject, map[string]string{"title": "q", "area": "review"})
	prop := n.say(t, "", "proposes", root, map[string]string{"title": "t", "text": "x", "why": "y",
		"options": `[{"id":"a","label":"A"}]`, "decider": n.lead})
	n.say(t, "peer", "decides", prop, map[string]string{"outcome": "https://schema.org/AcceptAction", "choice": "a"})
	open := false
	for _, row := range n.ask(t, "decisions/open", nil, nil) {
		if row["msg"] == iriOf(prop) {
			open = true
		}
	}
	if !open {
		t.Errorf("open: the proposal %s whose decider is lead (%s) is decided by peer's decides", prop, n.lead)
	}

	// member: lead says peer's branch; members lists it as peer's membership although peer never said it.
	n.say(t, "lead", "member", n.peerAg, map[string]string{"branch": "chosen/by-lead"})
	for _, row := range n.ask(t, "members", nil, nil) {
		if row["member"] == n.peerAg && row["signer"] != n.peerAg {
			t.Errorf("members: %s is listed with branch %s on %s's word", row["member"], row["branch"], row["signer"])
		}
	}
}
