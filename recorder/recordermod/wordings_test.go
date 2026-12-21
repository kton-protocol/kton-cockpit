package recordermod

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
)

// The line publish shows for a run after base-on says what the record is: a new step based on the one base-on
// brought the inputs of (its corpus names it), not a rerun of it (comms on v0.5.40, T8).
func TestTheBaseOnLineSaysTheRunIsBasedOnTheStep(t *testing.T) {
	r, id := normaliseStep(t)
	capture(t, func() error { return cmdBaseOn(context.Background(), []string{id}) })
	out := "out/viability-no-edges.csv"
	r.Write(t, "data/plates.csv", "plate,col,v\n1,1,5\n")
	r.Write(t, "scripts/normalise.R", "normalise\n")
	r.Write(t, out, "v,97\n")
	got := basedOnHere(t, r, "Rscript scripts/normalise.R data/plates.csv "+out+" --exclude-columns 1,12",
		[]string{"data/plates.csv", "scripts/normalise.R"}, []string{out})
	want := "based on " + short(id) + " (it read, unchanged, inputs that base-on brought from that step; every such run is based on it until checkout --remove " + id + ")"
	if len(got) != 1 || got[0].ID != id || got[0].Says != want {
		t.Fatalf("got %+v\nwant one entry saying %q", got, want)
	}
}

// Check-in counts steps as a reader says them: 1 step, 2 steps (comms on v0.5.40, T9).
func TestCheckInCountsStepsInTheSingularAndThePlural(t *testing.T) {
	_, _ = checkInRepo(t)
	ctx := context.Background()
	if a := checkInJSON(t, "figures/gof.txt"); a.Says != "figures/gof.txt comes from 2 steps: 1 new, 1 already checked in." {
		t.Errorf("plan of figures/gof.txt: %q", a.Says)
	}
	if a := checkInJSON(t, "figures/qc.csv"); a.Says != "figures/qc.csv comes from 1 step: 0 new, 1 already checked in." {
		t.Errorf("plan of figures/qc.csv: %q", a.Says)
	}
	if got := capture(t, func() error { return cmdCheckIn(ctx, []string{"figures/qc.csv"}) }); !strings.Contains(got,
		"figures/qc.csv: nothing new to check in; it comes from 1 step already checked in\n") {
		t.Errorf("check-in of figures/qc.csv: %q", got)
	}
	if got := capture(t, func() error {
		return cmdCheckIn(ctx, []string{"figures/gof.txt", "--describe", "R/04_gof.R=goodness of fit"})
	}); !strings.Contains(got, "Checked in figures/gof.txt with 1 new step · commit ") {
		t.Errorf("check-in of figures/gof.txt: %q", got)
	}
	if got := capture(t, func() error { return cmdCheckIn(ctx, []string{"figures/gof.txt"}) }); !strings.Contains(got,
		"figures/gof.txt: nothing new to check in; it comes from 2 steps already checked in\n") {
		t.Errorf("second check-in of figures/gof.txt: %q", got)
	}
}

// Check-in of two new steps says 2 new steps (T9).
func TestCheckInCountsTwoNewSteps(t *testing.T) {
	_, _ = checkInRepo(t)
	got := capture(t, func() error {
		return cmdCheckIn(context.Background(), []string{"report.html", "--describe", "R/04_gof.R=goodness of fit", "--describe", "report.html=the report"})
	})
	if !strings.Contains(got, "Checked in report.html with 2 new steps · commit ") {
		t.Errorf("check-in of report.html: %q", got)
	}
}

// The reproduce answer counts one step in the singular (T9).
func TestReproLineCountsOneStep(t *testing.T) {
	if got := reproLine([]reproStep{{Result: "same"}}); !strings.HasPrefix(got, "1 of 1 step reproduced") {
		t.Errorf("one step: %q", got)
	}
}

// status names who kept an input as is by the key the checkout signs with, as check-in names it, also where
// the identity verb is off (the test repo's default), never by git's author name; a mark from before the key
// was recorded still names what it stored (comms on v0.5.40, T10).
func TestStatusNamesTheKeyThatKeptAnInputAsIs(t *testing.T) {
	r, eda1, eda2, run := selectRepo(t)
	t.Setenv("GIT_AUTHOR_NAME", "git-author")
	ctx := context.Background()
	c := openHere(t, r)
	if err := checkout(ctx, c, run, &opts{}); err != nil {
		t.Fatal(err)
	}
	if err := checkout(ctx, c, eda2, &opts{take: []string{"data/obs.csv"}}); err != nil {
		t.Fatal(err)
	}
	capture(t, func() error { return cmdSelect(ctx, []string{eda1, "--keep-as-is"}) })
	st, err := status(ctx, c, r.Root)
	if err != nil {
		t.Fatal(err)
	}
	line := "kept as is by " + testrepo.SessionID + "\n"
	if got := capture(t, func() error { printStatus(st); return nil }); !strings.Contains(got, line) {
		t.Errorf("status says %q, want a line ending %q", got, line)
	}
	ms, err := readMarks(r.Root)
	if err != nil || len(ms) != 1 || ms[0].Key != testrepo.SessionID {
		t.Fatalf("the mark: %+v %v, want the key %s", ms, err, testrepo.SessionID)
	}
	// a mark written before the key was recorded: its stored name
	b, err := os.ReadFile(marksPath(r.Root))
	if err != nil {
		t.Fatal(err)
	}
	var raw []map[string]any
	if err := json.Unmarshal(b, &raw); err != nil {
		t.Fatal(err)
	}
	delete(raw[0], "key")
	raw[0]["by"] = "an older name"
	if b, err = json.Marshal(raw); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(marksPath(r.Root), b, 0o644); err != nil {
		t.Fatal(err)
	}
	if st, err = status(ctx, c, r.Root); err != nil {
		t.Fatal(err)
	}
	if got := capture(t, func() error { printStatus(st); return nil }); !strings.Contains(got, "kept as is by an older name\n") {
		t.Errorf("an older mark: status says %q", got)
	}
}
