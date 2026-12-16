package recordermod

import (
	"bufio"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/kton-protocol/kton-cockpit/cockpit/toolcall"
	"github.com/kton-protocol/kton-cockpit/recorder/watch"
)

// The folder's own trace: what the shim logged while the person worked here (.kton/local/trace*.tsv, written
// with KTON_TRACE_LOG pointing there). A step is one command the person started: a process the log knows no
// parent of, with every process under it. Nothing here is published; check-in decides which steps are.

// traceDir is where the folder's trace logs, the PAUSED switch and the recorder's own local state live.
func traceDir(root string) string { return filepath.Join(root, ".kton", "local") }

// traceFile is one file of a traced step: its path relative to the checkout and its hash ("sha256:…").
type traceFile struct {
	Path string `json:"path"`
	Hash string `json:"hash"`
}

// traceStep is one command as the shim saw it.
type traceStep struct {
	ID      string      `json:"id"` // trace/<start ns>-<pid>: stable while the log is kept
	Command string      `json:"command"`
	Cwd     string      `json:"cwd,omitempty"` // relative to the checkout; "" for the checkout itself
	Start   int64       `json:"-"`
	Agent   string      `json:"-"` // KTON_AGENT of a process of the step (an assistant's session)
	Reads   []traceFile `json:"-"`
	Writes  []traceFile `json:"-"`

	rootPID, rootPPID int
}

// readTrace reads every trace log of the folder into steps, oldest first.
func readTrace(root string) ([]*traceStep, error) {
	logs, _ := filepath.Glob(filepath.Join(traceDir(root), "trace*.tsv"))
	var all []*traceStep
	for _, l := range logs {
		f, err := os.Open(l)
		if err != nil {
			return nil, err
		}
		steps := parseTrace(f, root)
		f.Close()
		all = append(all, steps...)
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].Start < all[j].Start })
	return all, nil
}

// parseTrace cuts one log into steps. root is the checkout: files outside it, and its .git and .kton, are no
// step's files.
func parseTrace(r io.Reader, root string) []*traceStep {
	roots := []string{root}
	if real, err := filepath.EvalSymlinks(root); err == nil && real != root {
		roots = append(roots, real)
	}
	rel := func(p string) (string, bool) {
		for _, r := range roots {
			if q, ok := strings.CutPrefix(p, r+"/"); ok {
				if q == ".git" || q == ".kton" || strings.HasPrefix(q, ".git/") || strings.HasPrefix(q, ".kton/") {
					return "", false
				}
				return q, true
			}
		}
		return "", false
	}
	type state struct {
		s             *traceStep
		reads, writes map[string]string
		readN, writeN []string
		writtenHere   map[string]bool
	}
	var steps []*state
	stepOf := map[int]*state{}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	escaped := true
	for sc.Scan() {
		line := sc.Text()
		if h, ok := watch.ParseHeader(line); ok {
			escaped = h.Escaped()
			continue
		}
		var e watch.Event
		var ok bool
		if escaped {
			e, ok = watch.ParseEscaped(line)
		} else {
			e, ok = watch.Parse(line)
		}
		if !ok {
			continue
		}
		st, parent := stepOf[e.PID], stepOf[e.PPID]
		switch {
		case parent != nil && parent != st:
			st = parent // a child of a known process (also a pid used again under another step)
		case st != nil && parent == nil && e.Op == "exec" && (st.s.rootPID != e.PID || st.s.rootPPID != e.PPID):
			st = nil // a pid used again by a new command
		}
		if st == nil {
			st = &state{s: &traceStep{Start: e.TS, rootPID: e.PID, rootPPID: e.PPID}, reads: map[string]string{},
				writes: map[string]string{}, writtenHere: map[string]bool{}}
			st.s.ID = "trace/" + strconv.FormatInt(e.TS, 10) + "-" + strconv.Itoa(e.PID)
			steps = append(steps, st)
		}
		stepOf[e.PID] = st
		s := st.s
		hash := func() string {
			if h := e.KV("sha256"); h != "" {
				return "sha256:" + h
			}
			return ""
		}
		switch e.Op {
		case "exec":
			if e.PID == s.rootPID && s.Command == "" {
				s.Command, s.Agent = command(e.Extra, s.Agent)
				if c, ok := rel(e.Path); ok {
					s.Cwd = c
				}
			}
		case "agent":
			if s.Agent == "" {
				s.Agent = e.Path
			}
		case "open":
			p, ok := rel(e.Path)
			if !ok || strings.Contains(e.Mode, "d") {
				continue
			}
			if e.Mode == "r" {
				if _, seen := st.reads[p]; !seen && !st.writtenHere[p] {
					st.reads[p] = hash()
					st.readN = append(st.readN, p)
				}
			} else {
				st.writtenHere[p] = true
			}
		case "closew":
			p, ok := rel(e.Path)
			if !ok {
				continue
			}
			if _, seen := st.writes[p]; !seen {
				st.writeN = append(st.writeN, p)
			}
			st.writes[p] = hash()
		case "rename":
			to, ok1 := rel(e.Path)
			from, ok2 := rel(e.Extra)
			if h, had := st.writes[from]; ok2 && had {
				delete(st.writes, from)
				if ok1 {
					if _, seen := st.writes[to]; !seen {
						st.writeN = append(st.writeN, to)
					}
					st.writes[to] = h
				}
			}
		case "unlink":
			if p, ok := rel(e.Path); ok {
				delete(st.writes, p)
			}
		}
	}
	out := make([]*traceStep, 0, len(steps))
	for _, st := range steps {
		for _, p := range st.writeN {
			if h, ok := st.writes[p]; ok {
				st.s.Writes = append(st.s.Writes, traceFile{p, h})
			}
		}
		for _, p := range st.readN {
			if _, written := st.writes[p]; !written {
				st.s.Reads = append(st.s.Reads, traceFile{p, st.reads[p]})
			}
		}
		if len(st.s.Writes) == 0 && len(st.s.Reads) == 0 {
			continue // touched no file of the checkout
		}
		out = append(out, st.s)
	}
	return out
}

// command is the command the person ran, from the root process's command line: the shell's -c string
// rather than the shell, without a leading KTON_AGENT=… (the recorder's own mark, which also names the agent).
func command(cmdline, agent string) (string, string) {
	f := toolcall.SplitCmdline(cmdline)
	if len(f) >= 3 && f[1] == "-c" {
		switch filepath.Base(f[0]) {
		case "sh", "bash", "dash", "zsh":
			cmdline = strings.TrimSpace(f[2])
		}
	}
	for {
		w, rest, _ := strings.Cut(cmdline, " ")
		v, ok := strings.CutPrefix(w, "KTON_AGENT=")
		if !ok {
			break
		}
		if agent == "" {
			agent = v
		}
		cmdline = strings.TrimSpace(rest)
	}
	return cmdline, agent
}

// names says whether the step's command line names path (relative to the checkout), as the script it runs
// or an argument.
func (s *traceStep) names(path string) bool {
	for _, a := range toolcall.SplitCmdline(s.Command) {
		if filepath.Clean(filepath.Join(s.Cwd, a)) == filepath.Clean(path) {
			return true
		}
	}
	return false
}

// wrote is the hash the step left path with, "" when it did not write it.
func (s *traceStep) wrote(path string) (string, bool) {
	for _, w := range s.Writes {
		if w.Path == path {
			return w.Hash, true
		}
	}
	return "", false
}
