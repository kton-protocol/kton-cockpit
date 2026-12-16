package recordermod

import (
	"bufio"
	"bytes"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/kton-protocol/kton-cockpit/cockpit/toolcall"
	"github.com/kton-protocol/kton-cockpit/recorder/watch"
)

// The folder's trace: what the shim logged while the person worked here, in the folder's own .kton/local/trace*.tsv
// (written with KTON_TRACE_LOG pointing there) and in the shared trace folder the recorder logs every recorded
// folder to (~/.cache/kton-cockpit/trace), of which only the steps that touched this checkout's files count. A step is one command the person started: a process the log knows no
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

// readTrace reads every trace log of the folder into steps, oldest first: the folder's own (.kton/local/trace*.tsv)
// and the shared ones the recorder writes for every recorded folder (sharedTraceDirs), of which only the steps that
// touched a file of this checkout count. A step started after the folder's PAUSED was written is left out of the
// shared ones (the shim does not read a folder's PAUSED when it logs to the shared folder).
func readTrace(root string) ([]*traceStep, error) {
	logs, _ := filepath.Glob(filepath.Join(traceDir(root), "trace*.tsv"))
	var all []*traceStep
	seen := map[string]bool{}
	for _, l := range logs {
		f, err := os.Open(l)
		if err != nil {
			return nil, err
		}
		steps := parseTrace(f, root, logOwner(l))
		f.Close()
		for _, s := range steps {
			seen[s.ID] = true
		}
		all = append(all, steps...)
	}
	var pausedAt int64 = -1
	if fi, err := os.Stat(filepath.Join(traceDir(root), "PAUSED")); err == nil {
		pausedAt = fi.ModTime().UnixNano()
	}
	for _, s := range readSharedTrace(root) {
		if seen[s.ID] || (pausedAt >= 0 && s.Start >= pausedAt) {
			continue
		}
		seen[s.ID] = true
		all = append(all, s)
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].Start < all[j].Start })
	return all, nil
}

// The shared trace folder can hold many logs, most of them of other folders: at most maxSharedLogs of them are
// read, the most recently written first, and only those that name this checkout at all are parsed.
const maxSharedLogs = 2000

// traceCache is the user's cache folder ($XDG_CACHE_HOME, else ~/.cache), as ktonwatch finds it; tests put
// their own.
var traceCache = os.UserCacheDir

// sharedTraceDirs are where the shim logs for every recorded folder: the folder of $KTON_TRACE_LOG when it is
// set, and kton-cockpit/trace in the user's cache, where the documented editor and terminal settings (README),
// r/kton-R and the extension's traceDir point it and ktonwatch reads it. The folder's own .kton/local is none of them.
func sharedTraceDirs(root string) []string {
	var cands []string
	if l := os.Getenv("KTON_TRACE_LOG"); l != "" && filepath.IsAbs(l) {
		cands = append(cands, filepath.Dir(l))
	}
	if d, err := traceCache(); err == nil {
		cands = append(cands, filepath.Join(d, "kton-cockpit", "trace"))
	}
	key := func(d string) string {
		if r, err := filepath.EvalSymlinks(d); err == nil {
			return r
		}
		return filepath.Clean(d)
	}
	done := map[string]bool{key(traceDir(root)): true}
	var out []string
	for _, d := range cands {
		k := key(d)
		if done[k] {
			continue
		}
		done[k] = true
		if fi, err := os.Stat(d); err == nil && fi.IsDir() {
			out = append(out, d)
		}
	}
	return out
}

