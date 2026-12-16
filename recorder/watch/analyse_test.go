package watch

import (
	"bytes"
	"context"
	"encoding/json"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/kton-protocol/kton-cockpit/cockpit/toolcall"
)

// fixtureRepo copies testdata/analysers/<name>/<sub> to a new repository (a cockpit one) and gives every
// file the same modification time, an hour ago; git does not keep them.
func fixtureRepo(t *testing.T, from string) (string, time.Time) {
	t.Helper()
	repo := t.TempDir()
	at := time.Now().Add(-time.Hour).Truncate(time.Second)
	err := filepath.WalkDir(from, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		r, _ := filepath.Rel(from, p)
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		dst := filepath.Join(repo, r)
		os.MkdirAll(filepath.Dir(dst), 0o755)
		if err := os.WriteFile(dst, b, 0o644); err != nil {
			return err
		}
		return os.Chtimes(dst, at, at)
	})
	if err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Join(repo, ".kton"), 0o755)
	os.WriteFile(filepath.Join(repo, ".kton", "cockpit.config.json"), []byte("{}"), 0o644)
	return repo, at
}

// fixtureTasks reads recorded tasks from testdata, $REPO standing for the repository.
func fixtureTasks(t *testing.T, file, repo string) []*Task {
	t.Helper()
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var ts []*Task
	if err := json.Unmarshal(bytes.ReplaceAll(b, []byte("$REPO"), []byte(repo)), &ts); err != nil {
		t.Fatal(err)
	}
	return ts
}

func touch(t *testing.T, p string, at time.Time) {
	t.Helper()
	if err := os.Chtimes(p, at, at); err != nil {
		t.Fatal(err)
	}
}

func proposalFor(ps []HeuristicProposal, output string) *HeuristicProposal {
	for i := range ps {
		for _, o := range ps[i].Outputs {
			if o == output {
				return &ps[i]
			}
		}
	}
	return nil
}

func TestAnalysers_TheRegistryIsWhatDoctorCounts(t *testing.T) {
	var names []string
	for _, a := range Analysers() {
		names = append(names, a.Name()+"="+a.Language())
		if AnalyserNamed(a.Name()) != a || !heuristicName.MatchString(a.Name()) || !DeclaredForm.MatchString("heuristic:"+a.Name()) {
			t.Errorf("%s: not found by name, or not a name publish takes as declared=heuristic:<name>", a.Name())
		}
	}
	if strings.Join(names, " ") != "nonmem=NONMEM r=R quarto=Quarto" {
		t.Fatalf("analysers %v (owner's order: NONMEM, R, Quarto)", names)
	}
	if !reflect.DeepEqual(AnalyserLanguages(), map[string]bool{"NONMEM": true, "R": true, "Quarto": true}) {
		t.Fatalf("languages %v", AnalyserLanguages())
	}
	for f, want := range map[string]string{"models/run1.ctl": "nonmem", "run2.MOD": "nonmem", "R/clean.R": "r", "x.r": "r",
		"report.qmd": "quarto", "notes.Rmd": "quarto", "data/pk.csv": "", "run1.lst": ""} {
		got := ""
		if a := AnalyserFor(f); a != nil {
			got = a.Name()
		}
		if got != want {
			t.Errorf("%s is recognised by %q, want %q (an .Rmd is a document, not an R script)", f, got, want)
		}
	}
	if AnalyserNamed("sas") != nil {
		t.Fatal("an analyser that does not exist")
	}
}

