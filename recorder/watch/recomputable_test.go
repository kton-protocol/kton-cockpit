package watch

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
)

// The line of "Recomputable with" runs as it stands, from the project: a command typed in a folder below, or one with a
// here-document, leaves the next one where it was.
func TestTheLineThatRecomputesRunsAsItStands(t *testing.T) {
	repo := t.TempDir()
	if err := os.MkdirAll(filepath.Join(repo, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(repo, "a.R"), "echo a >> ../log\n")
	writeFile(t, filepath.Join(repo, "b.R"), "echo b >> log\n")
	run := func(session, script, typed string) *Task {
		return &Task{ID: "1", Session: session, Script: filepath.Join(repo, script), typed: typed}
	}
	v := verdictOf(&Recipe{Steps: []*Task{run("s1", "a.R", "cd sub && sh ../a.R"), run("s2", "b.R", "sh b.R")}},
		func(p string) string { return p })
	recs := map[string]string{"sha256:1": "cd sub && echo p >> ../log", "sha256:2": "sh <<'EOF'\necho q >> log\nEOF"}
	pl := NewPlacer(func(_ context.Context, _ string, q map[string]string) ([]byte, error) {
		if q["query"] == "record" {
			return json.Marshal(map[string]any{"record": map[string]any{"id": q["ref"], "cmd": recs[q["ref"]], "inputs": []any{},
				"outputs": []map[string]string{{"path": q["ref"], "hash": q["ref"]}}}})
		}
		return json.Marshal(map[string]any{"records": []map[string]string{{"id": "sha256:2"}, {"id": "sha256:1"}}})
	})
	st := &Story{Repo: repo, Target: FileVersion{SHA256: "x"}, Verdict: v}
	pl.addPublished(context.Background(), st)
	cmd := exec.Command("sh", "-c", st.Verdict.Command)
	cmd.Dir = repo
	out, err := cmd.CombinedOutput()
	b, _ := os.ReadFile(filepath.Join(repo, "log"))
	if err != nil || string(b) != "p\nq\na\nb\n" {
		t.Errorf("%s\n%v %s: ran %q", st.Verdict.Command, err, out, b)
	}
}

// A step typed in a console cannot stand in a shell line: then there is none, and the gap is named.
func TestAConsoleStepBeforeIsAGapAndNoShellLine(t *testing.T) {
	for cmd, console := range map[string]bool{`write.csv(d, "a.csv")`: true, "d <- read.csv('x')": true, "readr::write_csv(d, 'a')": true, "df = pd.read_csv('x')": true,
		"Rscript fit.R 'f(1)'": false, "nmfe75 run1.mod run1.lst": false, "cat a > b": false, "OMP_NUM_THREADS=2 ./fit": false, "./fit(1)": false} {
		pl := NewPlacer(func(_ context.Context, _ string, q map[string]string) ([]byte, error) {
			if q["query"] == "record" {
				return json.Marshal(map[string]any{"record": map[string]any{"id": "sha256:1", "cmd": cmd, "outputs": []map[string]string{{"path": "a", "hash": "a"}}}})
			}
			return json.Marshal(map[string]any{"records": []map[string]string{{"id": "sha256:1"}}})
		})
		st := &Story{Repo: "/r", Target: FileVersion{SHA256: "x"}, Verdict: Verdict{Kind: "scripts", Command: "Rscript b.R"}}
		pl.addPublished(context.Background(), st)
		if got := st.Verdict.Command == "" && st.Verdict.Kind == "scripts-with-gaps" && len(st.Gaps) == 1; got != console {
			t.Errorf("%s: %+v, gaps %q", cmd, st.Verdict, st.Gaps)
		}
	}
}

// Two runs of one script are two, each with its arguments; the lines of one run are one.
func TestTwoRunsOfOneScriptAreTwo(t *testing.T) {
	line := func(id, session, typed string) *Task {
		return &Task{ID: id, Session: session, Script: "/p/fit.R", typed: typed}
	}
	v := verdictOf(&Recipe{Steps: []*Task{line("1", "s1", "Rscript fit.R 1"), line("2", "s1", "Rscript fit.R 1"), line("1", "s2", "Rscript fit.R 2")}},
		func(p string) string { return p })
	if want := "Rscript fit.R 1 && Rscript fit.R 2"; v.Command != want {
		t.Errorf("got %q, want %q", v.Command, want)
	}
}

// A script's arguments and its folder go with the run, so whoever runs it again (the editor's Reproduce) starts it the same.
func TestAScriptRunKeepsItsArgumentsAndFolder(t *testing.T) {
	for cmd, c := range map[string]struct {
		cwd, line string
		args      []string
	}{
		"Rscript fit.R run1 'run 2'":              {"/p", "Rscript fit.R run1 'run 2'", []string{"run1", "run 2"}},
		"Rscript --vanilla ../fit.R a.csv --fast": {"/p/sub", "cd sub && Rscript /p/fit.R a.csv --fast", []string{"a.csv", "--fast"}},
		"R -q -f fit.R --args run1":               {"/p", "Rscript fit.R run1", []string{"run1"}},
		"Rscript fit.R -f in.R --file=b.R":        {"/p", "Rscript fit.R -f in.R --file=b.R", []string{"-f", "in.R", "--file=b.R"}},
		"R -f fit.R --args --file=b.R":            {"/p", "Rscript fit.R --file=b.R", []string{"--file=b.R"}},
		"Rscript fit.R other.R":                   {"/p", "Rscript fit.R other.R", []string{"other.R"}},
		"Rscript fit.R":                           {"/p", "Rscript fit.R", nil},
	} {
		rel := func(p string) string { r, _ := filepath.Rel("/p", p); return r }
		ran := []Command{{Cmdline: cmd, Cwd: c.cwd}}
		for how, task := range map[string]*Task{
			"typed in a shell":    {ID: "3", Session: "s", Script: "/p/fit.R", ran: ran},
			"system() in console": {ID: "3", Session: "s", Script: "/p/fit.R", Commands: append([]Command{{Cmdline: "sh -c x", Cwd: c.cwd}}, ran...)},
		} {
			v := verdictOf(&Recipe{Steps: []*Task{task}}, rel)
			if s := v.Scripts[0]; !slices.Equal(s.Args, c.args) || s.Dir != c.cwd || v.Command != c.line {
				t.Errorf("%s, %s: args %q in %s, line %q", cmd, how, s.Args, s.Dir, v.Command)
			}
		}
	}
	v := verdictOf(&Recipe{Steps: []*Task{{ID: "1", Script: "/p/fit.R"}}}, func(p string) string { return p })
	if s := v.Scripts[0]; s.Args != nil || s.Dir != "" {
		t.Errorf("source(\"fit.R\"): %+v", s)
	}
}
