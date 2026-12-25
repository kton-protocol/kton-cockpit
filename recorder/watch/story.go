package watch

import (
	"context"
	"fmt"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/kton-protocol/kton-cockpit/cockpit/toolcall"
)

// The story of a file: everything that happened in the sessions that led to it, from their
// beginning up to the file, told step by step. Steps that contributed are on the path; the
// others are the detours, kept so the person can say what they were. Whether a step is already
// in kton is not known here (that is a question to the cockpit); the reader asks it.

// StoryStep is one thing that happened.
type StoryStep struct {
	Session  string   `json:"session"`
	Task     string   `json:"task"`
	When     int64    `json:"when_ns"`
	Where    string   `json:"where"`    // "script 02_nca.R", "console", "chunk #1 of step3.qmd"
	Sentence string   `json:"sentence"` // what happened, in words
	Code     string   `json:"code,omitempty"`
	Reads    []string `json:"reads,omitempty"`     // project-relative
	Writes   []string `json:"writes,omitempty"`    // project-relative
	Hashes   []string `json:"hashes,omitempty"`    // sha256 of the writes, for asking kton
	InHashes []string `json:"in_hashes,omitempty"` // sha256 of everything it read, scripts too: kton has the step only with these inputs
	Uses     []string `json:"uses,omitempty"`
	Makes    []string `json:"makes,omitempty"` // variables it left
	// Values: the variables it left with their value hash and state (new, changed, same), and where
	// one was saved; filled when the R recorder hashed them (values.go)
	Values []StepValue `json:"values,omitempty"`
	OnPath bool        `json:"on_path"`
	Error  bool        `json:"error,omitempty"`
	Hand   bool        `json:"hand,omitempty"` // not recorded: a file changed by hand between two steps
	// DerivedFrom: model files it wrote through pharmpy and the files they were developed from (derive.go)
	DerivedFrom []ModelOrigin `json:"derived_from,omitempty"`
	// Declared: not recorded but declared in the story editor, "hand" or "heuristic:<name>" (edits.go)
	Declared string     `json:"declared,omitempty"`
	Tools    []string   `json:"tools,omitempty"`
	Warnings []string   `json:"warnings,omitempty"`
	Repro    *StepRepro `json:"repro,omitempty"` // what the latest reproduction gave for this step
	// Published: not recorded here, a foton in kton upstream of the story (session "kton", task its id)
	Published *PublishedStep `json:"published,omitempty"`
	// CheckedIn: the published records (fotons) that hold what this recorded step wrote, as it wrote it: the
	// step is in kton already (checked in, or published by the tool that ran it)
	CheckedIn []string `json:"checked_in,omitempty"`
}

// Story is the file's whole story.
type Story struct {
	Target  FileVersion `json:"target"`
	Verdict Verdict     `json:"verdict"`
	Gaps    []string    `json:"gaps"`
	Steps   []StoryStep `json:"steps"`
	Script  string      `json:"script"`
	Repo    string      `json:"repo"`
	// Reproductions of the target, newest first (kton-repro.json of the extension's runs)
	Reproductions []Reproduction `json:"reproductions,omitempty"`
	// Where its sources reside: the scope chain of the repository that published their bytes
	Context []Placement `json:"context,omitempty"`
	// NotRead are the federation sources the answers this story was built from could not read: placement,
	// publication and lineage may be partial without them. Each is also a line in Gaps.
	NotRead []UnreadSource `json:"notRead,omitempty"`

	sources []*Input // the recipe's sources, for placing them
}

