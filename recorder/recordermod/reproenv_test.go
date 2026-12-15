package recordermod

import (
	"path/filepath"
	"slices"
	"testing"
)

// A NONMEM-like step runs through the project's own tool (tools/, no recorded input) and writes a listing
// with a time in it: the reproduction brings tools/ along, and the project's normaliser takes the time out,
// so the step is the same, and says it is so only after the normaliser. An output the normaliser is not for
// still differs (demo test F6, MH 15.12.).
func TestReproduceBringsTheProjectsToolsAndNormalizesNonmemOutputs(t *testing.T) {
	r, _, _, step := reproRepo(t)
	r.Write(t, "tools/nonmem/nmfe", "mkdir -p out && { echo \"started $(date +%s%N)\"; echo 'OFV 104.561'; } > out/run.lst && cp out/run.lst out/run.txt\n")
	r.Write(t, "tools/nonmem/normalize-nonmem.sh", "grep -v '^started' \"$1\" > \"$2\"\n")
	id := step("sh tools/nonmem/nmfe data/raw.csv", []string{"data/raw.csv"}, []string{"out/run.lst", "out/run.txt"})
	a := reproJSON(t, id, "--into", filepath.Join(t.TempDir(), "repro"))
	if len(a.Steps) != 1 {
		t.Fatalf("steps %+v", a.Steps)
	}
	s := a.Steps[0]
	if s.Result != "differs" || !slices.Equal(s.Differs, []string{"out/run.txt"}) {
		t.Errorf("result %s, differs %v (%s); want differs out/run.txt only", s.Result, s.Differs, s.Reason)
	}
	if !slices.Equal(s.Normalized, []string{"out/run.lst"}) || s.Normalizer != "tools/nonmem/normalize-nonmem.sh" {
		t.Errorf("normalized %v by %q; want out/run.lst by tools/nonmem/normalize-nonmem.sh", s.Normalized, s.Normalizer)
	}
	// without the other output the step is the same
	id2 := step("sh tools/nonmem/nmfe data/raw.csv && rm out/run.txt", []string{"data/raw.csv"}, []string{"out/run.lst"})
	a = reproJSON(t, id2, "--into", filepath.Join(t.TempDir(), "repro2"))
	if s := a.Steps[0]; s.Result != "same" || !slices.Equal(s.Normalized, []string{"out/run.lst"}) {
		t.Errorf("result %s normalized %v (%s); want same, out/run.lst normalized", s.Result, s.Normalized, s.Reason)
	}
}
