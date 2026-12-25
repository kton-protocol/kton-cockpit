package watch

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/kton-protocol/kton-cockpit/cockpit/toolcall"
	"github.com/kton-protocol/kton-cockpit/recorder/internal/dirfiles"
)

// Service follows every log in a trace directory, one session per *.tsv, and keeps the
// resulting observations in a store directory (one JSON file per session). It is the
// recorder's only state, and it is a cache: delete the store and the logs rebuild it.
type Service struct {
	Dir   string // where shims write logs (…/kton-cockpit/trace)
	Store string // where observations are kept (…/kton-cockpit/observations)
	Idle  time.Duration
	// Exited closes a session that owns its log (Session.OwnLog: a terminal command, an Rscript
	// run) this long after its processes are gone, instead of Idle: its step is finished and can
	// be published while other sessions go on (MH 11.11.). 0: Idle for every session.
	Exited time.Duration
	// OldEvery: how often a log MaxAge left out is looked at again for growth (0: every poll).
	OldEvery time.Duration
	// MaxAge, when set, leaves out logs and stored sessions without data for longer: the
	// service then holds recent work only (a week of batch runs did not fit a 12 GB machine)
	MaxAge        time.Duration
	Web           string // a kton-web checkout: its graph viewer draws the observations
	NewClassifier func() *Classifier
	Logf          func(format string, args ...any)

	// CAS, when set, keeps the inputs and outputs of every tool call by their hash.
	CAS *toolcall.CAS

	// Placer, when set, finds where a story's sources reside (asks the cockpit).
	Placer *Placer

	// Notes are the drafts of descriptions and rationales per story step (Load opens them).
	Notes *Notes

	// Edits are the story editor's corrections and declared steps (Load opens them).
	Edits *Edits

	// Values: the R values the person saved from a story, by hash (Load opens them).
	Values *Values

	// Heuristics: the workspace scripts the person registered to reconstruct steps (Load opens them).
	Heuristics *Heuristics

	// UI passes what the MCP tools ask of the editor to the listening windows (Load makes it).
	UI *UIHub

	// Watched: the folders recorded and the sessions kept (Load opens it); HashFile is where the
	// folders go for the shim (KTON_TRACE_HASH=@<HashFile>).
	Watched  *Watched
	HashFile string

	allowedMu sync.Mutex
	allowed   map[string]string // registry id → a repository the MCP tools admitted (AllowRegistry)

	mu       sync.RWMutex
	tooOld   map[string]time.Time // log → its mtime when MaxAge left it out (read again once it grows)
	oldAt    time.Time            // when the left-out logs were last looked at again
	archived map[string]bool      // session\x00task whose call files were handed to the CAS
	callMemo sync.Map             // the calls of a task, until it grows (callsOf)
	sessions map[string]*tracked
	origins  []Origin
	oSize    int64
}

type tracked struct {
	s        *Session
	f        *os.File
	r        *bufio.Reader
	partial  string
	lastData time.Time
	dirty    bool
}

// OriginsFile is where the Positron extension writes executions, next to the logs.
const OriginsFile = "positron-exec.jsonl"

func (sv *Service) logf(format string, args ...any) {
	if sv.Logf != nil {
		sv.Logf(format, args...)
	}
}

// Load reads sessions a previous run stored whose log is gone. A session whose log still
// exists is read again from the log, so a newer watcher's rules apply to it: the store is a
// cache, the logs are the record.
func (sv *Service) Load() error {
	sv.mu.Lock()
	defer sv.mu.Unlock()
	if sv.sessions == nil {
		sv.sessions = map[string]*tracked{}
	}
	if sv.UI == nil {
		sv.UI = NewUIHub()
	}
	if sv.Notes == nil && sv.Store != "" {
		sv.Notes = OpenNotes(filepath.Join(sv.Store, "notes")) // not *.json beside the sessions: those are read as sessions
	}
	if sv.Heuristics == nil && sv.Store != "" {
		sv.Heuristics = OpenHeuristics(filepath.Join(sv.Store, "heuristics"))
	}
	if sv.Values == nil && sv.Store != "" {
		sv.Values = OpenValues(filepath.Join(sv.Store, "values"))
	}
	if sv.Edits == nil && sv.Store != "" {
		sv.Edits = OpenEdits(filepath.Join(sv.Store, "edits"))
	}
	if sv.Watched == nil && sv.Store != "" {
		sv.Watched = OpenWatched(sv.Store, sv.HashFile)
	}
	files, _ := dirfiles.Named(sv.Store, "", ".json") // not Glob: Store's own path is no pattern
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		s := &Session{}
		if json.Unmarshal(b, s) != nil || !s.Closed {
			continue
		}
		if _, err := os.Stat(s.Log); err == nil {
			continue
		}
		if sv.MaxAge > 0 && time.Since(time.Unix(0, s.Last)) > sv.MaxAge && !sv.Watched.Kept(s.ID) {
			continue
		}
		if !sv.Watched.Wanted(s) {
			continue
		}
		s.cls = &Classifier{Project: s.Project}
		sv.sessions[s.ID] = &tracked{s: s}
	}
	return nil
}

