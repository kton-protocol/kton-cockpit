package recordhook

import (
	"context"
	"errors"
	"testing"

	"github.com/kton-protocol/kton-cockpit/internal/config"
)

// ask reads evidence through the describer the material module registers: with none linked and evidence
// configured it is module.absent, and with nothing configured there is nothing to describe (SPEC §11).
func TestRecordHooks_DescribeNeedsTheMaterialModuleOnlyWhereMaterialIsConfigured(t *testing.T) {
	cfg := &config.Config{}
	if got, err := Describe(context.Background(), cfg, nil, "id", Foton, ""); got != nil || err != nil {
		t.Errorf("nothing configured: %v, %v", got, err)
	}
	cfg.Raw.Material.X509Roots = []string{"root.pem"}
	var f *Failure
	if _, err := Describe(context.Background(), cfg, nil, "id", Claim, ""); !errors.As(err, &f) || f.Code != "module.absent" {
		t.Errorf("roots configured, no module: %v", err)
	}
}
