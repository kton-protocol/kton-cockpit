package recordermod

import (
	"bufio"
	"bytes"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/kton-protocol/kton-cockpit/cockpit/toolcall"
	"github.com/kton-protocol/kton-cockpit/recorder/watch"
)

// One command, many logs. With a log name that holds %p, bash hands the name to its children as it got it, and each
// of them logs into a file of its own: `bash -c 'sed s/2/7/ a > t; mv t a'` leaves three logs, and the shell's own
// holds only the redirect that made t, still empty. The shell's log names each child where it starts it (spawn), and
// the child's log begins with that process, so the logs are read as one, in the order things happened.
//
// In a shell a person types into, each child is a command of its own and stays one, but for those a pipe connects
// (pipelines.go). What the shell did for the child
// before it became the program (`< a > b`) goes to the child's step.

// logFile is one log, and the logs read together with it.
type logFile struct {
	path     string
	first    watch.Event // its first event
	kind     shellKind
	children map[int][]*logFile // the logs of the processes started at a line of this one
	skip     map[int]bool       // lines that belong to a child's step
	lent     []watch.Event      // what the shell did for this process before it became the program
	typed    []*logFile         // the logs of the programs typed into this shell
	console  bool               // it holds commands a person typed into R or Python
	pipes    bool               // it says which pipes the processes it forked hold
	unseen   bool               // it read from a pipe, and what wrote into it is in no log
	ends     []gotEnd           // the pipes its first process got

	parts []*logFile   // the logs of a pipeline typed into a shell; path and first are those of the first
	pipe  *pipeline    // that pipeline
	only  map[int]bool // the lines that count, up to last, when it is a process's part of a shell's log
	last  int
}

type shellKind int

const (
	noShell    shellKind = iota
	shellRuns            // sh -c "…", or a script
	shellTyped           // a person types into it, or it reads its commands from a pipe or a file
)

// shellKindOf says what kind of shell a command line starts.
func shellKindOf(cmdline string) shellKind {
	f := toolcall.SplitCmdline(cmdline)
	if len(f) > 1 && filepath.Base(f[0]) == "env" {
		f = f[1:]
		for len(f) > 1 && (strings.HasPrefix(f[0], "-") || strings.Contains(f[0], "=")) {
			f = f[1:]
		}
	}
	if len(f) == 0 {
		return noShell
	}
	switch strings.TrimPrefix(filepath.Base(f[0]), "-") { // -bash: a login shell
	case "sh", "bash", "dash", "zsh", "ksh":
	default:
		return noShell
	}
	reads := false // -s: what follows the options are the arguments of the commands it reads
	for i := 1; i < len(f); i++ {
		a := f[i]
		switch {
		case a == "--rcfile" || a == "--init-file":
			i++
		case strings.HasPrefix(a, "--"):
		case len(a) > 1 && (a[0] == '-' || a[0] == '+'):
			if a[0] == '-' && strings.Contains(a, "c") {
				return shellRuns
			}
			reads = reads || strings.Contains(a, "s")
			if last := a[len(a)-1]; last == 'o' || last == 'O' { // -o pipefail, -O extglob
				i++
			}
		case reads:
			return shellTyped
		default:
			return shellRuns
		}
	}
	return shellTyped
}

// logReader reads a log's events; line is the number of the line the last one came from.
type logReader struct {
	sc      *bufio.Scanner
	escaped bool
	line    int
}

func newLogReader(r io.Reader) *logReader {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	return &logReader{sc: sc, escaped: true}
}

func (l *logReader) next() (watch.Event, bool) {
	for l.sc.Scan() {
		l.line++
		line := l.sc.Text()
		if h, ok := watch.ParseHeader(line); ok {
			l.escaped = h.Escaped()
			continue
		}
		parse := watch.Parse
		if l.escaped {
			parse = watch.ParseEscaped
		}
		if e, ok := parse(line); ok {
			return e, true
		}
	}
	return watch.Event{}, false
}

// spawned is a process start a log names.
type spawned struct {
	line, pid, ppid int
	ts              int64
}

