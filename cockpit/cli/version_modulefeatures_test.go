package cli

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/module"
	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
)

// moduleFeatureWords are the words the featuretest module declares, deliberately not in sorted order: they are
// listed as declared.
var moduleFeatureWords = []string{"featuretest.second", "featuretest.first"}

func init() {
	module.Register(module.Module{Name: "featuretest", Features: slices.Clone(moduleFeatureWords)})
}

// wantFeaturesAfterCore checks that features are the core's words, in their order, followed by the linked
// modules' words, the featuretest module's among them in the order it declared them.
func wantFeaturesAfterCore(t *testing.T, where string, features []string) {
	t.Helper()
	core := cockpit.Features()
	if len(features) < len(core) || !slices.Equal(features[:len(core)], core) {
		t.Fatalf("%s: features %v do not start with the core's %v", where, features, core)
	}
	if want := append(slices.Clone(core), module.Features()...); !slices.Equal(features, want) {
		t.Errorf("%s: features %v, want %v", where, features, want)
	}
	var got []string
	for _, f := range features[len(core):] {
		if slices.Contains(moduleFeatureWords, f) {
			got = append(got, f)
		}
	}
	if !slices.Equal(got, moduleFeatureWords) {
		t.Errorf("%s: the module's features after the core's are %v, want %v", where, got, moduleFeatureWords)
	}
}

// A linked module's feature words are listed in version --json after the core's, so a frontend offers a
// module's command only where the module is linked (SPEC §6).
func TestVersion_TheJSONListsAModulesFeaturesAfterTheCores(t *testing.T) {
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
	wantFeaturesAfterCore(t, "version --json", v.Features)
}

// serve reports the same features in initialize's cockpit and in its version answer (SPEC §6, SPEC §12.5).
func TestServe_ListsAModulesFeaturesAfterTheCores(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	c := startServe(t)
	var ini struct {
		Cockpit struct {
			Features []string `json:"features"`
		} `json:"cockpit"`
	}
	if err := json.Unmarshal(c.ok("initialize", map[string]any{"root": r.Root}), &ini); err != nil {
		t.Fatal(err)
	}
	wantFeaturesAfterCore(t, "initialize", ini.Cockpit.Features)
	var v struct {
		Features []string `json:"features"`
	}
	if err := json.Unmarshal(c.ok("version", nil), &v); err != nil {
		t.Fatal(err)
	}
	wantFeaturesAfterCore(t, "version", v.Features)
}
