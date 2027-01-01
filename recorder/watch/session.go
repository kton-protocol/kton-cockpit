package watch

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/kton-protocol/kton-cockpit/cockpit/toolcall"
)

// Session is one event log: one R session, one Positron kernel, one Claude session.
type Session struct {
	ID          string  `json:"id"`
	Log         string  `json:"log"`
	Project     string  `json:"project"`
	Start       int64   `json:"start_ns"`
	Last        int64   `json:"last_ns"`
	Closed      bool    `json:"closed"`
	CloseReason string  `json:"close_reason,omitempty"` // end | timeout | eof
	Script      string  `json:"script,omitempty"`       // the session is `R -f`/`Rscript` of this file
	Language    string  `json:"language,omitempty"`     // of its markers: r (ktonrec) or python (ktonrec.py); "" = r
	ScriptSHA   string  `json:"script_sha256,omitempty"`
	Where       string  `json:"where,omitempty"` // the directory its first command ran in (what watched folders are matched against)
	Tasks       []*Task `json:"tasks"`

	cls        *Classifier
	cur        *taskState
	seq        int
	owner      int              // pid whose markers count; others are an R a tool started underneath
	console    map[string]bool  // files the session's stdout/stderr go to (`R -f x.R > log`)
	redirects  map[int][]string // before any marker: write fds a process inherited from the session's own redirect
	producedBy map[string][]Ref // content hash → outputs that had it
	lastOutput map[string]*Output
	seenFiles  []FileOp          // project file versions seen since the service last took them (for the CAS)
	known      map[string]string // path → last content hash seen (closew, outputs)
	procs      map[int]bool
	tooling    map[int]bool // processes of the kton tooling itself (cockpit, ktonwatch …) and their children
	hashCache  map[string]string
	roots      []string // the log's hashed prefixes, for placing the session by where it ran
	placed     bool     // the project is settled: by ENV, or by the first command's directory
	escaped    bool     // the log's header says v2 or later: path and extra are escaped
	root       int      // the first process that wrote an event (not a marker)

	// Hash computes a file's content hash when the shim did not (files outside the hashed
	// prefixes). Replaceable in tests.
	Hash func(path string) (sum string, status string) `json:"-"`
}

type taskState struct {
	t          *Task
	written    map[string]bool
	closeSum   map[string]string
	closeAt    map[string][2]int64
	closeTS    map[string]int64 // when the file was last closed after writing: the write's time
	deleted    map[string]bool
	movedAway  map[string]bool
	firstRead  map[string]string
	readMtime  map[string]int64 // mtime when first read: a write changes it even if the bytes do not
	recreated  map[string]bool  // deleted or created anew in this task (a scratch file of the tool)
	inputIdx   map[string]bool
	listIdx    map[string]bool
	missingIdx map[string]bool
	sourceIdx  map[string]bool
	procs      map[int]bool
	spawns     map[int]Command // started, waiting for the program's own exec line
	opIdx      map[FileOp]bool
}

// op notes a file operation of a process on a project file once.
func (c *taskState) op(o FileOp) {
	if !c.opIdx[o] {
		c.opIdx[o] = true
		c.t.Ops = append(c.t.Ops, o)
	}
}

// seen hands a file version to the CAS right when the log shows it, not when the command ends:
// a tool may delete its files before (PsN zips its run directories at the end).
func (s *Session) seen(o FileOp) {
	if o.SHA256 != "" && !o.Outside && !Scratch(o.Path) {
		s.seenFiles = append(s.seenFiles, o)
	}
}

// TakeSeen returns the file versions seen since the last call, and forgets them.
func (s *Session) TakeSeen() []FileOp {
	out := s.seenFiles
	s.seenFiles = nil
	return out
}

func newTaskState(start int64) *taskState {
	return &taskState{
		t:       &Task{Start: start},
		written: map[string]bool{}, closeSum: map[string]string{}, closeAt: map[string][2]int64{}, closeTS: map[string]int64{},
		deleted: map[string]bool{}, movedAway: map[string]bool{}, firstRead: map[string]string{}, readMtime: map[string]int64{}, recreated: map[string]bool{},
		inputIdx: map[string]bool{}, listIdx: map[string]bool{}, missingIdx: map[string]bool{},
		sourceIdx: map[string]bool{}, procs: map[int]bool{}, spawns: map[int]Command{}, opIdx: map[FileOp]bool{},
	}
}