// starts are the processes the log says it started. It also finds out whether the log is a console's.
func (l *logFile) starts() []spawned {
	fh, err := os.Open(l.path)
	if err != nil {
		return nil
	}
	defer fh.Close()
	sc := bufio.NewScanner(fh)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	var out []spawned
	runs := l.first.Extra // what the log's first process runs
	for line := 1; sc.Scan(); line++ {
		b := sc.Bytes() // such a log can be a gigabyte: only the lines that count are taken apart
		l.pipes = l.pipes || bytes.Contains(b, []byte("\tpipe\t"))
		if !bytes.Contains(b, []byte("\tspawn\t")) && !bytes.Contains(b, []byte("\texec\t")) && !bytes.Contains(b, []byte("\tTASK\t")) {
			continue
		}
		e, ok := watch.ParseEscaped(string(b))
		if !ok {
			continue
		}
		switch {
		case e.Op == "exec" && e.PID == l.first.PID:
			runs = e.Extra
			if shellKindOf(runs) == shellTyped { // bash -c "…; exec bash"
				l.kind = shellTyped
			}
		case e.Op == "TASK" && e.PID == l.first.PID && !runsScript(runs):
			l.console = true
		case e.Op == "spawn":
			s := spawned{line: line, pid: e.PID, ppid: e.PPID, ts: e.TS} // a fork about to become the program
			if c, err := strconv.Atoi(e.KV("child")); err == nil {
				s.pid, s.ppid = c, e.PID
			}
			out = append(out, s)
		}
	}
	return out
}

