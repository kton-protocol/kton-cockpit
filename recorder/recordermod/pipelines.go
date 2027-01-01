package recordermod

import (
	"cmp"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/kton-protocol/kton-cockpit/cockpit/toolcall"
	"github.com/kton-protocol/kton-cockpit/recorder/watch"
)

// `sort a | uniq > b` typed into a shell is one command, but each program logs into a file of its own, and only the
// shell started both: read alone, uniq made b from nothing. The shell's log says which end of which pipe each process
// it forked holds, so the ones a pipe connects are read as one step. A shell in which recording was switched on
// (`eval "$(cockpit recorder env)"`) has no log; there each program's log says which pipes it got.

// fork is a process the shell forked that holds a pipe. What it did before it became its program, or instead of
// becoming one (a while loop), is in the shell's log.
type fork struct {
	first     watch.Event
	lines     map[int]bool // its lines in the shell's log
	last      int          // the last of them
	ends      []pipeEnd
	of        map[pipeEnd]int // the outermost process above that has the end's pipe as its own stdin, stdout or stderr
	spawnedAt int64           // when it was to become a program; 0 when it never was
	cmdline   string          // that program, as the shell's log names it
	cwd       string
	log       *logFile // the program's own log, nil when it has none
}

type pipeEnd struct {
	pipe   string
	fd     int
	writes bool
}

func pipeEndOf(e watch.Event) (pipeEnd, bool) {
	fd, err := strconv.Atoi(e.KV("fd"))
	return pipeEnd{e.Path, fd, e.Mode == "w"}, err == nil
}

// gotEnd is an end a program had when it began.
type gotEnd struct {
	pipeEnd
	of  int  // the outermost process above that has the pipe as its own stdin, stdout or stderr; 0: none
	fed bool // the process that started it writes into the pipe, or may
}

// named says whether the end is one a command line names, as <(…) and >(…) are given: /dev/fd/63.
func (e pipeEnd) named() bool { return e.fd > 2 }

// forks are the processes with a pipe in the log of a shell.
func (l *logFile) forks() []*fork {
	fh, err := os.Open(l.path)
	if err != nil {
		return nil
	}
	defer fh.Close()
	var out []*fork
	now := map[int]*fork{}
	for r := newLogReader(fh); ; {
		e, ok := r.next()
		if !ok {
			return out
		}
		f := now[e.PID]
		// a fork writes nothing more here once it is its program: a line long after is another process's
		if f != nil && (f.spawnedAt > 0 && e.TS-f.spawnedAt > quietSlack || e.Op == "pipe" && e.PPID != f.first.PPID) {
			delete(now, e.PID)
			f = nil
		}
		if e.Op == "pipe" {
			if f == nil {
				f = &fork{first: e, lines: map[int]bool{}}
				now[e.PID], out = f, append(out, f)
			}
			if end, ok := pipeEndOf(e); ok {
				f.ends = append(f.ends, end)
			}
		}
		if f == nil {
			continue
		}
		f.lines[r.line], f.last = true, r.line
		if e.Op == "spawn" {
			f.spawnedAt, f.cwd = e.TS, spawnCwd(e)
			_, f.cmdline, _ = strings.Cut(e.Extra, "argv=")
		}
	}
}

// pipeline is a command of several processes that pipes connect.
type pipeline struct{ forks []*fork }

