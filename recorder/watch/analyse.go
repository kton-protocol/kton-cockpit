package watch

import (
	"context"
	"path"
	"path/filepath"
	"sort"
	"strings"
)

// L3 analysers: built into the recorder, they propose steps like a registered heuristic script does
// (heuristics.go) and go through the same flow: run from a story (POST /api/heuristics/run with the
// analyser's name), each proposal checked against the repository's files, shown, and kept by a person as a
// declared step, published as declared=heuristic:<name> (the form kton-cockpit's publish takes). Unlike a
// script, an analyser also reads what the recorder saw in the project (its tasks), so a recorded R session
// becomes "Rscript x.R" with its reads and writes.
//
// The registry below is the only list: `recorder doctor` derives its L3 rows from it (AnalyserLanguages),
// so a row can never claim an analyser that does not exist.

// Analyser proposes steps for one kind of work.
type Analyser interface {
	// Name is its name in the registry and in declared=heuristic:<name>.
	Name() string
	// Language is the language row of `recorder doctor` it answers for.
	Language() string
	// Recognises tells, by a repository-relative path only, whether a file is one it reads.
	Recognises(rel string) bool
	// Propose gives the steps it finds; checkProposals checks them afterwards.
	Propose(w Workspace) []HeuristicProposal
}

// Workspace is what an analyser reads: the repository's files and what the recorder saw there.
type Workspace struct {
	Repo  string          // absolute repository root
	Files []heuristicFile // repository-relative, hidden folders left out (repoFiles), sorted by path
	// Tasks: the recorded tasks of the repository's sessions, noise removed, annotated, in time order;
	// their paths are absolute
	Tasks []*Task

	have map[string]*heuristicFile
}

// File is the repository file at rel, nil when there is none.
func (w *Workspace) File(rel string) *heuristicFile {
	if w.have == nil {
		w.have = map[string]*heuristicFile{}
		for i := range w.Files {
			w.have[w.Files[i].Path] = &w.Files[i]
		}
	}
	return w.have[rel]
}

// Rel is an absolute path as a repository-relative one when it names a file of the repository now;
// "" otherwise (outside it, under a hidden folder, or gone).
func (w *Workspace) Rel(p string) string {
	r, err := filepath.Rel(w.Repo, p)
	if err != nil {
		return ""
	}
	r = filepath.ToSlash(r)
	if r == ".." || strings.HasPrefix(r, "../") || w.File(r) == nil {
		return ""
	}
	return r
}

// analysers: the built-in analysers, in the order they were built (owner's decision: NONMEM, R, Quarto).
var analysers = []Analyser{nonmemAnalyser{}, rAnalyser{}, quartoAnalyser{}}

// Analysers lists the built-in analysers.
func Analysers() []Analyser { return append([]Analyser(nil), analysers...) }

// AnalyserNamed is the built-in analyser of that name, nil when there is none.
func AnalyserNamed(name string) Analyser {
	for _, a := range analysers {
		if a.Name() == name {
			return a
		}
	}
	return nil
}

// AnalyserLanguages are the languages an analyser proposes steps for: what `recorder doctor` may call
// "works" in L3.
func AnalyserLanguages() map[string]bool {
	m := map[string]bool{}
	for _, a := range analysers {
		m[a.Language()] = true
	}
	return m
}

// AnalyserFor is the analyser that recognises a repository file, nil when none does.
func AnalyserFor(rel string) Analyser {
	for _, a := range analysers {
		if a.Recognises(rel) {
			return a
		}
	}
	return nil
}

// RunAnalyser runs a built-in analyser over a repository and the tasks recorded there, and checks what it
// proposes the way a heuristic's proposals are checked.
func RunAnalyser(ctx context.Context, a Analyser, repo string, tasks []*Task) ([]HeuristicProposal, error) {
	files, err := repoFiles(repo, false)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	props := a.Propose(Workspace{Repo: repo, Files: files, Tasks: tasks})
	checkProposals(props, files)
	return props, nil
}

// Propose runs the analyser or the registered heuristic of that name over the repository of project. A
// built-in analyser wins over a script registered under the same name before it existed.
func (sv *Service) Propose(ctx context.Context, project, name string) ([]HeuristicProposal, error) {
	repo := RepoRoot(project)
	if a := AnalyserNamed(name); a != nil {
		return RunAnalyser(ctx, a, repo, sv.repoTasks(repo))
	}
	if sv.Heuristics == nil {
		return nil, errNoHeuristic(name)
	}
	return sv.Heuristics.Run(ctx, name, repo)
}

// repoTasks: every task of the sessions in the repository, noise removed, annotated, in time order.
func (sv *Service) repoTasks(repo string) []*Task {
	sv.mu.RLock()
	defer sv.mu.RUnlock()
	projects := map[string]bool{}
	for _, tr := range sv.sessions {
		if p := tr.s.Project; p != "" && RepoRoot(p) == repo {
			projects[p] = true
		}
	}
	check := NewChecker()
	var all []*Task
	for p := range projects {
		all = append(all, sv.projectTasks(check, p)...)
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].End < all[j].End })
	return all
}

// proposalFiles collects repository-relative paths in order, once each.
type proposalFiles struct {
	list []string
	seen map[string]bool
}

func (f *proposalFiles) add(rel string) {
	if rel == "" {
		return
	}
	if f.seen == nil {
		f.seen = map[string]bool{}
	}
	if !f.seen[rel] {
		f.seen[rel] = true
		f.list = append(f.list, rel)
	}
}

func (f *proposalFiles) has(rel string) bool { return f.seen[rel] }

// without is the list less what other holds (a file a step wrote is not also its input).
func (f *proposalFiles) without(other *proposalFiles) []string {
	out := []string{}
	for _, p := range f.list {
		if !other.has(p) {
			out = append(out, p)
		}
	}
	return out
}

// ioOf collects a task's project reads and writes as repository files: what an analyser built on the
// recording proposes. A read of a file the task rewrote, a tool's work file and an empty file are left out,
// as in a draft (draft.go).
func ioOf(w *Workspace, t *Task, in, out *proposalFiles) {
	for _, i := range t.Inputs {
		if i.Class != ClassProject || i.SHA256 == EmptySHA256 || i.Rewritten || Scratch(i.Path) {
			continue
		}
		in.add(w.Rel(i.Path))
	}
	for _, o := range t.Outputs {
		if o.Class != ClassProject || o.SHA256 == EmptySHA256 || Scratch(o.Path) {
			continue
		}
		out.add(w.Rel(o.Path))
	}
}

// hasExt: the path's extension, case ignored, is one of exts (with the dot).
func hasExt(p string, exts ...string) bool {
	e := strings.ToLower(path.Ext(p))
	for _, x := range exts {
		if e == x {
			return true
		}
	}
	return false
}