// Run polls until ctx ends.
func (sv *Service) Run(ctx context.Context, every time.Duration) error {
	if err := os.MkdirAll(sv.Dir, 0o755); err != nil {
		return err
	}
	if err := os.MkdirAll(sv.Store, 0o755); err != nil {
		return err
	}
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		sv.Poll(time.Now())
		sv.mu.Lock()
		pending := sv.collectPending()
		sv.mu.Unlock()
		sv.keep(pending) // without the lock: it reads files
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
		}
	}
}

// Poll does one round: new logs, new lines, timeouts, origins, store.
func (sv *Service) Poll(now time.Time) {
	sv.mu.Lock()
	defer sv.mu.Unlock()
	if sv.sessions == nil {
		sv.sessions = map[string]*tracked{}
	}
	logs, _ := dirfiles.Named(sv.Dir, "", ".tsv") // not Glob: Dir's own path is no pattern
	// logs MaxAge left out are looked at again only every OldEvery: thousands of them were stat'ed
	// twice a second, and ktonwatch used a third of a CPU doing nothing else (12.11.)
	recheckOld := sv.OldEvery <= 0 || now.Sub(sv.oldAt) >= sv.OldEvery
	if recheckOld {
		sv.oldAt = now
	}
	for _, l := range logs {
		id := strings.TrimSuffix(filepath.Base(l), ".tsv")
		if _, ok := sv.sessions[id]; ok {
			continue
		}
		if sv.MaxAge > 0 {
			if _, old := sv.tooOld[l]; old && !recheckOld {
				continue
			}
			fi, err := os.Stat(l)
			if err != nil {
				continue
			}
			if at, ok := sv.tooOld[l]; ok && fi.ModTime().Equal(at) {
				continue
			}
			if now.Sub(fi.ModTime()) > sv.MaxAge {
				if sv.tooOld == nil {
					sv.tooOld = map[string]time.Time{}
				}
				sv.tooOld[l] = fi.ModTime()
				continue
			}
			delete(sv.tooOld, l)
		}
		f, err := os.Open(l)
		if err != nil {
			continue
		}
		cls := sv.NewClassifier()
		cls.Log = l
		sv.sessions[id] = &tracked{s: NewSession(id, l, cls), f: f, r: bufio.NewReader(f), lastData: now}
		sv.logf("session %s: %s", id, l)
	}
	if fi, err := os.Stat(filepath.Join(sv.Dir, OriginsFile)); err == nil && fi.Size() != sv.oSize {
		if o, err := ParseOrigins(filepath.Join(sv.Dir, OriginsFile)); err == nil {
			sv.origins, sv.oSize = o, fi.Size()
			for _, tr := range sv.sessions {
				tr.dirty = tr.dirty || !tr.s.Closed // new executions belong to sessions still running
			}
		}
	}
	for id, tr := range sv.sessions {
		if tr.f == nil {
			continue // loaded from the store, closed
		}
		before := len(tr.s.Tasks)
		got := sv.read(tr)
		if got {
			tr.lastData = now
			if fi, err := tr.f.Stat(); err == nil && fi.ModTime().Before(now) {
				tr.lastData = fi.ModTime() // the data came when it was written, not when it was read
			}
		}
		if !tr.s.Closed && sv.Exited > 0 && tr.s.OwnLog() && now.Sub(tr.lastData) > sv.Exited && !anyAlive(tr.s.PIDs()) {
			tr.s.Close("exit", tr.s.Last)
			sv.logf("session %s: closed, its processes have exited", id)
		}
		if !tr.s.Closed && sv.Idle > 0 && now.Sub(tr.lastData) > sv.Idle && !anyAlive(tr.s.PIDs()) {
			tr.s.Close("timeout", tr.s.Last)
			sv.logf("session %s: closed after %s without data, no process left", id, sv.Idle)
		}
		if len(tr.s.Tasks) != before || tr.s.Closed {
			tr.dirty = true
		}
		if tr.s.Closed {
			tr.f.Close()
			tr.f, tr.r = nil, nil
		}
	}
	for id, tr := range sv.sessions {
		if tr.dirty && !sv.Watched.Wanted(tr.s) && !(tr.s.Closed && sv.Watched.Names(tr.s.Log)) {
			// ran outside every watched folder: not stored; once it has ended, its log goes too. One stored before ran in
			// a folder taken off the list since (record off): what was recorded of it stays.
			tr.dirty = false
			if tr.s.Closed && !sv.stored(id) {
				sv.drop(id, tr)
				sv.logf("session %s: not in a watched folder (%s), not kept", id, tr.s.Where)
			}
			continue
		}
		if tr.dirty {
			AttachOrigins(tr.s.Tasks, OriginsFor(tr.s, sv.origins))
			LinkVars(tr.s.Tasks)
			if err := sv.save(tr.s); err != nil {
				sv.logf("store %s: %v", tr.s.ID, err)
			}
			tr.dirty = false
		}
	}
}

