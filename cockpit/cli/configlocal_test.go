package cli

import (
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
)

// In local mode there is no git, so `cockpit config` does not tell the user to commit the file (SPEC §5.3);
// in git mode it still does.
func TestConfig_LocalModeDoesNotSayCommit(t *testing.T) {
	r := testrepo.NewLocal(t)
	out, errOut, code := r.CockpitSplit(t, "config", "persist.share", "off")
	if code != 0 {
		t.Fatalf("config persist.share off in local mode: exit %d\n%s%s", code, out, errOut)
	}
	if strings.Contains(out, "commit .kton/cockpit.config.json") {
		t.Errorf("local mode tells the user to commit the configuration:\n%s", out)
	}

	g := testrepo.New(t)
	out, errOut, code = g.CockpitSplit(t, "config", "persist.share", "off")
	if code != 0 {
		t.Fatalf("config persist.share off in git mode: exit %d\n%s%s", code, out, errOut)
	}
	if !strings.Contains(out, "commit .kton/cockpit.config.json to keep it") {
		t.Errorf("git mode no longer says to commit the configuration:\n%s", out)
	}
}
