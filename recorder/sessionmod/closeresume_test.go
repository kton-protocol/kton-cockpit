package sessionmod

import (
	"strings"
	"testing"
)

// MH 16.12.: closing a chat tab leaves the lane running. In a window, the tab's hand-back starts the session
// again when the host's tmux server is up (the new session runs in it, on the host); with no server up it is
// still refused, so no server is ever started in the window's container.
func TestAWindowHandsTheLaneBackWhileTheHostsServerRuns(t *testing.T) {
	h := host(t, fake{})
	if err := h.Adopt("a", t.TempDir(), "11111111-2222-3333-4444-555555555555"); err != nil {
		t.Fatal(err)
	}
	if err := h.Adopt("other", t.TempDir(), ""); err != nil {
		t.Fatal(err)
	}
	t.Setenv("KTON_SESSION_NO_START", "1")
	if err := h.Handover("a", 0); err == nil || !strings.Contains(err.Error(), "session.nostart") {
		t.Fatalf("hand-back in a window with no server up: %v", err)
	}
	t.Setenv("KTON_SESSION_NO_START", "0")
	if err := h.Start("other", true); err != nil { // the host runs another lane: its server is up
		t.Fatalf("start on the host: %v", err)
	}
	t.Setenv("KTON_SESSION_NO_START", "1")
	if err := h.Handover("a", 0); err != nil {
		t.Fatalf("hand-back in a window while the host's server runs: %v", err)
	}
	if _, _, up := h.pane("a"); !up {
		t.Fatal("the hand-back did not start the lane in the host's server")
	}
	// a second hand-back finds it running and leaves it be (a window can't judge the host's pids)
	if err := h.Handover("a", 0); err == nil || !strings.Contains(err.Error(), "session.running") {
		t.Fatalf("a second hand-back: %v", err)
	}
	if _, _, up := h.pane("a"); !up {
		t.Fatal("a second hand-back ended the running lane")
	}
}
