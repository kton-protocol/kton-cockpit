package watch

import (
	"path/filepath"
	"strings"
	"testing"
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
