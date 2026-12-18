package recordermod

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// A NONMEM-like step runs through the project's own tool (tools/, no recorded input) and writes a listing
// with a time in it: the reproduction brings tools/ along, and the project's normaliser takes the time out,
// so the step is the same, and says it is so only after the normaliser. An output the normaliser is not for
// still differs (demo test F6, MH 15.12.).
func TestReproduceBringsTheProjectsToolsAndNormalizesNonmemOutputs(t *testing.T) {
	r, _, _, step := reproRepo(t)
	r.Write(t, "tools/nonmem/nmfe", "mkdir -p out && { echo \"started $(date +%s%N)\"; echo 'OFV 104.561'; } > out/run.lst && cp out/run.lst out/run.txt\n")
	r.Write(t, "tools/nonmem/normalize-nonmem.sh", "#!/bin/sh\ngrep -v '^started' \"$1\" > \"$2\"\n")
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

// The normaliser runs as the program it is (MH 18.12., no scripts: no sh in front): one with a #! line runs from
// the folder's copy, made executable there while the project's file keeps its mode. One without a #! line cannot
// run: the listing then stays differs and the step says why, naming the missing #! line (as the extension's
// local reproduction does), never a silent byte comparison.
func TestReproduceRunsTheNormaliserAsItsOwnProgram(t *testing.T) {
	r, _, _, step := reproRepo(t)
	r.Write(t, "tools/nonmem/nmfe", "mkdir -p out && { echo \"started $(date +%s%N)\"; echo 'OFV 104.561'; } > out/run.lst\n")
	r.Write(t, "tools/nonmem/normalize-nonmem.sh", "#!/bin/sh\ngrep -v '^started' \"$1\" > \"$2\"\n")
	norm := filepath.Join(r.Root, "tools", "nonmem", "normalize-nonmem.sh")
	if err := os.Chmod(norm, 0o644); err != nil {
		t.Fatal(err)
	}
	id := step("sh tools/nonmem/nmfe data/raw.csv", []string{"data/raw.csv"}, []string{"out/run.lst"})
	a := reproJSON(t, id, "--into", filepath.Join(t.TempDir(), "repro"))
	if s := a.Steps[0]; s.Result != "same" || !slices.Equal(s.Normalized, []string{"out/run.lst"}) || s.Reason != "" {
		t.Errorf("with #!: result %s normalized %v (%q); want same, out/run.lst normalized", s.Result, s.Normalized, s.Reason)
	}
	if st, err := os.Stat(norm); err != nil || st.Mode().Perm() != 0o644 {
		t.Errorf("the project's normaliser changed mode: %v %v", st.Mode(), err)
	}

	// its own program, not sh (kton-review #894 F3): a #! naming awk, which no shell can read, still normalises;
	// run through sh it would fail and the listing would differs, wherever sh points
	r.Write(t, "tools/nonmem/normalize-nonmem.sh", "#!/usr/bin/awk -f\nBEGIN { out = ARGV[2]; ARGV[2] = \"\" }\n!/^started/ { print > out }\n")
	a = reproJSON(t, id, "--into", filepath.Join(t.TempDir(), "repro-awk"))
	if s := a.Steps[0]; s.Result != "same" || !slices.Equal(s.Normalized, []string{"out/run.lst"}) {
		t.Errorf("#!/usr/bin/awk -f: result %s normalized %v (%q); want same: the normaliser runs as its own program, not under sh", s.Result, s.Normalized, s.Reason)
	}

	r.Write(t, "tools/nonmem/normalize-nonmem.sh", "grep -v '^started' \"$1\" > \"$2\"\n")
	a = reproJSON(t, id, "--into", filepath.Join(t.TempDir(), "repro2"))
	s := a.Steps[0]
	if s.Result != "differs" || !slices.Equal(s.Differs, []string{"out/run.lst"}) || len(s.Normalized) != 0 {
		t.Errorf("without #!: result %s, differs %v, normalized %v; want differs out/run.lst", s.Result, s.Differs, s.Normalized)
	}
	if !strings.Contains(s.Reason, "has no #! line, so it cannot run as a program") {
		t.Errorf("without #!: reason %q; want it to name the missing #! line", s.Reason)
	}
}
