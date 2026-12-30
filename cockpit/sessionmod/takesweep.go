package sessionmod

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Takes that end with their window: a window refreshes its take every 30 s (take --refresh); the host's sweep
// releases a take not refreshed within its TTL, ends the window's process of each session below it in the
// window's container, and hands those sessions back to host tmux. A take with no RefreshedAt (a window from
// before) is never swept.

// defaultTTL is a refreshed take's TTL in seconds when none is given: three missed refreshes.
const defaultTTL = 90

// stamp is a refresh's time (the host's now): RFC 3339 with the zone offset, since a window container's zone need
// not be the host's.
func (h *Host) stamp() string { return h.now().Format(time.RFC3339) }

// parseStamp reads a refresh's time: RFC 3339, or now()'s local form without a zone.
func parseStamp(s string) (time.Time, error) {
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t, nil
	}
	return time.ParseInLocation("2006-01-02T15:04:05", s, time.Local)
}

// RefreshTake says that the take of exactly node, held by by ("" = $USER, as TakeNode), is still wanted: it sets
// RefreshedAt to now and TTL to ttl seconds (0 = keep the take's TTL, else defaultTTL).
func (h *Host) RefreshTake(node, by string, ttl int) (Take, error) {
	return h.refreshTake(node, by, ttl, false)
}

// refreshTake is RefreshTake that, with conv, also marks the take Conversation (take --refresh --conversation: a
// window that opened its view before it passed --conversation marks its take at its next refresh). Without conv the
// mark stays as it is: a refresh never clears it.
func (h *Host) refreshTake(node, by string, ttl int, conv bool) (Take, error) {
	if conv {
		if n := h.build().nodes[node]; n != nil && n.Kind != "session" {
			return Take{}, fmt.Errorf("session.not-session: %q is a group: a conversation view holds one session", node)
		}
	}
	if by == "" {
		by = os.Getenv("USER")
	}
	if ttl < 0 {
		return Take{}, fmt.Errorf("session.ttl: %d is not a number of seconds", ttl)
	}
	t, err := h.takes()
	if err != nil {
		return Take{}, err
	}
	for i := range t {
		if t[i].Node != node {
			continue
		}
		if t[i].By != by {
			return Take{}, fmt.Errorf("session.take-other: %q is held by %s (take %s), not by %s", node, t[i].By, t[i].ID, by)
		}
		switch {
		case ttl > 0:
			t[i].TTL = ttl
		case t[i].TTL == 0:
			t[i].TTL = defaultTTL
		}
		t[i].RefreshedAt = h.stamp()
		if conv {
			t[i].Conversation = true
		}
		if err := h.saveTakes(t); err != nil {
			return Take{}, err
		}
		return t[i], nil
	}
	return Take{}, fmt.Errorf("session.not-held: %q has no take of its own to refresh", node)
}

// dockerFunc runs `docker <args>` and returns its combined output.
type dockerFunc func(ctx context.Context, args ...string) (string, error)

func (h *Host) runDocker(ctx context.Context, args ...string) (string, error) {
	if h.docker != nil {
		return h.docker(ctx, args...)
	}
	out, err := exec.CommandContext(ctx, "docker", args...).CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

// errGone: the process is not there, or its container is not (no such container, or not running).
var errGone = errors.New("gone")

// signal sends sig to pid in container (`docker exec <container> kill -<sig> <pid>`): nil when sent, errGone
// when the process or the container is gone, otherwise what docker said.
func (h *Host) signal(ctx context.Context, container string, pid int, sig string) error {
	out, err := h.runDocker(ctx, "exec", container, "kill", "-"+sig, strconv.Itoa(pid))
	if err == nil {
		return nil
	}
	if strings.Contains(out, "No such container") || strings.Contains(out, "is not running") ||
		strings.Contains(out, "No such process") {
		return errGone
	}
	if out == "" {
		out = err.Error()
	}
	return fmt.Errorf("docker exec %s kill -%s %d: %s", container, sig, pid, out)
}

func (h *Host) mountsPath() string {
	if h.mounts != "" {
		return h.mounts
	}
	return "/proc/self/mountinfo"
}

// dockerMount is a mount docker makes in every container: /var/lib/docker/containers/<id>/{resolv.conf,hostname,hosts}.
var dockerMount = regexp.MustCompile(`/containers/([0-9a-f]{64})/(?:resolv\.conf|hostname|hosts)(?:\s|$)`)

// ownContainerID is the id of the docker container this process runs in, read from its mount table; "" when
// none is found.
func ownContainerID(mountinfo string) string {
	b, err := os.ReadFile(mountinfo)
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(b), "\n") {
		if m := dockerMount.FindStringSubmatch(line); m != nil {
			return m[1]
		}
	}
	return ""
}

