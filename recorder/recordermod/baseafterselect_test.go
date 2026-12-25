package recordermod

import (
	"context"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
)

var (
	edaCmd  = "Rscript R/eda.R"
	edaIns  = []string{"data/raw.csv", "R/eda.R"}
	edaOuts = []string{"data/obs.csv", "fig/ids.txt"}
)

// rerunEDA changes the script and writes other results, as the person's rerun does, and answers its based-on.
func rerunEDA(t *testing.T, r *testrepo.Repo, inputs []string) []basedOn {
	t.Helper()
	r.Write(t, "R/eda.R", "eda, mine\n")
	r.Write(t, "data/obs.csv", "obs, mine\n")
	r.Write(t, "fig/ids.txt", "ids, mine\n")
	return basedOnHere(t, r, edaCmd, inputs, edaOuts)
}

// base-on after a select of another version of the same step: the rerun is based on the step base-on was given,
// not on the selected version whose outputs lie here. Also when the only input it brought is the one changed.
func TestARerunIsBasedOnTheStepBaseOnWasGivenAlsoAfterASelect(t *testing.T) {
	for name, inputs := range map[string][]string{"an input unchanged": edaIns, "every input changed": {"R/eda.R"}} {
		t.Run(name, func(t *testing.T) {
			r, eda1, eda2, _ := selectRepo(t)
			capture(t, func() error { return cmdSelect(context.Background(), []string{eda2}) })
			capture(t, func() error { return cmdBaseOn(context.Background(), []string{eda1, "--take", "R/eda.R"}) })
			if got := rerunEDA(t, r, inputs); len(got) != 1 || got[0].ID != eda1 {
				t.Errorf("based on %+v, want EDA v1 %s (selected before: %s)", got, short(eda1), short(eda2))
			}
		})
	}
}

// The other order: what was brought last counts, a select or a check-out after the base-on.
func TestARerunIsBasedOnTheVersionBroughtAfterTheBaseOn(t *testing.T) {
	for name, bring := range map[string]func(id string) error{
		"select":   func(id string) error { return cmdSelect(context.Background(), []string{id}) },
		"checkout": func(id string) error { return cmdCheckout(context.Background(), []string{id, "--take", "R/eda.R"}) },
	} {
		t.Run(name, func(t *testing.T) {
			r, eda1, eda2, _ := selectRepo(t)
			capture(t, func() error { return cmdBaseOn(context.Background(), []string{eda1}) })
			capture(t, func() error { return bring(eda2) })
			if got := rerunEDA(t, r, edaIns); len(got) != 1 || got[0].ID != eda2 {
				t.Errorf("based on %+v, want EDA v2 %s", got, short(eda2))
			}
		})
	}
}

// Another step that only shares an input with the base-on's step is a rerun of its own version.
func TestARerunSharingAnInputWithTheBaseOnKeepsItsOwnVersion(t *testing.T) {
	r, eda1, _, run := selectRepo(t)
	capture(t, func() error { return cmdCheckout(context.Background(), []string{run}) })
	// the run's own inputs are data/obs.csv and models/run.mod; name the base-on's input among them too
	capture(t, func() error { return cmdBaseOn(context.Background(), []string{eda1}) })
	r.Write(t, "models/run.lst", "lst, mine\n")
	got := basedOnHere(t, r, "nmfe75 models/run.mod models/run.lst", []string{"data/raw.csv", "data/obs.csv", "models/run.mod"}, []string{"models/run.lst"})
	if len(got) != 1 || got[0].ID != run {
		t.Errorf("based on %+v, want the run %s", got, short(run))
	}
}