// readSharedTrace reads the shared logs' steps that touched a file of this checkout.
func readSharedTrace(root string) []*traceStep {
	type log struct {
		path string
		mod  int64
	}
	var logs []log
	for _, d := range sharedTraceDirs(root) {
		es, err := os.ReadDir(d)
		if err != nil {
			continue
		}
		for _, e := range es {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".tsv") {
				continue
			}
			fi, err := e.Info()
			if err != nil {
				continue
			}
			logs = append(logs, log{filepath.Join(d, e.Name()), fi.ModTime().UnixNano()})
		}
	}
	sort.Slice(logs, func(i, j int) bool { return logs[i].mod > logs[j].mod })
	if len(logs) > maxSharedLogs {
		logs = logs[:maxSharedLogs]
	}
	needles := [][]byte{[]byte(watch.Escape(root) + "/")}
	if real, err := filepath.EvalSymlinks(root); err == nil && real != root {
		needles = append(needles, []byte(watch.Escape(real)+"/"))
	}
	buf := make([]byte, 256*1024)
	var out []*traceStep
	for _, l := range logs {
		f, err := os.Open(l.path)
		if err != nil {
			continue
		}
		if mentions(f, needles, buf) {
			if _, err := f.Seek(0, io.SeekStart); err == nil {
				out = append(out, parseTrace(f, root, logOwner(l.path))...)
			}
		}
		f.Close()
	}
	return out
}

// mentions says whether r holds one of needles, reading it in blocks of buf rather than lines.
func mentions(r io.Reader, needles [][]byte, buf []byte) bool {
	keep := 0
	for _, n := range needles {
		keep = max(keep, len(n)-1)
	}
	have := 0
	for {
		n, err := r.Read(buf[have:])
		have += n
		for _, nd := range needles {
			if bytes.Contains(buf[:have], nd) {
				return true
			}
		}
		if err != nil {
			return false
		}
		if have == len(buf) {
			have = copy(buf, buf[have-keep:have])
		}
	}
}

// logOwner is the pids a log's name can carry when KTON_TRACE_LOG with %p made it (<prefix><pid>.tsv or
// <prefix><pid>-<n>.tsv, the shim's names): the last number, and the one before a last "-<n>". The shim puts the
// expanded name into the environment, so every process that logs into such a file descends from the process that
// made it, which is the log's first. nil for another name.
func logOwner(path string) []int {
	name := strings.TrimSuffix(filepath.Base(path), ".tsv")
	var out []int
	num := func(s string) {
		if n, err := strconv.Atoi(s); err == nil && n > 0 {
			out = append(out, n)
		}
	}
	end := len(name)
	for end > 0 && name[end-1] >= '0' && name[end-1] <= '9' {
		end--
	}
	num(name[end:])
	if end > 0 && name[end-1] == '-' {
		start := end - 1
		for start > 0 && name[start-1] >= '0' && name[start-1] <= '9' {
			start--
		}
		num(name[start : end-1])
	}
	return out
}

// parseTrace cuts one log into steps. root is the checkout: files outside it, and its .git and .kton, are no
// step's files. owner is logOwner of the log's name: when the log's first process is that pid, the log is that
// process's own, and a process whose parent the log never names (a subshell forked without exec: `$(…)`, a
// pipeline in a shell script) belongs to its step, not to a step of its own.
func parseTrace(r io.Reader, root string, owner []int) []*traceStep {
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
	var own *state // the log owner's step, when the log is one process's own
	first, owned := true, false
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
		if first {
			first = false
			owned = slices.Contains(owner, e.PID)
		}
		st, parent := stepOf[e.PID], stepOf[e.PPID]
		if st == nil && parent == nil && own != nil {
			st = own // forked without exec under the log's owner: the log is inherited only by its descendants
		}
		switch {
		case parent != nil && parent != st:
			st = parent // a child of a known process (also a pid used again under another step)
		case st != nil && st != own && parent == nil && e.Op == "exec" && (st.s.rootPID != e.PID || st.s.rootPPID != e.PPID):
			st = nil // a pid used again by a new command
		}
		if st == nil {
			st = &state{s: &traceStep{Start: e.TS, rootPID: e.PID, rootPPID: e.PPID}, reads: map[string]string{},
				writes: map[string]string{}, writtenHere: map[string]bool{}}
			st.s.ID = "trace/" + strconv.FormatInt(e.TS, 10) + "-" + strconv.Itoa(e.PID)
			steps = append(steps, st)
			if owned && own == nil {
				own = st
			}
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
