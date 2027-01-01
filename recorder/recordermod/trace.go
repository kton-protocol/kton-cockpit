package recordermod

import (
	"bytes"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/kton-protocol/kton-cockpit/cockpit/toolcall"
	"github.com/kton-protocol/kton-cockpit/recorder/watch"
)

// The folder's trace: what the shim logged while the person worked here, in the folder's own .kton/local/trace*.tsv
// (written with KTON_TRACE_LOG pointing there) and in the shared trace folder the recorder logs every recorded
// folder to (~/.cache/kton-cockpit/trace), of which only the steps that touched this checkout's files count. A step is
// one command the person started: a process the log knows no parent of, with every process under it, or in a console
// one command typed there (console.go). Its processes may log into files of their own (joinlogs.go). Nothing here is published; check-in decides which steps are.

// traceDir is where the folder's trace logs, the PAUSED switch and the recorder's own local state live.
func traceDir(root string) string { return filepath.Join(root, ".kton", "local") }

// traceFile is one file of a traced step: its path relative to the checkout and its hash ("sha256:…").
type traceFile struct {
	Path string `json:"path"`
	Hash string `json:"hash"`

	left fileStat // a write's: the file as the step's last close of it left it
	seen int64    // a read's: the file's mtime when the step first read it
}

// fileStat is a file's size and mtime as the shim logged them at a close.
type fileStat struct{ size, mtime int64 }

// leftAsNow says whether the file at abs is still as w (a write) left it: the same size and mtime (to the ns). It does
// not depend on the order of the steps' clocks: the wall clock the shim stamps steps with can step back between two
// runs (an NTP step, WSL's sync with its host), and a later run then sorts first.
func (w traceFile) leftAsNow(abs string) bool {
	if w.left.mtime == 0 {
		return false
	}
	fi, err := os.Stat(abs)
	return err == nil && fi.Size() == w.left.size && fi.ModTime().UnixNano() == w.left.mtime
}

// traceStep is one command as the shim saw it.
type traceStep struct {
	ID      string      `json:"id"` // trace/<start ns>-<pid>: stable while the log is kept
	Command string      `json:"command"`
	Cwd     string      `json:"cwd,omitempty"` // relative to the checkout; "" for the checkout itself
	Start   int64       `json:"-"`
	up      int64       // when it started, since the boot; 0 when not known
	boot    uint64      // which boot
	Agent   string      `json:"-"` // KTON_AGENT of a process of the step (an assistant's session)
	Reads   []traceFile `json:"-"`
	Writes  []traceFile `json:"-"`
	// Remote is what a tool that ran the step elsewhere logged about it (the improve module's nmfe75 logs
	// "improve=<step>;run=<run>" on a remote line): that tool published the step itself.
	Remote string `json:"-"`
	// Mixed are files the step met in two versions without making the second: it read one it had written, or had
	// read before, with other bytes. Somebody changed it while the step ran (an edit during a console session), and
	// its reads and writes name one version only.
	Mixed []string `json:"-"`
	// Replaced are files the step read and then wrote anew, as it read them (sed -i, a script that rewrites its
	// input): Writes has what it left, and Reads does not name them.
	Replaced []traceFile `json:"-"`

	// quiet is when a program that logs nothing (pandoc is static) may have written files under the step
	quiet []span
	// unseen are the programs of it that got a pipe to read from, into which nothing recorded wrote
	unseen []string

	rootPID, rootPPID int
}

// span is the time a program that logs nothing may have run: from the line that started it to the last line while it
// could still run. When no line came after, or a person typed it into a shell, whose next line can be hours later, its end
// is not known: until is 0.
type span struct {
	from, until int64
	program     string
	pid         int
}

// quietSlack is how far a file's time may lie outside such a span. A file's time moves in ticks of some ms, comes from
// another clock where Windows keeps the files, and WSL's own clock steps by seconds.
const quietSlack = int64(10e9)

// wroteQuietly is the program of s that logs nothing and can have left a file with this mtime, "" when there is none.
func (s *traceStep) wroteQuietly(mtime int64) string {
	for _, q := range s.quiet {
		if mtime >= q.from-quietSlack && mtime <= max(q.from, q.until)+quietSlack {
			return q.program
		}
	}
	return ""
}

// spawnCwd is the folder a spawn line says the program was started in; "" in a log of an older shim.
func spawnCwd(e watch.Event) string {
	before, _, _ := strings.Cut(e.Extra, "argv=")
	_, cwd, ok := strings.Cut(before, "cwd=")
	if !ok {
		return ""
	}
	return strings.TrimSuffix(cwd, ";")
}

