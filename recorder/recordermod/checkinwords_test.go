package recordermod

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
)

// madeStep is the step of the story that made its file.
func madeStep(t *testing.T, s story) storyStep {
	t.Helper()
	for _, st := range s.Steps {
		if st.Role == "made" {
			return st
		}
	}
	t.Fatalf("no step made %s: %+v", s.Path, s.Steps)
	return storyStep{}
}

// B.7: a step checked in without words (the nmfe shim's check-in of the data step on improve) gets them by a later
// check-in that names it: --describe and --rationale are said about the published step, and the story shows them.
// Said again with the same text they are already said; with another text refused; a name no step answers to is
// refused as before.
func TestCheckInSaysWordsAboutAStepCheckedInWithoutThem(t *testing.T) {
	r, qc := checkInRepo(t)
	ctx := context.Background()
	capture(t, func() error { return cmdCheckIn(ctx, []string{"figures/gof.txt"}) })
	gof := checkInJSON(t, "figures/gof.txt")
	if len(gof.New) != 0 || len(gof.CheckedIn) != 2 {
		t.Fatalf("gof after its check-in: new %+v, checked in %+v", gof.New, gof.CheckedIn)
	}
	if st := madeStep(t, storyOf(t, "figures/gof.txt")); len(st.Description)+len(st.Rationale) != 0 {
		t.Fatalf("gof was checked in without words, the story says %+v", st)
	}

	// --json plans the words and writes nothing
	head := r.HeadSHA(t)
	var plan checkInAnswer
	out := capture(t, func() error {
		return cmdCheckIn(ctx, []string{"report.html", "--json", "--describe", "R/04_gof.R=goodness of fit", "--describe", "R/02_qc.R=the QC"})
	})
	if err := json.Unmarshal([]byte(out), &plan); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if len(plan.WordsOnCheckedIn) != 2 || plan.WordsOnCheckedIn[0].Template != "describes" || plan.WordsOnCheckedIn[0].Text != "goodness of fit" ||
		plan.WordsOnCheckedIn[0].Status != wordToSay || plan.WordsOnCheckedIn[1].Step != qc || plan.WordsOnCheckedIn[1].Status != wordToSay {
		t.Fatalf("the plan's words on checked-in steps: %+v", plan.WordsOnCheckedIn)
	}
	if r.HeadSHA(t) != head {
		t.Fatal("check-in --json wrote a commit")
	}

	// the report is new; the words name gof, checked in already, and QC, published by hand
	said := capture(t, func() error {
		return cmdCheckIn(ctx, []string{"report.html", "--describe", "R/04_gof.R=goodness of fit", "--rationale", "R/04_gof.R=the fit decides run2",
			"--describe", "report.html=the report", "--describe", "R/02_qc.R=the QC"})
	})
	if !strings.Contains(said, "said describes about") || !strings.Contains(said, "said rationale about") || !strings.Contains(said, "with 1 new step ") {
		t.Errorf("check-in said:\n%s", said)
	}
	st := madeStep(t, storyOf(t, "figures/gof.txt"))
	if len(st.Description) != 1 || st.Description[0] != "goodness of fit" || len(st.Rationale) != 1 || st.Rationale[0] != "the fit decides run2" {
		t.Fatalf("the story of gof: %+v", st)
	}
	if st := madeStep(t, storyOf(t, "figures/qc.csv")); len(st.Description) != 1 || st.Description[0] != "the QC" {
		t.Fatalf("the story of QC: %+v", st)
	}

	// the same words again: already said, nothing signed; other words: refused, nothing written
	head = r.HeadSHA(t)
	again := capture(t, func() error {
		return cmdCheckIn(ctx, []string{"figures/gof.txt", "--describe", "R/04_gof.R=goodness of fit"})
	})
	if !strings.Contains(again, "already said: goodness of fit") {
		t.Errorf("the same words again said:\n%s", again)
	}
	err := cmdCheckIn(ctx, []string{"figures/gof.txt", "--describe", "R/04_gof.R=something else"})
	if err == nil || !strings.Contains(err.Error(), "already said: goodness of fit") {
		t.Fatalf("other words about a step that has some: %v", err)
	}
	if st := madeStep(t, storyOf(t, "figures/gof.txt")); len(st.Description) != 1 {
		t.Fatalf("words were signed: %+v", st)
	}
	err = cmdCheckIn(ctx, []string{"figures/gof.txt", "--describe", "R/09_none.R=x"})
	if err == nil || !strings.Contains(err.Error(), "no new step of this result runs or writes R/09_none.R") {
		t.Fatalf("a name no step answers to: %v", err)
	}
	if r.HeadSHA(t) != head {
		t.Fatal("a refused check-in wrote a commit")
	}
}