// sameContainer says whether container is still the one with id: false when it was recreated under its name
// (another id) or is gone; an error when docker could not tell.
func (h *Host) sameContainer(ctx context.Context, container, id string) (bool, error) {
	out, err := h.runDocker(ctx, "inspect", "-f", "{{.Id}}", container)
	if err != nil {
		if strings.Contains(out, "No such object") || strings.Contains(out, "No such container") {
			return false, nil
		}
		if out == "" {
			out = err.Error()
		}
		return false, fmt.Errorf("docker inspect %s: %s", container, out)
	}
	return strings.TrimSpace(out) == id, nil
}

// endInContainer ends pid in container: TERM, up to 10 s for it to go, then KILL. how is "gone" (it was not
// there), "term" or "kill".
func (h *Host) endInContainer(ctx context.Context, container string, pid int) (string, error) {
	return h.endWith(pid, "container "+container, func(sig string) error { return h.signal(ctx, container, pid, sig) })
}

// endOnHost ends pid, a process of this machine, as endInContainer ends one in a container.
func (h *Host) endOnHost(pid int) (string, error) {
	return h.endWith(pid, "this machine", func(sig string) error { return signalLocal(pid, sig) })
}

// endWith ends pid through send (a signal by name, errGone when the process is not there): TERM, up to 10 s for it
// to go, then KILL. where names where it runs, for the error.
func (h *Host) endWith(pid int, where string, send func(sig string) error) (string, error) {
	gone := func(sig string) (bool, error) {
		err := send(sig)
		if errors.Is(err, errGone) {
			return true, nil
		}
		return false, err
	}
	if g, err := gone("0"); g || err != nil {
		return "gone", err
	}
	if g, err := gone("TERM"); g || err != nil {
		return "gone", err
	}
	for i := 0; i < 20; i++ {
		h.wait(0.5)
		if g, err := gone("0"); g || err != nil {
			return "term", err
		}
	}
	if g, err := gone("KILL"); g || err != nil {
		return "kill", err
	}
	for i := 0; i < 10; i++ {
		h.wait(0.5)
		if g, err := gone("0"); g || err != nil {
			return "kill", err
		}
	}
	return "", fmt.Errorf("session.sweep: pid %d in %s still runs after KILL", pid, where)
}

// hostView says what the process of a panel marker with no container is on this machine: "live" when it is this
// session's view (the program's panel process resuming this session's conversation), "gone" when no process has
// its pid or another one has it (its pid was reused), "" when that can't be told (its command line can't be
// read). A marker from before Host was recorded may hold a pid of another machine's namespace (a window from
// before): only "live" is believed of it, never "gone".
func (h *Host) hostView(name string, m *Marker) string {
	s := h.Config.Sessions[name]
	if !alive(m.PID) {
		if m.Host {
			return "gone"
		}
		return ""
	}
	line, ok := cmdline(m.PID)
	if !ok {
		return ""
	}
	if s != nil && s.ID != "" && h.Adapter.Panel(m.PID) && strings.Contains(line, s.ID) {
		return "live"
	}
	if m.Host {
		return "gone"
	}
	return ""
}

// Ended is one window process the sweep ended: how is term, kill, or gone (it was not running any more).
type Ended struct {
	Session   string `json:"session"`
	Container string `json:"container"`
	PID       int    `json:"pid"`
	How       string `json:"how"`
}