// NewSession starts an empty session. The classifier's Project may be left empty; the log
// header fills it.
func NewSession(id, log string, cls *Classifier) *Session {
	s := &Session{
		ID: id, Log: log, cls: cls,
		producedBy: map[string][]Ref{}, lastOutput: map[string]*Output{}, known: map[string]string{},
		procs: map[int]bool{}, tooling: map[int]bool{}, hashCache: map[string]string{}, console: map[string]bool{}, redirects: map[int][]string{},
	}
	s.Hash = s.hashFile
	s.Project = cls.Project
	s.cur = newTaskState(0)
	return s
}

// Classifier exposes the session's path rules (read-only use).
func (s *Session) Classifier() *Classifier { return s.cls }

// PIDs are all processes the session has seen.
func (s *Session) PIDs() []int {
	var out []int
	for p := range s.procs {
		out = append(out, p)
	}
	sort.Ints(out)
	return out
}

func (s *Session) hashFile(p string) (string, string) {
	st, err := os.Stat(p)
	if err != nil {
		return "", "gone"
	}
	key := fmt.Sprintf("%s|%d|%d", p, st.Size(), st.ModTime().UnixNano())
	if h, ok := s.hashCache[key]; ok {
		return h, "hashed-by-watcher"
	}
	f, err := os.Open(p)
	if err != nil {
		return "", "gone"
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", "gone"
	}
	sum := hex.EncodeToString(h.Sum(nil))
	s.hashCache[key] = sum
	return sum, "hashed-by-watcher"
}

// Line feeds one raw log line (header or event).
func (s *Session) Line(line string) {
	if h, ok := ParseHeader(line); ok {
		s.escaped = h.Escaped()
		if len(h.Hash) > 0 && s.cls.Project == "" {
			s.cls.Project = h.Hash[0] // until the first command says where it runs
			s.Project = h.Hash[0]
			s.roots = h.Hash
		}
		return
	}
	parse := Parse
	if s.escaped {
		parse = ParseEscaped
	}
	if e, ok := parse(line); ok {
		s.Handle(e)
	}
}

