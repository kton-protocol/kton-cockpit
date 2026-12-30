package sessionmod

import (
	"bufio"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Host is one instance: its home, its config and the adapter for its sessions' program.
type Host struct {
	Home    string
	Adapter Adapter
	Config  *Config
	// Exe is the command that runs this module (for tmux's detach hook and the panel handover):
	// "" = this binary.
	Exe string

	// for tests
	pid      func() int                 // the hook's session process
	canWrite func() bool                // tests: whether this process may write the instance (default: the file system says)
	sleep    func(float64)              // seconds
	clock    func() time.Time           // the time a refresh stamps and the sweep compares with (nil = time.Now)
	watched  func(string) int           // terminals attached to a session
	spawn    func(args ...string) error // runs this module's command line in the background
	docker   dockerFunc                 // runs `docker <args>` (the sweep ends a window's process in its container)
	mounts   string                     // the mount table a window marker reads its container id from ("" = /proc/self/mountinfo)
	lanes    LaneReader                 // asks lane@1's queries (nil = the cockpit's ask, askLanes)
	// folderKey is the key id a folder's checkout signs as ("" = no identity); nil = readFolderKey
	folderKey func(dir string) (string, error)

	// Warnings are what a start went ahead despite (a lane claim's key the folder does not sign as); the command
	// line prints them on stderr.
	Warnings []string
}

// Open reads the instance at home.
func Open(home string, a Adapter) (*Host, error) {
	c, err := readConfig(home)
	if err != nil {
		return nil, err
	}
	if c.Tmux == "" {
		c.Tmux = "kton-session"
	}
	// claude runs with the home's env (run, Open), so it keeps its transcripts under that HOME: look there too
	if ca, ok := a.(ClaudeAdapter); ok && ca.Home == "" && c.Env["HOME"] != "" {
		a = ClaudeAdapter{Home: c.Env["HOME"]}
	}
	return &Host{Home: home, Adapter: a, Config: c}, nil
}

func (h *Host) save() error { return writeJSON(filepath.Join(h.Home, "config.json"), h.Config) }

func (h *Host) session(name string) (*Session, error) {
	s := h.Config.Sessions[name]
	if s == nil {
		return nil, fmt.Errorf("session.unknown: no session %q in %s", name, filepath.Join(h.Home, "config.json"))
	}
	return s, nil
}

// now is the host's time: what a take's refresh is stamped with and what the sweep tells a lapse by.
func (h *Host) now() time.Time {
	if h.clock != nil {
		return h.clock()
	}
	return time.Now()
}

func (h *Host) wait(sec float64) {
	if h.sleep != nil {
		h.sleep(sec)
		return
	}
	time.Sleep(time.Duration(sec * float64(time.Second)))
}

// ---- tmux

func (h *Host) tmux(args ...string) (string, error) {
	out, err := exec.Command("tmux", append([]string{"-L", h.Config.Tmux}, args...)...).CombinedOutput()
	return strings.TrimRight(string(out), "\n"), err
}

// pane is the session's tmux pane: its id, its process, and whether that process still runs.
func (h *Host) pane(name string) (id string, pid int, up bool) {
	out, err := h.tmux("display-message", "-p", "-t", "="+name+":", "#{pane_id} #{pane_pid} #{pane_dead}")
	if err != nil {
		return "", 0, false
	}
	f := strings.Fields(out)
	if len(f) != 3 {
		return "", 0, false
	}
	pid, _ = strconv.Atoi(f[1])
	return f[0], pid, f[2] == "0"
}

func (h *Host) clients(name string) int {
	if h.watched != nil {
		return h.watched(name)
	}
	out, err := h.tmux("list-clients", "-t", "="+name)
	if err != nil || out == "" {
		return 0
	}
	return len(strings.Split(out, "\n"))
}

func (h *Host) screen(name string) string {
	out, _ := h.tmux("capture-pane", "-e", "-p", "-t", "="+name+":")
	return out
}

// busy: a turn runs. The screen showing one counts even before its hook marked it (another wake may just
// have started it). A marker left busy by a turn interrupted with Escape, which runs no Stop hook, does not
// count once the screen shows the program idle at an empty prompt.
func (h *Host) busy(name string, m *Marker) bool {
	scr := h.screen(name)
	if h.Adapter.Working(scr) {
		return true
	}
	return m != nil && m.Busy && !h.Adapter.Idle(scr)
}

// lockWake holds state/<name>.typing while a wake types; a lock older than two minutes is left over from a
// process that died and is taken over.
func (h *Host) lockWake(name string) (func(), bool) {
	p := filepath.Join(h.Home, "state", name+".typing")
	for try := 0; try < 2; try++ {
		f, err := os.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			fmt.Fprintf(f, "%d %s\n", os.Getpid(), now())
			f.Close()
			return func() { os.Remove(p) }, true
		}
		st, serr := os.Stat(p)
		if serr != nil || time.Since(st.ModTime()) < 2*time.Minute {
			return nil, false
		}
		os.Remove(p)
	}
	return nil, false
}

func (h *Host) keys(name string, args ...string) error {
	_, err := h.tmux(append([]string{"send-keys", "-t", "=" + name + ":"}, args...)...)
	return err
}

func (h *Host) exe() string {
	if h.Exe != "" {
		return h.Exe
	}
	e, _ := os.Executable()
	return e
}

// ---- markers and the pending queue