// On improve the step keeps its words (StoryReader): a step whose backend step has a description has that word,
// so other words are refused and the same ones are already said.
func TestCheckInReadsTheWordsTheBackendKeepsOnACheckedInStep(t *testing.T) {
	_, _ = checkInRepo(t)
	ctx := context.Background()
	capture(t, func() error { return cmdCheckIn(ctx, []string{"figures/gof.txt"}) })
	id := checkInJSON(t, "report.html").New[0].Inputs[1].From // gof's foton
	SetResolver(wordsBackend{fakeBackend{local: id}, StepWords{Description: "gof, said on the step"}})
	defer SetResolver(nil)
	err := cmdCheckIn(ctx, []string{"figures/gof.txt", "--describe", "R/04_gof.R=other words"})
	if err == nil || !strings.Contains(err.Error(), "already said: gof, said on the step") {
		t.Fatalf("other words about a step whose backend step has some: %v", err)
	}
	out := capture(t, func() error {
		return cmdCheckIn(ctx, []string{"figures/gof.txt", "--describe", "R/04_gof.R=gof, said on the step", "--rationale", "R/04_gof.R=why gof"})
	})
	if !strings.Contains(out, "already said: gof, said on the step") || !strings.Contains(out, "said rationale about") {
		t.Fatalf("check-in said:\n%s", out)
	}
}

// kton-review #779 (a): two checked-in steps answer to one name: the word is refused with both ids, and none is
// taken. (b): a checked-in step that was not checked in from here (the improve shim's data step: no recorded run)
// answers to a file its record wrote, beside the one of this result it made.
func TestAWordOnCheckedInStepsIsRefusedForTwoAndFoundByARecordOutput(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	t.Chdir(r.Root)
	for p, b := range map[string]string{"data/raw.csv": "ID,DV\n1,5\n", "nm_data.csv": "ID,DV\n1,5\n", "qc.html": "<p>qc</p>\n",
		"raw.png": "png\n"} {
		r.Write(t, p, b)
	}
	qc := author(t, r, []string{"data/raw.csv"}, []string{"nm_data.csv", "qc.html"}, "Rscript qc.R data/raw.csv")
	plot := author(t, r, []string{"data/raw.csv"}, []string{"raw.png"}, "Rscript plot.R data/raw.csv")
	ctx := context.Background()
	c, err := cockpit.Open(ctx, cockpit.Start{Dir: r.Root})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	cand := func(id, cmd, path string) checkedInCandidate {
		f, err := fotonOf(ctx, c, id)
		if err != nil {
			t.Fatal(err)
		}
		return checkedInCandidate{checkedInStep: checkedInStep{ID: id, Command: cmd, Path: path}, foton: f} // no recorded run
	}
	cands := []checkedInCandidate{cand(qc, "Rscript qc.R data/raw.csv", "nm_data.csv"), cand(plot, "Rscript plot.R data/raw.csv", "raw.png")}
	desc := func(s storyStep) []string { return s.Description }

	_, err = wordOnCheckedIn(ctx, c, r.Root, cands, "data/raw.csv=the delivered data", "--describe", "describes", desc)
	if err == nil || !strings.Contains(err.Error(), "several checked-in steps answer to it") ||
		!strings.Contains(err.Error(), short(qc)) || !strings.Contains(err.Error(), short(plot)) {
		t.Fatalf("a name two checked-in steps answer to: %v", err)
	}

	w, err := wordOnCheckedIn(ctx, c, r.Root, cands, "qc.html=the QC report's step", "--describe", "describes", desc)
	if err != nil || w.Step != qc || w.Status != wordToSay || w.Text != "the QC report's step" {
		t.Fatalf("a file the record wrote: %+v, %v", w, err)
	}
}