// Handle applies one event.
func (s *Session) Handle(e Event) {
	if s.Closed {
		return
	}
	if s.Start == 0 {
		s.Start = e.TS
		s.cur.t.Start = e.TS
	}
	if e.TS > s.Last {
		s.Last = e.TS
	}
	switch e.Op {
	case "TASK", "END", "SOURCE", "ENV", "VARS", "DERIVE":
	default:
		if s.root == 0 {
			s.root = e.PID
		}
	}
	// the kton tooling never observes itself (MH 12.11.): a process that is the cockpit, ktonwatch or a
	// reproduction, and everything it starts (git, curl, the improve CLI …), is not part of the person's work
	switch e.Op {
	case "TASK", "END", "SOURCE", "ENV", "VARS", "DERIVE":
	default:
		if s.tooling == nil { // a session restored from the store
			s.tooling = map[int]bool{}
		}
		if s.tooling[e.PPID] && e.PPID != 0 {
			s.tooling[e.PID] = true
		}
		if e.Op == "exec" && isTooling(e.Extra) {
			s.tooling[e.PID] = true
		}
		if s.tooling[e.PID] {
			return
		}
	}
	c := s.cur
	t := c.t
	switch e.Op {
	case "TASK", "END", "SOURCE", "ENV", "VARS", "DERIVE":
		if s.owner == 0 {
			s.owner = e.PID
			// a traced wrapper (`sh run.sh` with `R -f x.R > log` in it): the redirect the
			// marking R received is its console, not an output of its first command
			for _, p := range s.redirects[e.PID] {
				s.console[p] = true
			}
		} else if e.PID != s.owner && s.procs[e.PID] {
			// markers of a nested R session (one a tool started underneath): that R is itself a
			// traced process. A marker from a process the shim never saw is the session's own,
			// written from outside, like the Claude Code hook that marks each Bash command from a
			// new, untraced process.
			return
		}
	default:
		c.procs[e.PID] = true
		s.procs[e.PID] = true
		if e.PPID != 0 {
			if t.Parents == nil {
				t.Parents = map[int]int{}
			}
			if _, ok := t.Parents[e.PID]; !ok {
				t.Parents[e.PID] = e.PPID
			}
		}
	}
	switch e.Op {
	case "exec":
		cmdline := lineCmdline(e.Mode, e.Extra)
		prog := ""
		if f := toolcall.SplitCmdline(cmdline); len(f) > 0 {
			prog = f[0]
		}
		t.Commands = append(t.Commands, Command{PID: e.PID, PPID: e.PPID, Program: prog, Cmdline: cmdline, Cwd: e.Path})
		if !s.placed {
			s.placeBy(e.Path)
		}
		delete(c.spawns, e.PID)
		if s.Script == "" && s.owner == 0 && s.seq == 0 {
			s.Script = rScriptArg(cmdline, e.Path)
		}
	case "spawn":
		pid := e.PID
		if ch := e.KV("child"); ch != "" {
			fmt.Sscan(ch, &pid)
		}
		argv := e.Extra
		if i := strings.Index(argv, "argv="); i >= 0 {
			argv = argv[i+5:]
		}
		c.spawns[pid] = Command{PID: pid, PPID: e.PID, Program: e.Path, Cmdline: lineCmdline(e.Mode, argv)}
	case "connect":
		s.connect(t, e)
	case "open", "inherit":
		s.open(c, e)
	case "closew":
		if cl := s.cls.Class(e.Path); cl == ClassProject || cl == ClassOutside {
			o := FileOp{PID: e.PID, Op: "c", Path: e.Path, SHA256: e.KV("sha256"), Outside: cl == ClassOutside}
			c.op(o)
			s.seen(o)
		}
		c.closeSum[e.Path] = e.KV("sha256")
		c.closeAt[e.Path] = [2]int64{e.Size, e.Mtime}
		c.closeTS[e.Path] = e.TS
		if h := e.KV("sha256"); h != "" {
			s.known[e.Path] = h
			if !c.written[e.Path] {
				s.closedLater(e.Path, h, e.TS)
			}
		}
	case "rename":
		src, dst := e.Extra, e.Path
		if cl := s.cls.Class(src); cl == ClassProject {
			c.op(FileOp{PID: e.PID, Op: "d", Path: src}) // gone from where it was
		}
		if c.written[src] {
			delete(c.written, src)
			c.movedAway[src] = true
		}
		if h, ok := c.closeSum[src]; ok {
			c.closeSum[dst] = h
			c.closeAt[dst] = c.closeAt[src]
			delete(c.closeSum, src)
			delete(c.closeAt, src)
		} else if h, ok := s.known[src]; ok {
			c.closeSum[dst] = h
		}
		if h, ok := s.known[src]; ok {
			s.known[dst] = h
			delete(s.known, src)
		}
		c.written[dst] = true
		delete(c.deleted, dst)
		if h := c.closeSum[dst]; h != "" && s.cls.Class(dst) == ClassProject {
			o := FileOp{PID: e.PID, Op: "c", Path: dst, SHA256: h}
			c.op(o)
			s.seen(o)
		}
	case "unlink":
		if s.cls.Class(e.Path) == ClassProject {
			c.op(FileOp{PID: e.PID, Op: "d", Path: e.Path})
		}
		if c.written[e.Path] {
			c.deleted[e.Path] = true
		}
		c.recreated[e.Path] = true
		delete(s.known, e.Path)
	case "openfail":
		if s.cls.Class(e.Path) == ClassProject {
			c.op(FileOp{PID: e.PID, Op: "m", Path: e.Path}) // per process, for the calls
			if !c.missingIdx[e.Path] {
				c.missingIdx[e.Path] = true
				t.Missing = append(t.Missing, e.Path)
			}
		}
	case "SOURCE":
		if !c.sourceIdx[e.Path] {
			c.sourceIdx[e.Path] = true
			t.Sources = append(t.Sources, Source{Path: e.Path, Class: s.cls.Class(e.Path)})
		}
	case "ENV":
		s.cls.AddEnv(strings.Split(e.Path, ",")...)
		if l := e.KV("lang"); l != "" {
			s.Language = l
		}
		if p := e.KV("project"); p != "" {
			// the session says where it works; more specific than the broad hashed prefix
			s.cls.Project, s.Project = p, p
			s.placed = true
		}
		// What the runtime read and wrote before it could say where it works is its start, and so
		// environment unless it is in the project: the shell profile it came up through, its own
		// bytecode cache, the connection file of the kernel supervisor. No user code ran yet.
		kept := t.Inputs[:0]
		for _, in := range t.Inputs {
			if in.Class = s.cls.Class(in.Path); in.Class != ClassProject {
				t.EnvFiles++
				continue
			}
			kept = append(kept, in)
		}
		t.Inputs = kept
		for p := range c.written {
			if s.cls.Class(p) != ClassProject {
				delete(c.written, p)
			}
		}
		t.Missing = nil // looked for at start (R's .Rhistory), not by a command
		c.missingIdx = map[string]bool{}
		listed := t.Listings[:0]
		for _, l := range t.Listings {
			if s.cls.Class(l) == ClassProject {
				listed = append(listed, l)
			}
		}
		t.Listings = listed
	case "DERIVE":
		if d, ok := parseDerive(e); ok {
			t.Derives = append(t.Derives, d)
		}
	case "VARS":
		for _, kv := range strings.Split(e.Extra, ";") {
			if n, d, ok := strings.Cut(kv, "="); ok && n != "" {
				t.Vars = append(t.Vars, parseVar(n, d))
			}
		}
	case "TASK":
		if e.Mode == "paused" {
			// run while recording was off (ktonrec, ktonrec.py): the shim looks at PAUSED at
			// most once a second and may have logged some of it. None of it is kept, not even
			// for the store, and the next command does not inherit it.
			s.forget(c)
			s.cur = newTaskState(e.TS)
			return
		}
		t.ID, t.Status, t.Expr, t.End = e.Path, e.Mode, e.Extra, e.TS
		s.finish()
		s.cur = newTaskState(e.TS)
	case "END":
		s.Close("end", e.TS)
	}
}

