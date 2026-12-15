package sessionmod

import (
	"strings"
	"testing"
)

// kton-review #654: a fresh start in a window refuses before it touches the session: its program id stays.
func TestReview654_AFreshStartInAWindowKeepsTheSessionsID(t *testing.T) {
	h := host(t, fake{})
	const id = "11111111-2222-3333-4444-555555555555"
	if err := h.Adopt("a", t.TempDir(), id); err != nil {
		t.Fatal(err)
	}
	t.Setenv("KTON_SESSION_NO_START", "1")
	if err := h.Start("a", true); err == nil || !strings.Contains(err.Error(), "session.nostart") {
		t.Fatalf("fresh start in a window: %v", err)
	}
	s, err := h.session("a")
	if err != nil {
		t.Fatal(err)
	}
	if s.ID != id || len(s.Previous) != 0 {
		t.Errorf("a refused fresh start changed the session: id %s, previous %v", s.ID, s.Previous)
	}
}
