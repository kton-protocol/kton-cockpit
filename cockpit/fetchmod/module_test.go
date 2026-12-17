package fetchmod_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/fetchmod"
	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
)

// TestFetch_OffUntilConfigured: dereferencing a locator is a request made from this host, so the module is off
// until claims.allowedModules names fetch (ADR-033 section 7): module.off, naming the line; on, it reads the
// repository's own claim registry.
func TestFetch_OffUntilConfigured(t *testing.T) {
	r := testrepo.NewLocal(t)
	c := cockpit.New(cockpit.Start{Dir: r.Root})
	hash := "sha256:" + strings.Repeat("e", 64)
	_, err := fetchmod.Fetch(context.Background(), c, fetchmod.Request{Hash: hash})
	var ref *cockpit.Refusal
	if !errors.As(err, &ref) || ref.Code != "module.off" || !strings.Contains(ref.Reason, `"allowedModules": ["fetch"]`) {
		t.Fatalf("want module.off naming the line that turns it on, got %v", err)
	}
	raw := testrepo.DefaultConfig()
	raw.Repo.Mode, raw.Repo.Root = "local", r.Root
	raw.Claims.AllowedModules = []string{"fetch"}
	r.WriteConfig(t, raw)
	if _, err := fetchmod.Fetch(context.Background(), c, fetchmod.Request{Hash: hash}); err == nil || !strings.Contains(err.Error(), "no located-at claim") {
		t.Fatalf("on, with nothing located: %v", err)
	}
}