func (s *Session) connect(t *Task, e Event) {
	class := e.KV("class")
	if class == "" { // logs from before the shim classified
		switch {
		case strings.HasPrefix(e.Path, "unix:"):
			class = "unix"
		case strings.HasPrefix(e.Path, "inet:127."), strings.HasPrefix(e.Path, "inet6:[::1]"):
			class = "loopback"
		default:
			class = "remote"
		}
	}
	rc, errno := e.KV("rc"), e.KV("errno")
	if rc == "" { // old format "rc=-1 errno=115"
		fmt.Sscanf(e.Extra, "rc=%s errno=%s", &rc, &errno)
	}
	t.Network = append(t.Network, Net{PID: e.PID, Address: e.Path, Class: class, OK: rc == "0" || errno == "115", ts: e.TS})
}

// arkBackground: Positron's R kernel (ark) fetches a package's sources from CRAN into its own cache
// (~/.cache/oak/source/…, for source references) in the background, from the console's own process,
// while a command runs (mh3, 12.11.: '⚠ connection to inet:137.208.57.37:443' on data-prep.R, which never
// touches the network). The same process writing into that cache within a few seconds after a remote
// connection shows whose it was: the session's, not the step's.
const arkBackgroundWindow = 5_000_000_000

func arkBackground(t *Task, e Event) {
	if !strings.Contains(e.Path, "/.cache/oak/") || (e.Mode != "w" && e.Mode != "rw") {
		return
	}
	for i := len(t.Network) - 1; i >= 0; i-- {
		n := &t.Network[i]
		if n.PID == e.PID && n.Class == "remote" && n.ts <= e.TS && e.TS-n.ts <= arkBackgroundWindow {
			n.Class, n.Why = "background", "Positron's R kernel fetching package sources into ~/.cache/oak"
		}
	}
}

// toolingPrograms: the kton tooling's own programs. Not the NONMEM shim (cockpit-improve-nmfe75, nmfe75)
// nor kton-call: they stand for the person's tool call and write its lines themselves.
var toolingPrograms = map[string]bool{"cockpit": true, "cockpit-improve": true, "ktonwatch": true}

// isTooling: a command line whose program (behind env and its assignments) is the kton tooling
func isTooling(cmdline string) bool {
	f := toolcall.SplitCmdline(cmdline)
	for len(f) > 0 && (filepath.Base(f[0]) == "env" || strings.HasPrefix(f[0], "-") || strings.Contains(f[0], "=")) {
		f = f[1:]
	}
	return len(f) > 0 && toolingPrograms[filepath.Base(f[0])]
}

