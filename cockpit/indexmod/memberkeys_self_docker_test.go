//go:build docker

package indexmod

import "testing"

// kton-review #765: a person's key that names itself (P says P is a key of P) is the self row only, never also a link.
func TestNeutralPackages_MemberKeysAKeyThatNamesItselfIsNoLink(t *testing.T) {
	t.Setenv("COCKPIT_INDEX_DIR", t.TempDir())
	n := newNeutralRepo(t, oxigraphImage)
	n.say(t, "", "key", n.ownAgent, map[string]string{"person": n.own})
	rows := n.ask(t, "keys", map[string]string{"PERSON": n.own}, nil)
	if len(rows) != 1 || rows[0]["via"] != "self" {
		t.Fatalf("keys of own once own named itself: want only the self row, got %v", rows)
	}
	if all := n.ask(t, "keys", nil, nil); len(all) != 0 {
		t.Fatalf("keys unbound once own named itself: want no link, got %v", all)
	}
}