// spawnNames says whether the command line of a program started in cwd names the folder r or something in it, also by a
// path from cwd.
func spawnNames(e watch.Event, cwd, r string) bool {
	_, argv, _ := strings.Cut(e.Extra, "argv=")
	if namesFolder(argv, r) {
		return true
	}
	return cwd != "" && slices.ContainsFunc(toolcall.SplitCmdline(argv), func(a string) bool {
		_, val, _ := strings.Cut(a, "=") // --output=trial/a.html
		return slices.ContainsFunc([]string{a, val}, func(p string) bool {
			p = filepath.Join(cwd, p)
			return p == r || strings.HasPrefix(p, r+"/")
		})
	})
}

// logInfo is what a log's name and its folder say about it.
type logInfo struct {
	owner   []int                              // logOwner of its name
	ranIn   []string                           // where the programs typed into this shell ran
	origins []watch.Origin                     // originsBeside it
	logged  func(pid, ppid int, ts int64) bool // whether process pid, started by ppid at ts, has a log of its own beside it
}

func logInfoOf(log string) logInfo {
	l := logInfo{owner: logOwner(log), origins: originsBeside(log)}
	var first map[int][]watch.Event // the first events of the logs beside this one, by process; read when first asked for
	l.logged = func(pid, ppid int, ts int64) bool {
		if len(l.owner) == 0 {
			return false
		}
		if first == nil {
			first = map[int][]watch.Event{}
			// any prefix: Positron's console logs as positron-<pid>, the terminal that started Positron as terminal-<pid>
			beside, _ := filepath.Glob(filepath.Join(filepath.Dir(log), "*.tsv"))
			for _, p := range beside {
				if len(logOwner(p)) == 0 {
					continue
				}
				if fh, err := os.Open(p); err == nil {
					if e, ok := newLogReader(fh).next(); ok {
						first[e.PID] = append(first[e.PID], e)
					}
					fh.Close()
				}
			}
		}
		return slices.ContainsFunc(first[pid], func(e watch.Event) bool { // not another process of that number
			return e.PPID == ppid && max(e.TS-ts, ts-e.TS) <= quietSlack
		})
	}
	return l
}

// clockStep is how far a wall clock that is being corrected steps at once. A larger change is another matter: the clock
// was set, or a container counts the time since the boot from somewhere else.
const clockStep = int64(time.Minute)

// straighten puts the starts of the steps of one boot in the order the steps were started in. The wall clock can step
// back between two of them (under WSL by seconds, every half a minute), and the later one then seems to come first.
func straighten(steps []*traceStep) {
	boots := map[uint64][]*traceStep{}
	for _, s := range steps {
		if s.boot != 0 && s.up != 0 {
			boots[s.boot] = append(boots[s.boot], s)
		}
	}
	for _, of := range boots {
		sort.SliceStable(of, func(i, j int) bool { return of[i].up < of[j].up })
		var last, off int64 // the start before, and the wall clock less the time since the boot there
		for i, s := range of {
			at := s.Start - s.up
			if i > 0 && s.Start <= last && max(at-off, off-at) <= clockStep {
				s.Start = last + 1
			}
			last, off = s.Start, at
		}
	}
}