// pipelines puts together the forks that a pipe connects: one writes into it, another reads from it. A pipe with one end
// here is none of a command's: the shell's own output, `x=$(cmd)`. Nor is one of which two processes that the shell itself
// forked hold the same end: in `a | b` one does, and `exec 3> >(tee log)` lends its pipe to every command. shellOf
// says which process the shell is, given the processes that hold a pipe.
func pipelines(forks []*fork, shellOf func(pipe string, fs []*fork) int) []pipeline {
	group := map[*fork]int{}
	for i, f := range forks {
		group[f] = i
	}
	byPipe := map[string][]*fork{}
	for _, f := range forks {
		for _, e := range f.ends {
			if !slices.Contains(byPipe[e.pipe], f) {
				byPipe[e.pipe] = append(byPipe[e.pipe], f)
			}
		}
	}
	for id, fs := range byPipe {
		shell := shellOf(id, fs)
		holds := func(writes bool) (all, own int) {
			for _, f := range fs {
				end := func(e pipeEnd) bool { return e.pipe == id && e.writes == writes }
				if slices.ContainsFunc(f.ends, end) {
					all++
					if f.first.PPID == shell {
						own++
					}
					if slices.ContainsFunc(f.ends, func(e pipeEnd) bool { return end(e) && shell != 0 && f.of[e] == shell }) { // the shell itself has it too
						own += 2
					}
				}
			}
			return all, own
		}
		w, ownW := holds(true)
		r, ownR := holds(false)
		if w == 0 || r == 0 || ownW > 1 || ownR > 1 {
			continue
		}
		for _, f := range fs[1:] {
			from, to := group[f], group[fs[0]]
			for g, n := range group {
				if n == from {
					group[g] = to
				}
			}
		}
	}
	var out []pipeline
	at := map[int]int{}
	for _, f := range forks {
		i, ok := at[group[f]]
		if !ok {
			i = len(out)
			at[group[f]], out = i, append(out, pipeline{})
		}
		out[i].forks = append(out[i].forks, f)
	}
	return slices.DeleteFunc(out, func(p pipeline) bool { return len(p.forks) < 2 })
}

// unsaidPipelines are the pipelines of programs whose shell has no log, by the pipes each of them got.
func unsaidPipelines(logs []*logFile) []pipeline {
	byPipe := map[string][]*logFile{}
	for _, l := range logs {
		for _, e := range l.ends {
			if !slices.Contains(byPipe[e.pipe], l) {
				byPipe[e.pipe] = append(byPipe[e.pipe], l)
			}
		}
	}
	// A pipe's number comes again, at the latest after a restart of the machine: only programs that ran at the same
	// time, or one right after the other, have the same pipe.
	forks := map[*logFile]*fork{}
	var out []*fork
	for id, ls := range byPipe {
		if len(ls) < 2 {
			continue
		}
		slices.SortFunc(ls, func(a, b *logFile) int { return cmp.Compare(a.first.TS, b.first.TS) })
		var until int64
		n := 0
		for i, l := range ls {
			if i > 0 && l.first.TS > until+quietSlack {
				n++
			}
			if fi, err := os.Stat(l.path); err == nil {
				until = max(until, fi.ModTime().UnixNano())
			}
			f := forks[l]
			if f == nil {
				f = &fork{first: l.first, log: l}
				forks[l], out = f, append(out, f)
			}
			for _, e := range l.ends {
				if e.pipe == id {
					e.pipe += "#" + strconv.Itoa(n)
					f.ends = append(f.ends, e.pipeEnd)
					if e.of != 0 {
						if f.of == nil {
							f.of = map[pipeEnd]int{}
						}
						f.of[e.pipeEnd] = e.of
					}
				}
			}
		}
	}
	slices.SortFunc(out, func(a, b *fork) int {
		return cmp.Or(cmp.Compare(a.first.TS, b.first.TS), cmp.Compare(a.first.PID, b.first.PID))
	})
	// the shell is the process that started programs at both ends; what started only the ones at one end is a part of it
	// that it forked, ( a; b ) | c
	return pipelines(out, func(pipe string, fs []*fork) int {
		startedBy := func(pid int, writes bool) bool {
			return slices.ContainsFunc(fs, func(f *fork) bool {
				return f.first.PPID == pid && slices.ContainsFunc(f.ends, func(e pipeEnd) bool { return e.pipe == pipe && e.writes == writes })
			})
		}
		for _, f := range fs {
			if pid := f.first.PPID; startedBy(pid, true) && startedBy(pid, false) {
				return pid
			}
			for _, e := range f.ends { // the shell's own, and only a part of it that it forked wrote there
				if of := f.of[e]; of != 0 && e.pipe == pipe && startedBy(of, !e.writes) {
					return of
				}
			}
		}
		return 0
	})
}