// Marker says which process runs a session now.
type Marker struct {
	Owner string `json:"owner"` // "panel" or "terminal"
	PID   int    `json:"pid"`
	Pane  string `json:"pane,omitempty"` // the tmux pane, when it runs in tmux
	Busy  bool   `json:"busy"`
	Since string `json:"since"`
	// Transcript is the transcript path the program itself reported to its hook. A wake checks arrival there:
	// the caller's HOME (a listener runs under a window's HOME) need not be the program's.
	Transcript string `json:"transcript,omitempty"`
	// Container is the window container the process runs in (its docker name or id, as the window names it in
	// KTON_SESSION_CONTAINER), set when the marker is written with KTON_SESSION_NO_START: PID is then a pid of that
	// container's namespace, and the host's sweep ends it there (docker exec). Empty: never swept.
	Container string `json:"container,omitempty"`
	// ContainerID is the full id of the container the marker was written in (from its mount table): a container
	// recreated under the same name has another id, so the sweep never signals a pid of the new one by the old
	// marker. Empty when it could not be read.
	ContainerID string `json:"containerId,omitempty"`
	// Host says a panel's marker was written without KTON_SESSION_NO_START: PID is a process of the host's own
	// machine, which the host's sweep reads and signals directly. A marker from before has neither Host nor
	// Container: its pid is only trusted when it is this session's view (hostView).
	Host bool `json:"host,omitempty"`
}

func (h *Host) markerPath(name string) string { return filepath.Join(h.Home, "state", name+".json") }
func (h *Host) pendingPath(name string) string {
	return filepath.Join(h.Home, "state", name+".pending")
}

// openingPath is the trace Open leaves when it ends a session's running program for a window: until a program runs the
// session again, or a person stops it, the session is stopped only because a window wanted it (sweepTake hands it back
// when the window is gone). A file of its own: the window refreshes its take meanwhile, and takes.json has no lock.
func (h *Host) openingPath(name string) string {
	return filepath.Join(h.Home, "state", name+".opening")
}

// opening says whether Open ended the session's program and none has run it since.
func (h *Host) opening(name string) bool {
	_, err := os.Stat(h.openingPath(name))
	return err == nil
}

func (h *Host) marker(name string) *Marker {
	b, err := os.ReadFile(h.markerPath(name))
	if err != nil {
		return nil
	}
	var m Marker
	if json.Unmarshal(b, &m) != nil {
		return nil
	}
	return &m
}

// removeMarker removes the session's marker only while it is still was, the one the caller acted on (the same
// owner, pid and container), read again just before it goes. Ending a view takes seconds, and meanwhile the view's
// own SessionEnd hook hands the session back to tmux, whose SessionStart hook writes a terminal marker: removed
// unread, that new marker went, and the lane ran in tmux with no marker, its wakes kept for ever (ui-dryrun bb3 on
// v0.5.45-rc1, item 11). It says whether it removed it.
func (h *Host) removeMarker(name string, was *Marker) bool {
	m := h.marker(name)
	if m == nil || was == nil || m.Owner != was.Owner || m.PID != was.PID || m.Container != was.Container {
		return false
	}
	return os.Remove(h.markerPath(name)) == nil
}

// restoreMarker writes the terminal marker of a session that runs in its tmux pane with none, and answers the
// marker the session has then. The pane's process must be the program resuming or starting this session's
// conversation (its command line names the session's id), and not a panel, and its tmux session must be older than
// markerGrace: a program just started has its marker written by its SessionStart hook, once it is ready. The marker
// is linked into place, so a marker its SessionStart hook writes meanwhile is never replaced. nil when the session
// is not such a one.
func (h *Host) restoreMarker(name string) *Marker {
	s := h.Config.Sessions[name]
	if s == nil || s.ID == "" {
		return nil
	}
	pane, pid, up := h.pane(name)
	if !up || !alive(pid) || h.Adapter.Panel(pid) {
		return nil
	}
	out, err := h.tmux("display-message", "-p", "-t", "="+name+":", "#{session_created}")
	created, cerr := strconv.ParseInt(strings.TrimSpace(out), 10, 64)
	if err != nil || cerr != nil || h.now().Sub(time.Unix(created, 0)) < markerGrace {
		return nil
	}
	if line, ok := cmdline(pid); !ok || !strings.Contains(line, s.ID) {
		return nil
	}
	m := &Marker{Owner: "terminal", PID: pid, Pane: pane, Since: now()}
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return nil
	}
	f, err := os.CreateTemp(filepath.Dir(h.markerPath(name)), "."+name+".json.restore-*")
	if err != nil {
		return nil
	}
	defer os.Remove(f.Name())
	f.Chmod(0o644) // as writeJSON's: a window reads the instance as another user
	_, err = f.Write(append(b, '\n'))
	if cerr := f.Close(); err != nil || cerr != nil {
		return nil
	}
	if err := os.Link(f.Name(), h.markerPath(name)); err != nil {
		return h.marker(name) // one was written meanwhile: it stays
	}
	return m
}

// markerGrace is how long a session runs in tmux before a missing marker counts as lost: its SessionStart hook
// writes one within seconds of the start.
const markerGrace = 60 * time.Second

// Pending is one wake kept for a session's next turn.
type Pending struct {
	Text string `json:"text"`
	Why  string `json:"why"`
	At   string `json:"at"`
	ID   string `json:"id,omitempty"` // a rule's look: what later calls join (N2)
	// Joins are the ids of earlier entries this one carries on (a flush that could not deliver keeps them as one)
	Joins []string `json:"joins,omitempty"`
	// Area, Subject and Thread say what the wake is about, when its writer knows: session list shows the newest
	// kept wake's as newest. session.wake writes them from the matched claim's fields (a later call that joins
	// the look gives it its own); a flush that keeps the wakes again as one keeps the newest's.
	Area    string `json:"area,omitempty"`
	Subject string `json:"subject,omitempty"`
	Thread  string `json:"thread,omitempty"`
}

// Newest is what the newest kept wake is about: the fields of its pending line that it carries.
type Newest struct {
	Area    string `json:"area,omitempty"`
	Subject string `json:"subject,omitempty"`
	Thread  string `json:"thread,omitempty"`
}

// newestOf is the newest of p's about-fields, nil when p is empty or its newest entry carries none.
func newestOf(p []Pending) *Newest {
	if len(p) == 0 {
		return nil
	}
	x := p[len(p)-1]
	if x.Area == "" && x.Subject == "" && x.Thread == "" {
		return nil
	}
	return &Newest{Area: x.Area, Subject: x.Subject, Thread: x.Thread}
}