func (sv *Service) Story(project, path, sum string) *Story {
	sv.mu.RLock()
	st := storyOf(sv.projectTasks(NewChecker(), project), project, path, sum)
	if st != nil {
		attachRepro(st, sv.Reproductions(project, path), func(p string) string {
			if r, err := filepath.Rel(project, p); err == nil {
				return r
			}
			return p
		})
	}
	sv.mu.RUnlock()
	if sv.Edits != nil {
		st = withDeclared(st, project, path, sum, sv.Edits.Declared(project))
	}
	if st != nil && sv.Values != nil { // which values were saved, and where
		for i := range st.Steps {
			for j := range st.Steps[i].Values {
				if x, ok := sv.Values.Saved(st.Steps[i].Values[j].Hash); ok {
					st.Steps[i].Values[j].Saved = x.Path
				}
			}
		}
	}
	if st == nil {
		return nil
	}
	var asked time.Time
	if sv.Placer != nil {
		asked = sv.Placer.Now()
	}
	sv.Placer.placeSources(st, project, st.sourcesOrNil()) // asks the cockpit: not under the lock
	if st != nil && sv.Placer != nil {
		ctx, cancel := context.WithTimeout(context.Background(), sv.Placer.Budget)
		sv.Placer.addPublished(ctx, st)
		cancel()
		st.NotRead = sv.Placer.unreadSince(st.Repo, asked)
		for _, u := range st.NotRead {
			st.Gaps = append(st.Gaps, NotReadGap(u))
		}
	}
	return st
}

func (st *Story) sourcesOrNil() []*Input {
	if st == nil {
		return nil
	}
	return st.sources
}

// StepWhere is where a step happened, in the story's words: "chunk #1 of report.qmd",
// "script R/02_nca.R", "R/04_fit.R" (lines sent from it), "$ Rscript …", or "console".
func StepWhere(t *Task, rel func(string) string) string {
	switch {
	case t.Origin() != nil && t.Origin().Chunk != "":
		return "chunk " + t.Origin().Chunk + " of " + rel(t.Origin().File)
	case t.Script != "":
		return "script " + rel(t.Script)
	case t.Origin() != nil && t.Origin().File != "":
		return rel(t.Origin().File)
	case shellSession(t.Session):
		return "$ " + shellPlace(t)
	}
	return "console"
}

var toolNames = []struct{ match, name string }{
	{"nmfe", "NONMEM (nmfe)"}, {"execute", "PsN execute"}, {"bbi", "bbi"}, {"quarto", "Quarto"},
	{"pharmpy", "pharmpy"}, {"summarise.py", "Python"}, {"Rscript", "Rscript"},
}

func toolsOf(t *Task) []string {
	seen := map[string]bool{}
	var out []string
	for _, c := range append(append([]Command{}, t.Commands...), t.Unrecorded...) {
		for _, tn := range toolNames {
			if strings.Contains(c.Cmdline+" "+c.Program, tn.match) && !seen[tn.name] {
				seen[tn.name] = true
				out = append(out, tn.name)
			}
		}
	}
	return out
}

func list(xs []string) string {
	q := make([]string, len(xs))
	for i, x := range xs {
		q[i] = "“" + x + "”"
	}
	switch len(q) {
	case 0:
		return ""
	case 1:
		return q[0]
	}
	if len(q) > 4 {
		return strings.Join(q[:3], ", ") + fmt.Sprintf(" and %d more", len(q)-3)
	}
	return strings.Join(q[:len(q)-1], ", ") + " and " + q[len(q)-1]
}

