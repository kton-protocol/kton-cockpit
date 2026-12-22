package sessionmod

import (
	"strings"
	"testing"
)

// the start watches the whole startWatch (300 ms in the tests), not only its first look: a program that ends a
// moment after it started fails the start too.
func TestStartFailsWhenTheProgramEndsWithinTheWatch(t *testing.T) {
	h := startHost(t, "sh", "-c", "sleep 0.15; echo agent-said-no-later; exit 3")
	err := h.Start("a", false)
	if err == nil || !strings.Contains(err.Error(), "session.start: a ended as it started: agent-said-no-later") {
		t.Fatalf("start: %v", err)
	}
	if _, err := h.tmux("has-session", "-t", "=a"); err == nil {
		t.Fatal("the dead session was left")
	}
}
