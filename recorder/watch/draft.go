package watch

import (
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/kton-protocol/kton-cockpit/cockpit/toolcall"
)

// Draft is a proposal for documenting one observed task with `cockpit publish`: the files
// it read and wrote, relative to the repository, and a command line describing it. Nothing
// is decided here; the person selects and edits, then runs the verb by hand.
type Draft struct {
	Repo    string      `json:"repo"`   // repository root the paths are relative to
	Inputs  []DraftFile `json:"inputs"` // candidates; Use says whether they are preselected
	Outputs []DraftFile `json:"outputs"`
	Cmd     string      `json:"cmd"`
	Notes   []string    `json:"notes,omitempty"` // what cannot be a foton input and needs a claim
	// Edited: the person corrected the recorded step in the story editor (edits.go)
	Edited bool `json:"edited,omitempty"`
	// Declared: not recorded but declared afterwards, "hand" or "heuristic:<name>" (publish --declared)
	Declared string `json:"declared,omitempty"`
	// DerivedFrom: model files the step wrote through pharmpy, each with the file it was developed
	// from (derive.go); Publish proposes the step as a child step (pmx/parent-step) of that file's step
	DerivedFrom []ModelOrigin `json:"derived_from,omitempty"`
}

type DraftFile struct {
	Path string `json:"path"` // repo-relative
	Use  bool   `json:"use"`
	Note string `json:"note,omitempty"`
	// Now is "changed" or "gone" for a file that belongs in the step's record and is not as the step met it: the
	// record cannot be made without leaving it out or naming other bytes. Never set for a file that is left out for
	// another reason (a work file of the tool, a file outside the repository); its Note says that one.
	Now string `json:"now,omitempty"`
	// SHA256 is the version the step met, "" when the recorder did not see it; not in the JSON.
	SHA256 string `json:"-"`
}

var toolCmd = regexp.MustCompile(`nmfe|execute|bbi|quarto|Rscript`)

// toolProgram: a program name that is a tool itself.
var toolProgram = regexp.MustCompile(`^(nmfe\d*|execute|bbi|quarto|Rscript)$`)

// MakeDraft proposes what to publish for a task.
func MakeDraft(s *Session, t *Task) Draft {
	repo := RepoRoot(s.Project)
	d := Draft{Repo: repo, Cmd: draftCmd(t, repo)}
	d.DerivedFrom = t.ModelOrigins
	// the file a written model was read from (an earlier cell, pharmpy): an input of this step too
	for _, o := range t.ModelOrigins {
		if filepath.IsAbs(o.From) {
			continue // not in the repository: publish takes only paths in it
		}
		have := false
		for _, f := range d.Inputs {
			have = have || f.Path == o.From
		}
		if !have {
			d.Inputs = append(d.Inputs, DraftFile{Path: o.From, Use: true, Note: "the model was read from it (pharmpy)"})
		}
	}
	d.Notes = append(d.Notes, sourcedNotes(t, d.Cmd)...)
	tool := toolScopeOf(t, d.Cmd)
	file := func(p string, cls Class, extra string) DraftFile {
		r, err := filepath.Rel(repo, p)
		if err != nil || strings.HasPrefix(r, "..") {
			return DraftFile{Path: p, Note: "not in the repo: cockpit publish takes only paths in the repo"}
		}
		f := DraftFile{Path: r, Use: cls == ClassProject, Note: extra}
		if inKtonDir(r) {
			f.Use, f.Note = false, ktonDirNote
		}
		return f
	}
	for _, in := range t.Inputs {
		if in.SHA256 == EmptySHA256 {
			continue
		}
		if tool != nil && !tool.reads(in) {
			continue // the scripts that started the tool, not what the tool read
		}
		note := ""
		if in.Status == "changed-outside" {
			note = "changed without being recorded"
		}
		f := file(in.Path, in.Class, note)
		if in.Rewritten || Scratch(in.Path) {
			f.Use = false
			f.Note = "a work file of the tool"
		}
		nowNote(&f, in.Now)
		f.SHA256 = in.SHA256
		d.Inputs = append(d.Inputs, f)
	}
	// files reached through R objects: a step that only uses `d` from an earlier command still
	// depends on what that command read (`d <- nm_join(mod)` reads 106.tab; `ggsave(p)` reads
	// nothing itself). Followed back through every command whose objects it used.
	seen := map[string]bool{}
	for _, f := range d.Inputs {
		seen[f.Path] = true
	}
	for _, o := range t.Outputs {
		if r, err := filepath.Rel(repo, o.Path); err == nil {
			seen[r] = true // what it writes is not its input
		}
	}
	for _, v := range viaObjects(s, t) {
		if v.in.SHA256 == EmptySHA256 || v.in.Rewritten || Scratch(v.in.Path) {
			continue
		}
		f := file(v.in.Path, v.in.Class, "read by command "+v.task+" for "+v.name)
		if seen[f.Path] {
			continue
		}
		seen[f.Path] = true
		f.SHA256 = v.in.SHA256
		d.Inputs = append(d.Inputs, f)
	}
	for _, o := range t.Outputs {
		if o.SHA256 == EmptySHA256 {
			continue
		}
		f := file(o.Path, o.Class, "")
		if Scratch(o.Path) {
			f.Use, f.Note = false, "a work file of the tool"
		}
		nowNote(&f, o.Now)
		f.SHA256 = o.SHA256
		d.Outputs = append(d.Outputs, f)
	}
	for _, n := range t.Network {
		if n.Class == "remote" {
			d.Notes = append(d.Notes, "network access "+n.Address+": not a foton, needs a claim")
		}
	}
	for _, u := range t.Unrecorded {
		d.Notes = append(d.Notes, "program not recorded "+u.Program+": its files are missing from the selection")
	}
	if o := t.Origin(); o != nil && o.Language == "python" {
		d.Notes = append(d.Notes, pyNotes(*o)...)
	}
	if n := len(t.Origins); n > 1 {
		d.Notes = append(d.Notes, "this step ran "+itoa(n)+" commands without a boundary between them; the command names the last of them, the files are all of theirs")
	}
	return d
}

