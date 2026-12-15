package cli

import (
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
)

// The dispatcher is `cockpit asif serve` (MH 15.12.); `cockpit shim` still runs it for one release and says
// on stderr that the word is now asif. `asif` itself says nothing of the kind.
func TestAsifCommand_ShimIsAnAliasThatSaysSo(t *testing.T) {
	r := testrepo.New(t)
	_, stderr, code := r.CockpitSplit(t, "shim", "serve")
	if code == 0 || !strings.Contains(stderr, "'shim' is now 'asif'") || !strings.Contains(stderr, "usage: cockpit asif serve") {
		t.Errorf("shim serve: exit %d, want the note and asif's usage:\n%s", code, stderr)
	}
	_, stderr, code = r.CockpitSplit(t, "asif", "serve")
	if code == 0 || strings.Contains(stderr, "is now 'asif'") || !strings.Contains(stderr, "usage: cockpit asif serve") {
		t.Errorf("asif serve: exit %d, want asif's usage without the note:\n%s", code, stderr)
	}
}
