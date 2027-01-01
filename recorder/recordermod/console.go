package recordermod

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/kton-protocol/kton-cockpit/cockpit/toolcall"
	"github.com/kton-protocol/kton-cockpit/recorder/watch"
)

// A console (R in Positron or a terminal, Python) is one process for a whole working day. The recorder's R and Python
// files mark the end of each command in the log (TASK), and the editor shows the day command by command. Check-in
// reads it the same way, with the editor's own reader (watch.Session, watch.MakeDraft): a command's files, the files it
// used through objects of earlier commands, and the command line that stands for it.

// command notes e, the log's nth event, for the console command that runs, and ends that command at its marker.
func (st *stepState) command(e watch.Event, n int, apply func(*stepState, watch.Event, int)) {
	st.events = append(st.events, e)
	if st.cur == nil {
		st.cur = newStepState(e)
	}
	apply(st.cur, e, n)
	if e.Op == "TASK" && e.PID == st.s.rootPID { // not the marker of an R that a command started
		if e.Mode != "paused" { // run while recording was off: no command of the story
			st.cmds = append(st.cmds, st.cur)
		}
		st.cur = nil
	}
}

// runsScript says whether a command line runs R on a script or an expression: its markers cut one command, which the
// person can run again as it is, into the script's lines.
func runsScript(cmdline string) bool {
	f := toolcall.SplitCmdline(cmdline)
	if len(f) == 0 {
		return false
	}
	switch filepath.Base(f[0]) {
	case "Rscript":
		return true
	case "R":
		return slices.ContainsFunc(f[1:], func(a string) bool {
			return a == "-f" || a == "-e" || strings.HasPrefix(a, "--file=")
		})
	}
	return false
}

// originsBeside are the executions the Positron extension wrote beside the log: which file each command came from.
func originsBeside(log string) []watch.Origin {
	o, err := watch.ParseOrigins(filepath.Join(filepath.Dir(log), watch.OriginsFile))
	if err != nil {
		return nil // no extension here, or none yet
	}
	return o
}

// tailGrace is how long after a command's end a program it started may still finish a write, as the editor counts it.
const tailGrace = int64(2e9)

// consoleSteps are the console's commands as steps. roots are the checkout and its real path, rel a path's place in it.
func (st *stepState) consoleSteps(roots []string, rel func(string) (string, bool), origins []watch.Origin) []*traceStep {
	home, _ := os.UserHomeDir()
	s := watch.NewSession(st.s.ID, "", &watch.Classifier{Project: roots[0], Env: watch.DefaultEnv(home),
		System: watch.DefaultSystem, Temp: watch.DefaultTemp})
	// The log is read long after it was written: a file the shim did not hash counts as it is now only when it was not
	// changed since.
	var until int64
	s.Hash = func(p string) (string, string) {
		const status = "hashed-by-watcher"
		fi, err := os.Stat(p)
		if err != nil {
			return "", "gone"
		}
		if fi.ModTime().UnixNano() > until {
			return "", status
		}
		h, err := fileHash(p)
		if err != nil {
			return "", "gone"
		}
		return strings.TrimPrefix(h, "sha256:"), status
	}
	here := func(p string) string {
		if q, ok := rel(p); ok {
			return filepath.Join(roots[0], q)
		}
		return p
	}
	for _, e := range st.events {
		if e.PPID == 0 && e.PID != st.s.rootPID {
			continue // a marker of an R that a command started: those name no parent
		}
		until = e.TS
		switch e.Op {
		case "TASK", "END":
			until += tailGrace
		case "ENV":
			// the console's own folder can be one below the checkout; the story is the checkout's
			kv := strings.Split(e.Extra, ";")
			e.Extra = strings.Join(slices.DeleteFunc(kv, func(x string) bool { return strings.HasPrefix(x, "project=") }), ";")
		case "rename":
			e.Extra = here(e.Extra)
		}
		if e.Op != "ENV" {
			e.Path = here(e.Path)
		}
		s.Handle(e)
	}
	s.Close("eof", s.Last)
	watch.AttachOrigins(s.Tasks, watch.OriginsFor(s, origins))
	watch.LinkVars(s.Tasks)

	cmds := st.cmds
	if st.cur != nil {
		cmds = append(cmds, st.cur) // what came after the last marker
	}
	var out []*traceStep
	for i, t := range s.Tasks {
		if i >= len(cmds) {
			break
		}
		if step := cmds[i].consoleStep(t, watch.MakeDraft(s, t), rel, st.s.Cwd); step != nil {
			if step.Command == "" {
				step.Command = program(st.s.Command) // its command line has paths of this machine
			}
			if step.Agent == "" {
				step.Agent = st.s.Agent
			}
			out = append(out, step)
		}
	}
	return out
}

// consoleStep is the step of one command: the draft's files and command line, with what only check-in's reader knows.
// cwd is where the console was started. nil when it touched no file of the checkout.
func (c *stepState) consoleStep(t *watch.Task, d watch.Draft, rel func(string) (string, bool), cwd string) *traceStep {
	s := c.s
	s.ID += "/" + t.ID
	s.Command, s.Cwd = d.Cmd, ""
	if o := t.Origin(); d.Cmd == "" || d.Cmd == t.Expr || o != nil && d.Cmd == strings.TrimSpace(o.Code) {
		s.Cwd = cwd // a line holds where it was typed; a script's name is the draft's, from the checkout
	}
	if o := t.Origin(); o != nil && o.TS > s.Start {
		s.Start, s.up = o.TS, 0 // before that the console waited, while Positron read its files
	}
	path := func(f watch.DraftFile) (string, bool) {
		if !f.Use {
			return "", false
		}
		if filepath.IsAbs(f.Path) {
			return rel(f.Path)
		}
		return rel(filepath.Join(d.Repo, f.Path))
	}
	hash := func(h string) string {
		if h == "" {
			return ""
		}
		return "sha256:" + h
	}
	versions := map[string]int{}
	for _, f := range d.Inputs {
		if p, ok := path(f); ok {
			if versions[p]++; versions[p] == 1 {
				in := traceFile{Path: p, Hash: hash(f.SHA256)}
				if sameHash(c.reads[p], in.Hash) { // not one an earlier command read
					in.seen = c.seen[p]
				}
				s.Reads = append(s.Reads, in)
			}
		}
	}
	for _, f := range d.Outputs {
		p, ok := path(f)
		if !ok || c.toolWork[p] {
			continue
		}
		w := traceFile{Path: p, Hash: hash(f.SHA256)}
		if sameHash(c.writes[p], w.Hash) {
			w.left = c.left[p]
		}
		s.Writes = append(s.Writes, w)
	}
	s.Replaced = c.replaced(s.Writes)
	for _, p := range c.mixN {
		// a script the console read while it waited, edited before the command that ran it, is one version
		_, written := s.wrote(p)
		if _, still := c.mixed[p]; still && (versions[p] > 1 || written) && !contains(s.Mixed, p) {
			s.Mixed = append(s.Mixed, p)
		}
	}
	if len(s.Reads)+len(s.Writes)+len(s.quiet) == 0 {
		return nil
	}
	return s
}