func (s *Session) open(c *taskState, e Event) {
	t := c.t
	arkBackground(t, e)
	class := s.cls.Class(e.Path)
	switch class {
	case ClassSelf, ClassSystem:
		return
	case ClassEnv:
		t.EnvFiles++
		return
	}
	if strings.HasSuffix(e.Mode, "d") {
		if class != ClassTemp && !c.listIdx[e.Path] {
			c.listIdx[e.Path] = true
			t.Listings = append(t.Listings, e.Path)
		}
		return
	}
	mode := strings.TrimSuffix(e.Mode, "d")
	writes := strings.Contains(mode, "w")
	if e.Op == "inherit" && s.owner == 0 && s.seq == 0 {
		if !c.written[e.Path] {
			s.console[e.Path] = true // the session's own console log, before any command
			return
		}
		// a file the session opened itself and handed to a child (`awk … > out.csv` in a
		// script) is an output, unless that child turns out to be the marking R (see above)
		s.redirects[e.PID] = append(s.redirects[e.PID], e.Path)
	}
	if e.Op == "inherit" || class == ClassTemp {
		if writes {
			c.written[e.Path] = true
		}
		return
	}
	fresh := e.KV("new") == "1" || e.KV("trunc") == "1"
	if class == ClassProject || class == ClassOutside {
		if strings.HasPrefix(mode, "r") && !fresh {
			o := FileOp{PID: e.PID, Op: "r", Path: e.Path, SHA256: e.KV("sha256"), Outside: class == ClassOutside}
			if o.Outside && o.SHA256 == "" && e.KV("unhashed") != "large" && stillAsRead(e) {
				o.SHA256, _ = s.Hash(e.Path) // the shim hashes the project only; a reuse checks this one too
			}
			c.op(o)
			s.seen(o)
		}
		if writes {
			c.op(FileOp{PID: e.PID, Op: "w", Path: e.Path, Outside: class == ClassOutside})
		}
	}
	if s.Script != "" && e.Path == s.Script && s.ScriptSHA == "" {
		s.ScriptSHA = e.KV("sha256")
	}
	if strings.HasPrefix(mode, "r") && !fresh && !c.written[e.Path] {
		h, st := e.KV("sha256"), "observed"
		switch {
		case e.KV("unhashed") == "large":
			st = "unhashed-large"
		case h == "":
			h, st = s.Hash(e.Path)
		}
		key := e.Path + "\x00" + h
		if !c.inputIdx[key] {
			c.inputIdx[key] = true
			in := &Input{Path: e.Path, Class: class, SHA256: h, Status: st, PID: e.PID, LastRead: e.TS}
			s.link(in)
			t.Inputs = append(t.Inputs, in)
		} else {
			for _, in := range t.Inputs {
				if in.Path == e.Path && in.SHA256 == h {
					in.LastRead = e.TS
				}
			}
		}
		if _, ok := c.firstRead[e.Path]; !ok {
			c.firstRead[e.Path] = h
			c.readMtime[e.Path] = e.Mtime
		}
	}
	if writes {
		c.written[e.Path] = true
		if fresh {
			c.recreated[e.Path] = true
		}
	}
}

// racyNS: a file modified this shortly before it was read may have been rewritten with the
// same size inside one mtime tick (the shim's rule for its hash cache, too).
const racyNS = 2_000_000_000

// stillAsRead: the file as it is now is the one the event read, as far as size and mtime tell,
// and its mtime was not racy at the read. The watcher may process a line long after it was
// written (catch-up, restart); hashing today's bytes then would name the wrong input.
func stillAsRead(e Event) bool {
	st, err := os.Stat(e.Path)
	return err == nil && e.Mtime != 0 && st.Size() == e.Size && st.ModTime().UnixNano() == e.Mtime && e.TS-e.Mtime >= racyNS
}

// link connects an input to the earlier output it came from. Only the same path counts as
// provenance: a different file with the same bytes (pharmpy's dataset copy, two identical CSVs)
// is a coincidence of content, recorded but not followed.
func (s *Session) link(in *Input) {
	if in.SHA256 == "" || in.SHA256 == EmptySHA256 {
		return
	}
	if prev, ok := s.lastOutput[in.Path]; ok {
		if prev.SHA256 == in.SHA256 {
			for i := len(s.producedBy[in.SHA256]) - 1; i >= 0; i-- {
				if r := s.producedBy[in.SHA256][i]; r.Path == in.Path {
					in.From = []Ref{r}
					return
				}
			}
		} else {
			in.Status = "changed-outside" // written by a task, then changed by nothing that was recorded
			return
		}
	}
	seen := map[string]bool{}
	for _, r := range s.producedBy[in.SHA256] {
		if !seen[r.Path] && r.Path != in.Path {
			seen[r.Path] = true
			in.SameAs = append(in.SameAs, r)
		}
	}
}

