package recordermod

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
)

// orderRepo publishes steps whose files a test server serves, and leaves the checkout without the files.
type orderRepo struct {
	*testrepo.Repo
	srv    *httptest.Server
	served map[string]string
	n      int
}

func newOrderRepo(t *testing.T) *orderRepo {
	t.Helper()
	r := &orderRepo{Repo: testrepo.New(t), served: map[string]string{}}
	r.Use(t)
	t.Chdir(r.Root)
	r.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		if b, ok := r.served[q.URL.Path]; ok {
			w.Write([]byte(b))
			return
		}
		http.NotFound(w, q)
	}))
	t.Cleanup(r.srv.Close)
	return r
}

// pub publishes one step; ins and outs are path, content pairs. The files are gone again after it.
func (r *orderRepo) pub(t *testing.T, cmd string, ins, outs []string) string {
	t.Helper()
	r.n++
	tag := string(rune('a' + r.n))
	var in, out, located []string
	for i, fs := range [][]string{ins, outs} {
		for j := 0; j < len(fs); j += 2 {
			r.Write(t, fs[j], fs[j+1])
			r.served["/"+tag+"/"+fs[j]] = fs[j+1]
			located = append(located, fs[j]+"="+r.srv.URL+"/"+tag+"/"+fs[j])
			if i == 0 {
				in = append(in, fs[j])
			} else {
				out = append(out, fs[j])
			}
		}
	}
	id := author(t, r.Repo, in, out, cmd, located...)
	for _, p := range append(in, out...) {
		os.Remove(filepath.Join(r.Root, p))
	}
	return id
}

func do(t *testing.T, f func(context.Context, []string) error, args ...string) {
	t.Helper()
	capture(t, func() error { return f(context.Background(), args) })
}

func wantBase(t *testing.T, r *testrepo.Repo, got []basedOn, id string) {
	t.Helper()
	if len(got) != 1 || got[0].ID != id {
		b, _ := os.ReadFile(manifestPath(r.Root))
		t.Errorf("based on %+v, want %s\n%s", got, short(id), b)
	}
}

// What was brought last counts, in every order of commands: v1 and v2 are versions of one step; both, and qc,
// read data/raw.csv, which another step made (kton-review on #1001).
func TestWhatWasBroughtLastIsTheBaseInEveryOrder(t *testing.T) {
	take := []string{"--take", "R/eda.R"}
	for _, c := range []struct {
		name string
		acts func(t *testing.T, v1, v2, qc string)
		want string
	}{
		{"select v2, base-on v1", func(t *testing.T, v1, v2, qc string) {}, "v1"},
		{"then base-on another step sharing an input", func(t *testing.T, v1, v2, qc string) { do(t, cmdBaseOn, qc) }, "v1"},
		{"then checkout another step sharing an input", func(t *testing.T, v1, v2, qc string) { do(t, cmdCheckout, qc) }, "v1"},
		{"then restore v2", func(t *testing.T, v1, v2, qc string) { do(t, cmdRestore, append([]string{v2}, take...)...) }, "v2"},
		{"then checkout v2 --inputs-only", func(t *testing.T, v1, v2, qc string) {
			do(t, cmdCheckout, append([]string{v2, "--inputs-only"}, take...)...)
		}, "v2"},
		{"then checkout v2", func(t *testing.T, v1, v2, qc string) { do(t, cmdCheckout, append([]string{v2}, take...)...) }, "v2"},
		{"then select v2", func(t *testing.T, v1, v2, qc string) { do(t, cmdSelect, v2) }, "v2"},
		{"then base-on v2", func(t *testing.T, v1, v2, qc string) { do(t, cmdBaseOn, append([]string{v2}, take...)...) }, "v2"},
		{"then checkout --remove v1", func(t *testing.T, v1, v2, qc string) { do(t, cmdCheckout, "--remove", v1) }, "v2"},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newOrderRepo(t)
			r.pub(t, "Rscript R/derive.R", []string{"R/derive.R", "derive\n"}, []string{"data/raw.csv", "raw\n"})
			v1 := r.pub(t, edaCmd, []string{"data/raw.csv", "raw\n", "R/eda.R", "eda v1\n"}, []string{"data/obs.csv", "obs v1\n", "fig/ids.txt", "ids v1\n"})
			v2 := r.pub(t, edaCmd, []string{"data/raw.csv", "raw\n", "R/eda.R", "eda v2\n"}, []string{"data/obs.csv", "obs v2\n", "fig/ids.txt", "ids v2\n"})
			qc := r.pub(t, "Rscript R/qc.R", []string{"data/raw.csv", "raw\n", "R/qc.R", "qc\n"}, []string{"fig/qc.txt", "qc out\n"})
			do(t, cmdSelect, v2)
			do(t, cmdBaseOn, append([]string{v1}, take...)...)
			c.acts(t, v1, v2, qc)
			wantBase(t, r.Repo, rerunEDA(t, r.Repo, edaIns), map[string]string{"v1": v1, "v2": v2}[c.want])
		})
	}
}

