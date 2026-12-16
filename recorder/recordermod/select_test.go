package recordermod

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
)

// selectRepo authors two versions of an EDA step (raw.csv, eda.R -> obs.csv, ids.txt) and a run made from EDA
// v1's obs.csv, every file located at a test server; the checkout then holds only the delivered raw.csv.
func selectRepo(t *testing.T) (r *testrepo.Repo, eda1, eda2, run string) {
	t.Helper()
	r = testrepo.New(t)
	r.Use(t)
	t.Chdir(r.Root)
	served := map[string]string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		if b, ok := served[q.URL.Path]; ok {
			w.Write([]byte(b))
			return
		}
		http.NotFound(w, q)
	}))
	t.Cleanup(srv.Close)
	pub := func(tag, cmd string, files map[string]string, ins, outs []string) string {
		t.Helper()
		var located []string
		for _, p := range append(append([]string{}, ins...), outs...) {
			r.Write(t, p, files[p])
			served["/"+tag+"/"+p] = files[p]
			located = append(located, p+"="+srv.URL+"/"+tag+"/"+p)
		}
		return author(t, r, ins, outs, cmd, located...)
	}
	edaIns, edaOuts := []string{"data/raw.csv", "R/eda.R"}, []string{"data/obs.csv", "fig/ids.txt"}
	eda1 = pub("eda1", "Rscript R/eda.R", map[string]string{"data/raw.csv": "raw\n", "R/eda.R": "eda v1\n", "data/obs.csv": "obs v1\n", "fig/ids.txt": "ids v1\n"}, edaIns, edaOuts)
	run = pub("run", "nmfe75 models/run.mod models/run.lst", map[string]string{"data/obs.csv": "obs v1\n", "models/run.mod": "run\n", "models/run.lst": "lst\n"},
		[]string{"data/obs.csv", "models/run.mod"}, []string{"models/run.lst"})
	eda2 = pub("eda2", "Rscript R/eda.R", map[string]string{"data/raw.csv": "raw\n", "R/eda.R": "eda v2\n", "data/obs.csv": "obs v2\n", "fig/ids.txt": "ids v2\n"}, edaIns, edaOuts)
	for _, p := range []string{"R/eda.R", "data/obs.csv", "fig/ids.txt", "models/run.mod", "models/run.lst"} {
		os.Remove(filepath.Join(r.Root, p))
	}
	r.Git(t, "add", "--", "data/raw.csv")
	r.Git(t, "-c", "user.name=user-b", "-c", "user.email=user-b@example.invalid", "commit", "-q", "-m", "delivered data", "--", "data/raw.csv")
	return r, eda1, eda2, run
}