// readTrace reads every trace log of the folder into steps, oldest first: the folder's own (.kton/local/trace*.tsv)
// and the shared ones the recorder writes for every recorded folder (sharedTraceDirs), of which only the steps that
// touched a file of this checkout count. A step started after the folder's PAUSED was written is left out of the
// shared ones (the shim does not read a folder's PAUSED when it logs to the shared folder).
func readTrace(root string) ([]*traceStep, error) {
	logs, _ := filepath.Glob(filepath.Join(traceDir(root), "trace*.tsv"))
	var all []*traceStep
	seen := map[string]bool{}
	for _, l := range logs { // a log that cannot be read is an error here: it is the folder's own
		f, err := os.Open(l)
		if err != nil {
			return nil, err
		}
		f.Close()
	}
	for _, l := range joinLogs(logs, nil) {
		steps := l.steps(root)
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
	straighten(all)
	sort.SliceStable(all, func(i, j int) bool { return all[i].Start < all[j].Start })
	nameUnhashedReads(all)
	return all, nil
}

// nameUnhashedReads gives a read that has no hash (hashAsRead: the file is another one by now) the hash another step met
// the same version with: the same path and mtime. None when they name two.
func nameUnhashedReads(steps []*traceStep) {
	type version struct {
		path  string
		mtime int64
	}
	known, two := map[version]string{}, map[version]bool{}
	note := func(p string, mtime int64, h string) {
		if mtime == 0 || h == "" {
			return
		}
		v := version{p, mtime}
		if k, ok := known[v]; ok && !sameHash(k, h) {
			two[v] = true
		}
		known[v] = h
	}
	for _, s := range steps {
		for _, f := range s.Writes {
			note(f.Path, f.left.mtime, f.Hash)
		}
		for _, f := range s.Reads {
			note(f.Path, f.seen, f.Hash)
		}
	}
	for _, s := range steps {
		for i, f := range s.Reads {
			if v := (version{f.Path, f.seen}); f.Hash == "" && !two[v] {
				s.Reads[i].Hash = known[v]
			}
		}
	}
}

// namesFolder says whether a command line names the folder r or something in it, not one whose name only begins the same.
func namesFolder(cmdline, r string) bool {
	for {
		_, after, ok := strings.Cut(cmdline, r)
		if !ok {
			return false
		}
		if after == "" || strings.ContainsRune("/ \t\n\\'\"`;:,|&<>()[]{}=", rune(after[0])) {
			return true
		}
		cmdline = after
	}
}

// The shared trace folder can hold many logs, most of them of other folders: at most maxSharedLogs of them are
// read, the most recently written first, and only those that name this checkout at all are parsed.
const maxSharedLogs = 2000

// traceCache is the user's cache folder ($XDG_CACHE_HOME, else ~/.cache), as ktonwatch finds it; tests put
// their own.
var traceCache = os.UserCacheDir

// sharedTraceDirs are where the shim logs for every recorded folder: the folder of $KTON_TRACE_LOG when it is
// set, and kton-cockpit/trace in the user's cache, where the documented editor and terminal settings (README),
// `cockpit recorder env`, `exec` and `r`, and the extension's traceDir point it and ktonwatch reads it. The folder's own .kton/local is none of them.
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
	var needles [][]byte
	needle := func(r string) { // a file in it, a command started there, a program started from there
		r = watch.Escape(r)
		needles = append(needles, []byte(r+"/"), []byte("\t"+r+"\t"), []byte("cwd="+r+";"))
	}
	needle(root)
	if real, err := filepath.EvalSymlinks(root); err == nil && real != root {
		needle(real)
	}
	buf := make([]byte, 256*1024)
	var paths []string
	named := map[string]bool{}
	for _, l := range logs {
		f, err := os.Open(l.path)
		if err != nil {
			continue
		}
		paths = append(paths, l.path)
		named[l.path] = mentions(f, needles, buf)
		f.Close()
	}
	var out []*traceStep
	for _, l := range joinLogs(paths, named) {
		out = append(out, l.steps(root)...)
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

// stepState is a step while its log is read.
type stepState struct {
	s             *traceStep
	typed         bool   // that is a shell a person types into
	here          bool   // a program of it ran in the checkout, or its command line names it
	joined        bool   // files of it come from a log joined to its own
	runs          string // what its first process runs now: a shell's last command takes the shell's place
	reads, writes map[string]string
	seen          map[string]int64       // each read's mtime
	left          map[string]fileStat    // each write's file as its last close left it
	later         map[string]watch.Event // the reads whose hash the shim left to the reader of the log
	readN, writeN []string
	writtenHere   map[string]bool
	mixed         map[string]bool  // see Mixed; false while a close can still show that the step itself wrote it
	writers       map[writer]int64 // who has a file open for writing, and its size at the open
	mixN          []string
	now           map[string]known // each file's version as the step last met it
	unseen        map[int]started  // the processes started that have logged no exec
	isQuiet       bool             // one of them may still write
	toolWork      map[string]bool  // written by a compiler or linker under the step: the tool's own work files

	// a console, read command by command (console.go)
	events []watch.Event
	cur    *stepState   // the command that runs
	cmds   []*stepState // the commands that ended, one per marker
}

func newStepState(e watch.Event) *stepState {
	var up int64
	var boot uint64
	if e.Op == "exec" {
		up, boot = e.Mtime, e.Ino
	}
	return &stepState{s: &traceStep{Start: e.TS, up: up, boot: boot, rootPID: e.PID, rootPPID: e.PPID,
		ID: "trace/" + strconv.FormatInt(e.TS, 10) + "-" + strconv.Itoa(e.PID)},
		reads: map[string]string{}, writes: map[string]string{}, seen: map[string]int64{}, later: map[string]watch.Event{}, left: map[string]fileStat{}, writtenHere: map[string]bool{},
		mixed: map[string]bool{}, writers: map[writer]int64{}, now: map[string]known{}, unseen: map[int]started{}, toolWork: map[string]bool{}}
}

// writer is a process that opened a file for writing.
type writer struct {
	path string
	pid  int
}

// openForWriting says whether a process of the step has p open for writing.
func (st *stepState) openForWriting(p string) bool {
	for w := range st.writers {
		if w.path == p {
			return true
		}
	}
	return false
}

// known is a version of a file the step met, and when: the number of the log's event.
type known struct {
	hash string
	at   int
}

// started is a process start: the number of the log's event, and the process that started it.
type started struct{ at, parent int }

// startedBy says whether pid is by, or a process under it.
func startedBy(pid, by int, parentOf map[int]int) bool {
	for i := 0; pid > 0 && i < 64; i++ {
		if pid == by {
			return true
		}
		pid = parentOf[pid]
	}
	return false
}

// met notes that the step met p with hash h at event n, by its own write or a read.
func (st *stepState) met(p, h string, n int) {
	if h == "" {
		delete(st.now, p)
		return
	}
	st.now[p] = known{h, n}
}

// noteQuiet notes when a program that logs nothing may be writing. e is the log's nth event.
func (st *stepState) noteQuiet(e watch.Event, n int) {
	q := &st.s.quiet
	if st.typed {
		for pid, u := range st.unseen {
			if u.at == n {
				*q = append(*q, span{from: e.TS, program: filepath.Base(e.Path), pid: pid})
			}
		}
		if e.Op == "exec" { // it logs
			*q = slices.DeleteFunc(*q, func(s span) bool { return s.pid == e.PID })
		}
		return
	}
	switch {
	case len(st.unseen) > 0 && !st.isQuiet:
		*q, st.isQuiet = append(*q, span{from: e.TS, program: filepath.Base(e.Path)}), true
	case len(st.unseen) > 0:
		(*q)[len(*q)-1].until = e.TS
	case st.isQuiet && e.Op == "TASK":
		(*q)[len(*q)-1].until, st.isQuiet = e.TS, false
	case st.isQuiet: // its exec followed: it logs
		*q, st.isQuiet = (*q)[:len(*q)-1], false
	}
}

// replaced are the files of writes that the step read before it wrote them, as it read them.
func (st *stepState) replaced(writes []traceFile) (out []traceFile) {
	for _, w := range writes {
		if h := st.reads[w.Path]; h != "" && !sameHash(h, w.Hash) {
			out = append(out, traceFile{Path: w.Path, Hash: h, seen: st.seen[w.Path]})
		}
	}
	return out
}

// asRead are the hashes hashAsRead took, by path, size and mtime: a large file is hashed once, not for every step.
var asRead sync.Map

// hashAsRead is the hash of the file that e, a read the shim did not hash, names; "" when it is not as it was then.
func hashAsRead(e watch.Event) string {
	type version struct {
		path        string
		size, mtime int64
	}
	v := version{e.Path, e.Size, e.Mtime}
	same := func() bool {
		fi, err := os.Stat(e.Path)
		return err == nil && fi.Size() == v.size && fi.ModTime().UnixNano() == v.mtime
	}
	if !same() {
		return ""
	}
	if h, ok := asRead.Load(v); ok {
		return h.(string)
	}
	h, err := fileHash(e.Path)
	if err != nil || !same() {
		return ""
	}
	asRead.Store(v, h)
	return h
}

// readChanged says whether p, read with hash h, is another version than the step last met, and nothing the step did
// can have made it: no program that logs nothing (a static one: pandoc) was started since, by the console command that
// is still running or in a session that says nothing of its commands.
func (st *stepState) readChanged(p, h string) bool {
	k, ok := st.now[p]
	if !ok || h == "" || sameHash(k.hash, h) {
		return false
	}
	for _, u := range st.unseen {
		if u.at > k.at {
			return false
		}
	}
	return true
}

// steps are the log's steps, with the logs read together with it.
func (l *logFile) steps(root string) []*traceStep {
	f, err := os.Open(l.path)
	if err != nil {
		return nil
	}
	defer f.Close()
	marked := mentions(f, [][]byte{[]byte("\tTASK\t")}, make([]byte, 64*1024))
	info := logInfoOf(l.path)
	for _, c := range l.typed {
		info.ranIn = append(info.ranIn, c.first.Path)
	}
	steps := parseEvents(l.events(), marked, root, info)
	parts := l.parts
	if len(parts) == 0 {
		parts = []*logFile{l}
	}
	for _, p := range parts {
		if !p.unseen {
			continue
		}
		p.starts() // finds out whether it is a console: what a person types there is recorded
		if f := toolcall.SplitCmdline(p.first.Extra); !p.console && len(f) > 0 {
			for _, s := range steps {
				if name := filepath.Base(f[0]); !slices.Contains(s.unseen, name) {
					s.unseen = append(s.unseen, name)
				}
			}
		}
	}
	if l.pipe != nil {
		roots := rootForms(root)
		cmd, cwd := l.pipe.command(roots)
		for _, s := range steps {
			s.Command, s.Cwd = cmd, ""
			for _, r := range roots {
				if q, ok := strings.CutPrefix(cwd, r+"/"); ok {
					s.Cwd = q
				}
			}
		}
	}
	return steps
}

// rootForms are the checkout's folder and, when a link leads to it, its real path.
func rootForms(root string) []string {
	if real, err := filepath.EvalSymlinks(root); err == nil && real != root {
		return []string{root, real}
	}
	return []string{root}
}

// within says whether p is one of roots or lies in one.
func within(roots []string, p string) bool {
	return slices.ContainsFunc(roots, func(r string) bool { return p == r || strings.HasPrefix(p, r+"/") })
}

// parseTrace cuts one log into steps.
func parseTrace(r io.ReadSeeker, root string, l logInfo) []*traceStep {
	marked := mentions(r, [][]byte{[]byte("\tTASK\t")}, make([]byte, 64*1024))
	if _, err := r.Seek(0, io.SeekStart); err != nil {
		return nil
	}
	lr := newLogReader(r)
	return parseEvents(func() (watch.Event, int, bool) {
		e, ok := lr.next()
		return e, 0, ok
	}, marked, root, l)
}

// parseEvents cuts a log's events into steps. marked: it holds the end marks of a console's commands. root is the checkout: files outside it, and its .git and .kton, are no
// step's files. When the log's first process is one of l.owner, the log is that
// process's own, and a process whose parent the log never names (a subshell forked without exec: `$(…)`, a
// pipeline in a shell script) belongs to its step, not to a step of its own.
func parseEvents(next func() (watch.Event, int, bool), marked bool, root string, l logInfo) []*traceStep {
	roots := rootForms(root)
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
	var steps []*stepState
	stepOf := map[int]*stepState{}
	prog := map[int]string{}  // the program each process runs, by its last exec; a fork runs its parent's
	inTool := map[int]bool{}  // a process under a tool that builds its own program (selfBuilding); inherited
	parentOf := map[int]int{} // the parent each pid was last seen under: a pid seen under another parent is a new process
	var own *stepState        // the log owner's step, when the log is one process's own
	first, owned := true, false
	execed := map[int]bool{} // the processes that logged an exec
	within := func(p string) bool { return within(roots, p) }
	// apply notes what event e, the log's nth, says of st's files
	apply := func(st *stepState, e watch.Event, n int) {
		defer st.noteQuiet(e, n)
		s := st.s
		hash := func() string {
			if h := e.KV("sha256"); h != "" {
				return "sha256:" + h
			}
			return ""
		}
		switch e.Op {
		case "exec":
			delete(st.unseen, e.PID)
			execed[e.PID] = true
			if e.PID == s.rootPID {
				st.runs, st.typed = e.Extra, shellKindOf(e.Extra) == shellTyped
			}
			if within(e.Path) || slices.ContainsFunc(roots, func(r string) bool { return namesFolder(e.Extra, r) }) ||
				st.typed && slices.ContainsFunc(l.ranIn, within) { // opened at home, then cd
				st.here = true
			}
			prog[e.PID] = program(e.Extra)
			if selfBuilding(e.Extra) {
				inTool[e.PID] = true
			}
			if e.PID == s.rootPID && s.Command == "" {
				s.Command, s.Agent = command(e.Extra, s.Agent, e.Path, roots)
				if c, ok := rel(e.Path); ok {
					s.Cwd = c
				}
			}
		case "remote":
			if s.Remote == "" {
				s.Remote = e.Extra
			}
		case "agent":
			if s.Agent == "" {
				s.Agent = e.Path
			}
		case "open":
			p, ok := rel(e.Path)
			if !ok || strings.Contains(e.Mode, "d") {
				return
			}
			if e.Mode == "r" {
				if _, had := st.reads[p]; hash() == "" && e.KV("inherited") != "" && (had || st.writtenHere[p]) {
					return // a loop's program got the file the loop reads: nothing new, and its version is not known
				}
				if e.KV("unhashed") == "later" {
					st.later[p] = e
				}
				if st.readChanged(p, hash()) {
					if _, noted := st.mixed[p]; !noted {
						st.mixN = append(st.mixN, p)
						st.mixed[p] = !st.openForWriting(p) // no writer of the step's own that a later close could show
					}
				}
				st.met(p, hash(), n)
				if _, seen := st.reads[p]; !seen && !st.writtenHere[p] {
					st.reads[p], st.seen[p] = hash(), e.Mtime
					st.readN = append(st.readN, p)
				}
			} else {
				if _, waits := st.mixed[p]; waits && (e.KV("trunc") != "" || e.KV("new") != "") {
					st.mixed[p] = true // written anew: the close that follows says nothing about what was read before
				}
				st.writtenHere[p] = true
				st.writers[writer{p, e.PID}] = e.Size
			}
		case "inherit": // a program started with the file open: `cmd > log &`, a script's child
			if p, ok := rel(e.Path); ok && strings.Contains(e.Mode, "w") {
				st.writers[writer{p, e.PID}] = e.Size
			}
		case "closew":
			p, ok := rel(e.Path)
			if !ok {
				return
			}
			// closed as long as it was: a shell's redirect, which opens the file, copies the handle and closes the first
			if size, open := st.writers[writer{p, e.PID}]; open && size != e.Size {
				delete(st.writers, writer{p, e.PID})
			}
			if !contains(st.writeN, p) { // written again after it was deleted: still one file
				st.writeN = append(st.writeN, p)
			}
			if sure, waits := st.mixed[p]; waits && !sure {
				delete(st.mixed, p) // the step had it open for writing all along (`{ …; cat log; } > log`)
			}
			st.writes[p] = hash()
			st.met(p, hash(), n)
			st.left[p] = fileStat{e.Size, e.Mtime}
			if buildTools[prog[e.PID]] && inTool[e.PID] {
				st.toolWork[p] = true
			}
		case "rename":
			to, ok1 := rel(e.Path)
			from, ok2 := rel(e.Extra)
			if ok1 {
				st.met(to, st.now[from].hash, n)
			}
			delete(st.now, from)
			if h, had := st.writes[from]; ok2 && had {
				delete(st.writes, from)
				if ok1 {
					if !contains(st.writeN, to) {
						st.writeN = append(st.writeN, to)
					}
					st.writes[to] = h
					st.left[to] = st.left[from] // a rename keeps the size and mtime
				}
			}
		case "unlink":
			if p, ok := rel(e.Path); ok {
				delete(st.writes, p)
				delete(st.now, p)
			}
		case "TASK": // a console command is done: what it started has written what it had to write
			for pid, u := range st.unseen {
				if startedBy(u.parent, e.PID, parentOf) { // not what an R around this one started
					delete(st.unseen, pid)
				}
			}
		case "spawn":
			if cwd := spawnCwd(e); within(cwd) || slices.ContainsFunc(roots, func(r string) bool { return spawnNames(e, cwd, r) }) {
				st.here = true // the program may log nothing itself (a static one)
			} else if cwd != "" {
				break // started elsewhere, and it does not name the checkout: what changed here is not its work
			}
			if c, err := strconv.Atoi(e.KV("child")); err != nil {
				// a process that logged its exec has its log already: what takes its place now (nice X) may log nothing
				if l.logged != nil && !execed[e.PID] && !slices.Contains(l.owner, e.PID) && l.logged(e.PID, e.PPID, e.TS) {
					break
				}
				st.unseen[e.PID] = started{n, e.PPID} // the process is to become the program, unless its exec follows
			} else if !execed[c] && (l.logged == nil || !l.logged(c, e.PID, e.TS)) {
				// posix_spawn is logged once the child runs, which may have logged its exec already
				st.unseen[c] = started{n, e.PID}
			}
		}
	}
	for n := 1; ; n++ {
		e, of, ok := next() // of: the process whose log, joined to this one, the event is from
		if !ok {
			break
		}
		if first {
			first = false
			owned = slices.Contains(l.owner, e.PID)
		}
		st, parent := stepOf[e.PID], stepOf[e.PPID]
		if st == nil && parent == nil {
			st = stepOf[of]
		}
		if st == nil && parent == nil && own != nil {
			st = own // forked without exec under the log's owner: the log is inherited only by its descendants
		}
		switch {
		case parent != nil && parent != st:
			st = parent // a child of a known process (also a pid used again under another step)
		case of == 0 && st != nil && st != own && parent == nil && e.Op == "exec" && (st.s.rootPID != e.PID || st.s.rootPPID != e.PPID):
			st = nil // a pid used again by a new command
		}
		if st == nil {
			st = newStepState(e)
			steps = append(steps, st)
			if owned && own == nil {
				own = st
			}
		}
		stepOf[e.PID] = st
		if _, ok := prog[e.PID]; !ok {
			prog[e.PID] = prog[e.PPID]
		}
		if pp, ok := parentOf[e.PID]; !ok || pp != e.PPID {
			parentOf[e.PID] = e.PPID
			inTool[e.PID] = inTool[e.PPID] // a new process (or a pid used again): what its parent is
		}
		if _, here := rel(e.Path); of != 0 && here && slices.Contains([]string{"open", "closew", "rename", "unlink"}, e.Op) {
			st.joined = true
		}
		apply(st, e, n)
		if marked {
			st.command(e, n, apply)
		}
	}
	out := make([]*traceStep, 0, len(steps))
	for _, st := range steps {
		if len(st.cmds) > 0 && !runsScript(st.s.Command) && !runsScript(st.runs) {
			out = append(out, st.consoleSteps(roots, rel, l.origins)...)
			continue
		}
		for p, e := range st.later {
			st.reads[p] = hashAsRead(e)
		}
		// what a compiler or linker wrote under a tool that builds its own program is the tool's work (NONMEM
		// compiles the control stream into FSUBS.o and links nonmem); a person's own build keeps its result
		for _, p := range st.writeN {
			if h, ok := st.writes[p]; ok && !watch.Scratch(p) && !st.toolWork[p] {
				st.s.Writes = append(st.s.Writes, traceFile{Path: p, Hash: h, left: st.left[p]})
			}
		}
		for _, p := range st.readN {
			if watch.Scratch(p) {
				continue // a tool's work file, left by an earlier run
			}
			if _, written := st.writes[p]; !written {
				st.s.Reads = append(st.s.Reads, traceFile{Path: p, Hash: st.reads[p], seen: st.seen[p]})
			}
		}
		if st.joined {
			// Read without the other logs it was a step with fewer files, which may have been checked in under its id:
			// that record does not name the others.
			st.s.ID += "/joined"
		}
		st.s.Replaced = st.replaced(st.s.Writes)
		for _, p := range st.mixN {
			if _, still := st.mixed[p]; still && !watch.Scratch(p) && !st.toolWork[p] && !contains(st.s.Mixed, p) {
				st.s.Mixed = append(st.s.Mixed, p)
			}
		}
		if len(st.s.Writes) == 0 && len(st.s.Reads) == 0 && (len(st.s.quiet) == 0 || !st.here) {
			continue // touched no file of the checkout
		}
		out = append(out, st.s)
	}
	return out
}

// buildTools are the compilers and linkers a tool runs to build its own program (nmfe75 compiles the control
// stream): what they write under such a tool (selfBuilding) is the tool's work, never the step's result.
var buildTools = map[string]bool{
	"gfortran": true, "f95": true, "f77": true, "ifort": true, "ifx": true, "gcc": true, "cc": true, "g++": true,
	"c++": true, "clang": true, "cc1": true, "cc1plus": true, "f951": true, "as": true, "ld": true, "ld.bfd": true,
	"ld.gold": true, "collect2": true, "make": true, "gmake": true, "ninja": true, "cmake": true,
}

// selfBuilding says whether a command line runs a tool that compiles and links its own program before it runs
// it: NONMEM's nmfe*, run directly, as a shell's script (sh nmfe75 …) or as the first word of a shell's -c
// string. A file argument named nmfe… does not count.
func selfBuilding(cmdline string) bool {
	f := toolcall.SplitCmdline(cmdline)
	if len(f) == 0 {
		return false
	}
	nmfe := func(a string) bool { return strings.HasPrefix(filepath.Base(a), "nmfe") }
	if nmfe(f[0]) {
		return true
	}
	switch filepath.Base(f[0]) {
	case "sh", "bash", "dash", "zsh":
	default:
		return false
	}
	if len(f) >= 3 && f[1] == "-c" {
		w := toolcall.SplitCmdline(strings.TrimSpace(f[2]))
		return len(w) > 0 && nmfe(w[0])
	}
	return len(f) >= 2 && nmfe(f[1])
}

// program is the base name of the program a command line runs.
func program(cmdline string) string {
	f := toolcall.SplitCmdline(cmdline)
	if len(f) == 0 {
		return ""
	}
	return filepath.Base(f[0])
}

// command is the command the person ran, from the root process's command line: the shell's -c string
// rather than the shell, a script as the person named it rather than the interpreter its #! line started
// (typed), without a leading KTON_AGENT=… (the recorder's own mark, which also names the agent). cwd is
// where the process started, roots the checkout (and its real path).
func command(cmdline, agent, cwd string, roots []string) (string, string) {
	f := toolcall.SplitCmdline(cmdline)
	unwrapped := false
	if len(f) >= 3 && f[1] == "-c" {
		switch filepath.Base(f[0]) {
		case "sh", "bash", "dash", "zsh":
			cmdline, unwrapped = strings.TrimSpace(f[2]), true
		}
	}
	if !unwrapped {
		cmdline = typed(f, cmdline, cwd, roots)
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

// shebangRunners are the interpreters a #! line names: the kernel starts a script as <interpreter> [<its
// option>] <the script's path> <args>, so the log has the interpreter where the person typed the script.
var shebangRunners = map[string]bool{"sh": true, "bash": true, "dash": true, "zsh": true, "ksh": true, "env": true,
	"perl": true, "python": true, "python3": true, "Rscript": true, "ruby": true}

// typed is the command line f (cmdline) as the person typed it when its program is an interpreter by its
// absolute path, as a #! line names it, followed by a script's path: the script's name when it is the program
// PATH finds by that name (nmfe75, as improve's nmfe75 shim names it too), a path from cwd when it lies in the
// checkout (./fit.sh), else its name; never an absolute path of the machine. A script named without a path
// (sh fit.sh: the interpreter was typed), one that does not begin with "#!" (/usr/bin/python3 /p/x.py: the
// person typed the interpreter's path) and any other command line stay as they are.
func typed(f []string, cmdline, cwd string, roots []string) string {
	if len(f) < 2 || !filepath.IsAbs(f[0]) || !shebangRunners[filepath.Base(f[0])] {
		return cmdline
	}
	i := 1
	if filepath.Base(f[0]) == "env" { // #!/usr/bin/env python3: env, its options, the interpreter
		for i < len(f) && strings.HasPrefix(f[i], "-") {
			i++
		}
		i++
	}
	for i < len(f) && strings.HasPrefix(f[i], "-") { // the #! line's option (#!/bin/bash -e)
		i++
	}
	if i >= len(f) || !strings.Contains(f[i], "/") || !viaShebang(f[i], cwd) {
		return cmdline
	}
	return toolcall.ShellJoin(append([]string{scriptAsTyped(f[i], cwd, roots)}, f[i+1:]...))
}

// viaShebang says whether the script at p (from cwd when relative) can have been started through its #! line:
// it begins with "#!". A script without one ran because the person typed its interpreter (/usr/bin/python3
// /p/x.py), and that command line stays. A script that cannot be read now counts as started through its #! line.
func viaShebang(p, cwd string) bool {
	if !filepath.IsAbs(p) {
		if cwd == "" {
			return true
		}
		p = filepath.Join(cwd, p)
	}
	fh, err := os.Open(p)
	if err != nil {
		return true
	}
	defer fh.Close()
	head := make([]byte, 2)
	if _, err := io.ReadFull(fh, head); err != nil {
		return err != io.EOF && err != io.ErrUnexpectedEOF // shorter than "#!": read, and none
	}
	return string(head) == "#!"
}

// scriptAsTyped is how a person names the script at path p: as it is when relative, by its name when PATH finds
// it, from cwd (the step's working folder) when it lies in the checkout, else by its name.
func scriptAsTyped(p, cwd string, roots []string) string {
	if !filepath.IsAbs(p) {
		return p
	}
	name := filepath.Base(p)
	if lp, err := exec.LookPath(name); err == nil && sameFile(lp, p) {
		return name
	}
	for _, r := range roots {
		if q, ok := strings.CutPrefix(p, r+"/"); ok {
			if cwd != "" {
				if rel, err := filepath.Rel(cwd, p); err == nil { // where the command ran: ../bin/fit.sh too
					q = rel
				}
			}
			if !strings.Contains(q, "/") {
				q = "./" + q
			}
			return q
		}
	}
	return name
}

// sameFile says whether a and b are the same file.
func sameFile(a, b string) bool {
	fa, err1 := os.Stat(a)
	fb, err2 := os.Stat(b)
	return err1 == nil && err2 == nil && os.SameFile(fa, fb)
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
	w, ok := s.write(path)
	return w.Hash, ok
}

// write is the step's write of path.
func (s *traceStep) write(path string) (traceFile, bool) {
	for _, w := range s.Writes {
		if w.Path == path {
			return w, true
		}
	}
	return traceFile{}, false
}

// madeBy is the step that made path (relative to the checkout root) with hash: of the steps that left it with
// those bytes, the one whose write the file still is (its size and mtime), else the latest to start. Steps
// are ordered by the wall clock, which can step back between two runs; the file's own stat names the run that wrote
// it last whatever the clock did. nil when no step wrote those bytes.
func madeBy(steps []*traceStep, root, path, hash string) *traceStep {
	if hash == "" {
		return nil
	}
	var latest *traceStep
	for i := len(steps) - 1; i >= 0; i-- {
		w, ok := steps[i].write(path)
		if !ok || !sameHash(w.Hash, hash) {
			continue
		}
		if w.leftAsNow(filepath.Join(root, path)) {
			return steps[i]
		}
		if latest == nil {
			latest = steps[i]
		}
	}
	return latest
}