// pyRun reads IPython's `%run [options] [--] file.py [args]`, the form Positron sends when a
// Python file is run in the console. ok is false for anything else (a Quarto cell, typed code);
// options (-i, -e, -t …) change how the file runs, so a draft with them needs a look.
func pyRun(code string) (file string, args, opts []string, ok bool) {
	code = strings.TrimSpace(code)
	if strings.Contains(code, "\n") { // a cell that does more than %run: console code, as a whole
		return "", nil, nil, false
	}
	rest, found := strings.CutPrefix(code, "%run ")
	if !found {
		return "", nil, nil, false
	}
	f := shellWords(strings.TrimSpace(rest))
	i := 0
	for ; i < len(f) && strings.HasPrefix(f[i], "-") && f[i] != "--"; i++ {
		opts = append(opts, f[i])
	}
	if i < len(f) && f[i] == "--" {
		i++
	}
	if i >= len(f) || !strings.HasSuffix(f[i], ".py") {
		return "", nil, nil, false
	}
	return f[i], f[i+1:], opts, true
}

// shellWords splits as a POSIX shell does for words: single quotes literal, double quotes with
// backslash escapes, a backslash outside quotes escapes the next character. IPython's %run
// splits its line that way, and Positron quotes the file in double quotes.
func shellWords(s string) []string {
	var out []string
	var b strings.Builder
	in := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '\'':
			in = true
			for i++; i < len(s) && s[i] != '\''; i++ {
				b.WriteByte(s[i])
			}
		case c == '"':
			in = true
			for i++; i < len(s) && s[i] != '"'; i++ {
				if s[i] == '\\' && i+1 < len(s) && strings.ContainsRune(`"\$`+"`", rune(s[i+1])) {
					i++
				}
				b.WriteByte(s[i])
			}
		case c == '\\' && i+1 < len(s):
			in = true
			i++
			b.WriteByte(s[i])
		case c == ' ' || c == '\t' || c == '\n':
			if in {
				out = append(out, b.String())
				b.Reset()
				in = false
			}
		default:
			in = true
			b.WriteByte(c)
		}
	}
	if in {
		out = append(out, b.String())
	}
	return out
}