// forget drops what a paused command touched from the file versions waiting for the store.
func (s *Session) forget(c *taskState) {
	touched := map[string]bool{}
	for p := range c.written {
		touched[p] = true
	}
	for p := range c.firstRead {
		touched[p] = true
	}
	kept := s.seenFiles[:0]
	for _, o := range s.seenFiles {
		if !touched[o.Path] {
			kept = append(kept, o)
		}
	}
	s.seenFiles = kept
}

// closedLater: a file a finished task opened for writing is closed in a later task (R's png() opens gof.png in
// the plot's step, dev.off() in the next writes and closes it). That task ended without a closew, so the watcher
// hashed the file itself, and what it read depends on when it read the log: before the close it is still empty,
// the output was noise and the file had no producer (A.11 of the recorded flow, a 404 for gof.png about one run
// in three). The shim's hash at the close is what the file became: it replaces the watcher's own reading.
func (s *Session) closedLater(p, h string, ts int64) {
	prev, ok := s.lastOutput[p]
	if !ok || prev.Status != "hashed-by-watcher" || prev.SHA256 == h {
		return
	}
	var by *Task
	for i := len(s.Tasks) - 1; i >= 0 && by == nil; i-- {
		for _, o := range s.Tasks[i].Outputs {
			if o == prev {
				by = s.Tasks[i]
				break
			}
		}
	}
	if by == nil {
		return
	}
	if old := s.producedBy[prev.SHA256]; len(old) > 0 {
		kept := old[:0]
		for _, r := range old {
			if r != (Ref{Task: by.ID, Path: p}) {
				kept = append(kept, r)
			}
		}
		s.producedBy[prev.SHA256] = kept
	}
	prev.SHA256, prev.Status, prev.WrittenAt = h, "observed", ts
	if h != EmptySHA256 {
		s.producedBy[h] = append(s.producedBy[h], Ref{Task: by.ID, Path: p})
	}
}