func storyOf(tasks []*Task, project, path, sum string) *Story {
	r := recipeOf(tasks, project, path, sum)
	if r == nil {
		return nil
	}
	rel := func(p string) string {
		if x, err := filepath.Rel(project, p); err == nil && !strings.HasPrefix(x, "..") {
			return x
		}
		return p
	}
	on := map[string]bool{}
	sessions := map[string]bool{}
	var hands []StoryStep
	// the way to the file, and behind every hand edit on it the way to the version that was
	// edited: the story starts where the first of them starts, not at the gap
	todo := [][]*Task{r.Steps}
	for len(todo) > 0 {
		steps := todo[0]
		todo = todo[1:]
		for _, t := range steps {
			if on[stepKey(t)] {
				continue
			}
			on[stepKey(t)] = true
			sessions[t.Session] = true
			for _, in := range t.Inputs {
				if in.Status != "changed-outside" {
					continue
				}
				w, sum := writerBefore(tasks, in.Path, t.Start)
				hands = append(hands, StoryStep{Session: "hand", Task: rel(in.Path) + "@" + in.SHA256[:12], When: t.Start - 1,
					Where: "outside the recording", OnPath: true, Hand: true, Reads: []string{rel(in.Path)}, Hashes: nil,
					Sentence: "You change “" + rel(in.Path) + "” by hand, in Excel for example. That was not recorded: what you changed here is known only from your description.",
					Warnings: []string{"cannot be recomputed: whoever runs the scripts again gets the file without this change"}})
				if w != nil {
					if before := recipeOf(tasks, project, in.Path, sum); before != nil {
						todo = append(todo, before.Steps)
					}
				}
			}
		}
	}
	end := r.Target.When
	st := &Story{Target: r.Target, Verdict: r.Verdict, Gaps: r.Gaps, Script: r.Script, Repo: RepoRoot(project), sources: r.Sources}
	var picked []*Task
	for _, t := range tasks {
		if sessions[t.Session] && t.End <= end && (on[stepKey(t)] || Effect(t) || len(t.Vars) > 0 || t.Status == "err") {
			picked = append(picked, t)
		}
	}
	sort.SliceStable(picked, func(i, j int) bool { return picked[i].End < picked[j].End })
	for _, t := range picked {
		s := StoryStep{Session: t.Session, Task: t.ID, When: t.End, Code: t.Code(), OnPath: on[stepKey(t)], Error: t.Status == "err"}
		s.DerivedFrom = t.ModelOrigins
		s.Where = StepWhere(t, rel)
		var srcs []string
		for _, x := range t.Sources {
			if x.Class == ClassProject {
				srcs = append(srcs, rel(x.Path))
			}
		}
		var handEdited []string
		for _, in := range t.Inputs {
			p := rel(in.Path)
			if in.SHA256 != "" {
				s.InHashes = append(s.InHashes, in.SHA256)
			}
			if IsCodeFile(in.Path) && (contains(srcs, p) || t.Script == in.Path) {
				continue // the script itself is the "where", not something it read
			}
			s.Reads = append(s.Reads, p)
			if in.Status == "changed-outside" {
				handEdited = append(handEdited, p)
			}
		}
		for _, o := range t.Outputs {
			s.Writes = append(s.Writes, rel(o.Path))
			s.Hashes = append(s.Hashes, o.SHA256)
		}
		for _, u := range t.Uses {
			s.Uses = append(s.Uses, u.Name)
		}
		for _, v := range t.Vars {
			s.Makes = append(s.Makes, v.Name)
			if v.Hash != "" || v.Skip != "" {
				s.Values = append(s.Values, StepValue{Var: v})
			}
		}
		// the sentence: who, what was read, what ran, what came out
		var parts []string
		if len(srcs) > 0 {
			parts = append(parts, "run "+list(srcs))
		}
		if len(s.Reads) > 0 {
			parts = append(parts, "read "+list(s.Reads))
		}
		if len(s.Uses) > 0 {
			parts = append(parts, "work with "+list(s.Uses))
		}
		if tools := toolsOf(t); len(tools) > 0 {
			s.Tools = tools
			parts = append(parts, "start "+strings.Join(tools, ", "))
		}
		if len(s.Writes) > 0 {
			parts = append(parts, "write "+list(s.Writes))
		} else if len(s.Makes) > 0 {
			parts = append(parts, "create "+list(s.Makes))
		}
		lead := "You "
		switch {
		case strings.HasPrefix(s.Where, "script "), strings.HasPrefix(s.Where, "chunk "):
			lead = "In " + s.Where + ", you "
		case s.Where == "console":
			lead = "In the console, you "
		case strings.HasPrefix(s.Where, "$ "):
			lead = "With “" + s.Where[2:] + "”, you "
		}
		if len(parts) == 0 {
			parts = []string{"run code that touches no file"}
		}
		s.Sentence = lead + strings.Join(parts, ", ") + "."
		if s.Error {
			s.Sentence += " It fails."
		}
		for _, h := range handEdited {
			s.Warnings = append(s.Warnings, h+" had been changed by hand before")
		}
		for _, in := range t.Inputs {
			switch l := in.Later; {
			case l == nil, l.Same:
			case l.Unrecorded:
				s.Warnings = append(s.Warnings, rel(in.Path)+" was changed afterwards outside the recording: it no longer holds what this step used")
			default:
				s.Warnings = append(s.Warnings, rel(in.Path)+" was overwritten later ("+l.Session+", command "+l.Task+"): this step used an earlier version")
			}
		}
		for _, o := range t.Outputs {
			if l := o.Later; l != nil && l.Unrecorded {
				s.Warnings = append(s.Warnings, rel(o.Path)+" was changed afterwards outside the recording: it no longer holds what this step wrote")
			}
		}
		for _, m := range t.Missing {
			if !probe(m) {
				s.Warnings = append(s.Warnings, rel(m)+" did not exist")
			}
		}
		for _, n := range t.Network {
			if n.Class == "remote" {
				s.Warnings = append(s.Warnings, "connection to "+n.Address)
			}
		}
		for _, u := range t.Unrecorded {
			s.Warnings = append(s.Warnings, filepath.Base(u.Program)+" ran but could not be recorded")
		}
		st.Steps = append(st.Steps, s)
	}
	seen := map[string]bool{}
	for _, h := range hands {
		if !seen[h.Task] {
			seen[h.Task] = true
			st.Steps = append(st.Steps, h)
		}
	}
	sort.SliceStable(st.Steps, func(i, j int) bool { return st.Steps[i].When < st.Steps[j].When })
	st.Steps = flowOrder(st.Steps)
	return st
}