// pyDraftCmd: a Python execution as a command. Only a %run of a .py file is a program run
// (python3 file args); anything else names where the code was, or is the code as typed, and the
// draft says to check it (pyNotes). R's source() is never a Python command.
func pyDraftCmd(o Origin, rel func(string) string) string {
	if file, args, _, ok := pyRun(o.Code); ok {
		if filepath.Base(file) == filepath.Base(o.File) {
			file = o.File // %run names it relative to the console's directory; the extension knows where
		}
		return toolcall.ShellJoin(append([]string{"python3", rel(file)}, args...))
	}
	switch {
	case o.Chunk != "":
		return "chunk " + o.Chunk + " of " + rel(o.File)
	case o.StartLine > 0:
		return rel(o.File) + ":" + itoa(o.StartLine) + "-" + itoa(o.EndLine)
	}
	return strings.TrimSpace(o.Code)
}

// pyNotes: what a person must check in a Python draft's cmd.
func pyNotes(o Origin) []string {
	file, args, opts, ok := pyRun(o.Code)
	switch {
	case !ok && strings.HasPrefix(strings.TrimSpace(o.Code), "%run"):
		return []string{"check cmd: a %run that python3 cannot repeat as is (-m, or an option with a value)"}
	case !ok:
		return []string{"check cmd: Python code from the console, not a program run"}
	case len(opts) > 0:
		return []string{"check cmd: %run with " + strings.Join(opts, " ") + " runs differently from python3 " + filepath.Base(file)}
	}
	for _, a := range args {
		if strings.ContainsAny(a, "$*?[") {
			return []string{"check cmd: %run expands $… and patterns (*, ?) before the script sees them"}
		}
	}
	return nil
}

// scriptRun is t, or, where the session is one run of an R script whose lines each have a marker (the R profile that
// `cockpit recorder env` sets), the whole run as one task: a line of it is no step anybody can run again.
func scriptRun(s *Session, t *Task, repo string) *Task {
	if s.Script == "" || len(s.Tasks) == 0 || len(s.Tasks[0].Commands) == 0 {
		return t
	}
	c := s.Tasks[0].Commands[0]
	if rScriptArg(c.Cmdline, c.Cwd) == "" {
		return t // the script ran under another program
	}
	run := *t
	run.run = c.Cmdline
	if d, err := filepath.Rel(repo, c.Cwd); err == nil && d != "." && filepath.IsLocal(d) {
		run.run = "cd " + toolcall.ShellJoin([]string{filepath.ToSlash(d)}) + " && " + c.Cmdline
	}
	run.Uses = nil // objects of its own earlier lines
	run.Inputs, run.Outputs, run.Commands, run.Network, run.Unrecorded, run.ModelOrigins = nil, nil, nil, nil, nil, nil
	read, wrote := map[string]bool{}, map[string]bool{}
	var outs []*Output
	for _, x := range s.Tasks {
		for _, in := range x.Inputs {
			if k := in.Path + "\x00" + in.SHA256; !wrote[in.Path] && !read[k] {
				read[k] = true
				run.Inputs = append(run.Inputs, in)
			}
		}
		gone := func(p string) { outs = slices.DeleteFunc(outs, func(o *Output) bool { return o.Path == p }) }
		for _, op := range x.Ops {
			if op.Op == "d" {
				gone(op.Path)
			}
		}
		for _, o := range x.Outputs {
			gone(o.Path)
			wrote[o.Path] = true
			outs = append(outs, o)
		}
		run.Commands = append(run.Commands, x.Commands...)
		run.Network = append(run.Network, x.Network...)
		run.Unrecorded = append(run.Unrecorded, x.Unrecorded...)
		run.ModelOrigins = append(run.ModelOrigins, x.ModelOrigins...)
	}
	run.Outputs = outs
	return &run
}

