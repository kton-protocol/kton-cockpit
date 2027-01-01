package watch

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A script run under the R profile has a marker after each of its lines. Each line's draft is the whole run: the command
// as typed, all it read and wrote.
func TestDraft_ALineOfAScriptRunIsTheRun(t *testing.T) {
	root := t.TempDir()
	log := func(cwd, cmd string) *Session {
		l := (&logb{}).
			ev(100, "exec", "q", cwd, cmd).
			ev(100, "exec", "q", cwd, "Rscript fit.R"). // a program it starts
			ev(100, "ENV", "-", "/usr/lib/R", "project="+root).
			ev(100, "open", "r", root+"/fit.R", "sha256=s").
			task(1, "ok", `runs <- commandArgs(trailingOnly = TRUE)`).
			ev(100, "open", "r", root+"/in.csv", "sha256=in").
			task(2, "ok", `d <- read.csv("in.csv")`).
			ev(100, "open", "w", root+"/a.csv", "new=1").
			ev(100, "closew", "w", root+"/a.csv", "sha256=a").
			ev(100, "open", "w", root+"/work.csv", "new=1").
			ev(100, "closew", "w", root+"/work.csv", "sha256=w").
			task(3, "ok", `write.csv(d, "a.csv")`).
			ev(100, "open", "r", root+"/a.csv", "sha256=a").
			ev(100, "open", "r", root+"/in.csv", "sha256=in").
			ev(100, "open", "w", root+"/b.csv", "new=1").
			ev(100, "closew", "w", root+"/b.csv", "sha256=b").
			ev(100, "unlink", "-", root+"/work.csv", "-").
			task(4, "ok", `write.csv(read.csv("a.csv"), "b.csv")`)
		s := sess(t, l, nil)
		task(t, s, "3").Uses = []VarUse{{Name: "d"}}
		return s
	}
	paths := func(fs []DraftFile) string {
		var out []string
		for _, f := range fs {
			out = append(out, f.Path)
		}
		return strings.Join(out, ",")
	}
	for name, c := range map[string]struct{ cwd, cmd, want string }{
		"typed in the project":          {root, "Rscript fit.R run1 'run 2'", "Rscript fit.R run1 'run 2'"},
		"typed in a folder below":       {filepath.Join(root, "sub"), "Rscript ../fit.R", "cd sub && Rscript ../fit.R"},
		"typed somewhere else":          {filepath.Dir(root), "Rscript " + root + "/fit.R", "Rscript " + root + "/fit.R"},
		"R -f":                          {root, "R --no-echo --file=fit.R", "R --no-echo --file=fit.R"},
		"under another program, a line": {root, "sh run.sh", `write.csv(d, "a.csv")`},
	} {
		t.Run(name, func(t *testing.T) {
			s := log(c.cwd, c.cmd)
			d := MakeDraft(s, scriptRun(s, task(t, s, "3"), root))
			if d.Cmd != c.want {
				t.Errorf("cmd %q, want %q", d.Cmd, c.want)
			}
			if strings.HasPrefix(name, "under") {
				return
			}
			if in, out := paths(d.Inputs), paths(d.Outputs); in != "fit.R,in.csv" || out != "a.csv,b.csv" || len(d.Notes) != 0 {
				t.Errorf("inputs %s outputs %s notes %q", in, out, d.Notes)
			}
			if e := MakeDraft(s, scriptRun(s, task(t, s, "4"), root)); e.Cmd != d.Cmd || paths(e.Inputs) != paths(d.Inputs) || paths(e.Outputs) != paths(d.Outputs) {
				t.Errorf("another line gives another step: %+v", e)
			}
		})
	}
}