// base-on v1, then check-out v2: the base mark stays on the shared input, the later check-out counts.
func TestACheckOutAfterABaseOnCountsThoughTheMarkStays(t *testing.T) {
	r := newOrderRepo(t)
	r.pub(t, "Rscript R/derive.R", []string{"R/derive.R", "derive\n"}, []string{"data/raw.csv", "raw\n"})
	v1 := r.pub(t, edaCmd, []string{"data/raw.csv", "raw\n", "R/eda.R", "eda v1\n"}, []string{"data/obs.csv", "obs v1\n", "fig/ids.txt", "ids v1\n"})
	v2 := r.pub(t, edaCmd, []string{"data/raw.csv", "raw\n", "R/eda.R", "eda v2\n"}, []string{"data/obs.csv", "obs v2\n", "fig/ids.txt", "ids v2\n"})
	do(t, cmdBaseOn, v1)
	do(t, cmdCheckout, v2, "--take", "R/eda.R")
	wantBase(t, r.Repo, rerunEDA(t, r.Repo, edaIns), v2)
}

// The versions differ only in an input another step made: a restore of v2 brings that input alone, no line of it
// names v2, and still v2 was brought last. Kept as it was (--keep), v1's input stays and so does the base.
func TestARestoreOfOnlyAnotherStepsFileCounts(t *testing.T) {
	for how, want := range map[string]string{"--take": "v2", "--keep": "v1"} {
		t.Run(how, func(t *testing.T) {
			r := newOrderRepo(t)
			r.pub(t, "Rscript R/derive.R 1", []string{"R/derive.R", "derive\n"}, []string{"data/raw.csv", "raw 1\n"})
			r.pub(t, "Rscript R/derive.R 2", []string{"R/derive.R", "derive\n"}, []string{"data/raw.csv", "raw 2\n"})
			outs := func(v string) []string { return []string{"data/obs.csv", "obs " + v, "fig/ids.txt", "ids " + v} }
			v1 := r.pub(t, edaCmd, []string{"data/raw.csv", "raw 1\n", "R/eda.R", "eda\n"}, outs("v1\n"))
			v2 := r.pub(t, edaCmd, []string{"data/raw.csv", "raw 2\n", "R/eda.R", "eda\n"}, outs("v2\n"))
			do(t, cmdSelect, v2)
			do(t, cmdBaseOn, v1, "--take", "data/raw.csv")
			do(t, cmdRestore, v2, how, "data/raw.csv")
			wantBase(t, r.Repo, rerunEDA(t, r.Repo, edaIns), map[string]string{"v1": v1, "v2": v2}[want])
		})
	}
}

// The base's step is the run changed when it ran the same command or wrote one of the outputs; one is enough.
func TestTheBaseIsThisRunByCommandOrByOutput(t *testing.T) {
	for name, v1step := range map[string][2]string{
		"same command, another output": {edaCmd, "data/other.csv"},
		"other arguments, same output": {edaCmd + " --all", "data/obs.csv"},
	} {
		t.Run(name, func(t *testing.T) {
			r := newOrderRepo(t)
			v1 := r.pub(t, v1step[0], []string{"data/raw.csv", "raw\n", "R/eda.R", "eda v1\n"}, []string{v1step[1], "v1\n"})
			v2 := r.pub(t, edaCmd, []string{"data/raw.csv", "raw\n", "R/eda.R", "eda v2\n"}, []string{"data/obs.csv", "obs v2\n", "fig/ids.txt", "ids v2\n"})
			do(t, cmdSelect, v2)
			do(t, cmdBaseOn, v1, "--take", "R/eda.R")
			wantBase(t, r.Repo, rerunEDA(t, r.Repo, edaIns), v1)
		})
	}
}