func draftCmd(t *Task, repo string) string {
	if t.run != "" {
		return t.run
	}
	rel := func(p string) string {
		if r, err := filepath.Rel(repo, p); err == nil && !strings.HasPrefix(r, "..") {
			return r
		}
		return p
	}
	if o := t.Origin(); o != nil && o.File != "" {
		if o.Language == "python" {
			return pyDraftCmd(*o, rel)
		}
		switch {
		case o.Chunk != "":
			return "chunk " + o.Chunk + " of " + rel(o.File)
		case o.StartLine > 0 && !(strings.HasPrefix(strings.TrimSpace(o.Code), "source(")):
			return rel(o.File) + ":" + itoa(o.StartLine) + "-" + itoa(o.EndLine)
		}
		return rscript(rel(o.File))
	}
	for _, s := range t.Sources {
		if s.Class == ClassProject {
			return rscript(rel(s.Path))
		}
	}
	if o := t.Origin(); o != nil && o.Language != "python" && strings.TrimSpace(o.Code) != "" {
		return strings.TrimSpace(o.Code) // typed in Positron's console: its R kernel marks a command without its text
	}
	if t.Expr != "" && t.ID != "tail" && !strings.HasPrefix(t.Expr, "base::") {
		return t.Expr // what the person typed, e.g. system("nmfe75 …")
	}
	// the tool itself before a line that only mentions it: a wrapper script runs as
	// `/usr/bin/env bash …/nmfe75 run1.ctl run1.lst`, the call is `nmfe75 run1.ctl run1.lst`
	// (a stand-in that writes its own lines, like the improve nmfe75 shim's wrapper, 11.11.)
	// a program that is the tool (nmfe75) before one that only carries it in its name
	// (cockpit-improve-nmfe75, the improve shim, which then writes `nmfe75 …` itself); of the
	// programs that are the tool, the innermost: `tools/nonmem/nmfe75 run1.ctl` typed by the person
	// runs the wrapper, which hands over to the shim, whose own line `nmfe75 run1.ctl run1.lst` is
	// the call it published (12.11.: the short form made every run look unpublished)
	// ... but only through wrappers: a later tool call replaces the one before only when it runs
	// under it through shells (or exec, the same pid). `Rscript script/render-report.R` runs quarto,
	// whose own `Rscript …/rmd.R` is not the call (12.11., mh3 dry run).
	var exact *Command
	for i, c := range t.Commands {
		if f := toolcall.SplitCmdline(c.Cmdline); len(f) > 0 && toolProgram.MatchString(filepath.Base(f[0])) {
			if exact == nil || wrappedBy(t.Commands, c, *exact) {
				exact = &t.Commands[i]
			}
		}
	}
	if exact != nil {
		return exact.Cmdline
	}
	for _, c := range t.Commands {
		if f := toolcall.SplitCmdline(c.Cmdline); len(f) > 0 && toolCmd.MatchString(filepath.Base(f[0])) {
			return c.Cmdline
		}
	}
	for _, c := range t.Commands {
		if toolCmd.MatchString(c.Cmdline) {
			return c.Cmdline
		}
	}
	if t.ID == "tail" && len(t.Commands) > 0 {
		return t.Commands[0].Cmdline // no markers (a shell script): the command the session ran
	}
	return ""
}

// nowNote: publish hashes the file as it is today. A file that changed or vanished since it
// was observed would register other bytes than the ones that took part, so it is not
// preselected. A file left out for another reason keeps the note that says it.
func nowNote(f *DraftFile, now string) {
	if !f.Use {
		return
	}
	switch now {
	case NowChanged:
		f.Use, f.Now, f.Note = false, now, "changed since it was observed: publish would register the new content"
	case NowGone:
		f.Use, f.Now, f.Note = false, now, "no longer there"
	}
}

// compare looks at each used file the recorder saw: one reached through an object, or taken in by a correction, was
// not compared with the disk yet.
func (d *Draft) compare(check *Checker) {
	for _, fs := range [][]DraftFile{d.Inputs, d.Outputs} {
		for i := range fs {
			if fs[i].Use && fs[i].SHA256 != "" {
				nowNote(&fs[i], check.State(filepath.Join(d.Repo, filepath.FromSlash(fs[i].Path)), fs[i].SHA256))
			}
		}
	}
}

// cwdInRepo is dir relative to repo in slash form (the draft's command is a POSIX shell line), and whether dir is
// inside repo. filepath.Rel answers in the platform's separators: on Windows a folder outside is `..\x`, so the test
// for "outside" is made on the slash form.
func cwdInRepo(repo, dir string) (string, bool) {
	r, err := filepath.Rel(repo, dir)
	if err != nil {
		return "", false
	}
	r = filepath.ToSlash(r)
	if r == ".." || strings.HasPrefix(r, "../") {
		return "", false
	}
	return r, true
}

