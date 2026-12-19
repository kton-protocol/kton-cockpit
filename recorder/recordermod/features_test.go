package recordermod

import (
	"encoding/json"
	"os/exec"
	"slices"
	"testing"
)

// The recorder preset lists the recorder's feature words in version --json, and says it is that preset: the
// kton-recorder extension calls the recorder verbs only when they are there, and keeps its own ways otherwise.
// session.open is the lanes preset's (cockpit/sessionmod's test), no longer this build's (ADR-033).
func TestVersionListsTheRecorderFeatures(t *testing.T) {
	out, err := exec.Command(theCockpit(t), "version", "--json").Output()
	if err != nil {
		t.Fatal(err)
	}
	var v struct {
		Features []string `json:"features"`
		Preset   string   `json:"preset"`
		Modules  []string `json:"modules"`
	}
	if err := json.Unmarshal(out, &v); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	for _, w := range []string{"recorder.story", "recorder.reproduce", "recorder.reproduce.sign", "recorder.reproduce.unpublished", "recorder.record", "recorder.baseon", "recorder.note", "recorder.checkin", "recorder.env", "recorder.r"} {
		if !slices.Contains(v.Features, w) {
			t.Errorf("version --json features %v: no %s", v.Features, w)
		}
	}
	if v.Preset != "recorder" || !slices.Contains(v.Modules, "recorder") {
		t.Errorf("version --json preset %q modules %v; want the recorder preset with the recorder module", v.Preset, v.Modules)
	}
}
