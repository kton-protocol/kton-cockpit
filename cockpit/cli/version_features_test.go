package cli

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit"
)

// version --json names what the cockpit can do as features, so a frontend need not compare release
// numbers, which a build from main does not have (ui-shell, #285).
func TestVersion_TheJSONListsTheFeatures(t *testing.T) {
	b, err := json.Marshal(versionInfo())
	if err != nil {
		t.Fatal(err)
	}
	var v struct {
		Features []string `json:"features"`
	}
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{cockpit.FeatureSayBatch, cockpit.FeatureSayStoredFields, cockpit.FeatureIdentity, cockpit.FeatureSayUnlessSaid, cockpit.FeatureRuns, cockpit.FeatureFederationPull} {
		if !slices.Contains(v.Features, f) {
			t.Errorf("version --json features %v lack %s", v.Features, f)
		}
	}
}
