package recordermod

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/recorder/watch"
)

// L3's rows come from the recorder's analyser registry: a language "works" only when an analyser for it
// exists, and every analyser's language is one the doctor counts. An .Rmd is a document (Quarto's), not an
// R script.
func TestDoctor_L3RowsAreTheAnalysersThatExist(t *testing.T) {
	langs := map[string]bool{}
	for _, l := range extLanguage {
		langs[l] = true
	}
	for _, a := range watch.Analysers() {
		if !langs[a.Language()] {
			t.Errorf("analyser %s answers for %s, which the doctor never counts", a.Name(), a.Language())
		}
	}
	e := fakeMachine(t, "linux", nil, nil)
	proj := filepath.Join(e.home, "proj")
	for _, f := range []string{"models/run1.ctl", "R/eda.R", "report.qmd", "notes.Rmd", "sas/t.sas", ".kton/cockpit.config.json"} {
		put(t, filepath.Join(proj, f), "x\n")
	}
	e.dir = proj
	r := doctor(e)
	if r.Languages["R"] != 1 || r.Languages["Quarto"] != 2 {
		t.Fatalf("languages %v", r.Languages)
	}
	for _, l := range []string{"NONMEM", "R", "Quarto"} {
		if c := check(t, r, "L3", l); c.Verdict != "works" || watch.AnalyserLanguages()[l] != true {
			t.Errorf("L3 %s %+v", l, c)
		}
	}
	if c := check(t, r, "L3", "SAS"); c.Verdict != "falls back" {
		t.Errorf("L3 SAS has no analyser: %+v", c)
	}
	if !strings.Contains(r.Answer, "L3 for NONMEM, Quarto, R") {
		t.Errorf("answer %q", r.Answer)
	}
}
