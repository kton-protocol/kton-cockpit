package recordermod

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
)

func basedOnHere(t *testing.T, r *testrepo.Repo, cmd string, ins, outs []string) []basedOn {
	t.Helper()
	ctx := context.Background()
	c, err := cockpit.Open(ctx, cockpit.Start{Dir: r.Root})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	got, err := basedOnFor(ctx, c, r.Root, cmd, ins, outs)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func ids(bs []basedOn) []string {
	var out []string
	for _, b := range bs {
		out = append(out, b.ID)
	}
	return out
}

// K3 rule 1: `; based_on: run1` names the step that made run1's results as they are here.
func TestBasedOnLineNamesTheStepThatMadeTheRun(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	r.Write(t, "data/pk.csv", "id,dv\n1,2\n")
	r.Write(t, "models/run1.mod", "$PROBLEM run1\n")
	r.Write(t, "models/run1.lst", "run1\n")
	run1 := author(t, r, []string{"models/run1.mod", "data/pk.csv"}, []string{"models/run1.lst"}, "nmfe75 models/run1.mod models/run1.lst")
	r.Write(t, "models/run2.mod", "; based_on: run1\n$PROBLEM run2\n")
	r.Write(t, "models/run2.lst", "run2\n")
	got := basedOnHere(t, r, "nmfe75 models/run2.mod models/run2.lst", []string{"models/run2.mod", "data/pk.csv"}, []string{"models/run2.lst"})
	if len(got) != 1 || got[0].ID != run1 {
		t.Fatalf("based on %+v, want run1 %s alone", got, short(run1))
	}
}

// Rule 1 with run1 checked out: the check-out's version, while run1's results are as it brought them.
func TestBasedOnLineNamesTheCheckedOutVersion(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	r.Write(t, "models/run1.lst", "run1\n")
	imported := "sha256:" + repeat("1a", 32)
	h, _ := fileHash(filepath.Join(r.Root, "models/run1.lst"))
	if err := writeManifest(r.Root, []entry{{Path: "models/run1.lst", Step: imported, Version: imported, Hash: h, Call: "nmfe75 models/run1.mod models/run1.lst"}}); err != nil {
		t.Fatal(err)
	}
	r.Write(t, "models/run3.mod", ";based_on: run1.mod\n$PROBLEM run3\n")
	got := basedOnHere(t, r, "nmfe75 models/run3.mod models/run3.lst", []string{"models/run3.mod"}, []string{"models/run3.lst"})
	if len(got) != 1 || got[0].ID != imported {
		t.Fatalf("based on %+v, want the checked-out %s", got, short(imported))
	}
	r.Write(t, "models/run1.lst", "run1 rerun here\n") // changed since the check-out, and nobody published it
	if got := basedOnHere(t, r, "nmfe75 models/run3.mod models/run3.lst", []string{"models/run3.mod"}, []string{"models/run3.lst"}); len(got) != 0 {
		t.Errorf("run1 changed here and unpublished: based on %+v, want nothing", got)
	}
}

// K3 rule 2: a rerun of the same call over the same outputs rests on the earlier step (EDA v2 on v1); a step
// published once rests on nothing.
func TestARerunOfTheSameCallRestsOnTheEarlierStep(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	cmd := "sh R/03_eda.R"
	r.Write(t, "R/03_eda.R", "v1\n")
	r.Write(t, "figures/eda/n.txt", "5\n")
	if got := basedOnHere(t, r, cmd, []string{"R/03_eda.R"}, []string{"figures/eda/n.txt"}); len(got) != 0 {
		t.Fatalf("a first publish: based on %+v, want nothing", got)
	}
	v1 := author(t, r, []string{"R/03_eda.R"}, []string{"figures/eda/n.txt"}, cmd)
	r.Write(t, "figures/qc/qc.csv", "rows,5\n")
	author(t, r, []string{"R/03_eda.R"}, []string{"figures/qc/qc.csv"}, "sh R/02_qc.R") // another call: no version of it
	r.Write(t, "R/03_eda.R", "v2\n")
	r.Write(t, "figures/eda/n.txt", "4\n")
	got := basedOnHere(t, r, cmd, []string{"R/03_eda.R"}, []string{"figures/eda/n.txt"})
	if len(got) != 1 || got[0].ID != v1 {
		t.Fatalf("EDA v2 based on %+v, want EDA v1 %s", ids(got), short(v1))
	}
}

// Rule 2 after a check-out: a rerun of an imported run2 rests on the imported foton (T10), not on an earlier
// step of the same call here.
func TestARerunOfACheckedOutRunRestsOnTheImportedFoton(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	cmd := "nmfe75 models/run2.mod models/run2.lst"
	r.Write(t, "models/run2.mod", "$PROBLEM run2\n")
	r.Write(t, "models/run2.lst", "mine\n")
	author(t, r, []string{"models/run2.mod"}, []string{"models/run2.lst"}, cmd)
	imported := "sha256:" + repeat("2b", 32)
	if err := writeManifest(r.Root, []entry{{Path: "models/run2.lst", Step: imported, Version: imported, Hash: "sha256:" + repeat("00", 32), Call: cmd}}); err != nil {
		t.Fatal(err)
	}
	r.Write(t, "models/run2.lst", "rerun\n")
	got := basedOnHere(t, r, cmd, []string{"models/run2.mod"}, []string{"models/run2.lst"})
	if len(got) != 1 || got[0].ID != imported {
		t.Fatalf("the rerun based on %+v, want the imported %s alone", ids(got), short(imported))
	}
}

func repeat(s string, n int) string {
	out := ""
	for i := 0; i < n; i++ {
		out += s
	}
	return out
}

// Two steps made run1's results as they are here: the recorder picks neither and names both.
func TestTwoCandidatesForABasedOnRefuseNamingBoth(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	r.Write(t, "models/run1.mod", "$PROBLEM run1\n")
	r.Write(t, "models/run1.lst", "run1\n")
	a := author(t, r, []string{"models/run1.mod"}, []string{"models/run1.lst"}, "nmfe75 models/run1.mod models/run1.lst")
	b := author(t, r, []string{"models/run1.mod"}, []string{"models/run1.lst"}, "nmfe75 -background models/run1.mod models/run1.lst")
	r.Write(t, "models/run2.mod", "; based_on: run1\n")
	ctx := context.Background()
	c, err := cockpit.Open(ctx, cockpit.Start{Dir: r.Root})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_, err = basedOnFor(ctx, c, r.Root, "nmfe75 models/run2.mod models/run2.lst", []string{"models/run2.mod"}, []string{"models/run2.lst"})
	var ref *cockpit.Refusal
	if !errors.As(err, &ref) || ref.Code != "recorder.based-on.ambiguous" || !strings.Contains(ref.Reason, "--corpus "+a) || !strings.Contains(ref.Reason, "--corpus "+b) {
		t.Fatalf("two run1 versions: %v, want a refusal naming both", err)
	}
}

// Rule 1 across folders: a model in models/iiv/run3/ based on run2 finds models/run2 (T9).
func TestBasedOnLineFindsTheRunInAFolderAbove(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	r.Write(t, "models/run2.mod", "$PROBLEM run2\n")
	r.Write(t, "models/run2.lst", "run2\n")
	run2 := author(t, r, []string{"models/run2.mod"}, []string{"models/run2.lst"}, "nmfe75 models/run2.mod models/run2.lst")
	r.Write(t, "models/iiv/run3/run3.mod", "; based_on: run2\n$PROBLEM run3\n")
	got := basedOnHere(t, r, "nmfe75 models/iiv/run3/run3.mod models/iiv/run3/run3.lst", []string{"models/iiv/run3/run3.mod"}, []string{"models/iiv/run3/run3.lst"})
	if len(got) != 1 || got[0].ID != run2 {
		t.Fatalf("run3 based on %+v, want run2 %s", got, short(run2))
	}
}

// Rule 2 after --inputs-only: no output came with the check-out, but its inputs did, recorded with the call;
// the same call here reruns that step and rests on it, even with the same bytes (T6).
func TestARerunAfterAnInputsOnlyCheckOutRestsOnTheCheckedOutStep(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	cmd := "nmfe75 models/run2.mod models/run2.lst"
	r.Write(t, "models/run2.mod", "$PROBLEM run2\n")
	r.Write(t, "models/run2.lst", "ofv 2\n")
	imported := "sha256:" + repeat("3c", 32)
	h, _ := fileHash(filepath.Join(r.Root, "models/run2.mod"))
	if err := writeManifest(r.Root, []entry{{Path: "models/run2.mod", Step: imported, Version: imported, Hash: h, Call: cmd}}); err != nil {
		t.Fatal(err)
	}
	got := basedOnHere(t, r, cmd, []string{"models/run2.mod"}, []string{"models/run2.lst"})
	if len(got) != 1 || got[0].ID != imported || got[0].Rule != "rerun" {
		t.Fatalf("based on %+v, want the checked-out %s by rerun", got, short(imported))
	}
	if got := basedOnHere(t, r, "nmfe75 models/run2.mod models/other.lst", []string{"models/run2.mod"}, []string{"models/other.lst"}); len(got) != 0 {
		t.Errorf("another call reading the same input: based on %+v, want nothing", got)
	}
}

// Rule 1 with a folder per run (New run, PsN; the THEO-101 demo, 15.12.): model/pk/run5/run5.ctl based on run3
// finds model/pk/run3/run3.lst, the run's own folder beside its own.
func TestBasedOnLineFindsTheRunInItsOwnFolderBeside(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	r.Write(t, "model/pk/run3/run3.ctl", "$PROBLEM run3\n")
	r.Write(t, "model/pk/run3/run3.lst", "run3\n")
	run3 := author(t, r, []string{"model/pk/run3/run3.ctl"}, []string{"model/pk/run3/run3.lst"}, "nmfe75 model/pk/run3/run3.ctl model/pk/run3/run3.lst")
	r.Write(t, "model/pk/run5/run5.ctl", "; model:       run5\n; based_on:    run3\n$PROBLEM run5\n")
	got := basedOnHere(t, r, "nmfe75 model/pk/run5/run5.ctl model/pk/run5/run5.lst", []string{"model/pk/run5/run5.ctl"}, []string{"model/pk/run5/run5.lst"})
	if len(got) != 1 || got[0].ID != run3 {
		t.Fatalf("run5 based on %+v, want run3 %s", got, short(run3))
	}
}