// flowOrder: a step that wrote bytes another step read comes before it, whatever the clock says; time
// orders the rest. WSL's clock can step back by seconds (12.11., mh3 dry run: render-report.R stamped
// 1.4 s before the model-table.R it read), and Publish follows the story's order: a reader published
// before its producer gets its input as a file, not as a link to the producer's step.
func flowOrder(steps []StoryStep) []StoryStep {
	// the same path and bytes: run8, a copy of run6's model, writes sdtab8 with sdtab6's bytes, and is
	// no producer of what GOF run6 read
	writer := map[string][]int{}
	for i, s := range steps {
		for k, p := range s.Writes {
			if k < len(s.Hashes) {
				writer[p+"\x00"+s.Hashes[k]] = append(writer[p+"\x00"+s.Hashes[k]], i)
			}
		}
	}
	before := make([]map[int]bool, len(steps)) // before[i]: the steps that must come before i
	for i, s := range steps {
		before[i] = map[int]bool{}
		for _, p := range s.Reads {
			for _, h := range s.InHashes {
				for _, j := range writer[p+"\x00"+h] {
					if j != i {
						before[i][j] = true
					}
				}
			}
		}
	}
	out := make([]StoryStep, 0, len(steps))
	done := make([]bool, len(steps))
	for len(out) < len(steps) {
		next := -1
		for i := range steps { // the earliest step whose producers are all placed
			if done[i] {
				continue
			}
			ready := true
			for j := range before[i] {
				if !done[j] {
					ready = false
					break
				}
			}
			if ready {
				next = i
				break
			}
		}
		if next < 0 { // a cycle (the same bytes written by two steps that read each other's): by time
			for i := range steps {
				if !done[i] {
					next = i
					break
				}
			}
		}
		done[next] = true
		out = append(out, steps[next])
	}
	return out
}

// writerBefore: the last step before `until` that wrote path, and the bytes it left
func writerBefore(tasks []*Task, path string, until int64) (*Task, string) {
	var last *Task
	var sum string
	for _, t := range tasks {
		if t.End > until {
			continue
		}
		for _, o := range t.Outputs {
			if o.Path == path && (last == nil || t.End >= last.End) {
				last, sum = t, o.SHA256
			}
		}
	}
	return last, sum
}

func contains(xs []string, x string) bool {
	for _, y := range xs {
		if y == x {
			return true
		}
	}
	return false
}

