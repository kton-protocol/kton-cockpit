package sessionmod

import (
	"encoding/json"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
)

// The lanes preset (ADR-033), the build that links this module, says session.open in version --json: ui-shell's
// window opens a session through it only then. (Moved here from the recorder's test: the recorder preset does
// not link the session module.)
func TestTheLanesPresetSaysSessionOpen(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "cockpit")
	build := exec.Command("go", "build", "-o", bin, "./presets/lanes/cockpit")
	build.Dir = filepath.Join("..", "..")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("building the lanes preset: %v\n%s", err, out)
	}
	out, err := exec.Command(bin, "version", "--json").Output()
	if err != nil {
		t.Fatal(err)
	}
	var v struct {
		Features []string `json:"features"`
		Preset   string   `json:"preset"`
	}
	if err := json.Unmarshal(out, &v); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if v.Preset != "lanes" || !slices.Contains(v.Features, "session.open") {
		t.Errorf("lanes preset: preset %q features %v; want lanes with session.open", v.Preset, v.Features)
	}
}
