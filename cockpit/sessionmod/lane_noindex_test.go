//go:build !docker

package sessionmod

import (
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
)

// The catalog does not make session need index: a build without it runs every session from config.json as
// before, and only an instance whose config.json names a lanes repository needs it. There the cockpit's ask
// refuses module.absent, and start refuses with that reason instead of running from config.json (ADR-035
// section 2, point 5). This test binary links no index module (the docker tests do).
func TestLane_WithoutTheIndexModuleRefuses(t *testing.T) {
	r := testrepo.New(t)
	h := host(t, fake{})
	if err := h.Adopt("a", gitDir(t, "lane/a"), ""); err != nil {
		t.Fatal(err)
	}
	h.Config.Lanes, h.Config.LanesTier = r.Root, "leads"
	err := h.Start("a", false)
	if err == nil || !strings.HasPrefix(err.Error(), "session.lane:") || !strings.Contains(err.Error(), "module.absent") {
		t.Fatalf("start: %v", err)
	}
	// a process pointed at another repository (COCKPIT_REPO_DIR) never reads that one's claims as the lanes
	t.Setenv("COCKPIT_REPO_DIR", t.TempDir())
	if err := h.Start("a", false); err == nil || !strings.Contains(err.Error(), "COCKPIT_REPO_DIR is") {
		t.Fatalf("start under another COCKPIT_REPO_DIR: %v", err)
	}
	h.Config.Lanes = ""
	if err := h.Start("a", false); err != nil {
		t.Fatalf("start without a lanes repository: %v", err)
	}
}
