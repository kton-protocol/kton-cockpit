package recordermod

import (
	"encoding/json"
	"os/exec"
	"slices"
	"testing"
)

// The cockpit built with the recorder lists the recorder's feature words in version --json: the kton-recorder
// extension calls the recorder verbs only when they are there, and keeps its own ways otherwise.
func TestVersionListsTheRecorderFeatures(t *testing.T) {
	out, err := exec.Command(theCockpit(t), "version", "--json").Output()
	if err != nil {
		t.Fatal(err)
	}
	var v struct {
		Features []string `json:"features"`
	}
	if err := json.Unmarshal(out, &v); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	for _, w := range []string{"recorder.story", "recorder.reproduce", "recorder.reproduce.sign", "recorder.record", "session.open"} {
		if !slices.Contains(v.Features, w) {
			t.Errorf("version --json features %v: no %s", v.Features, w)
		}
	}
}