// A correction made on one line of a script run is the run's: every line's draft is read through it, so the run is not
// published a second time as recorded. A later one on another line takes its place, and going back takes it away.
func TestAPI_ACorrectionOfAScriptRunHoldsForEveryLine(t *testing.T) {
	repo, dir, store := editsRepo(t), t.TempDir(), t.TempDir()
	pk, rep, two := filepath.Join(repo, "data", "pk.csv"), filepath.Join(repo, "report.html"), filepath.Join(repo, "two.csv")
	writeFile(t, two, "2\n")
	writeFile(t, filepath.Join(repo, "fit.R"), "x\n")
	b := (&logb{}).ev(100, "exec", "q", repo, "Rscript fit.R run1").
		ev(100, "ENV", "-", "/usr/lib/R", "project="+repo).
		ev(100, "open", "r", filepath.Join(repo, "fit.R"), "sha256="+sha("x\n")).
		ev(100, "open", "r", pk, "sha256="+sha("id,conc\n1,2\n")).
		ev(100, "open", "w", rep, "new=1").
		ev(100, "closew", "w", rep, "sha256="+sha("<p>report</p>")).
		task(1, "ok", "one").
		ev(100, "open", "w", two, "new=1").
		ev(100, "closew", "w", two, "sha256="+sha("2\n")).
		task(2, "ok", "two")
	writeFile(t, filepath.Join(dir, "s1.tsv"), "#ktontrace v1\thash="+repo+"\n"+strings.Join(b.lines, "\n")+"\n")
	sv := &Service{Dir: dir, Store: store, Idle: time.Hour, NewClassifier: func() *Classifier { return &Classifier{} }}
	sv.Edits = OpenEdits(filepath.Join(store, "edits"))
	sv.Poll(time.Now())
	h := sv.Handler()
	put := func(body string) {
		t.Helper()
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("PUT", "/api/edits", strings.NewReader(body)))
		if w.Code != 200 {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
	}
	check := func(what, cmd, outs string) {
		t.Helper()
		for _, line := range []string{"1", "2"} {
			w := httptest.NewRecorder()
			h.ServeHTTP(w, httptest.NewRequest("GET", "/api/draft?session=s1&task="+line, nil))
			var d Draft
			if err := json.Unmarshal(w.Body.Bytes(), &d); err != nil {
				t.Fatal(err)
			}
			got := ""
			for _, f := range d.Outputs {
				if f.Use {
					got += f.Path + " "
				}
			}
			if d.Cmd != cmd || got != outs {
				t.Errorf("%s, line %s: %q makes %q, want %q makes %q", what, line, d.Cmd, got, cmd, outs)
			}
		}
	}
	if st := sv.Recipe(repo, two, ""); st == nil || st.Verdict.Command != "Rscript fit.R run1" {
		t.Errorf("recomputable with %+v, want the command as typed", st)
	}
	if st := sv.Recipe(repo, two, ""); st == nil || len(st.Verdict.Scripts) != 1 || strings.Join(st.Verdict.Scripts[0].Args, " ") != "run1" || st.Verdict.Scripts[0].Dir != repo {
		t.Errorf("a later line of the run: %+v, want its arguments and folder", st)
	}
	check("as recorded", "Rscript fit.R run1", "report.html two.csv ")
	put(`{"key":"s1/1","outputs":["report.html"]}`)
	check("corrected on line 1", "Rscript fit.R run1", "report.html ")
	put(`{"key":"s1/2","cmd":"Rscript fit.R again"}`)
	check("then on line 2", "Rscript fit.R again", "report.html two.csv ")
	put(`{"key":"s1/2"}`)
	check("back to the recording", "Rscript fit.R run1", "report.html two.csv ")

	// two kept from before a run was one step: the newest counts, whichever line it is on
	for _, newest := range []string{"1", "2"} {
		for _, line := range []string{"1", "2"} {
			cmd, when := "Rscript fit.R on "+line, int64(1)
			if line == newest {
				when = 2
			}
			if err := sv.Edits.PutStep("s1/"+line, StepEdit{Cmd: &cmd, When: when}); err != nil {
				t.Fatal(err)
			}
		}
		check("two old ones", "Rscript fit.R on "+newest, "report.html two.csv ")
	}
}

// The command line of a run as the story names it works from the project, also when it was typed outside of it.
func TestTheTypedCommandWorksFromTheProject(t *testing.T) {
	top := t.TempDir()
	repo, away, dir := filepath.Join(top, "p"), filepath.Join(top, "my notes"), filepath.Join(top, "logs")
	for _, d := range []string{repo, away, dir} {
		if err := os.Mkdir(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	writeFile(t, filepath.Join(repo, "fit.R"), "x\n")
	out := filepath.Join(repo, "a.csv")
	b := (&logb{}).ev(100, "exec", "q", away, "Rscript ../p/fit.R run1").
		ev(100, "ENV", "-", "/usr/lib/R", "project="+repo).
		ev(100, "open", "r", filepath.Join(repo, "fit.R"), "sha256="+sha("x\n")).
		ev(100, "open", "w", out, "new=1").ev(100, "closew", "w", out, "sha256=a").task(1, "ok", "one")
	writeFile(t, filepath.Join(dir, "s1.tsv"), "#ktontrace v1\thash="+repo+"\n"+strings.Join(b.lines, "\n")+"\n")
	sv := &Service{Dir: dir, Store: t.TempDir(), Idle: time.Hour, NewClassifier: func() *Classifier { return &Classifier{} }}
	sv.Poll(time.Now())
	r := sv.Recipe(repo, out, "")
	if want := "cd '" + away + "' && Rscript ../p/fit.R run1"; r == nil || r.Verdict.Command != want {
		t.Errorf("got %+v, want %q", r, want)
	}
}