// Swept is one take the sweep released, as a line of state/sweep.log.
type Swept struct {
	At          string   `json:"at"`
	Take        string   `json:"take"`
	Node        string   `json:"node"`
	By          string   `json:"by,omitempty"`
	RefreshedAt string   `json:"refreshedAt"`
	TTL         int      `json:"ttl"`
	Ended       []Ended  `json:"ended"`
	HandedBack  []string `json:"handedBack"`
	Errors      []string `json:"errors"`
	// Why is set on a take released for another reason than its lapse: a conversation take that held nothing
	// (sweepHeldNothing).
	Why string `json:"why,omitempty"`
}

// SweepSkipped is an expired take the sweep left held, and why.
type SweepSkipped struct {
	Take   string `json:"take"`
	Node   string `json:"node"`
	Reason string `json:"reason"`
}

// GoneView is a window's conversation view (a panel marker with a container) whose process the sweep found gone
// with no take holding its session: the sweep removes its marker and hands the session back to tmux. HandedBack
// says whether that worked, Error why not.
type GoneView struct {
	Session    string `json:"session"`
	Container  string `json:"container"`
	PID        int    `json:"pid"`
	HandedBack bool   `json:"handedBack"`
	Error      string `json:"error,omitempty"`
}

// SweepReport is one pass of the sweep: the takes released, the expired ones left held, the views found gone, and
// the sessions whose kept wakes it typed.
type SweepReport struct {
	At       string         `json:"at"`
	Released []Swept        `json:"released"`
	Skipped  []SweepSkipped `json:"skipped"`
	Gone     []GoneView     `json:"gone"`
	// HeldNothing is the conversation takes the sweep released because they held nothing any more: the view was
	// gone and its session back in its tmux pane (sweepHeldNothing).
	HeldNothing []Swept `json:"heldNothing"`
	// Delivered names the sessions whose kept wakes the sweep typed (arrived, or typed as a turn started).
	Delivered []string `json:"delivered"`
}

func (h *Host) sweepLogPath() string { return filepath.Join(h.Home, "state", "sweep.log") }

// Sweep is one pass over the takes: each refreshed one not refreshed within its TTL is released. The window
// processes of its sessions are ended in their containers and their markers removed, the take is released (kept
// wakes are flushed), and each session whose window process it ended is handed back to host tmux, as is one whose
// program Open ended for a window that never showed it (opening); no other: a stopped session stays stopped; one line per released take goes to state/sweep.log. A panel with no container is ended on this machine when it is this session's view there
// (hostView); a take with a session open in a panel that can't be told (a window from before) is left held. A
// conversation take that holds nothing any more is released next (sweepHeldNothing). Then it types the kept wakes of each session that is ready for them now (sweepKept). The sweep is the
// host's: in a window it is refused.
func (h *Host) Sweep(ctx context.Context) (SweepReport, error) {
	rep := SweepReport{At: h.stamp(), Released: []Swept{}, Skipped: []SweepSkipped{}, Gone: []GoneView{}, HeldNothing: []Swept{}, Delivered: []string{}}
	if NoStart() {
		return rep, fmt.Errorf("session.sweep-window: this cockpit runs in a window (%s); the sweep is the host's", noStartEnv)
	}
	t, err := h.takes()
	if err != nil {
		return rep, err
	}
	now := h.now()
	for _, x := range t {
		if err := ctx.Err(); err != nil {
			return rep, err
		}
		if x.RefreshedAt == "" {
			continue
		}
		at, err := parseStamp(x.RefreshedAt)
		if err != nil {
			rep.Skipped = append(rep.Skipped, SweepSkipped{Take: x.ID, Node: x.Node, Reason: "refreshedAt is not a time: " + x.RefreshedAt})
			continue
		}
		ttl := x.TTL
		if ttl <= 0 {
			ttl = defaultTTL
		}
		if !at.Add(time.Duration(ttl) * time.Second).Before(now) {
			continue
		}
		s, skip := h.sweepTake(ctx, x, ttl)
		if skip != "" {
			rep.Skipped = append(rep.Skipped, SweepSkipped{Take: x.ID, Node: x.Node, Reason: skip})
			continue
		}
		rep.Released = append(rep.Released, s)
		h.logSweep(s)
	}
	if err := ctx.Err(); err != nil {
		return rep, err
	}
	if err := h.sweepHeldNothing(&rep); err != nil {
		return rep, err
	}
	for _, name := range h.Config.names() {
		if err := ctx.Err(); err != nil {
			return rep, err
		}
		if g, ok := h.sweepGone(ctx, name); ok {
			rep.Gone = append(rep.Gone, g)
		}
	}
	for _, name := range h.Config.names() {
		if err := ctx.Err(); err != nil {
			return rep, err
		}
		if h.sweepKept(name) {
			rep.Delivered = append(rep.Delivered, name)
		}
	}
	return rep, nil
}

