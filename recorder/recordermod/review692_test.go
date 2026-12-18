package recordermod

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// kton-review #692: a listing that still differs once the normaliser ran stays differs. Only run-to-run noise
// is taken out, never a result.
func TestReview692_AListingThatDiffersAfterTheNormaliserStillDiffers(t *testing.T) {
	r, _, _, step := reproRepo(t)
	r.Write(t, "tools/nonmem/nmfe", "mkdir -p out && { echo \"started $(date +%s%N)\"; echo \"OFV $(date +%N)\"; } > out/run.lst\n")
	r.Write(t, "tools/nonmem/normalize-nonmem.sh", "#!/bin/sh\ngrep -v '^started' \"$1\" > \"$2\"\n")
	id := step("sh tools/nonmem/nmfe data/raw.csv", []string{"data/raw.csv"}, []string{"out/run.lst"})
	a := reproJSON(t, id, "--into", filepath.Join(t.TempDir(), "repro"))
	s := a.Steps[0]
	if s.Result != "differs" || !slices.Equal(s.Differs, []string{"out/run.lst"}) || len(s.Normalized) != 0 {
		t.Errorf("result %s, differs %v, normalized %v; want differs out/run.lst, nothing normalized", s.Result, s.Differs, s.Normalized)
	}
}

// kton-review #692: --sign signs byte-identical steps only. A step that is the same only after the project's
// normaliser (a script from the working folder, pinned nowhere) is not signed, and the answer says why.
func TestReview692_SignLeavesAStepTheSameOnlyAfterTheNormaliser(t *testing.T) {
	bin := theCockpit(t)
	r, _, _, step := reproRepo(t)
	raw := r.Config(t).Raw
	raw.Execution.Executor = "host"
	raw.Execution.Options = json.RawMessage(`{"name":"test-host"}`)
	raw.Execution.Network = true
	r.WriteConfig(t, raw)
	r.Write(t, "tools/nonmem/nmfe", "mkdir -p out && { echo \"started $(date +%s%N)\"; echo 'OFV 104.561'; } > out/run.lst\n")
	r.Write(t, "tools/nonmem/normalize-nonmem.sh", "#!/bin/sh\ngrep -v '^started' \"$1\" > \"$2\"\n")
	id := step("sh tools/nonmem/nmfe data/raw.csv", []string{"data/raw.csv"}, []string{"out/run.lst"})
	was := cockpitBinary
	cockpitBinary = func() (string, error) { return bin, nil }
	t.Cleanup(func() { cockpitBinary = was })
	a := reproJSON(t, id, "--sign")
	s := a.Steps[len(a.Steps)-1]
	if s.Result != "same" || s.Sign == nil || s.Sign.Signed || !strings.HasPrefix(s.Sign.Why, "the same only after") {
		t.Fatalf("the normalised step: %s %+v, want same and not signed: the same only after …", s.Result, s.Sign)
	}
}