// Clock is the time of day of a step, for the reader.
func Clock(ns int64) string { return time.Unix(0, ns).Format("15:04") }

// shellSession: a session of shell commands, each marked from outside: Claude Code's Bash tool
// (claude-…) or a recorded shell script (shell-…, recorder/demo/example.sh).
// Every command is its own place in the story, not one "console" for all.
func shellSession(id string) bool {
	return strings.HasPrefix(id, "claude-") || strings.HasPrefix(id, "shell-")
}

// shellCommand: the part of a shell command line that says what it does: a leading `cd …`
// dropped, cut at the first `&&`, `;`, `|` or line break.
func shellCommand(cmd string) string {
	cmd = strings.TrimSpace(cmd)
	for {
		if !strings.HasPrefix(cmd, "cd ") {
			break
		}
		i := strings.IndexAny(cmd, ";&\n")
		if i < 0 {
			break
		}
		cmd = strings.TrimLeft(cmd[i:], ";& \n")
	}
	for _, sep := range []string{"\n", " && ", "; ", " | ", " # "} {
		if i := strings.Index(cmd, sep); i > 0 {
			cmd = cmd[:i]
		}
	}
	cmd = strings.TrimSpace(cmd)
	if r := []rune(cmd); len(r) > 60 {
		cmd = string(r[:59]) + "…"
	}
	return cmd
}

// The tools a shell command started, as the reader names them: the program and its arguments,
// paths shortened to their file name. Scripts run by an interpreter (bash nmfe75, perl vpc)
// are named by the script.
var toolProg = regexp.MustCompile(`^(Rscript|R|nmfe\d*|execute|vpc|bootstrap|scm|sse|psn|bbi|quarto|python3?(\.\d+)?)$`)

func toolCall(cmdline string) string {
	f := toolcall.SplitCmdline(cmdline)
	for len(f) > 1 && toolcall.ScriptRunners[filepath.Base(f[0])] && !strings.HasPrefix(f[1], "-") {
		f = f[1:]
	}
	if len(f) == 0 || !toolProg.MatchString(filepath.Base(f[0])) {
		return ""
	}
	if b := filepath.Base(f[0]); b == "R" && !strings.Contains(cmdline, "--file=") && !contains(f, "-f") {
		return "" // an R that is not running a script: a probe or a helper
	}
	out := make([]string, len(f))
	for i, a := range f {
		if strings.HasPrefix(a, "/") {
			a = filepath.Base(a)
		}
		out[i] = a
	}
	c := strings.Join(out, " ")
	if r := []rune(c); len(r) > 60 {
		c = string(r[:59]) + "…"
	}
	return c
}

// shellPlace: what a shell command did, by the outermost tools it started (`Rscript R/01.R ·
// Rscript R/02.R`, `nmfe75 run001.mod run001.lst`); a tool started by another tool (NONMEM
// under PsN, R under Rscript) is part of it. Without any tool: the command line itself.
func shellPlace(t *Task) string {
	parent := map[int]int{}
	for p, pp := range t.Parents {
		parent[p] = pp
	}
	for _, c := range t.Commands {
		if _, ok := parent[c.PID]; !ok {
			parent[c.PID] = c.PPID
		}
	}
	tool := map[int]string{}
	var order []int
	for _, c := range t.Commands {
		if _, seen := tool[c.PID]; seen {
			continue
		}
		if n := toolCall(c.Cmdline); n != "" {
			tool[c.PID] = n
			order = append(order, c.PID)
		}
	}
	var names []string
	for _, pid := range order {
		nested := false
		for p, hops := parent[pid], 0; p != 0 && hops < 64; p, hops = parent[p], hops+1 {
			if _, ok := tool[p]; ok {
				nested = true
				break
			}
		}
		if !nested && !contains(names, tool[pid]) {
			names = append(names, tool[pid])
		}
	}
	switch {
	case len(names) == 0:
		return shellCommand(t.Code())
	case len(names) > 3:
		return strings.Join(names[:3], " · ") + fmt.Sprintf(" · +%d", len(names)-3)
	}
	return strings.Join(names, " · ")
}
