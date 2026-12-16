package watch

import (
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/kton-protocol/kton-cockpit/cockpit/toolcall"
)

// The R analyser: what the recorder saw an R script do becomes one step, "Rscript <script>". A session that
// is `Rscript x.R` (or `R -f x.R`) is one run of x.R, however many commands it has; a console command that
// source()s a script of the project is one run of that script; so is `Rscript x.R` started from R or a shell.
// Its inputs are the project files the run read (the script first), its outputs those it wrote; a file it
// wrote is not also its input. Scripts x.R sources in turn (a source() chain) are inputs and named in the
// note. A command that renders a Quarto or R Markdown document is the Quarto analyser's, not this one's.
// Only what was recorded: a script nobody ran under the recorder gets no step here.
type rAnalyser struct{}

func (rAnalyser) Name() string     { return "r" }
func (rAnalyser) Language() string { return "R" }
func (rAnalyser) Recognises(rel string) bool {
	return hasExt(rel, ".r")
}

// rRun is one run of a script, gathered over the tasks that belong to it.
type rRun struct {
	script  string // repository-relative
	session string
	console bool   // source() in a console command, not a session of its own
	cwd     string // where it ran, when the recording says (absolute)
	in, out proposalFiles
	sources proposalFiles // scripts it sourced, the chain below the script
	uses    []string      // variables of earlier commands it used (console only)
}

func (a rAnalyser) Propose(w Workspace) []HeuristicProposal {
	var order []string
	runs := map[string]*rRun{}
	for _, t := range w.Tasks {
		if len(quartoRenders(&w, t)) > 0 {
			continue // a render: the Quarto analyser's step
		}
		abs, cwd, console := rScriptRun(t)
		rel := w.Rel(abs)
		if rel == "" || !a.Recognises(rel) {
			continue
		}
		key := t.Session + "\x00" + rel
		if console {
			key += "\x00" + t.ID // each command that sources it is a run of its own
		}
		r := runs[key]
		if r == nil {
			r = &rRun{script: rel, session: t.Session, console: console, cwd: cwd}
			r.in.add(rel)
			runs[key] = r
			order = append(order, key)
		}
		ioOf(&w, t, &r.in, &r.out)
		for _, s := range t.Sources {
			if s.Class == ClassProject {
				if sr := w.Rel(s.Path); sr != "" && sr != rel {
					r.sources.add(sr)
					r.in.add(sr)
				}
			}
		}
		for _, u := range t.Uses {
			r.uses = append(r.uses, u.Name)
		}
	}
	var out []HeuristicProposal
	for _, key := range order {
		r := runs[key]
		if len(r.out.list) == 0 {
			continue // it wrote no file of the repository: nothing to document as a step
		}
		p := HeuristicProposal{Inputs: r.in.without(&r.out), Outputs: r.out.list, Cmd: rscriptIn(w.Repo, r.cwd, r.script)}
		if r.console {
			p.Note = "source()d in a console session"
		} else {
			p.Note = "an Rscript session"
		}
		p.Note += " the recorder saw (" + r.session + ")"
		if len(r.sources.list) > 0 {
			p.Note += "; it sources " + strings.Join(r.sources.list, ", ")
		}
		if len(r.uses) > 0 {
			sort.Strings(r.uses)
			p.Note += "; it used variables of earlier commands (" + strings.Join(compactStrings(r.uses), ", ") + "): run alone it may compute something else"
		}
		out = append(out, p)
	}
	return out
}

var sourceCall = regexp.MustCompile(`\b(?:sys\.)?source\(\s*(?:file\s*=\s*)?["']([^"']+)["']`)

// rScriptRun: the script a task ran (absolute), where it ran when known, and whether it was source()d in a
// console rather than run as a session of its own. "" when it ran none.
func rScriptRun(t *Task) (script, cwd string, console bool) {
	if t.Script != "" {
		for _, c := range t.Commands {
			if rScriptArg(c.Cmdline, c.Cwd) == t.Script {
				return t.Script, c.Cwd, false
			}
		}
		return t.Script, "", false
	}
	// source("x.R") typed or sent: the file the command names, else the first project script it sourced
	var project []Source
	for _, s := range t.Sources {
		if s.Class == ClassProject && hasExt(s.Path, ".r") {
			project = append(project, s)
		}
	}
	if len(project) > 0 {
		if m := sourceCall.FindStringSubmatch(t.Expr); m != nil {
			named := path.Clean(filepath.ToSlash(m[1]))
			for _, s := range project {
				if p := filepath.ToSlash(s.Path); p == named || strings.HasSuffix(p, "/"+named) {
					return s.Path, "", true
				}
			}
		}
		return project[0].Path, "", true
	}
	// Rscript x.R started by system() or a shell
	for _, c := range t.Commands {
		if p := rScriptArg(c.Cmdline, c.Cwd); p != "" {
			return p, c.Cwd, false
		}
	}
	return "", "", false
}

// rscriptIn is `Rscript <script>` run where the recording says it ran: from the repository root, or with a
// cd into the folder inside it it ran in.
func rscriptIn(repo, cwd, script string) string {
	if cwd != "" {
		if d, err := filepath.Rel(repo, cwd); err == nil && d != "." && !strings.HasPrefix(d, "..") && !filepath.IsAbs(d) {
			d = filepath.ToSlash(d)
			if s, err := filepath.Rel(d, script); err == nil {
				return "cd " + toolcall.ShellJoin([]string{d}) + " && Rscript " + toolcall.ShellJoin([]string{filepath.ToSlash(s)})
			}
		}
	}
	return "Rscript " + toolcall.ShellJoin([]string{script})
}

// compactStrings drops repeats from a sorted list.
func compactStrings(s []string) []string {
	out := s[:0:0]
	for i, x := range s {
		if i == 0 || x != s[i-1] {
			out = append(out, x)
		}
	}
	return out
}