// joinLogs puts the logs of one folder together: each log returned is read as one, with its children. Only what
// names the checkout (wanted; nil for all) is returned.
func joinLogs(paths []string, wanted map[string]bool) []*logFile {
	want := func(l *logFile) bool { return wanted == nil || wanted[l.path] }
	var logs []*logFile
	byPID := map[int][]*logFile{}
	for _, p := range paths {
		fh, err := os.Open(p)
		if err != nil {
			continue
		}
		l := &logFile{path: p}
		r := newLogReader(fh)
		if e, ok := r.next(); ok {
			l.first = e
			for e, ok = r.next(); ok && e.Op == "ends"; e, ok = r.next() {
				if end, ok := pipeEndOf(e); ok {
					of, _ := strconv.Atoi(e.KV("of"))
					l.ends = append(l.ends, gotEnd{end, of, e.KV("fed") == "1"})
				}
			}
			e = l.first
			if e.Op == "exec" {
				l.kind = shellKindOf(e.Extra)
				byPID[e.PID] = append(byPID[e.PID], l)
			}
		}
		fh.Close()
		logs = append(logs, l)
	}
	// started is the log of the process that s started, nil when it has none of its own
	started := func(by *logFile, s spawned) *logFile {
		var best *logFile
		for _, c := range byPID[s.pid] {
			d := func(l *logFile) int64 { return max(l.first.TS-s.ts, s.ts-l.first.TS) }
			if c.first.PID == by.first.PID && c.first.TS < by.first.TS {
				continue // this process before it became by's program, under another log name
			}
			if c != by && c.first.PPID == s.ppid && d(c) <= quietSlack && (best == nil || d(c) < d(best)) {
				best = c
			}
		}
		return best
	}
	// could says whether reading l can bring a log to join: one that counts here, and another begun while l was written
	could := func(l *logFile) bool {
		fi, err := os.Stat(l.path)
		if err != nil {
			return false
		}
		return slices.ContainsFunc(logs, func(c *logFile) bool {
			return c != l && c.first.Op == "exec" && filepath.Dir(c.path) == filepath.Dir(l.path) && (want(l) || want(c)) &&
				c.first.TS >= l.first.TS-quietSlack && c.first.TS <= fi.ModTime().UnixNano()+quietSlack
		})
	}

	type child struct {
		at  spawned
		log *logFile
	}
	found := map[*logFile][]child{}
	childrenOf := func(l *logFile) []child {
		c, done := found[l]
		if !done {
			for _, s := range l.starts() {
				if f := started(l, s); f != nil && !slices.ContainsFunc(c, func(o child) bool { return o.log == f }) {
					c = append(c, child{s, f})
				}
			}
			found[l] = c
		}
		return c
	}
	// tree is l and every log under it; false when a person works in one of them: a script that starts an editor or
	// a console is no command whose files belong together
	var tree func(l *logFile, in map[*logFile]bool) bool
	tree = func(l *logFile, in map[*logFile]bool) bool {
		if in[l] {
			return true
		}
		in[l] = true
		cs := childrenOf(l)
		if l.console || l.kind == shellTyped {
			return false
		}
		for _, c := range cs {
			if !tree(c.log, in) {
				return false
			}
		}
		return true
	}

	under := map[*logFile]bool{}
	var holders []holder
	var piped []*logFile
	for _, l := range logs {
		if l.kind == noShell || !could(l) {
			continue
		}
		if cs := childrenOf(l); l.kind == shellTyped {
			var forks []*fork
			if l.pipes {
				forks = l.forks()
				for _, f := range forks { // when one ended is not known: no later than its shell
					h := holder{first: f.first.TS, until: l.lastWrite()}
					for _, e := range f.ends {
						h.ends = append(h.ends, gotEnd{pipeEnd: e})
					}
					holders = append(holders, h)
				}
			}
			for _, f := range forks {
				for _, c := range cs {
					if f.lines[c.at.line] {
						f.log = c.log
					}
				}
				// the program that started it can have ended before it began (`a > >(b)`): then it names another parent
				for _, c := range byPID[f.first.PID] {
					if f.log == nil && f.spawnedAt > 0 && c.first.Extra == f.cmdline && c.first.Path == f.cwd &&
						max(c.first.TS-f.spawnedAt, f.spawnedAt-c.first.TS) <= quietSlack {
						f.log = c
						cs = append(cs, child{spawned{line: f.last, pid: f.first.PID, ppid: f.first.PPID}, c})
					}
				}
			}
			byProcess := map[[2]int][]child{}
			for _, c := range cs {
				l.typed = append(l.typed, c.log)
				k := [2]int{c.at.pid, c.at.ppid}
				byProcess[k] = append(byProcess[k], c)
			}
			if len(cs) > 0 {
				l.lend(func(e watch.Event, line int) *logFile {
					for _, c := range byProcess[[2]int{e.PID, e.PPID}] {
						if line <= c.at.line {
							return c.log
						}
					}
					return nil
				})
			}
			for _, p := range pipelines(forks, func(string, []*fork) int { return l.first.PID }) {
				if slices.ContainsFunc(p.forks, func(f *fork) bool { return f.log != nil && !tree(f.log, map[*logFile]bool{}) }) {
					continue // a person works in one of them
				}
				if l.skip == nil {
					l.skip = map[int]bool{}
				}
				piped = append(piped, p.asLog(l))
				for _, f := range p.forks {
					if f.log != nil {
						under[f.log] = true
					}
				}
			}
			continue
		}
		in := map[*logFile]bool{}
		if !tree(l, in) {
			continue
		}
		for m := range in {
			if m != l {
				under[m] = true
			}
			m.children = map[int][]*logFile{}
			for _, c := range found[m] {
				m.children[c.at.line] = append(m.children[c.at.line], c.log)
			}
		}
	}
	// what a shell that is not recorded joined by pipes: its programs say themselves which ones they got
	typed := map[*logFile]bool{}
	for _, l := range logs {
		for _, c := range l.typed {
			typed[c] = true
		}
	}
	for _, p := range unsaidPipelines(slices.DeleteFunc(slices.Clone(logs), func(l *logFile) bool { return under[l] || typed[l] })) {
		if slices.ContainsFunc(p.forks, func(f *fork) bool { return !tree(f.log, map[*logFile]bool{}) }) {
			continue // a person works in one of them
		}
		piped = append(piped, p.asLog(nil))
		for _, f := range p.forks {
			under[f.log] = true
		}
	}
	for _, l := range logs {
		if len(l.ends) > 0 {
			holders = append(holders, holder{l.first.TS, l.lastWrite(), l, l.ends})
		}
	}
	markUnseen(holders)
	var wants func(l *logFile) bool
	wants = func(l *logFile) bool {
		if want(l) || len(l.lent) > 0 || slices.ContainsFunc(l.typed, want) || slices.ContainsFunc(l.parts, wants) {
			return true
		}
		for _, cs := range l.children {
			if slices.ContainsFunc(cs, wants) {
				return true
			}
		}
		return false
	}
	return slices.DeleteFunc(append(logs, piped...), func(l *logFile) bool { return under[l] || !wants(l) })
}