func (s *Session) finish() {
	c := s.cur
	t := c.t
	s.seq++
	t.Seq = s.seq
	// a file the command looked for and then created itself was not missing
	stillMissing := t.Missing[:0]
	for _, m := range t.Missing {
		if !c.written[m] {
			stillMissing = append(stillMissing, m)
		}
	}
	t.Missing = stillMissing
	paths := make([]string, 0, len(c.written))
	for p := range c.written {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	for _, p := range paths {
		if s.console[p] {
			continue
		}
		if c.deleted[p] || s.cls.Class(p) == ClassTemp {
			t.Temporary = append(t.Temporary, p)
			continue
		}
		h, ok := c.closeSum[p]
		st := "observed"
		if ok && h == "" {
			st = "unhashed-large"
		}
		if !ok {
			// no closew: written through something the shim did not see close. Ask the file.
			if h, st = s.Hash(p); st == "gone" {
				t.Temporary = append(t.Temporary, p)
				continue
			}
		}
		// ... and a process the shim cannot see (a static binary: pandoc embedding resources)
		// may have written it again after the last write the shim saw. When the file changed
		// after that write but before the command ended, it is the command's output; a change
		// after the end (a hand edit) is not.
		if at, seen := c.closeAt[p]; ok && h != "" && seen && t.End > 0 {
			// A program the shim cannot see may finish its write just after the step's end marker
			// (11.11.: pandoc's final report.html, 68 ms after the console's marker on /mnt/c,
			// where Windows sets the time when the file is closed): a short grace then.
			grace := int64(0)
			if len(c.spawns) > 0 {
				grace = unseenGrace
			}
			if mt, okm := fileMtime(p); okm && mt != at[1] && mt <= t.End+grace {
				if dh, dst := s.Hash(p); dh != "" && dh != h && dst != "gone" {
					h, st = dh, "written-unseen"
					o := FileOp{PID: lastWriter(t, p), Op: "c", Path: p, SHA256: h}
					c.op(o)
					s.seen(o)
				}
			}
		}
		// A closew hash is never replaced by what is on disk now: the watcher may read the log
		// after someone edited the file by hand, and that edit is not this task's output.
		if fr, read := c.firstRead[p]; read && fr == h && !c.recreated[p] && !c.rewrote(p) {
			continue // opened for writing, left unchanged: not an output
		}
		// environment and system files are never outputs, however they were written: git writes .git/index
		// and its refs by renaming a .lock into place (MH 12.11., jf1-git3: the cockpit's commits filled the
		// observations with .git files), and a rename marks its target written whatever its class
		if cl := s.cls.Class(p); cl == ClassEnv || cl == ClassSystem || cl == ClassSelf {
			continue
		}
		out := &Output{Path: p, Class: s.cls.Class(p), SHA256: h, Status: st, WrittenAt: c.closeTS[p]}
		if prev, ok := s.lastOutput[p]; ok && prev.SHA256 != h {
			prev.Overwritten = true
		}
		s.lastOutput[p] = out
		if h != "" && h != EmptySHA256 {
			s.producedBy[h] = append(s.producedBy[h], Ref{Task: t.ID, Path: p})
		}
		s.known[p] = h
		t.Outputs = append(t.Outputs, out)
	}
	// programs and scripts the task started are environment, not data (bash reads nmfe75)
	progs := map[string]bool{}
	for _, cm := range t.Commands {
		for _, f := range toolcall.SplitCmdline(cm.Cmdline) {
			if strings.HasPrefix(f, "/") {
				progs[f] = true
				if r, err := filepath.EvalSymlinks(f); err == nil {
					progs[r] = true
				}
			}
		}
	}
	kept := t.Inputs[:0]
	for _, in := range t.Inputs {
		if progs[in.Path] && in.Class != ClassProject {
			t.EnvFiles++
			continue
		}
		if c.written[in.Path] {
			if h, ok := c.closeSum[in.Path]; !ok || h != in.SHA256 || c.recreated[in.Path] || c.rewrote(in.Path) {
				in.Rewritten = true
			}
		}
		kept = append(kept, in)
	}
	t.Inputs = kept
	for p := range c.movedAway {
		if !c.written[p] {
			t.Temporary = append(t.Temporary, p) // written, then renamed into its final place
		}
	}
	sort.Strings(t.Temporary)
	for _, sp := range c.spawns {
		t.Unrecorded = append(t.Unrecorded, sp)
	}
	sort.Slice(t.Unrecorded, func(i, j int) bool { return t.Unrecorded[i].PID < t.Unrecorded[j].PID })
	for p := range c.procs {
		t.PIDs = append(t.PIDs, p)
	}
	t.Script, t.ScriptSHA = s.Script, s.ScriptSHA
	sort.Ints(t.PIDs)
	if t.ID == "tail" && len(t.Inputs)+len(t.Outputs)+len(t.Commands)+len(t.Network)+len(t.Missing) == 0 {
		return
	}
	valueStates(s.Tasks, t)
	// pharmpy: the model files it wrote and where their models came from, followed back over the whole
	// session now (later readers see only the tasks with files, derive.go)
	if len(t.Derives) > 0 && s.Project != "" {
		t.ModelOrigins = modelOriginsIn(append(append([]*Task{}, s.Tasks...), t), t, RepoRoot(s.Project))
	}
	s.Tasks = append(s.Tasks, t)
}

// placeBy settles the project of a session that does not say it (a plain Rscript or python run,
// a terminal) by where its first command ran: the repository around that directory (.git or
// .kton/cockpit.config.json) when it lies within a hashed prefix, else the most specific prefix that
// holds it. Before, the first hashed prefix was taken, so with several (or a broad one such as
// /mnt/c/dev) a batch run in a repository was filed under the wrong project.
func (s *Session) placeBy(cwd string) {
	if cwd == "" || !filepath.IsAbs(cwd) {
		return
	}
	s.placed = true
	s.Where = cwd
	base := ""
	for _, r := range s.roots {
		r = filepath.Clean(r)
		if (cwd == r || strings.HasPrefix(cwd, r+"/")) && len(r) > len(base) {
			base = r
		}
	}
	if base == "" {
		return // ran outside everything hashed: keep the first prefix, as before
	}
	project := base
	if repo := RepoRoot(cwd); repo != cwd || isRepoDir(cwd) {
		if repo == base || strings.HasPrefix(repo, base+"/") {
			project = repo
		}
	}
	s.cls.Project, s.Project = project, project
}

func isRepoDir(d string) bool {
	for _, m := range []string{ConfigFile, ".git"} {
		if _, err := os.Stat(filepath.Join(d, m)); err == nil {
			return true
		}
	}
	return false
}

// Close ends the session: what came after the last marker becomes the task "tail".
func (s *Session) Close(reason string, ts int64) {
	if s.Closed {
		return
	}
	t := s.cur.t
	t.ID, t.Status, t.Expr, t.End = "tail", "-", "(after the last command)", ts
	s.finish()
	s.Closed = true
	s.CloseReason = reason
	// what only reading needs: a closed session reads no more lines, and thousands of them are
	// kept at once (ddmanymore's batch: 12,000 sessions held 6.7 GB at startup)
	s.cur, s.producedBy, s.lastOutput, s.known = nil, nil, nil, nil
	s.procs, s.hashCache, s.console, s.redirects = nil, nil, nil, nil
}

// rewrote: the file's mtime at its last tracked close differs from when it was first read, so
// the task wrote it, even if the bytes came out the same (a NONMEM rerun of the same model).
func (c *taskState) rewrote(p string) bool {
	at, ok := c.closeAt[p]
	rm, read := c.readMtime[p]
	return ok && read && at[1] != 0 && rm != 0 && at[1] != rm
}

// lineCmdline puts a logged command line in the quoted form. A line in mode q quotes its
// arguments (the v3 shim, kton-call); any other was joined by spaces, so its words are its
// arguments and a quote in one is just a character. Per line, not per log: an older shim or
// another writer may append to the same log.
func lineCmdline(mode, line string) string {
	if mode == "q" {
		return line
	}
	return toolcall.ShellJoin(strings.Fields(line))
}

// rScriptArg: the file of `R -f x.R`, `R --file=x.R`, `Rscript x.R`, made absolute against cwd.
func rScriptArg(cmdline, cwd string) string {
	f := toolcall.SplitCmdline(cmdline)
	if len(f) == 0 {
		return ""
	}
	prog := filepath.Base(f[0])
	if prog != "R" && prog != "Rscript" {
		return ""
	}
	path := ""
	for i := 1; i < len(f); i++ {
		if f[i] == "--args" || prog == "Rscript" && path != "" {
			break // the rest is the script's own: Rscript fit.R --file=in.csv
		}
		switch {
		case f[i] == "-f" && i+1 < len(f):
			path = f[i+1]
		case strings.HasPrefix(f[i], "--file="):
			path = strings.TrimPrefix(f[i], "--file=")
		case prog == "Rscript" && !strings.HasPrefix(f[i], "-") && path == "":
			path = f[i]
		}
	}
	if path == "" || !strings.HasSuffix(strings.ToLower(path), ".r") {
		return ""
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(cwd, path)
	}
	return filepath.Clean(path)
}

// fileMtime: a file's modification time in ns; replaceable in tests.
var fileMtime = func(p string) (int64, bool) {
	fi, err := os.Stat(p)
	if err != nil {
		return 0, false
	}
	return fi.ModTime().UnixNano(), true
}

// lastWriter: the process that last finished writing p in this task, as far as the shim saw.
func lastWriter(t *Task, p string) int {
	pid := 0
	for _, o := range t.Ops {
		if o.Path == p && (o.Op == "c" || o.Op == "w") {
			pid = o.PID
		}
	}
	return pid
}

// OwnLog: the session has no markers and its log is its first process's own (a %p log, named
// after that pid, maybe with -2 …): a terminal command, an Rscript run. Once its processes are
// gone nothing can add to it, so its one step is finished (MH 11.11.: publish a step as soon as
// it ended). A log with markers can still get them from outside (the Claude Code hook writes a
// TASK per Bash command, between processes), and a fixed log name can be shared by later runs.
func (s *Session) OwnLog() bool {
	if s.owner != 0 || s.root == 0 {
		return false
	}
	base := strings.TrimSuffix(filepath.Base(s.Log), filepath.Ext(s.Log))
	return ownLogName(base, s.root)
}

func ownLogName(base string, pid int) bool {
	p := fmt.Sprint(pid)
	if i := strings.LastIndex(base, "-"); i > 0 && strings.HasSuffix(base[:i], p) && isDigits(base[i+1:]) {
		base = base[:i] // <pid>-2
	}
	if !strings.HasSuffix(base, p) {
		return false
	}
	before := strings.TrimSuffix(base, p)
	return before == "" || !isDigits(before[len(before)-1:])
}

func isDigits(x string) bool {
	if x == "" {
		return false
	}
	for _, r := range x {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// unseenGrace: how long after a step's end a write by a program the shim could not see (a static
// binary the step started) still counts as the step's.
const unseenGrace = int64(2e9)

// Console: the session is a console that marks its executions (ktonrec in R or Python), not a
// terminal or a script run.
func (s *Session) Console() bool { return s.owner != 0 }