// After select and base-on, a second rerun rests on the first one published here, not again on the base.
func TestASecondRerunAfterSelectAndBaseOnIsBasedOnTheFirst(t *testing.T) {
	r, eda1, eda2, _ := selectRepo(t)
	do(t, cmdSelect, eda2)
	do(t, cmdBaseOn, eda1, "--take", "R/eda.R")
	r.Write(t, "R/eda.R", "eda, first\n")
	r.Write(t, "data/obs.csv", "obs, first\n")
	r.Write(t, "fig/ids.txt", "ids, first\n")
	first := author(t, r, edaIns, edaOuts, edaCmd)
	wantBase(t, r, rerunEDA(t, r, edaIns), first)
}

// A check-out of v2 that keeps v1's script and takes only v2's data does not make the run one of v2: the lines it
// writes name another step, and its own files were kept.
func TestACheckOutThatKeepsTheBasesScriptLeavesTheBase(t *testing.T) {
	r := newOrderRepo(t)
	r.pub(t, "Rscript R/derive.R 1", []string{"R/derive.R", "derive\n"}, []string{"data/raw.csv", "raw 1\n"})
	r.pub(t, "Rscript R/derive.R 2", []string{"R/derive.R", "derive\n"}, []string{"data/raw.csv", "raw 2\n"})
	v1 := r.pub(t, edaCmd, []string{"data/raw.csv", "raw 1\n", "R/eda.R", "eda v1\n"}, []string{"data/obs.csv", "obs v1\n", "fig/ids.txt", "ids v1\n"})
	v2 := r.pub(t, edaCmd, []string{"data/raw.csv", "raw 2\n", "R/eda.R", "eda v2\n"}, []string{"data/obs.csv", "obs v2\n", "fig/ids.txt", "ids v2\n"})
	do(t, cmdSelect, v2)
	do(t, cmdBaseOn, v1, "--take", "R/eda.R", "--take", "data/raw.csv")
	do(t, cmdCheckout, v2, "--inputs-only", "--keep", "R/eda.R", "--take", "data/raw.csv")
	wantBase(t, r.Repo, rerunEDA(t, r.Repo, edaIns), v1)
}

// The base's only input is brought again by a check-out of another step: the mark keeps the act of its base-on.
func TestABaseMarkKeepsItsActUnderALaterCheckOut(t *testing.T) {
	r := newOrderRepo(t)
	r.pub(t, "Rscript R/derive.R", []string{"R/derive.R", "derive\n"}, []string{"data/raw.csv", "raw\n"})
	v1 := r.pub(t, edaCmd, []string{"data/raw.csv", "raw\n"}, []string{"data/obs.csv", "obs v1\n", "fig/ids.txt", "ids v1\n"})
	v2 := r.pub(t, edaCmd, []string{"data/raw.csv", "raw\n"}, []string{"data/obs.csv", "obs v2\n", "fig/ids.txt", "ids v2\n"})
	qc := r.pub(t, "Rscript R/qc.R", []string{"data/raw.csv", "raw\n", "R/qc.R", "qc\n"}, []string{"fig/qc.txt", "qc out\n"})
	do(t, cmdSelect, v2)
	do(t, cmdBaseOn, v1)
	do(t, cmdCheckout, qc)
	wantBase(t, r.Repo, rerunEDA(t, r.Repo, []string{"data/raw.csv"}), v1)
}

// Of two base-ons of versions of the run whose marks both stand, the newer counts, also when the list names the
// older first (it is sorted by path).
func TestOfTwoBaseOnsTheNewerIsTheBase(t *testing.T) {
	r := newOrderRepo(t)
	outs := func(v string) []string { return []string{"data/obs.csv", "obs " + v, "fig/ids.txt", "ids " + v} }
	v1 := r.pub(t, edaCmd, []string{"A/extra.csv", "extra\n", "R/eda.R", "eda v1\n"}, outs("v1\n"))
	v2 := r.pub(t, edaCmd, []string{"R/eda.R", "eda v2\n"}, outs("v2\n"))
	v3 := r.pub(t, edaCmd, []string{"R/eda.R", "eda v3\n"}, outs("v3\n"))
	do(t, cmdSelect, v2)
	do(t, cmdBaseOn, v1, "--take", "R/eda.R")
	do(t, cmdBaseOn, v3, "--take", "R/eda.R")
	wantBase(t, r.Repo, rerunEDA(t, r.Repo, []string{"A/extra.csv", "R/eda.R"}), v3)
}

