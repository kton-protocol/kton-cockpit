//go:build docker

package indexmod

import "testing"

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