// holder is a process that holds ends of pipes, from first to until.
type holder struct {
	first, until int64
	log          *logFile // nil: a process a recorded shell forked
	ends         []gotEnd
}

// lastWrite is when the log was last written, which is when what it records ended.
func (l *logFile) lastWrite() int64 {
	if fi, err := os.Stat(l.path); err == nil {
		return fi.ModTime().UnixNano()
	}
	return l.first.TS
}

// markUnseen marks the logs whose first process got a pipe to read from into which none of hs wrote: a program that
// logs nothing did, or a shell's own echo. A program whose starter sends it its input (an editor) is not marked: most
// of them have such a pipe and read nothing from it. Nor is one that got its pipe from a shell that reads its commands
// there (`bash -s <<EOF`, `curl … | bash`): what came through it are the commands, and only the shell's own step lacks them.
func markUnseen(hs []holder) {
	byPipe := map[string][]holder{}
	for _, h := range hs {
		for _, e := range h.ends {
			byPipe[e.pipe] = append(byPipe[e.pipe], holder{h.first, h.until, h.log, []gotEnd{e}})
		}
	}
	for _, hs := range byPipe {
		slices.SortFunc(hs, func(a, b holder) int { return cmp.Compare(a.first, b.first) })
		for len(hs) > 0 {
			// a pipe's number comes again: those of one pipe ran at the same time, or one right after the other
			n, until := 1, hs[0].until
			for n < len(hs) && hs[n].first <= until+quietSlack {
				until = max(until, hs[n].until)
				n++
			}
			written := slices.ContainsFunc(hs[:n], func(h holder) bool { return h.ends[0].writes })
			told := func(h holder) bool { return h.log != nil && h.log.kind == shellTyped && h.ends[0].fd == 0 }
			commands := slices.ContainsFunc(hs[:n], told)
			for _, h := range hs[:n] {
				if h.log != nil && !written && !h.ends[0].fed && (!commands || told(h)) {
					h.log.unseen = true
				}
			}
			hs = hs[n:]
		}
	}
}

// asLog is the pipeline as one log: that of the first program, with the others beside it. shell is the
// log of the shell it was typed into, which keeps none of its lines.
func (p pipeline) asLog(shell *logFile) *logFile {
	var parts []*logFile
	var lead *logFile
	for _, f := range p.forks {
		part := f.log
		if part == nil {
			part = &logFile{path: shell.path, first: f.first, only: f.lines, last: f.last}
			for n := range f.lines {
				shell.skip[n] = true
			}
		} else if lead == nil {
			lead = part
		}
		parts = append(parts, part)
	}
	if lead == nil {
		lead = parts[0]
	}
	parts = append([]*logFile{lead}, slices.DeleteFunc(parts, func(l *logFile) bool { return l == lead })...)
	return &logFile{path: lead.path, first: lead.first, parts: parts, pipe: &p}
}

// shellWork stands in a command for what the shell did itself in a pipeline: no log has its text.
const shellWork = "(shell commands)"