func (sv *Service) read(tr *tracked) bool {
	got := false
	for {
		line, err := tr.r.ReadString('\n')
		if line != "" {
			got = true
		}
		if err != nil {
			tr.partial += line // incomplete last line: wait for the rest
			if !errors.Is(err, io.EOF) {
				sv.logf("read %s: %v", tr.s.Log, err)
			}
			return got
		}
		tr.s.Line(tr.partial + line)
		tr.partial = ""
		if tr.s.Closed {
			return got
		}
	}
}

func anyAlive(pids []int) bool {
	for _, p := range pids {
		if p > 0 && alive(p) {
			return true
		}
	}
	return false
}

// stored says whether the store has observations of the session, or may have.
func (sv *Service) stored(id string) bool {
	if sv.Store == "" {
		return false
	}
	_, err := os.Stat(filepath.Join(sv.Store, id+".json"))
	return !os.IsNotExist(err)
}

// drop forgets a session and deletes its log and stored observations (sv.mu held).
func (sv *Service) drop(id string, tr *tracked) {
	if tr.f != nil {
		tr.f.Close()
	}
	delete(sv.sessions, id)
	if tr.s.Log != "" {
		os.Remove(tr.s.Log)
	}
	if sv.Store != "" {
		os.Remove(filepath.Join(sv.Store, id+".json"))
	}
}

// DeleteSession deletes an ended session: the person's "Delete" in the session list.
func (sv *Service) DeleteSession(id string) error {
	sv.mu.Lock()
	defer sv.mu.Unlock()
	tr, ok := sv.sessions[id]
	if !ok {
		return fmt.Errorf("no session %s", id)
	}
	if !tr.s.Closed {
		return fmt.Errorf("session %s is still running", id)
	}
	sv.drop(id, tr)
	if sv.Watched != nil && sv.Watched.Kept(id) {
		sv.Watched.SetKeep(id, false)
	}
	return nil
}

func (sv *Service) save(s *Session) error {
	if sv.Store == "" {
		return nil
	}
	b, err := json.MarshalIndent(s, "", " ")
	if err != nil {
		return err
	}
	tmp := filepath.Join(sv.Store, "."+s.ID+".json.tmp")
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(sv.Store, s.ID+".json"))
}

// Summary is one line of the session list.
type Summary struct {
	ID      string `json:"id"`
	Project string `json:"project"`
	Start   int64  `json:"start_ns"`
	Last    int64  `json:"last_ns"`
	Closed  bool   `json:"closed"`
	Tasks   int    `json:"tasks"`
	Kept    bool   `json:"kept,omitempty"`
}

// Sessions lists all sessions, newest first.
func (sv *Service) Sessions() []Summary {
	sv.mu.RLock()
	defer sv.mu.RUnlock()
	var out []Summary
	for _, tr := range sv.sessions {
		s := tr.s
		out = append(out, Summary{s.ID, s.Project, s.Start, s.Last, s.Closed, len(s.Tasks), sv.Watched.Kept(s.ID)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Last > out[j].Last })
	return out
}

// With runs fn with a session under the read lock.
func (sv *Service) With(id string, fn func(*Session)) bool {
	sv.mu.RLock()
	defer sv.mu.RUnlock()
	tr, ok := sv.sessions[id]
	if !ok {
		return false
	}
	fn(tr.s)
	return true
}
