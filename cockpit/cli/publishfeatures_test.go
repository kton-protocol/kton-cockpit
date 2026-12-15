package cli

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
)

// version --json and serve's initialize list publish.claims and publish.heading, the words a frontend checks
// before it sends claims or a heading with a publish (SPEC §7.4, SPEC §7.9).
func TestVersionAndServe_ListThePublishWords(t *testing.T) {
	want := []string{"publish.claims", "publish.heading"}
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
	for _, w := range want {
		if !slices.Contains(v.Features, w) {
			t.Errorf("version --json does not list %s: %v", w, v.Features)
		}
		if !slices.Contains(ini.Cockpit.Features, w) {
			t.Errorf("serve's initialize does not list %s: %v", w, ini.Cockpit.Features)
		}
	}
}