// A restore or a check-out --inputs-only after the version of the run checked out here brings another version's
// inputs and leaves the outputs' lines: it was brought last, so it is the base, with no base-on at all.
func TestInputsBroughtAfterACheckOutAreTheBase(t *testing.T) {
	for _, first := range []string{"select", "checkout"} {
		for _, then := range []string{"restore", "inputs-only"} {
			for _, last := range []string{"", "qc"} {
				t.Run(first+", "+then+" "+last, func(t *testing.T) {
					r := newOrderRepo(t)
					r.pub(t, "Rscript R/derive.R", []string{"R/derive.R", "derive\n"}, []string{"data/raw.csv", "raw\n"})
					v1 := r.pub(t, edaCmd, []string{"data/raw.csv", "raw\n", "R/eda.R", "eda v1\n"}, []string{"data/obs.csv", "obs v1\n", "fig/ids.txt", "ids v1\n"})
					v2 := r.pub(t, edaCmd, []string{"data/raw.csv", "raw\n", "R/eda.R", "eda v2\n"}, []string{"data/obs.csv", "obs v2\n", "fig/ids.txt", "ids v2\n"})
					qc := r.pub(t, "Rscript R/qc.R", []string{"data/raw.csv", "raw\n", "R/qc.R", "qc\n"}, []string{"fig/qc.txt", "qc out\n"})
					do(t, map[string]func(context.Context, []string) error{"select": cmdSelect, "checkout": cmdCheckout}[first], v2)
					if then == "restore" {
						do(t, cmdRestore, v1, "--take", "R/eda.R")
					} else {
						do(t, cmdCheckout, v1, "--inputs-only", "--take", "R/eda.R")
					}
					if last == "qc" {
						do(t, cmdCheckout, qc)
					}
					wantBase(t, r.Repo, rerunEDA(t, r.Repo, edaIns), v1)
				})
			}
		}
	}
}

// The versions differ only in an input another step made; the restore's line names v1 by its act alone.
func TestARestoreOfOnlyAnotherStepsFileCountsWithoutABaseOn(t *testing.T) {
	r := newOrderRepo(t)
	r.pub(t, "Rscript R/derive.R 1", []string{"R/derive.R", "derive\n"}, []string{"data/raw.csv", "raw 1\n"})
	r.pub(t, "Rscript R/derive.R 2", []string{"R/derive.R", "derive\n"}, []string{"data/raw.csv", "raw 2\n"})
	v1 := r.pub(t, edaCmd, []string{"data/raw.csv", "raw 1\n", "R/eda.R", "eda\n"}, []string{"data/obs.csv", "obs v1\n", "fig/ids.txt", "ids v1\n"})
	v2 := r.pub(t, edaCmd, []string{"data/raw.csv", "raw 2\n", "R/eda.R", "eda\n"}, []string{"data/obs.csv", "obs v2\n", "fig/ids.txt", "ids v2\n"})
	do(t, cmdSelect, v2)
	do(t, cmdRestore, v1, "--take", "data/raw.csv")
	wantBase(t, r.Repo, rerunEDA(t, r.Repo, edaIns), v1)
}

// A later step's check-out brings the version of the run it read from. That version was brought last, also when it
// wrote another output than the version selected before, whose own output's line stays.
func TestAVersionBroughtForALaterStepIsTheBase(t *testing.T) {
	r := newOrderRepo(t)
	v1 := r.pub(t, edaCmd, []string{"R/eda.R", "eda v1\n"}, []string{"fig/ids.txt", "ids v1\n"})
	v2 := r.pub(t, edaCmd, []string{"R/eda.R", "eda v2\n"}, []string{"data/obs.csv", "obs v2\n"})
	report := r.pub(t, "Rscript R/report.R", []string{"fig/ids.txt", "ids v1\n", "R/report.R", "report\n"}, []string{"report.txt", "done\n"})
	do(t, cmdSelect, v2)
	do(t, cmdCheckout, report, "--take", "R/eda.R")
	wantBase(t, r.Repo, rerunEDA(t, r.Repo, []string{"R/eda.R"}), v1)
}

// The line shown before signing names the act that gave the base: a base-on is not called a check-out.
func TestABaseOnAfterASelectIsNamedAsOneBeforeSigning(t *testing.T) {
	r, eda1, eda2, _ := selectRepo(t)
	do(t, cmdSelect, eda2)
	do(t, cmdBaseOn, eda1, "--take", "R/eda.R")
	got := rerunEDA(t, r, edaIns)
	wantBase(t, r, got, eda1)
	if len(got) == 1 && !strings.Contains(got[0].Says, "the step base-on named") {
		t.Errorf("says %q", got[0].Says)
	}
}
