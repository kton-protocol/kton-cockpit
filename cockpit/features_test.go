package cockpit

import (
	"slices"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit/module"
)

// The module door refuses a core feature word (module.ReservedFeatures), so that list must be the core's:
// a word added to Features and not reserved could be declared by a module too (SPEC §6).
func TestFeatures_TheCoreWordsAreReserved(t *testing.T) {
	if got := Features(); !slices.Equal(got, module.ReservedFeatures) {
		t.Errorf("cockpit.Features() = %v, module.ReservedFeatures = %v: keep them equal", got, module.ReservedFeatures)
	}
	for _, f := range Features() {
		if !module.ValidFeature(f) {
			t.Errorf("the core's feature %q is not a feature word", f)
		}
	}
}