// command is the pipeline as a person can type it, and the folder it ran in. Redirects are not in it, as in every
// command read from a log.
func (p pipeline) command(roots []string) (cmd, cwd string) {
	line := func(f *fork) (string, string) {
		if f.log != nil {
			return f.log.first.Extra, f.log.first.Path
		}
		return f.cmdline, f.cwd
	}
	with := func(pipe string, writes bool) (fs []*fork, end pipeEnd) {
		for _, f := range p.forks {
			for _, e := range f.ends {
				if e.pipe == pipe && e.writes == writes {
					if end = e; !slices.Contains(fs, f) {
						fs = append(fs, f)
					}
				}
			}
		}
		return fs, end
	}
	// aside says that a pipe is not what its writers' stdout goes into: >(…) on their command line, or 2> >(…)
	aside := func(pipe string) bool {
		ws, _ := with(pipe, true)
		return !slices.ContainsFunc(ws, func(f *fork) bool { return slices.Contains(f.ends, pipeEnd{pipe, 1, true}) })
	}
	// the pipe f reads as its stdin, "" when none here writes it; given says it is another program's >(f)
	stdin := func(f *fork) (pipe string, given bool) {
		for _, e := range f.ends {
			if e.fd == 0 && !e.writes {
				if ws, _ := with(e.pipe, true); len(ws) > 0 {
					return e.pipe, aside(e.pipe)
				}
			}
		}
		return "", false
	}
	var last []*fork // what no other one here reads from
	for _, f := range p.forks {
		_, given := stdin(f)
		if !given && !slices.ContainsFunc(f.ends, func(e pipeEnd) bool {
			rs, _ := with(e.pipe, false)
			return e.writes && !aside(e.pipe) && len(rs) > 0
		}) {
			last = append(last, f)
		}
	}
	if len(last) == 0 {
		last = p.forks
	}
	for _, f := range last {
		if _, dir := line(f); dir != "" {
			cwd = dir
			break
		}
	}

	busy := map[string]bool{} // the pipes being written out: a ring of them has no such text
	var text func(fs []*fork) string
	one := func(f *fork) string {
		s, dir := line(f)
		if s == "" {
			return shellWork
		}
		s = typed(toolcall.SplitCmdline(s), s, dir, roots)
		for _, e := range f.ends {
			errors := e.fd == 2 && e.writes && aside(e.pipe)
			if !e.named() && !errors || busy[e.pipe] {
				continue
			}
			if others, _ := with(e.pipe, !e.writes); len(others) > 0 {
				busy[e.pipe] = true
				sub := map[bool]string{true: ">(", false: "<("}[e.writes] + text(others) + ")"
				delete(busy, e.pipe)
				if errors {
					s += " 2> " + sub
					continue
				}
				s = regexp.MustCompile(`(/dev|/proc/self)/fd/`+strconv.Itoa(e.fd)+`\b`).ReplaceAllLiteralString(s, sub)
			}
		}
		if dir != "" && cwd != "" && dir != cwd {
			if rel, err := filepath.Rel(cwd, dir); err == nil && within(roots, dir) && within(roots, cwd) {
				s = "(cd " + toolcall.ShellJoin([]string{rel}) + " && " + s + ")"
			}
		}
		return s
	}
	text = func(fs []*fork) string {
		fs = slices.DeleteFunc(slices.Clone(fs), func(f *fork) bool {
			if s, _ := line(f); s != "" {
				_, given := stdin(f)
				return given && len(fs) > 1 && slices.ContainsFunc(fs, func(o *fork) bool { // >(f) of one of them, which it is written with
					return slices.ContainsFunc(o.ends, func(w pipeEnd) bool {
						return w.writes && aside(w.pipe) && slices.ContainsFunc(f.ends, func(r pipeEnd) bool { return !r.writes && r.pipe == w.pipe })
					})
				})
			}
			return slices.ContainsFunc(fs, func(o *fork) bool { return o.first.PPID == f.first.PID }) // ( a; b ): a and b say it
		})
		from := func(f *fork) string {
			if pipe, given := stdin(f); !given && !busy[pipe] {
				return pipe
			}
			return ""
		}
		before := func(pipe string) string {
			if pipe == "" {
				return ""
			}
			busy[pipe] = true
			defer delete(busy, pipe)
			ws, _ := with(pipe, true)
			both := " | "
			if slices.ContainsFunc(ws, func(f *fork) bool { return slices.Contains(f.ends, pipeEnd{pipe, 2, true}) }) {
				both = " 2>&1 | "
			}
			return text(ws) + both
		}
		common := ""
		if len(fs) > 0 {
			common = from(fs[0])
		}
		for _, f := range fs {
			if from(f) != common {
				common = ""
			}
		}
		var out []string
		for _, f := range fs {
			s := one(f)
			if common == "" {
				s = before(from(f)) + s
			}
			if !slices.Contains(out, s) {
				out = append(out, s)
			}
		}
		s := strings.Join(out, "; ")
		switch {
		case len(out) == 0 || len(out) > 5: // a loop's programs
			s = shellWork
		case len(out) > 1:
			s = "{ " + s + "; }"
		}
		return before(common) + s
	}
	return text(last), cwd
}