// CallDraft proposes a `cockpit publish` for one tool call (an nmfe run, a PsN vpc): exactly the
// files the call read and left, and its command line run from its working directory. ADR-010
// needs such a record for every nmfe call an orchestrator makes; the recorder sees each one.
// now says whether a file still has the observed bytes (Checker.State); nil skips the check.
func CallDraft(c Call, repo string, now func(path, sum string) string) Draft {
	cwd, outside := ".", false
	if r, ok := cwdInRepo(repo, c.Cwd); ok {
		cwd = r
	} else {
		outside = true
	}
	d := Draft{Repo: repo, Cmd: toolcall.ShellJoin(c.Argv)}
	if cwd != "." {
		d.Cmd = "cd " + toolcall.ShellJoin([]string{cwd}) + " && " + d.Cmd
	}
	if outside {
		d.Notes = append(d.Notes, "ran outside the repo in "+c.Cwd+": cmd does not hold from the repo root, please check")
	}
	file := func(f CallFile) DraftFile {
		r, err := filepath.Rel(repo, f.Path)
		if err != nil || strings.HasPrefix(r, "..") {
			return DraftFile{Path: f.Path, Note: "not in the repo: cockpit publish takes only paths in the repo"}
		}
		df := DraftFile{Path: r, Use: true}
		if Scratch(f.Path) {
			df.Use, df.Note = false, "a work file of the tool"
		}
		if inKtonDir(r) {
			df.Use, df.Note = false, ktonDirNote
		}
		if now != nil && df.Use {
			nowNote(&df, now(f.Path, f.SHA256))
		}
		return df
	}
	for _, f := range c.Reads {
		if f.SHA256 != EmptySHA256 {
			d.Inputs = append(d.Inputs, file(f))
		}
	}
	for _, f := range c.Writes {
		if f.SHA256 != EmptySHA256 {
			d.Outputs = append(d.Outputs, file(f))
		}
	}
	for _, f := range c.Outside {
		d.Notes = append(d.Notes, "reads outside the project "+f.Path+": not a foton input, belongs to the environment or needs a claim")
	}
	for _, f := range c.Missing {
		d.Notes = append(d.Notes, "looked for "+f.Rel+" and did not find it")
	}
	if c.Parent != 0 {
		d.Notes = append(d.Notes, "runs inside another call (pid "+itoa(c.Parent)+")")
	}
	if len(d.Outputs) == 0 {
		d.Notes = append(d.Notes, "leaves no file: nothing to publish")
	}
	return d
}

type objectInput struct {
	in   *Input
	task string // the command that read it
	name string // the object through which this task depends on it
}

// viaObjects lists the files read by the earlier commands of the session whose objects t
// uses, transitively, nearest first.
func viaObjects(s *Session, t *Task) []objectInput {
	byID := map[string]*Task{}
	for _, x := range s.Tasks {
		byID[x.ID] = x
	}
	var out []objectInput
	done := map[string]bool{t.ID: true}
	type hop struct{ task, name string }
	queue := []hop{}
	for _, u := range t.Uses {
		queue = append(queue, hop{u.Task, u.Name})
	}
	for len(queue) > 0 {
		h := queue[0]
		queue = queue[1:]
		if done[h.task] {
			continue
		}
		done[h.task] = true
		x := byID[h.task]
		if x == nil {
			continue
		}
		for _, in := range x.Inputs {
			out = append(out, objectInput{in: in, task: h.task, name: h.name})
		}
		for _, u := range x.Uses {
			queue = append(queue, hop{u.Task, h.name})
		}
	}
	return out
}

// rscript: a sourced script is published as the call that runs it alone, `Rscript <file>`
// from the project root (MH 11.11.): that is what a run server's R tool executes, and what
// reproduces it. Where the console's objects went into it, the draft says so (sourcedNotes).
func rscript(file string) string { return toolcall.ShellJoin([]string{"Rscript", file}) }

// sourcedNotes: a script sourced in a console session that uses objects earlier commands left
// is not self-contained; `Rscript` alone would not find them.
func sourcedNotes(t *Task, cmd string) []string {
	if !strings.HasPrefix(cmd, "Rscript ") || len(t.Uses) == 0 {
		return nil
	}
	var names []string
	for _, u := range t.Uses {
		names = append(names, u.Name)
	}
	return []string{"not self-contained: the script uses " + strings.Join(names, ", ") +
		" from earlier commands of the console session, which Rscript alone does not have"}
}