// conversationGrace is how long a conversation take is left alone after it was taken or last refreshed before the
// sweep may find that it holds nothing: Open conversation takes the lane, stops its tmux program and starts the view
// (about 10 s), and meanwhile neither a terminal nor a panel marker may exist.
const conversationGrace = 60 * time.Second

// sweepHeldNothing releases each conversation take that holds nothing any more (rc2 FAULT 5.9, ui-dryrun bb7 on
// v0.5.45-rc2): a window took its lane with take --conversation and no TTL, its view closed and the view's
// SessionEnd hook handed the lane back to tmux, but the window's release never ran. A take without a TTL never
// lapses, so the lane said conversation and kept every wake for ever (MH: closing the window must never keep a lane
// held). A take is released here only when all hold: it is marked Conversation (a plain take is a person's and is
// never released this way); it was taken or last refreshed more than conversationGrace ago (never during the
// switch from tmux to the view); its session has no panel marker (a session has one marker, so a view that is live,
// or one that can't be told, keeps it); and its session runs in its own tmux pane with a live terminal marker (the
// view has handed it back). It is released as Release does (its kept wakes flushed as one; the sweep's
// sweepKept types them if the flush has not yet), reported in HeldNothing and logged to state/sweep.log.
func (h *Host) sweepHeldNothing(rep *SweepReport) error {
	t, err := h.takes()
	if err != nil {
		return err
	}
	b := h.build()
	now := h.now()
	for _, x := range t {
		if !x.Conversation {
			continue
		}
		n := b.nodes[x.Node]
		if n == nil || n.Session == "" {
			continue
		}
		name := n.Session
		last, err := parseStamp(x.Since)
		if err != nil {
			continue // a take with no time can't be told past its grace: left as it is
		}
		if x.RefreshedAt != "" {
			if at, err := parseStamp(x.RefreshedAt); err == nil && at.After(last) {
				last = at
			}
		}
		if !last.Add(conversationGrace).Before(now) {
			continue
		}
		m := h.marker(name)
		if m == nil || m.Owner != "terminal" || !alive(m.PID) || m.Pane == "" {
			continue
		}
		if _, _, up := h.pane(name); !up {
			continue
		}
		s := Swept{At: h.stamp(), Take: x.ID, Node: x.Node, By: x.By, RefreshedAt: x.RefreshedAt, TTL: x.TTL,
			Ended: []Ended{}, HandedBack: []string{}, Errors: []string{},
			Why: fmt.Sprintf("a conversation take that held nothing: %s runs in its tmux pane (terminal pid %d)", name, m.PID)}
		if _, _, err := h.Release(x.Node); err != nil {
			rep.Skipped = append(rep.Skipped, SweepSkipped{Take: x.ID, Node: x.Node, Reason: "a conversation take that held nothing: " + err.Error()})
			continue
		}
		rep.HeldNothing = append(rep.HeldNothing, s)
		h.logSweep(s)
	}
	return nil
}