// A NONMEM run folder: run1 with $DATA, $INCLUDE, two tables (one FILE= on a record's second line) and an
// MSFO file; run2 based on run1 with a quoted $DATA path but a listing older than it; run3's dataset is gone;
// run4 never ran.
func TestAnalyser_NONMEM(t *testing.T) {
	repo, at := fixtureRepo(t, "testdata/analysers/nonmem")
	later := at.Add(10 * time.Minute)
	for _, f := range []string{"run1.lst", "run1.ext", "run1.phi", "run1.cov", "run1.xml", "sdtab1", "patab1", "run1.msf", "run3.lst"} {
		touch(t, filepath.Join(repo, "models", f), later)
	}
	// nmfe's work files, written by the same run (a real run folder, NONMEM 7.5): never outputs
	scratch := []string{"INTER", "LINK.LNK", "LINKC.LNK", "PRSIZES.f90", "compile.lnk", "gfortran.txt", "nmprd4p.mod",
		"FDATA", "FCON", "FSIZES", "FSTREAM", "FREPORT", "fort.2002", "tempzzzz1", "temporaryfile.xml"}
	for _, f := range scratch {
		touch(t, filepath.Join(repo, "models", f), later)
	}
	touch(t, filepath.Join(repo, "models", "run2.lst"), at.Add(-time.Hour)) // from an earlier version of run2.mod
	touch(t, filepath.Join(repo, "models", "run1.coi"), at.Add(-time.Hour)) // left by an earlier run1
	ps, err := RunAnalyser(context.Background(), nonmemAnalyser{}, repo, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(ps) != 3 {
		t.Fatalf("%d proposals, want run1, run2 (refused), run3 (refused): %+v", len(ps), ps)
	}
	r1 := ps[0]
	if r1.Refused != "" {
		t.Fatalf("run1 refused: %s", r1.Refused)
	}
	if want := []string{"models/run1.ctl", "data/pk.csv", "models/common.inc"}; !reflect.DeepEqual(r1.Inputs, want) {
		t.Errorf("run1 inputs %v, want %v", r1.Inputs, want)
	}
	if want := []string{"models/run1.lst", "models/run1.ext", "models/run1.phi", "models/run1.cov", "models/run1.xml",
		"models/run1.msf", "models/sdtab1", "models/patab1"}; !reflect.DeepEqual(r1.Outputs, want) {
		t.Errorf("run1 outputs %v, want %v", r1.Outputs, want)
	}
	for _, f := range scratch {
		if proposalFor(ps, "models/"+f) != nil || strings.Contains(strings.Join(r1.Inputs, " "), f) {
			t.Errorf("nmfe's work file %s is in a proposal", f)
		}
	}
	if r1.Cmd != "cd models && nmfe75 run1.ctl run1.lst" || len(r1.BasedOn) != 0 {
		t.Errorf("run1 cmd %q based_on %v", r1.Cmd, r1.BasedOn)
	}
	// the inputs are exactly what the asif tool shim's collector says the call reads: one reader of $DATA,
	// $MSFI and $INCLUDE, not another
	if c, err := toolcall.Collect("nonmem", repo, "models", []string{"run1.ctl"}); err != nil || !reflect.DeepEqual(c, r1.Inputs) {
		t.Errorf("collector says %v (%v)", c, err)
	}
	r2 := ps[1]
	if !strings.Contains(r2.Refused, "run2.lst is older than run2.mod") {
		t.Errorf("run2: %+v", r2)
	}
	if r3 := ps[2]; !strings.Contains(r3.Refused, "missing.csv") || r3.Outputs[0] != "models/run3.lst" {
		t.Errorf("run3: %+v", r3)
	}
	// rerun run2: now it is proposed, its quoted $DATA found, based on run1 as its header says
	touch(t, filepath.Join(repo, "models", "run2.lst"), later)
	ps, _ = RunAnalyser(context.Background(), nonmemAnalyser{}, repo, nil)
	r2 = ps[1]
	if r2.Refused != "" || !reflect.DeepEqual(r2.Inputs, []string{"models/run2.mod", "data/pk.csv", "models/common.inc"}) ||
		!reflect.DeepEqual(r2.Outputs, []string{"models/run2.lst"}) || !reflect.DeepEqual(r2.BasedOn, []string{"run1"}) ||
		!strings.Contains(r2.Note, "based on run1") {
		t.Errorf("run2 rerun: %+v", r2)
	}
	if r2.Cmd != "cd models && nmfe75 run2.mod run2.lst" {
		t.Errorf("run2 cmd %q (no version in its listing: nmfe75)", r2.Cmd)
	}
}

func TestBasedOnNames(t *testing.T) {
	p := filepath.Join(t.TempDir(), "run5.ctl")
	os.WriteFile(p, []byte("; based_on: run3.ctl\n;based_on:run4\n$PROBLEM x\n; based_on run9 (no colon)\n"), 0o644)
	if got := BasedOnNames(p); !reflect.DeepEqual(got, []string{"run3", "run4"}) {
		t.Fatalf("based_on %v", got)
	}
	if BasedOnNames(filepath.Join(t.TempDir(), "nope.ctl")) != nil {
		t.Fatal("a file that is not there names no run")
	}
}

// An Rscript session (with a source() chain), a script source()d in the console that used a variable of an
// earlier command, an Rscript run in a subfolder, a script that wrote nothing, and a Quarto render, which is
// not the R analyser's.
func TestAnalyser_R(t *testing.T) {
	repo, _ := fixtureRepo(t, "testdata/analysers/r/repo")
	tasks := fixtureTasks(t, "testdata/analysers/r/tasks.json", repo)
	ps, err := RunAnalyser(context.Background(), rAnalyser{}, repo, tasks)
	if err != nil {
		t.Fatal(err)
	}
	if len(ps) != 3 {
		t.Fatalf("%d proposals, want clean.R, plot.R, eda.R: %+v", len(ps), ps)
	}
	for _, p := range ps {
		if p.Refused != "" {
			t.Fatalf("refused: %+v", p)
		}
	}
	c := ps[0]
	if !reflect.DeepEqual(c.Inputs, []string{"R/clean.R", "R/helpers.R", "data/raw.csv"}) || !reflect.DeepEqual(c.Outputs, []string{"data/clean.csv"}) ||
		c.Cmd != "Rscript R/clean.R" || !strings.Contains(c.Note, "Rscript session") || !strings.Contains(c.Note, "sources R/helpers.R") {
		t.Errorf("clean.R (a rewritten scratch file, a temp file and a file gone since are left out): %+v", c)
	}
	p := ps[1]
	if !reflect.DeepEqual(p.Inputs, []string{"R/plot.R", "R/helpers.R", "data/clean.csv"}) || !reflect.DeepEqual(p.Outputs, []string{"out/fig.png"}) ||
		p.Cmd != "Rscript R/plot.R" || !strings.Contains(p.Note, "console") || !strings.Contains(p.Note, "(cfg)") {
		t.Errorf("plot.R: %+v", p)
	}
	e := ps[2]
	if !reflect.DeepEqual(e.Inputs, []string{"analysis/eda.R", "data/clean.csv"}) || !reflect.DeepEqual(e.Outputs, []string{"out/eda.csv"}) ||
		e.Cmd != "cd analysis && Rscript eda.R" {
		t.Errorf("eda.R, run in its folder: %+v", e)
	}
	if proposalFor(ps, "report.html") != nil {
		t.Error("the render is the Quarto analyser's")
	}
	// nothing recorded: nothing proposed
	if ps, _ := RunAnalyser(context.Background(), rAnalyser{}, repo, nil); len(ps) != 0 {
		t.Errorf("without a recording: %+v", ps)
	}
}

// A `quarto render` of a qmd with an include, a bibliography and _quarto.yml, from a shell; an Rmd with a
// child document rendered with rmarkdown::render in the console; a render that left nothing; one of a document
// the command never read.
func TestAnalyser_Quarto(t *testing.T) {
	repo, _ := fixtureRepo(t, "testdata/analysers/quarto/repo")
	tasks := fixtureTasks(t, "testdata/analysers/quarto/tasks.json", repo)
	ps, err := RunAnalyser(context.Background(), quartoAnalyser{}, repo, tasks)
	if err != nil {
		t.Fatal(err)
	}
	if len(ps) != 2 {
		t.Fatalf("%d proposals, want report.qmd and notes.Rmd: %+v", len(ps), ps)
	}
	q := ps[0]
	if q.Refused != "" || q.Cmd != "quarto render report.qmd" ||
		!reflect.DeepEqual(q.Inputs, []string{"report.qmd", "_quarto.yml", "_methods.qmd", "refs.bib", "data/clean.csv"}) ||
		!reflect.DeepEqual(q.Outputs, []string{"report.html", "report.pdf", "report_files/figure-html/p1.png"}) {
		t.Errorf("report.qmd (its .knit.md, the .tex it removed and .quarto/ are left out): %+v", q)
	}
	n := ps[1]
	if n.Refused != "" || n.Cmd != `Rscript -e 'rmarkdown::render("docs/notes.Rmd")'` ||
		!reflect.DeepEqual(n.Inputs, []string{"docs/notes.Rmd", "docs/child.Rmd"}) || !reflect.DeepEqual(n.Outputs, []string{"docs/notes.html"}) {
		t.Errorf("notes.Rmd: %+v", n)
	}
	// the R analyser leaves these commands alone
	if ps, _ := RunAnalyser(context.Background(), rAnalyser{}, repo, tasks); len(ps) != 0 {
		t.Errorf("R proposed a render: %+v", ps)
	}
}

// ktonwatch: the analysers are listed with the registered scripts, run by name like one (no script store
// needed), and their names cannot be taken by a script; a script keeps working beside them.
func TestAPI_AnalysersRunLikeHeuristics(t *testing.T) {
	repo, at := fixtureRepo(t, "testdata/analysers/nonmem")
	for _, f := range []string{"run1.lst", "run1.ext"} {
		touch(t, filepath.Join(repo, "models", f), at.Add(time.Minute))
	}
	sv := &Service{Dir: t.TempDir(), Idle: time.Hour, NewClassifier: func() *Classifier { return &Classifier{} }}
	sv.Poll(time.Now())
	srv := httptest.NewServer(sv.Handler())
	defer srv.Close()
	send := func(method, path string, body any, v any) int {
		b, _ := json.Marshal(body)
		req, _ := http.NewRequest(method, srv.URL+path, bytes.NewReader(b))
		r, err := srv.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer r.Body.Close()
		if v != nil {
			json.NewDecoder(r.Body).Decode(v)
		}
		return r.StatusCode
	}
	var list map[string]string
	if send("GET", "/api/heuristics", nil, &list); list["nonmem"] != "built-in analyser (NONMEM)" || list["r"] == "" || list["quarto"] == "" {
		t.Fatalf("list %v", list)
	}
	var ps []HeuristicProposal
	if code := send("POST", "/api/heuristics/run", map[string]string{"project": repo, "name": "nonmem"}, &ps); code != 200 || len(ps) == 0 {
		t.Fatalf("run: %d %+v", code, ps)
	}
	if r1 := proposalFor(ps, "models/run1.lst"); r1 == nil || r1.Refused != "" || len(r1.Inputs) != 3 {
		t.Fatalf("run1 %+v", r1)
	}
	if code := send("POST", "/api/heuristics/run", map[string]string{"project": repo, "name": "sas"}, nil); code != 400 {
		t.Fatalf("an unknown name: %d", code)
	}
	h := OpenHeuristics(t.TempDir())
	script := filepath.Join(t.TempDir(), "nm")
	os.WriteFile(script, []byte("#!/bin/sh\necho '[]'\n"), 0o755)
	if h.Register("nonmem", script) == nil {
		t.Fatal("a script took a built-in analyser's name")
	}
	if err := h.Register("nonmem-runs", script); err != nil {
		t.Fatal(err)
	}
	sv.Heuristics = h
	if send("GET", "/api/heuristics", nil, &list); list["nonmem-runs"] != script || list["nonmem"] == "" {
		t.Fatalf("list with a script %v", list)
	}
	if code := send("POST", "/api/heuristics/run", map[string]string{"project": repo, "name": "nonmem-runs"}, &ps); code != 200 || len(ps) != 0 {
		t.Fatalf("the script: %d %+v", code, ps)
	}
}

// The R analyser reads what ktonwatch recorded: an Rscript session from its log, through Service.Propose.
func TestPropose_RFromARecordedSession(t *testing.T) {
	repo, _ := fixtureRepo(t, "testdata/analysers/r/repo")
	dir := t.TempDir()
	b := (&logb{}).
		ev(10, "exec", "q", repo, "Rscript R/clean.R").
		ev(10, "open", "r", filepath.Join(repo, "R/clean.R"), "sha256=c1").
		ev(10, "open", "r", filepath.Join(repo, "data/raw.csv"), "sha256=r1").
		ev(10, "open", "w", filepath.Join(repo, "data/clean.csv"), "new=1").
		ev(10, "closew", "w", filepath.Join(repo, "data/clean.csv"), "sha256=k1").
		ev(10, "END", "-", "-", "")
	os.WriteFile(filepath.Join(dir, "s1.tsv"), []byte("#ktontrace v1\thash="+repo+"\n"+strings.Join(b.lines, "\n")+"\n"), 0o644)
	sv := &Service{Dir: dir, Store: t.TempDir(), Idle: time.Hour, NewClassifier: func() *Classifier { return &Classifier{} }}
	sv.Poll(time.Now())
	ps, err := sv.Propose(context.Background(), repo, "r")
	if err != nil {
		t.Fatal(err)
	}
	if len(ps) != 1 || ps[0].Refused != "" || ps[0].Cmd != "Rscript R/clean.R" ||
		!reflect.DeepEqual(ps[0].Inputs, []string{"R/clean.R", "data/raw.csv"}) || !reflect.DeepEqual(ps[0].Outputs, []string{"data/clean.csv"}) {
		t.Fatalf("proposals %+v", ps)
	}
}
