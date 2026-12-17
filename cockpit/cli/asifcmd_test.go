package cli

import (
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
)

// The dispatcher is `cockpit asif serve` (MH 15.12.). `shim`, its old word, was an alias for one release
// (decision 10) and was removed after v0.5.39 (MH 17.12.): `cockpit shim serve` is an unknown command, which
// fails with the usage and does not reach asif.
func TestAsifCommand_ShimIsAnUnknownCommand(t *testing.T) {
	r := testrepo.New(t)
	_, stderr, code := r.CockpitSplit(t, "shim", "serve")
	if code == 0 || strings.Contains(stderr, "usage: cockpit asif serve") || strings.Contains(stderr, "is now 'asif'") ||
		!strings.Contains(stderr, "cockpit publish") {
		t.Errorf("shim serve: exit %d, want the usage of an unknown command, not asif's:\n%s", code, stderr)
	}
	_, stderr, code = r.CockpitSplit(t, "asif", "serve")
	if code == 0 || !strings.Contains(stderr, "usage: cockpit asif serve") {
		t.Errorf("asif serve: exit %d, want asif's usage:\n%s", code, stderr)
	}
}