// sweepKept types the wakes kept for a session that is ready for them now, and says whether it did. A wake kept
// because a person was attached with typed input waits for their next turn or the next flush, but nothing flushes
// when that input is cleared (C-u runs no hook) or the terminal detaches (detach runs none either): the wake stayed
// kept for ever (ui-dryrun bb3 on v0.5.42, item 9). Ready is what a wake types at: the session runs in its tmux
// pane as the terminal's (not a panel's), no take holds it, no dialog waits, no turn runs and the input line is
// empty, attached or not. Only a session with kept wakes is looked at (its screen is read only then), and only when
// one of them waits for a turn (retypable, as the Stop hook's flush): the rest go as context at the next prompt.
// The wakes go through flush (typed under the typing lock and recorded as delivered); a session not ready keeps them.
// A session that runs in its tmux pane with no marker gets its terminal marker back first (restoreMarker): with
// none, no flush and no wake types to it, and its wakes stayed kept for ever (ui-dryrun bb3 on v0.5.45-rc1, item 11).
func (h *Host) sweepKept(name string) bool {
	p := h.pending(name)
	if !slices.ContainsFunc(p, retypable) {
		return false
	}
	m := h.marker(name)
	if m == nil {
		m = h.restoreMarker(name)
	}
	if m == nil || !alive(m.PID) || m.Owner != "terminal" || m.Pane == "" {
		return false
	}
	if _, _, up := h.pane(name); !up {
		return false
	}
	if _, held := h.takenBy(name); held {
		return false
	}
	scr := h.screen(name)
	if h.Adapter.Dialog(scr) || h.Adapter.Working(scr) || (m.Busy && !h.Adapter.Idle(scr)) || !h.Adapter.InputEmpty(scr) {
		return false
	}
	r, err := h.flush(name, false)
	return err == nil && (r == "arrived" || r == typedUnconfirmed)
}

// sweepGone hands a session back to tmux when a window's view had it open and its process is gone without a
// SessionEnd (killed, or its window removed): its marker goes, and Handover resumes it in tmux, where its
// SessionStart hook types the kept wakes once the prompt is drawn (flush --settle). ok is false when there is
// nothing to do: no panel marker, a panel with no container from before Host was recorded (a host panel's pid, or
// a window's from before, can't be told apart: left as it is), a take holding the session (its release or lapse
// decides), or a process that still runs. A host panel (Host) is gone when hostView says so: no process has its
// pid, or one that is not this session's view. A docker error leaves the marker and is reported.
func (h *Host) sweepGone(ctx context.Context, name string) (GoneView, bool) {
	m := h.marker(name)
	if m == nil || m.Owner != "panel" || (m.Container == "" && !m.Host) {
		return GoneView{}, false
	}
	if _, held := h.takenBy(name); held {
		return GoneView{}, false
	}
	g := GoneView{Session: name, Container: m.Container, PID: m.PID}
	gone := false
	if m.Container == "" { // a host panel: its pid is this machine's
		if h.hostView(name, m) != "gone" {
			return GoneView{}, false
		}
		gone = true
	} else if m.ContainerID != "" {
		same, err := h.sameContainer(ctx, m.Container, m.ContainerID)
		if err != nil {
			g.Error = err.Error()
			return g, true
		}
		gone = !same
	}
	if !gone && m.Container != "" {
		err := h.signal(ctx, m.Container, m.PID, "0")
		switch {
		case errors.Is(err, errGone):
			gone = true
		case err != nil:
			g.Error = err.Error()
			return g, true
		}
	}
	if !gone {
		return GoneView{}, false
	}
	h.removeMarker(name, m)
	if err := h.handBack(name); err != nil {
		g.Error = err.Error()
		return g, true
	}
	g.HandedBack = true
	return g, true
}