func openHere(t *testing.T, r *testrepo.Repo) *cockpit.Cockpit {
	t.Helper()
	c, err := cockpit.Open(context.Background(), cockpit.Start{Dir: r.Root})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

func wantFiles(t *testing.T, r *testrepo.Repo, want map[string]string) {
	t.Helper()
	for p, w := range want {
		if b, err := os.ReadFile(filepath.Join(r.Root, p)); err != nil || string(b) != w {
			t.Errorf("%s = %q, %v; want %q", p, b, err, w)
		}
	}
}

// T22: select goes back to v1's bytes (script and outputs), the manifest names v1, and select v2 comes forward
// again; what the first check-out replaced is still what --remove puts back.
func TestSelectBringsBackAVersionAndForwardAgain(t *testing.T) {
	r, eda1, eda2, _ := selectRepo(t)
	ctx := context.Background()
	r.Write(t, "R/eda.R", "mine\n") // the person's own script, committed: the check-out takes it over
	r.Git(t, "add", "--", "R/eda.R")
	r.Git(t, "-c", "user.name=user-b", "-c", "user.email=user-b@example.invalid", "commit", "-q", "-m", "my eda.R", "--", "R/eda.R")
	c := openHere(t, r)
	if err := checkout(ctx, c, eda2, &opts{take: []string{"R/eda.R"}}); err != nil {
		t.Fatalf("checkout v2: %v", err)
	}
	out := capture(t, func() error { return cmdSelect(ctx, []string{eda1}) })
	wantFiles(t, r, map[string]string{"R/eda.R": "eda v1\n", "data/obs.csv": "obs v1\n", "fig/ids.txt": "ids v1\n"})
	if !strings.Contains(out, "selected "+eda1) {
		t.Errorf("select says:\n%s", out)
	}
	if msg := r.Git(t, "log", "-1", "--format=%B"); !strings.Contains(msg, "select: foton "+eda1) {
		t.Errorf("the select's commit: %q", msg)
	}
	es, _ := readManifest(r.Root)
	for _, e := range es {
		if e.Version != eda1 || len(e.By) != 1 || e.By[0] != eda1 {
			t.Errorf("manifest line %s: version %s by %v, want EDA v1", e.Path, short(e.Version), shorts(e.By))
		}
		if e.Path == "R/eda.R" && !strings.HasPrefix(e.Was, "sha256:") {
			t.Errorf("R/eda.R lost what the check-out replaced: was %q", e.Was)
		}
	}
	capture(t, func() error { return cmdSelect(ctx, []string{eda2}) })
	wantFiles(t, r, map[string]string{"R/eda.R": "eda v2\n", "data/obs.csv": "obs v2\n", "fig/ids.txt": "ids v2\n"})
	if err := remove(ctx, c, []string{eda2}); err != nil {
		t.Fatalf("checkout --remove v2: %v", err)
	}
	wantFiles(t, r, map[string]string{"R/eda.R": "mine\n", "data/raw.csv": "raw\n"})
	if _, err := os.Stat(filepath.Join(r.Root, "data/obs.csv")); err == nil {
		t.Error("data/obs.csv, which the check-out brought, is still here")
	}
	if left, _ := filepath.Glob(filepath.Join(wasDir(r.Root), "*")); len(left) > 0 {
		t.Errorf("copies of replaced files are left: %v", left)
	}
}

// A change nobody published is not replaced: publish first, nothing written.
func TestSelectRefusesOverAnUnpublishedChange(t *testing.T) {
	r, eda1, eda2, _ := selectRepo(t)
	ctx := context.Background()
	if err := checkout(ctx, openHere(t, r), eda2, &opts{}); err != nil {
		t.Fatal(err)
	}
	r.Write(t, "R/eda.R", "eda v2, edited\n")
	err := cmdSelect(ctx, []string{eda1})
	if err == nil || !strings.Contains(err.Error(), "publish first") || !strings.Contains(err.Error(), "R/eda.R") {
		t.Fatalf("select over an unpublished change: %v", err)
	}
	wantFiles(t, r, map[string]string{"R/eda.R": "eda v2, edited\n", "data/obs.csv": "obs v2\n"})
}

// T23: run was made from v1's obs.csv and the folder has v2; selecting v1 changes run's input: refused, naming run
// and the three choices; --rerun is not built; --keep-as-is writes and status marks run inputs changed.
func TestSelectStopsWhenALaterStepReadWhatItChanges(t *testing.T) {
	// who chose keep-as-is: the fixture's key has no name, so it is the git author; give the test its own, so
	// it does not depend on the machine's git config (a CI runner has none)
	t.Setenv("GIT_AUTHOR_NAME", "user-a")
	t.Setenv("GIT_AUTHOR_EMAIL", "user-a@example.invalid")
	r, eda1, eda2, run := selectRepo(t)
	ctx := context.Background()
	c := openHere(t, r)
	if err := checkout(ctx, c, run, &opts{}); err != nil {
		t.Fatalf("checkout run: %v", err)
	}
	if err := checkout(ctx, c, eda2, &opts{take: []string{"data/obs.csv"}}); err != nil {
		t.Fatalf("checkout v2: %v", err)
	}
	head := r.Git(t, "rev-parse", "HEAD")
	err := cmdSelect(ctx, []string{eda1})
	if err == nil {
		t.Fatal("select v1 went ahead over run's input")
	}
	for _, w := range []string{run, "nmfe75 models/run.mod", "data/obs.csv", "--rerun", "--with-matching", "--keep-as-is", "nothing was written"} {
		if !strings.Contains(err.Error(), w) {
			t.Errorf("the refusal does not say %q:\n%v", w, err)
		}
	}
	if err := cmdSelect(ctx, []string{eda1, "--rerun"}); err == nil || !strings.Contains(err.Error(), "not built yet") {
		t.Errorf("--rerun: %v", err)
	}
	if r.Git(t, "rev-parse", "HEAD") != head {
		t.Fatal("a refused select committed")
	}
	wantFiles(t, r, map[string]string{"data/obs.csv": "obs v2\n"})

	capture(t, func() error { return cmdSelect(ctx, []string{eda1, "--keep-as-is"}) })
	wantFiles(t, r, map[string]string{"data/obs.csv": "obs v1\n", "R/eda.R": "eda v1\n"})
	st, err := status(ctx, c, r.Root)
	if err != nil {
		t.Fatal(err)
	}
	var got *statusStep
	for i := range st.Steps {
		if st.Steps[i].Step == run {
			got = &st.Steps[i]
		}
	}
	if got == nil || got.State != "inputs changed" || len(got.KeptAsIs) != 1 || got.KeptAsIs[0].Path != "data/obs.csv" || got.KeptAsIs[0].Cause != eda1 || got.KeptAsIs[0].By == "" {
		t.Fatalf("status of run: %+v", got)
	}
	// a rerun replaces run's output: the mark goes
	r.Write(t, "models/run.lst", "lst, rerun\n")
	if st, _ := status(ctx, c, r.Root); strings.Contains(mustJSON(t, st), "keep-as-is") {
		t.Errorf("the mark stays after a rerun: %s", mustJSON(t, st))
	}
}

// --with-matching: a later step that read the bytes the select brings needs nothing; one with no version made
// from them refuses.
func TestSelectWithMatching(t *testing.T) {
	r, eda1, eda2, run := selectRepo(t)
	ctx := context.Background()
	c := openHere(t, r)
	if err := checkout(ctx, c, run, &opts{}); err != nil {
		t.Fatal(err)
	}
	if err := checkout(ctx, c, eda2, &opts{take: []string{"data/obs.csv"}}); err != nil {
		t.Fatal(err)
	}
	capture(t, func() error { return cmdSelect(ctx, []string{eda1, "--with-matching"}) })
	wantFiles(t, r, map[string]string{"data/obs.csv": "obs v1\n"})
	if ms, _ := readMarks(r.Root); len(ms) != 0 {
		t.Errorf("--with-matching marked: %+v", ms)
	}
	// back to v2: run has no version made from v2's obs.csv
	err := cmdSelect(ctx, []string{eda2, "--with-matching"})
	if err == nil || !strings.Contains(err.Error(), "no version made from") || !strings.Contains(err.Error(), short(run)) {
		t.Fatalf("--with-matching with no matching version: %v", err)
	}
	wantFiles(t, r, map[string]string{"data/obs.csv": "obs v1\n"})
}

// T32: with EDA put back, status names run's missing obs.csv, made by EDA, with the restore command; restore of
// the missing file brings it and EDA's other outputs.
func TestStatusAndRestoreOfAMissingFile(t *testing.T) {
	r, eda1, _, run := selectRepo(t)
	ctx := context.Background()
	c := openHere(t, r)
	if err := checkout(ctx, c, run, &opts{}); err != nil {
		t.Fatal(err)
	}
	if err := remove(ctx, c, []string{eda1}); err != nil {
		t.Fatal(err)
	}
	st, err := status(ctx, c, r.Root)
	if err != nil {
		t.Fatal(err)
	}
	if len(st.Missing) != 1 || st.Missing[0].Path != "data/obs.csv" || st.Missing[0].MadeBy != eda1 ||
		st.Missing[0].Restore != "cockpit recorder restore data/obs.csv" || len(st.Missing[0].ReadBy) != 1 || st.Missing[0].ReadBy[0] != run {
		t.Fatalf("status missing: %s", mustJSON(t, st))
	}
	if len(st.Steps) != 1 || st.Steps[0].State != "inputs missing" {
		t.Errorf("status steps: %s", mustJSON(t, st))
	}
	if a := restoreJSON(t, "data/obs.csv"); a.Step != eda1 || len(a.Bring) == 0 {
		t.Errorf("restore data/obs.csv --json: %+v", a)
	}
	if _, err := os.Stat(filepath.Join(r.Root, "data/obs.csv")); err == nil {
		t.Fatal("restore --json wrote the file")
	}
	out := capture(t, func() error { return cmdRestore(ctx, []string{"data/obs.csv"}) })
	wantFiles(t, r, map[string]string{"data/obs.csv": "obs v1\n", "fig/ids.txt": "ids v1\n", "R/eda.R": "eda v1\n"})
	if msg := r.Git(t, "log", "-1", "--format=%B"); !strings.Contains(msg, "restore: data/obs.csv with the step that made it, foton "+eda1) {
		t.Errorf("restore's commit %q; it said:\n%s", msg, out)
	}
	if st, _ := status(ctx, c, r.Root); len(st.Missing) != 0 {
		t.Errorf("still missing after restore: %s", mustJSON(t, st))
	}
	// a file no step here read offers nothing
	if out := capture(t, func() error { return cmdRestore(ctx, []string{"data/nowhere.csv"}) }); !strings.Contains(out, "nothing to restore") {
		t.Errorf("restore of an unknown file: %s", out)
	}
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