// lend moves the lines that to gives to a child's log out of this one.
func (l *logFile) lend(to func(e watch.Event, line int) *logFile) {
	fh, err := os.Open(l.path)
	if err != nil {
		return
	}
	defer fh.Close()
	l.skip = map[int]bool{}
	for r := newLogReader(fh); ; {
		e, ok := r.next()
		if !ok {
			return
		}
		if c := to(e, r.line); c != nil {
			l.skip[r.line] = true
			if e.Op != "spawn" { // the child's log says itself that the program runs
				c.lent = append(c.lent, e)
			}
		}
	}
}

// stream is a log being read together with others.
type stream struct {
	log  *logFile
	fh   *os.File
	r    *logReader
	by   *stream
	lent []watch.Event

	head watch.Event // the next event
	line int         // its line; 0 for a lent one
	at   int64       // its time, on a clock that never steps back
	back bool        // the clock stepped back before it
	add  int64       // what the steps back so far add up to
}

func openStream(l *logFile, by *stream) *stream {
	fh, err := os.Open(l.path)
	if err != nil {
		return nil
	}
	s := &stream{log: l, fh: fh, r: newLogReader(fh), by: by}
	if by != nil {
		s.add = by.add
	}
	if !s.advance() {
		return nil
	}
	return s
}

// advance goes to the next event; false, and the file is closed, when there is none.
func (s *stream) advance() bool {
	if len(s.lent) > 0 {
		s.head, s.line, s.lent = s.lent[0], 0, s.lent[1:]
		return true
	}
	begins := s.r.line == 0
	for {
		e, ok := s.r.next()
		if !ok {
			s.fh.Close()
			return false
		}
		if s.log.only != nil {
			if s.r.line > s.log.last {
				s.fh.Close()
				return false
			}
			if !s.log.only[s.r.line] {
				continue
			}
		} else if s.log.skip[s.r.line] {
			continue
		}
		if begins {
			s.lent = s.log.lent // they come right after the exec the log begins with
		}
		s.head, s.line = e, s.r.line
		t := e.TS + s.add
		if s.back = t < s.at; s.back {
			s.add += s.at - t
			t = s.at
		}
		s.at = t
		return true
	}
}

// events gives the events of the log and of the logs under it one after the other, by their time, and for one from a log
// under it that log's process. The wall clock can
// step back between a child's end and the shell's next line: then the child's log is read to its end first, since a
// shell waits for what it starts unless told otherwise. A pipeline's begin with the first program's own, whose process
// stands for all of them.
func (l *logFile) events() func() (watch.Event, int, bool) {
	var open []*stream
	lead, rest := l, []*logFile(nil)
	if len(l.parts) > 0 {
		lead, rest = l.parts[0], l.parts[1:]
	}
	if s := openStream(lead, nil); s != nil {
		open = append(open, s)
	}
	return func() (watch.Event, int, bool) {
		if len(open) == 0 {
			return watch.Event{}, 0, false
		}
		var s *stream
		for _, o := range open {
			waits := o.back && slices.ContainsFunc(open, func(c *stream) bool {
				for b := c.by; b != nil; b = b.by {
					if b == o {
						return true
					}
				}
				return false
			})
			if !waits && (s == nil || o.at < s.at) {
				s = o
			}
		}
		e, of := s.head, 0
		if s.log != lead {
			of = s.log.first.PID
			if s.by == nil {
				of = l.first.PID
			}
		}
		for _, c := range s.log.children[s.line] {
			if n := openStream(c, s); n != nil {
				open = append(open, n)
			}
		}
		if !s.advance() {
			open = slices.DeleteFunc(open, func(o *stream) bool { return o == s })
		}
		for _, p := range rest {
			if n := openStream(p, nil); n != nil {
				open = append(open, n)
			}
		}
		rest = nil
		return e, of, true
	}
}