// sweepTake releases one expired take; skip says why it was left held instead.
func (h *Host) sweepTake(ctx context.Context, x Take, ttl int) (Swept, string) {
	s := Swept{At: h.stamp(), Take: x.ID, Node: x.Node, By: x.By, RefreshedAt: x.RefreshedAt, TTL: ttl,
		Ended: []Ended{}, HandedBack: []string{}, Errors: []string{}}
	b := h.build()
	var sessions []string
	if b.nodes[x.Node] != nil { // a take of a node that left the tree holds nothing: release drops it
		for _, n := range b.below(x.Node) {
			if name := b.nodes[n].Session; name != "" {
				sessions = append(sessions, name)
			}
		}
	}
	// a panel with no container runs on this machine (a window on the host, bb3 FAULT 11 on v0.5.43: its take
	// lapsed and was left held beside its live view) or is a window from before, whose process can't be reached:
	// only one hostView can tell keeps the take
	host := map[string]string{}
	for _, name := range sessions {
		if m := h.marker(name); m != nil && m.Owner == "panel" && m.Container == "" {
			if host[name] = h.hostView(name, m); host[name] == "" {
				return s, fmt.Sprintf("session %s is open in a panel with no container (pid %d): left held", name, m.PID)
			}
		}
	}
	for _, name := range sessions {
		m := h.marker(name)
		if m == nil || m.Owner != "panel" {
			continue
		}
		if m.Container == "" {
			how, err := "gone", error(nil)
			if host[name] == "live" {
				how, err = h.endOnHost(m.PID)
			}
			if err != nil {
				return s, fmt.Sprintf("session %s: %v", name, err)
			}
			s.Ended = append(s.Ended, Ended{Session: name, PID: m.PID, How: how})
			h.removeMarker(name, m)
			continue
		}
		how, err := "gone", error(nil)
		same := true
		if m.ContainerID != "" { // a container recreated under its name runs other processes: never signal them
			same, err = h.sameContainer(ctx, m.Container, m.ContainerID)
		}
		if same && err == nil {
			how, err = h.endInContainer(ctx, m.Container, m.PID)
		}
		if err != nil {
			return s, fmt.Sprintf("session %s: %v", name, err)
		}
		s.Ended = append(s.Ended, Ended{Session: name, Container: m.Container, PID: m.PID, How: how})
		h.removeMarker(name, m) // stale now: its process is gone (not a marker written since)
	}
	if _, _, err := h.Release(x.Node); err != nil {
		s.Errors = append(s.Errors, err.Error())
		if strings.HasPrefix(err.Error(), "session.not-held") { // inside another take: it stays held there
			return s, err.Error()
		}
	}
	// only the window's open conversations go back to tmux, and the ones it was about to open (Open ended their
	// program, and the window closed before its view ran: ui-dryrun 30.12.): a session it never opened, or one a
	// person stopped, stays as it is
	var back []string
	for _, e := range s.Ended {
		back = append(back, e.Session)
	}
	for _, name := range sessions {
		if _, _, up := h.pane(name); !up && h.opening(name) && !slices.Contains(back, name) {
			back = append(back, name)
		}
	}
	for _, name := range back {
		if err := h.handBack(name); err != nil {
			s.Errors = append(s.Errors, name+": "+err.Error())
			continue
		}
		s.HandedBack = append(s.HandedBack, name)
	}
	return s, ""
}

// handBack is Handover for the sweep, which ends a view and hands its session back: the view's own SessionEnd hook
// (or its window) may have handed it back already while the view ended, and Handover then refuses, session.running
// (no marker yet) or session.held by the terminal (its SessionStart hook wrote one). A session that runs in its tmux
// pane with no live panel owning it is handed back, by whoever did it: not an error.
func (h *Host) handBack(name string) error {
	err := h.Handover(name, 0)
	if err == nil {
		return nil
	}
	if !strings.HasPrefix(err.Error(), "session.running") && !strings.HasPrefix(err.Error(), "session.held") {
		return err
	}
	if _, _, up := h.pane(name); !up {
		return err
	}
	if m := h.marker(name); m != nil && alive(m.PID) && m.Owner != "terminal" {
		return err
	}
	return nil
}

func (h *Host) logSweep(s Swept) {
	if err := os.MkdirAll(filepath.Dir(h.sweepLogPath()), 0o755); err != nil {
		return
	}
	f, err := os.OpenFile(h.sweepLogPath(), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	b, _ := json.Marshal(s)
	f.Write(append(b, '\n'))
}