// wakeIDs are the ids the entries carry, their own and the ones they joined.
func wakeIDs(p []Pending) []string {
	var out []string
	for _, x := range p {
		if x.ID != "" {
			out = append(out, x.ID)
		}
		out = append(out, x.Joins...)
	}
	return out
}

// Delivered is one delivery of kept wakes, a line of state/<name>.delivered: which ids, when, and how
// ("typed": the text arrived in the transcript; "context": handed over at a prompt).
type Delivered struct {
	IDs []string `json:"ids"`
	At  string   `json:"at"`
	How string   `json:"how"`
}

func (h *Host) deliveredPath(name string) string {
	return filepath.Join(h.Home, "state", name+".delivered")
}

// delivered records that the wakes with these ids reached the session (nothing for wakes with no id).
func (h *Host) delivered(name string, ids []string, how string) {
	if len(ids) == 0 {
		return
	}
	f, err := os.OpenFile(h.deliveredPath(name), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	b, _ := json.Marshal(Delivered{IDs: ids, At: now(), How: how})
	f.Write(append(b, '\n'))
}

// Why a wake was kept. Only the waiting ones are typed again from a hook (retypable); one typed that did not
// arrive is never retyped by a hook (kton-review on #361, F1): it goes as context at the next prompt.
const (
	whyBusy     = "busy"
	whyAttached = "a person is attached"
	whyHeld     = "held by the "
	whyRule     = "a listen-rule"
	whyDialog   = "a dialog waits for a person"
)

func retypable(p Pending) bool {
	return p.Why == whyBusy || p.Why == whyAttached || p.Why == whyRule || p.Why == whyDialog ||
		strings.HasPrefix(p.Why, whyHeld)
}

func now() string { return time.Now().Format("2006-01-02T15:04:05") }

func (h *Host) keep(name, text, why string) (string, error) {
	return "queued: " + why, h.keepPending(name, Pending{Text: text, Why: why, At: now()})
}

// lockPending holds the session's kept-wakes lock, state/<name>.pending.lock, until unlock runs. Every append to
// state/<name>.pending and every read-modify-write of it (take, setAbout) holds it, so none loses a wake another
// process adds meanwhile (SPEC §12.9). It is held only for the file's own work, never across typing into tmux, and
// never twice in one call chain (a second hold in the same process would wait for the first for ever).
func (h *Host) lockPending(name string) (unlock func(), err error) {
	if err := os.MkdirAll(filepath.Join(h.Home, "state"), 0o755); err != nil {
		return nil, err
	}
	return lockFile(h.pendingPath(name) + ".lock")
}

// keepPending appends ps to the session's kept wakes, in one write under the lock.
func (h *Host) keepPending(name string, ps ...Pending) error {
	unlock, err := h.lockPending(name)
	if err != nil {
		return err
	}
	defer unlock()
	f, err := os.OpenFile(h.pendingPath(name), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	var b []byte
	for _, p := range ps {
		line, _ := json.Marshal(p)
		b = append(append(b, line...), '\n')
	}
	_, err = f.Write(b)
	return err
}

func (h *Host) pending(name string) []Pending {
	f, err := os.Open(h.pendingPath(name))
	if err != nil {
		return nil
	}
	defer f.Close()
	var out []Pending
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		var p Pending
		if json.Unmarshal(sc.Bytes(), &p) == nil {
			out = append(out, p)
		}
	}
	return out
}

// take removes and returns the pending wakes, under the lock: a wake kept meanwhile is either among them or stays.
// A home it cannot lock (a read-only mount) is read as before, unlocked.
func (h *Host) take(name string) []Pending {
	if unlock, err := h.lockPending(name); err == nil {
		defer unlock()
	}
	p := h.pending(name)
	os.Remove(h.pendingPath(name))
	return p
}

// background runs `session <args> --home H` detached from the caller (the listener's pass, the program's hook).
func (h *Host) background(args ...string) error {
	args = append(append([]string{"session"}, args...), "--home", h.Home)
	if h.spawn != nil {
		return h.spawn(args...)
	}
	cmd := exec.Command(h.exe(), args...)
	detach(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait()
	return nil
}

// ---- operations

// State is one session as List and Who show it.
type State struct {
	Name     string `json:"name"`
	Dir      string `json:"dir,omitempty"`
	ID       string `json:"id,omitempty"`
	Running  bool   `json:"running"`
	Owner    string `json:"owner,omitempty"`
	PID      int    `json:"pid,omitempty"`
	Busy     bool   `json:"busy"`
	Attached int    `json:"attached"`
	Pending  int    `json:"pending"`
	Protect  bool   `json:"protected,omitempty"`
	// State is one word for a list or tree: stopped, held (an editor panel has it), prompt (waits at a dialog
	// a person must answer), attached (a person has its terminal), busy, idle.
	State string `json:"state"`
	// Waiting: wakes are kept for it (pending > 0), as a column a badge can test.
	Waiting bool `json:"waiting"`
	// Wakes says the kept wakes as text for a row: "3 waiting", empty when none (a tree drops empty values).
	Wakes string `json:"wakes"`
	// Seen: when the host wrote the list a read-only reader shows (listing.go); empty when asked live.
	Seen string `json:"seen,omitempty"`
	// KeyMismatch: the session's lane claim names a key its folder does not sign as, or the folder's identity
	// can't be read (session list only, when config.json names a lanes repository; MH 16.12.).
	KeyMismatch string `json:"keyMismatch,omitempty"`
	// Status is the word a Sessions pane renders (MH 19.12.), one of statusWords: stopped, conversation (a window's
	// conversation view, the panel, runs it), held (a take holds it), attached (a person has its terminal),
	// running (in tmux, in a turn or at a dialog), idle. State keeps its own words byte for byte.
	Status string `json:"status,omitempty"`
	// Newest is what the newest kept wake is about (area, subject, thread), when pending > 0 and its line says.
	Newest *Newest `json:"newest,omitempty"`
	// Taken: the take that holds the session, itself or through a node above it (session list's table shows a
	// running one as held, Status says held; State stays what the program does: session tree names the take).
	Taken string `json:"-"`
	// TakenConversation: that take is a window's conversation view's (Take.Conversation): Status says conversation.
	TakenConversation bool    `json:"-"`
	Marker            *Marker `json:"-"`
}

// Who is the state of one session: who runs it, busy or idle, how many terminals watch it. A read-only
// instance answers from the host's list.
func (h *Host) Who(name string) (State, error) {
	if h.readOnly() {
		if _, err := h.session(name); err != nil {
			return State{}, err
		}
		l, err := h.fromListing()
		if err != nil {
			return State{}, err
		}
		for _, st := range l {
			if st.Name == name {
				return st, nil
			}
		}
		return State{}, fmt.Errorf("session.listing: %s is not in the host's list yet", name)
	}
	return h.who(name)
}

func (h *Host) who(name string) (State, error) {
	s, err := h.session(name)
	if err != nil {
		return State{}, err
	}
	kept := h.pending(name)
	st := State{Name: name, Dir: s.Dir, ID: s.ID, Protect: h.Config.protected(name), Pending: len(kept), Newest: newestOf(kept)}
	_, _, up := h.pane(name)
	if m := h.marker(name); m != nil && alive(m.PID) {
		st.Owner, st.PID, st.Busy, st.Marker = m.Owner, m.PID, m.Busy, m
		if up {
			st.Busy = h.busy(name, m)
		}
		st.Running = true
	}
	if up {
		st.Running = true
		st.Attached = h.clients(name)
	}
	st.Waiting = st.Pending > 0
	if st.Waiting {
		st.Wakes = strconv.Itoa(st.Pending) + " waiting"
	}
	switch {
	case !st.Running:
		st.State = "stopped"
	case st.Owner == "panel":
		st.State = "held"
	case up && h.Adapter.Dialog(h.screen(name)):
		st.State = "prompt"
	case st.Attached > 0:
		st.State = "attached"
	case st.Busy:
		st.State = "busy"
	default:
		st.State = "idle"
	}
	if x, held := h.takenBy(name); held {
		st.Taken, st.TakenConversation = x.ID, x.Conversation
	}
	st.Status = statusOf(st)
	return st, nil
}

// statusWords are the words State.Status takes.
var statusWords = []string{"stopped", "conversation", "held", "attached", "running", "idle"}

// statusOf is a session's Status from its other fields: not running is stopped; a panel's, or one a take marked
// conversation holds (a window's conversation view, take --conversation), is conversation, before any other take
// and before attached (MH 21.12.: open in a conversation is its own state, not a hold; its wakes are kept either way,
// and the pane must show the view); then held (a take by a person; before attached: a held lane's wakes are kept,
// which the pane must show), attached, idle (State idle) and running (busy, a dialog).
//
// A take marked conversation says conversation even while nothing runs (MH 21.12., bb3 on v0.5.44): Open conversation
// takes the lane, ends its tmux pane and then starts the view, and for those seconds the row must not say stopped.
// It says so from the take until its release or lapse (the sweep releases a lapsed take); then a session that does
// not run is stopped again. A panel's marker counts only while its pid lives (who reads no owner from a dead one),
// so a panel without a take and without a process is stopped: a stale view the sweep hands back.
func statusOf(st State) string {
	switch {
	case st.Taken != "" && st.TakenConversation:
		return "conversation"
	case !st.Running || st.State == "stopped":
		return "stopped"
	case st.Owner == "panel" || st.State == "held":
		return "conversation"
	case st.Taken != "":
		return "held"
	case st.Attached > 0 || st.State == "attached":
		return "attached"
	case st.State == "idle":
		return "idle"
	default:
		return "running"
	}
}

// List is every session's state. On the host it also writes the list a read-only reader shows; a read-only
// instance answers from that list.
func (h *Host) List() ([]State, error) {
	if _, err := os.Stat(h.Home); os.IsNotExist(err) {
		return []State{}, nil // a home not made yet has no sessions (another machine's list asked over ssh)
	}
	if h.readOnly() {
		return h.fromListing()
	}
	l, err := h.live()
	if err == nil {
		h.writeListing(l, "", nil)
	}
	return l, err
}

func (h *Host) live() ([]State, error) {
	var out []State
	for _, n := range h.Config.names() {
		st, err := h.who(n)
		if err != nil {
			return nil, err
		}
		out = append(out, st)
	}
	return out, nil
}

// Adopt records a session: name runs in dir and continues the program session id ("" = the newest the
// folder has, or a new one at the first start). The folder is made trusted, so a start never stops at the
// program's trust question (P3).
func (h *Host) Adopt(name, dir, id string) error {
	defer h.refresh("", nil)
	if !plainName.MatchString(name) {
		return fmt.Errorf("session.name: %q is not a plain name (letters, digits, _ and -)", name)
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	if st, err := os.Stat(abs); err != nil || !st.IsDir() {
		return fmt.Errorf("session.dir: %s is not a folder", abs)
	}
	if id == "" {
		if c := h.Adapter.Conversations(abs); len(c) > 0 {
			id = c[0]
		}
	}
	if !h.Adapter.Trusted(abs) {
		if err := h.Adapter.Trust(abs); err != nil {
			return fmt.Errorf("session.untrusted: %s: %w", abs, err)
		}
	}
	h.Config.Sessions[name] = &Session{Dir: abs, ID: id}
	return h.save()
}

func newID() string {
	b := make([]byte, 16)
	rand.Read(b)
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}

// noStartEnv set (to anything but "" or "0") marks a cockpit that runs in a window (ui-dryrun 15.12.): it may
// take, open and release a session, but never starts a tmux server, since one started there lives in the
// window's container, with its HOME, and ends with it. While the host's server runs (the window reaches it
// through TMUX_TMPDIR), a start from the window is a new session in that server: it runs on the host, so
// closing a chat tab hands the lane back to tmux (MH 16.12.: closing leaves the lane running). With no server
// up, the host starts the session on its next wake; a wake that comes through the window is kept for it.
const noStartEnv = "KTON_SESSION_NO_START"

// containerEnv names the window's container (its docker name or id), set by whoever starts the window; the
// host's sweep reaches the window's conversation process through it (takesweep.go).
const containerEnv = "KTON_SESSION_CONTAINER"

func noStart(name string) error {
	return fmt.Errorf("session.nostart: %s is not started here: this cockpit runs in a window (%s) and the host's tmux server is not up, so only the host starts it; a wake there starts it", name, noStartEnv)
}

// NoStart says whether this cockpit must not start sessions (noStartEnv).
func NoStart() bool { v := os.Getenv(noStartEnv); return v != "" && v != "0" }

// cannotStart says whether a start here is refused: in a window (NoStart) unless the host's tmux server is up,
// so that the new session runs in it, on the host, and no server is ever started in the window's container.
func (h *Host) cannotStart() bool {
	if !NoStart() {
		return false
	}
	_, err := h.tmux("list-sessions")
	return err != nil
}

// Start runs the session in its own tmux session, resuming its program session. It refuses a folder that
// already has conversations the session doesn't know (adopt one, or fresh=true), and a folder the program
// would ask to trust.
func (h *Host) Start(name string, fresh bool) error {
	defer h.refresh("", nil)
	s, err := h.session(name)
	if err != nil {
		return err
	}
	if h.cannotStart() {
		return noStart(name)
	}
	lc, err := h.laneGate(name, true)
	if err != nil {
		return err
	}
	if lc != nil { // reported, never refused (MH 16.12.)
		if _, why := h.keyCheck(s.Dir, lc.Key); why != "" {
			h.Warnings = append(h.Warnings, fmt.Sprintf("session.key: %s: %s; started anyway", name, why))
		}
	}
	if st, _ := h.Who(name); st.Running {
		return fmt.Errorf("session.running: %s runs already (%s, pid %d)", name, st.Owner, st.PID)
	}
	if !h.Adapter.Trusted(s.Dir) {
		return fmt.Errorf("session.untrusted: %s would stop at the trust question; adopt it again to trust the folder", s.Dir)
	}
	resume := s.ID != "" && !fresh
	if resume {
		if _, err := os.Stat(h.Adapter.Transcript(*s)); err != nil {
			resume = false // a known id that never ran here would end at once
		}
	}
	if !resume {
		if c := h.Adapter.Conversations(s.Dir); len(c) > 0 && !fresh && s.ID == "" {
			return fmt.Errorf("session.conversations: %s already has conversations (newest %s); adopt one, or start it fresh", s.Dir, c[0])
		}
		if s.ID == "" || fresh {
			if s.ID != "" {
				s.Previous = append(s.Previous, s.ID)
			}
			s.ID = newID()
			if err := h.save(); err != nil {
				return err
			}
		}
	}
	if err := h.run(name, *s, resume, true); err != nil {
		return err
	}
	return h.lives(name)
}

// watch: lives looks at the program next, so its pane stays when it ends.
func (h *Host) run(name string, s Session, resume, watch bool) error {
	// every start goes through here (Start, Handover): a cockpit in a window starts nothing (ui-dryrun 15.12.:
	// the guard in Start alone left the panel's handover starting tmux in the container)
	if h.cannotStart() {
		return noStart(name)
	}
	// a live pane of this name is never replaced: a window can't see the host's process ids, so its markers'
	// pids say nothing there; only a dead pane left from before goes
	if _, _, up := h.pane(name); up {
		return fmt.Errorf("session.running: %s runs already in tmux", name)
	}
	h.tmux("kill-session", "-t", "="+name) // a dead pane left from before
	cmd, env, err := h.program(h.Adapter.Command(s, resume))
	if err != nil {
		return err
	}
	args := []string{"new-session", "-d", "-s", name, "-x", "200", "-y", "50", "-c", s.Dir}
	for _, k := range slices.Sorted(maps.Keys(env)) {
		args = append(args, "-e", k+"="+env[k])
	}
	args = append(args, cmd...)
	// the pane stays when its program ends, until lives has looked (a program that ends at once leaves its words)
	if watch {
		args = append(args, ";", "set-option", "-w", "-t", "="+name+":", "remain-on-exit", "on")
	}
	if out, err := h.tmux(args...); err != nil {
		return fmt.Errorf("session.tmux: %s", strings.TrimSpace(out))
	}
	os.Remove(h.openingPath(name)) // it runs again
	// a person who detaches gets the wakes that waited for them delivered (P4's gap)
	if flush, ok := detachHook(h.exe(), name, h.Home); ok {
		h.tmux("set-hook", "-t", "="+name, "client-detached", flush)
	}
	return nil
}

// startWatch is how long a start watches the new program: one that ends within it has not started. The watch
// sleeps itself, not through h.wait (what a test counts as the start's waiting for a prompt); tests shorten it.
var startWatch = 2 * time.Second

// lives watches a session just started for startWatch seconds: a program that ends in that time (not found on the
// PATH tmux gave it, refusing its arguments, …) fails the start with what its pane showed last, and its tmux
// session goes. Then the pane goes with its program again, as before.
func (h *Host) lives(name string) error {
	defer h.tmux("set-option", "-w", "-t", "="+name+":", "remain-on-exit", "off")
	for waited := time.Duration(0); ; waited += 100 * time.Millisecond {
		if _, _, up := h.pane(name); !up {
			out, _ := h.tmux("capture-pane", "-p", "-S", "-", "-t", "="+name+":") // its history too: a program that ended at once printed there
			h.tmux("kill-session", "-t", "="+name)
			var last []string
			for _, l := range strings.Split(strings.TrimSpace(out), "\n") {
				if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, "Pane is dead") {
					last = append(last, l)
				}
			}
			if len(last) > 5 {
				last = last[len(last)-5:]
			}
			return fmt.Errorf("session.start: %s ended as it started: %s", name, orNothing(strings.Join(last, " | ")))
		}
		if waited >= startWatch {
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func orNothing(s string) string {
	if s == "" {
		return "it printed nothing"
	}
	return s
}

// program is the command line tmux runs and the environment it gets: config.json's env, and PATH as the session
// finds programs (env's PATH, else this process's). A program named without a folder is looked up there, then in
// ~/.local/bin of the session's HOME (where installers put claude; a command over ssh gets a PATH without it), and
// named by its path; PATH gets that folder too. Not found: refused, nothing started.
func (h *Host) program(cmd []string) ([]string, map[string]string, error) {
	env := maps.Clone(h.Config.Env)
	if env == nil {
		env = map[string]string{}
	}
	path, ok := env["PATH"]
	if !ok {
		path = os.Getenv("PATH")
	}
	if len(cmd) == 0 || strings.ContainsRune(cmd[0], '/') {
		return cmd, env, nil
	}
	home := env["HOME"]
	if home == "" {
		home, _ = os.UserHomeDir()
	}
	local := filepath.Join(home, ".local", "bin")
	dirs := filepath.SplitList(path)
	found := ""
	for _, d := range append(dirs, local) {
		if d == "" {
			continue
		}
		p := filepath.Join(d, cmd[0])
		if st, err := os.Stat(p); err == nil && !st.IsDir() && st.Mode()&0o111 != 0 {
			found = p
			break
		}
	}
	if found == "" {
		return nil, nil, fmt.Errorf("session.program: %s is not on the PATH the session gets (%s) nor in %s; set config.json's env.PATH (cockpit session config env.PATH …)", cmd[0], path, local)
	}
	if !slices.Contains(dirs, filepath.Dir(found)) {
		path = strings.Join(append(dirs, filepath.Dir(found)), string(os.PathListSeparator))
	}
	env["PATH"] = path
	return append([]string{found}, cmd[1:]...), env, nil
}

// Attach is the command line that shows the session in a terminal. Closing that terminal (or C-b d)
// leaves the session running.
func (h *Host) Attach(name string) ([]string, error) {
	if _, err := h.session(name); err != nil {
		return nil, err
	}
	return []string{"tmux", "-L", h.Config.Tmux, "attach", "-t", "=" + name}, nil
}

// Handover continues a session in tmux unless a live process holds it (the panel closed). waitPID, when
// set, is the panel's process: it goes first, so two never run one session. It returns once the resumed
// program shows an empty prompt, or after handoverReady seconds with a session.notready warning.
func (h *Host) Handover(name string, waitPID int) error {
	defer h.refresh("", nil)
	s, err := h.session(name)
	if err != nil {
		return err
	}
	if h.cannotStart() { // refuse at once, not after waiting for the panel's process (kton-review #654)
		return noStart(name)
	}
	for i := 0; i < 100 && alive(waitPID); i++ {
		h.wait(0.3)
	}
	if m := h.marker(name); m != nil && alive(m.PID) {
		return fmt.Errorf("session.held: %s is held by the %s (pid %d)", name, m.Owner, m.PID)
	}
	if s.ID == "" {
		return fmt.Errorf("session.noid: %s has no program session to continue", name)
	}
	if err := h.run(name, *s, true, false); err != nil {
		return err
	}
	// a caller that opens the session right after its handover must not meet the program still drawing: before
	// it shows its prompt the pane reads as typed input, and open refused it (ui-shell 17.12.: 0.07 s later)
	if why := h.settle(name); why != "" {
		h.Warnings = append(h.Warnings, fmt.Sprintf("session.notready: %s %s; handed over anyway", name, why))
	}
	return nil
}

// handoverReady is how long, in seconds, a handover waits for the resumed program to be ready.
const handoverReady = 10.0

// settle waits, up to handoverReady, until the session's program is ready for open's check: no turn running and
// an empty input line. It answers why not when it is not.
func (h *Host) settle(name string) string {
	for waited := 0.0; ; waited += 0.25 {
		if _, _, up := h.pane(name); !up {
			return "ended as it resumed"
		}
		scr := h.screen(name)
		if !h.Adapter.Working(scr) && h.Adapter.InputEmpty(scr) {
			return ""
		}
		if waited >= handoverReady {
			return fmt.Sprintf("shows no empty prompt after %gs (still drawing, a dialog, a turn or typed input)", handoverReady)
		}
		h.wait(0.25)
	}
}

// Wake brings text to the session: typed when it runs idle in tmux at an empty prompt (also with a terminal
// attached), otherwise kept for its next turn. A session that doesn't run is started first. The answer is "arrived" (the text is in the
// transcript), "typed, turn started" (typed while a turn began: it starts or follows that turn, unconfirmed),
// or "queued: <why>".
func (h *Host) Wake(name, text string) (string, error) {
	defer h.refresh("", nil)
	return h.wake(name, text, nil, Newest{})
}

// wake is Wake for kept wakes with these ids: kept again, they keep their ids and what the newest of them is
// about (session list's newest).
func (h *Host) wake(name, text string, joins []string, about Newest) (string, error) {
	keep := func(why string) (string, error) {
		return "queued: " + why, h.keepPending(name, Pending{Text: text, Why: why, At: now(), Joins: joins,
			Area: about.Area, Subject: about.Subject, Thread: about.Thread})
	}
	s, err := h.session(name)
	if err != nil {
		return "", err
	}
	// its lane claim, read at every wake (ADR-035 section 2): a closed lane, unreadable or two claims refuse the
	// wake, never kept for later; the branch is checked when the wake has to start it
	if _, err := h.laneGate(name, false); err != nil {
		return "", err
	}
	// a newline typed into the program would submit half the wake
	text = strings.Join(strings.Fields(strings.ReplaceAll(text, "\r", " ")), " ")
	m := h.marker(name)
	if m == nil || !alive(m.PID) {
		if _, _, up := h.pane(name); !up {
			if err := h.Start(name, false); err != nil {
				return keep("could not start: " + err.Error())
			}
		}
		for i := 0; i < 80; i++ { // its SessionStart hook writes the marker
			if m = h.marker(name); m != nil && alive(m.PID) && m.Pane != "" {
				break
			}
			h.wait(0.5)
		}
		if m == nil || !alive(m.PID) {
			return keep("started, but no turn could begin yet")
		}
		h.wait(4) // its prompt to be ready
	}
	switch {
	case m.Owner == "panel" || m.Pane == "":
		return keep(whyHeld + m.Owner)
	case h.Adapter.Dialog(h.screen(name)):
		// a dialog is the person's to answer: nothing is typed or pressed into it (kton-review F1 on #380)
		return keep(whyDialog)
	case h.busy(name, m):
		return keep(whyBusy)
	case h.clients(name) > 0 && !h.Adapter.InputEmpty(h.screen(name)):
		// a terminal attached to an idle program at an empty prompt is typed into: a closed editor window keeps
		// its terminal attached, and its lane would keep every wake (ui-dryrun bb2 S4; MH 19.12.: closing a
		// window leaves lanes running and woken). Typed input there is the person's: the wake waits for their
		// turn (its UserPromptSubmit carries it) or for the next flush at an empty prompt.
		h.tmux("display-message", "-t", "="+name+":", "kton: a wake-up waits for your next turn")
		return keep(whyAttached)
	}
	// one wake types at a time: two typing at once mix their text, and the second would find the turn the
	// first started and press Escape into it
	unlock, ok := h.lockWake(name)
	if !ok {
		return keep(whyBusy)
	}
	defer unlock()
	path := h.Adapter.Transcript(*s)
	if m.Transcript != "" {
		path = m.Transcript
	}
	for try := 0; try < 2; try++ {
		var size int64
		if st, err := os.Stat(path); err == nil {
			size = st.Size()
		}
		if try > 0 {
			// Escape clears a dialog that swallowed the first try (P3), but in a turn it interrupts it. A turn
			// running now started with our text, or Claude Code holds the text as queued input and sends it
			// when the turn ends: delivered without proof of arrival (kton-review P1 on #376).
			scr := h.screen(name)
			// a dialog draws its choice with ❯, so it looks like typed input: Enter would answer it for the
			// person, Escape would cancel it. Press nothing; keep the wake until it is answered.
			if h.Adapter.Dialog(scr) {
				return keep(whyDialog)
			}
			if h.Adapter.Working(scr) {
				return typedUnconfirmed, nil
			}
			// No turn, but the text sits in the input line (its Enter was swallowed): send it, never Escape
			// it away, and never type it a second time (kton-review on #378).
			if !h.Adapter.InputEmpty(scr) {
				h.keys(name, "Enter")
				if h.arrived(path, text, size) {
					return "arrived", nil
				}
				if h.Adapter.Working(h.screen(name)) {
					return typedUnconfirmed, nil
				}
				return keep(whyNotSent)
			}
			h.keys(name, "Escape")
			h.wait(0.5)
		}
		h.keys(name, "-l", text)
		h.wait(0.5)
		h.keys(name, "Enter")
		if h.arrived(path, text, size) {
			return "arrived", nil
		}
	}
	return keep("typed but did not arrive")
}

// typedUnconfirmed: the wake was typed and a turn is running, but its text was not seen in the transcript.
const typedUnconfirmed = "typed, turn started"

// whyNotSent keeps a wake whose text stays in the input line after one more Enter: it is not typed again (the
// line already holds it), and the session's next prompt carries it as context.
const whyNotSent = "typed but not sent"

// arrived waits up to 25 s for the start of text to appear in the transcript after offset.
func (h *Host) arrived(path, text string, offset int64) bool {
	head := text
	if len(head) > 60 {
		head = head[:60]
	}
	quoted, _ := json.Marshal(head)
	esc := strings.Trim(string(quoted), `"`)
	for i := 0; i < 50; i++ {
		if f, err := os.Open(path); err == nil {
			f.Seek(offset, 0)
			b := make([]byte, 4<<20)
			n, _ := f.Read(b)
			f.Close()
			if s := string(b[:n]); strings.Contains(s, head) || strings.Contains(s, esc) {
				return true
			}
		}
		h.wait(0.5)
	}
	return false
}

// Flush delivers the wakes kept for a session as one, if it can take them now; otherwise they stay.
func (h *Host) Flush(name string) (string, error) { return h.flush(name, false) }

// flush is Flush; settle first waits, up to handoverReady, for the program to show an empty prompt with no turn
// running (a program that has just started is still drawing), and keeps the wakes when it does not.
func (h *Host) flush(name string, settle bool) (string, error) {
	defer h.refresh("", nil)
	p := h.pending(name)
	if len(p) == 0 {
		return "nothing pending", nil
	}
	// only a running session takes them, when idle; one a person stopped keeps them for its next
	// start (stop is a person's word: no wake starts it again)
	// a session below a held node gets no autonomous wake: the person who holds it decides (tree.go); release
	// flushes again
	if x, held := h.takenBy(name); held {
		return fmt.Sprintf("kept: %d pending, held by take %s of %q", len(p), x.ID, x.Node), nil
	}
	m := h.marker(name)
	if settle && m != nil && alive(m.PID) && m.Owner != "panel" && m.Pane != "" {
		if why := h.settle(name); why != "" {
			return fmt.Sprintf("kept: %d pending, %s", len(p), why), nil
		}
	}
	// a person attached does not keep them: wake types at an empty prompt and keeps them at typed input
	if m == nil || !alive(m.PID) || m.Owner == "panel" || h.busy(name, m) {
		return fmt.Sprintf("kept: %d pending", len(p)), nil
	}
	// what is delivered is what the take removed: a wake kept since the read above goes with them, and one a hook
	// took meanwhile is not delivered twice
	if p = h.take(name); len(p) == 0 {
		return "nothing pending", nil
	}
	var about Newest
	if n := newestOf(p); n != nil {
		about = *n
	}
	r, err := h.wake(name, joinPending(p), wakeIDs(p), about)
	if err != nil {
		h.keepPending(name, p...) // never lose kept wakes
	}
	switch r {
	case "arrived":
		h.delivered(name, wakeIDs(p), "typed")
	case typedUnconfirmed:
		h.delivered(name, wakeIDs(p), "typed, unconfirmed")
	}
	return r, err
}

func joinPending(p []Pending) string {
	if len(p) == 1 {
		return p[0].Text
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%d wake-ups arrived while you were away:", len(p))
	for _, x := range p {
		fmt.Fprintf(&b, " (%s) %s;", x.At, x.Text)
	}
	return b.String()
}

// Stop ends a session's program, never a protected one, a busy one, one with typed input or one that keeps
// background tasks. Only a person stops a session (the caller asks them).
func (h *Host) Stop(name string) (string, error) {
	defer h.refresh("", nil)
	if _, err := h.session(name); err != nil {
		return "", err
	}
	if h.Config.protected(name) {
		return "", fmt.Errorf("session.protected: %s is never stopped", name)
	}
	opening := h.opening(name)
	how, err := h.end(name)
	if err == nil {
		os.Remove(h.openingPath(name)) // stopped by a person: it stays stopped, also when a window had ended it before
		if opening && how == notRunning {
			how += "; it stays stopped" // without this stop the sweep would have started it again
		}
	}
	return how, err
}

// notRunning is what stop answers for a session whose program does not run in tmux.
const notRunning = "not running"

// end ends the session's program in tmux at a clean point: never a busy one, one with typed input or one
// that keeps background tasks.
func (h *Host) end(name string) (string, error) {
	_, _, up := h.pane(name)
	if !up {
		return notRunning, nil
	}
	if m := h.marker(name); m != nil && alive(m.PID) && h.busy(name, m) {
		return "", fmt.Errorf("session.busy: %s is in a turn; left running", name)
	}
	if !h.Adapter.InputEmpty(h.screen(name)) {
		return "", fmt.Errorf("session.input: %s has typed or queued input; left running", name)
	}
	for _, k := range h.Adapter.Exit() {
		h.keys(name, k...)
		h.wait(0.4)
	}
	h.wait(3)
	if h.Adapter.KeepsTasks(h.screen(name)) {
		h.keys(name, "Escape")
		return "", fmt.Errorf("session.tasks: %s runs background tasks; left running", name)
	}
	for i := 0; i < 20; i++ {
		if _, _, up := h.pane(name); !up {
			h.tmux("kill-session", "-t", "="+name)
			return "stopped", nil
		}
		h.wait(0.5)
	}
	return "", fmt.Errorf("session.stop: %s did not end", name)
}

// Opening is what a window needs to continue a session's conversation itself: its folder, the program
// session id, and the command line that resumes it (for a terminal tab).
type Opening struct {
	Dir     string   `json:"dir"`
	ID      string   `json:"id"`
	Program string   `json:"program"`
	Args    []string `json:"args"`
	// Env is what the window sets in the program's environment, over its own (the home's env).
	Env map[string]string `json:"env,omitempty"`
}

// Open hands a session's conversation to a window (an editor tab): its tmux process ends at a clean point,
// refused when a turn runs, input is typed, background tasks run, or a person has its terminal. A protected
// session can be opened: its conversation goes on in the tab. Closing the tab hands it back (Handover).
func (h *Host) Open(name string) (*Opening, error) {
	defer h.refresh("", nil)
	s, err := h.session(name)
	if err != nil {
		return nil, err
	}
	if s.ID == "" {
		return nil, fmt.Errorf("session.noid: %s has no program session to open", name)
	}
	st, err := h.Who(name)
	if err != nil {
		return nil, err
	}
	if st.Owner == "panel" && st.Running {
		return nil, fmt.Errorf("session.held: %s is open in an editor panel already (pid %d)", name, st.PID)
	}
	if st.Attached > 0 {
		return nil, fmt.Errorf("session.attached: a person has %s's terminal; left running", name)
	}
	if _, _, up := h.pane(name); up {
		// said before it is done, so an Open that is killed on the way leaves the trace too
		if err := writeJSON(h.openingPath(name), map[string]string{"at": h.stamp()}); err != nil {
			return nil, err
		}
	}
	if _, err := h.end(name); err != nil {
		if !strings.HasPrefix(err.Error(), "session.stop") { // that one was told to end and may still do it
			os.Remove(h.openingPath(name))
		}
		return nil, err
	}
	argv := h.Adapter.Command(*s, true)
	return &Opening{Dir: s.Dir, ID: s.ID, Program: argv[0], Args: argv[1:], Env: h.Config.Env}, nil
}

// Fresh starts a session over with a new program session; the old id is kept in Previous. text, if any,
// is its first wake.
func (h *Host) Fresh(name, text string) (string, error) {
	defer h.refresh("", nil)
	if h.Config.protected(name) {
		return "", fmt.Errorf("session.protected: %s is never made fresh", name)
	}
	// refused before it stops: a lane that may not start again is left running
	if _, err := h.laneGate(name, true); err != nil {
		return "", err
	}
	if _, err := h.Stop(name); err != nil {
		return "", err
	}
	if err := h.Start(name, true); err != nil {
		return "", err
	}
	if text == "" {
		return "started fresh", nil
	}
	return h.Wake(name, text)
}

var plainName = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// detachHook is the tmux command that flushes a session's kept wakes when a person detaches. tmux expands
// $VAR inside its double quotes (kton-review on #358), so the command is in tmux single quotes, which expand
// nothing, and its words are in sh double quotes. A path with a single quote can't be written that way: then
// there is no hook, and the kept wakes wait for the session's next turn.
func detachHook(exe, name, home string) (string, bool) {
	if strings.Contains(exe, "'") || strings.Contains(home, "'") {
		return "", false
	}
	return "run-shell -b '" + shDQ(exe) + " session flush " + name + " --home " + shDQ(home) + "'", true
}

// shDQ quotes s for sh in double quotes.
func shDQ(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `"`, `\"`, `$`, `\$`, "`", "\\`")
	return `"` + r.Replace(s) + `"`
}