// toolScope: a draft whose command is a tool's own call (`nmfe75 run1.ctl run1.lst`) names what
// that call read: the files its process and the processes it started read, without the scripts a
// shell ran on the way there (run-model.sh, the nmfe75 wrapper). The improve shim publishes the
// same run with exactly those inputs (11.11.); any other input would make a second foton.
type toolScope struct {
	pids    map[int]bool
	scripts map[string]bool
}

func toolScopeOf(t *Task, cmd string) *toolScope {
	var root *Command
	for i, c := range t.Commands {
		if c.Cmdline == cmd {
			if f := toolcall.SplitCmdline(c.Cmdline); len(f) > 0 && toolProgram.MatchString(filepath.Base(f[0])) && filepath.Base(f[0]) != "Rscript" {
				root = &t.Commands[i]
				break
			}
		}
	}
	if root == nil {
		return nil
	}
	sc := &toolScope{pids: map[int]bool{root.PID: true}, scripts: map[string]bool{}}
	for changed := true; changed; {
		changed = false
		for p, pp := range t.Parents {
			if sc.pids[pp] && !sc.pids[p] {
				sc.pids[p], changed = true, true
			}
		}
	}
	for _, c := range t.Commands {
		f := toolcall.SplitCmdline(c.Cmdline)
		if len(f) < 2 || !sc.pids[c.PID] {
			continue
		}
		// the script a shell runs is its first operand (`bash run.sh args`, `env bash run.sh args`)
		words := f[1:]
		if filepath.Base(f[0]) == "env" {
			for len(words) > 0 && (strings.HasPrefix(words[0], "-") || strings.Contains(words[0], "=")) {
				words = words[1:]
			}
			if len(words) == 0 || !isShell(words[0]) {
				continue
			}
			words = words[1:]
		} else if !isShell(f[0]) {
			continue
		}
		for _, w := range words {
			if strings.HasPrefix(w, "-") {
				continue
			}
			sc.scripts[w] = true
			if c.Cwd != "" && !filepath.IsAbs(w) {
				sc.scripts[filepath.Join(c.Cwd, w)] = true
			}
			break
		}
	}
	return sc
}

func (sc *toolScope) reads(in *Input) bool {
	return sc.pids[in.PID] && !sc.scripts[in.Path]
}

// isShell: a program name that runs a script given as its first operand.
// wrappedBy: inner runs under outer with nothing but shells between them: the same pid (exec), or
// parents whose every recorded command is a shell line (`bash x`, `/usr/bin/env bash x`).
func wrappedBy(cmds []Command, inner, outer Command) bool {
	byPID := map[int][]Command{}
	for _, c := range cmds {
		byPID[c.PID] = append(byPID[c.PID], c)
	}
	p := inner.PID
	for seen := 0; seen < 64; seen++ {
		if p == outer.PID {
			return true
		}
		rs := byPID[p]
		if len(rs) == 0 {
			return false
		}
		if p != inner.PID {
			for _, r := range rs {
				if !shellLine(r.Cmdline) {
					return false
				}
			}
		}
		p = rs[0].PPID
	}
	return false
}

// shellLine: a command line that runs a shell (directly or through env)
func shellLine(cmdline string) bool {
	f := toolcall.SplitCmdline(cmdline)
	if len(f) > 1 && filepath.Base(f[0]) == "env" {
		f = f[1:]
	}
	return len(f) > 0 && isShell(f[0])
}

func isShell(prog string) bool {
	switch filepath.Base(prog) {
	case "bash", "sh", "dash", "zsh", "ksh":
		return true
	}
	return false
}

// ktonDirNote: why a file under .kton/ is never preselected. It holds the repository's configuration,
// registries and keys; cockpit publish refuses any path in it (SPEC §7.3), so a script that reads
// .kton/derivations.json (the model table: which run was developed from which) would stop the publish.
const ktonDirNote = "the cockpit's own configuration (.kton/): publish never takes it"

// inKtonDir: a repository-relative path in .kton/
func inKtonDir(rel string) bool {
	rel = filepath.ToSlash(rel)
	return rel == ".kton" || strings.HasPrefix(rel, ".kton/")
}
