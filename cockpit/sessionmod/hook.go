package sessionmod

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
)

// HookEvent is what the program's hook passes on stdin (Claude Code's field names).
type HookEvent struct {
	Event      string `json:"hook_event_name"`
	SessionID  string `json:"session_id"`
	Transcript string `json:"transcript_path"`
	Reason     string `json:"reason"`
}

// Hook keeps the owner marker and the busy flag, and hands a session the wakes kept for it (P2, P4):
//   - SessionStart, UserPromptSubmit: this process owns the session. A panel opening a session that runs in
//     tmux ends the tmux side first; two live owners otherwise get a warning and nothing changes.
//     UserPromptSubmit marks it busy and hands over the pending wakes as context of the turn that starts.
//     SessionStart hands over none (no turn follows): a session in tmux gets them typed once its prompt is drawn
//     (flush --settle), any other keeps them for its first prompt.
//   - Stop, StopFailure (a turn that ended on an API error): idle.
//   - SessionEnd: the marker goes; a panel that closed a session with a turn in it hands it to tmux.
//
// Whatever the hook prints goes back to the program (out). A session the instance doesn't know is left alone.
func (h *Host) Hook(ev HookEvent, out io.Writer) error {
	name, _ := h.Config.byID(ev.SessionID)
	if name == "" {
		return nil
	}
	var adjust func(*State) // what this event says of its own session before the screen shows it
	defer func() { h.refresh(name, adjust) }()
	pid := h.ownPID()
	owner := "terminal"
	if h.Adapter.Panel(pid) {
		owner = "panel"
	}
	m := h.marker(name)
	mine := m != nil && m.PID == pid
	if mine && ev.Transcript != "" {
		m.Transcript = ev.Transcript // a marker from before this field learns it at the next hook
	}
	switch ev.Event {
	case "Stop", "StopFailure": // StopFailure ends a turn on an API error, in place of Stop (Claude Code hooks)
		if mine {
			adjust = turn(false)
			m.Busy = false
			if err := writeJSON(h.markerPath(name), m); err != nil {
				return err
			}
			for _, p := range h.pending(name) { // wakes that waited for the turn, once its prompt is back
				if retypable(p) {
					return h.background("flush", name, "--after", "3")
				}
			}
		}
		return nil
	case "UserPromptSubmit":
		if mine {
			adjust = turn(true)
			m.Busy = true
			// a turn starts: an open that left its trace did not end this program (it was killed, or gave up)
			os.Remove(h.openingPath(name))
			if err := writeJSON(h.markerPath(name), m); err != nil {
				return err
			}
			return h.deliver(name, ev.Event, out)
		}
		fallthrough
	case "SessionStart":
		if m != nil && !mine && alive(m.PID) {
			if owner == "panel" && m.Owner == "terminal" {
				h.endTerminalSide(name, m.PID) // the panel takes it back (P2)
			} else {
				return hookContext(out, ev.Event, twice(pid, owner, m))
			}
		}
		nm := &Marker{Owner: owner, PID: pid, Pane: os.Getenv("TMUX_PANE"), Busy: ev.Event == "UserPromptSubmit", Since: now(), Transcript: ev.Transcript}
		if NoStart() { // a window container: its pid means something only there (takesweep.go)
			// the window names its container (docker exec accepts its name or id); its hostname need not be
			// either (windows run with the host's hostname). Unnamed: no container, never swept.
			nm.Container = os.Getenv(containerEnv)
			if nm.Container != "" {
				nm.ContainerID = ownContainerID(h.mountsPath())
			}
		} else if owner == "panel" { // the host's own panel (or a window that runs on the host): its pid is ours
			nm.Host = true
		}
		if err := writeJSON(h.markerPath(name), nm); err != nil {
			return err
		}
		// the session has a program again: from here on its marker tells who holds it
		os.Remove(h.openingPath(name))
		if ev.Event == "UserPromptSubmit" { // a turn starts: it carries the kept wakes as its context
			return h.deliver(name, ev.Event, out)
		}
		// what was kept while it was stopped or held reaches it as it starts, not only at its first prompt (S8
		// D24). Context handed over at SessionStart starts no turn: the resumed program sat at its prompt and the
		// wake, marked delivered, went unanswered and unseen (ui-dryrun bb2, 19.12.). So a session in tmux gets
		// them typed, by a flush that waits for its prompt and keeps them when none comes; one outside tmux keeps
		// them for its first prompt. Every SessionStart (start, resume, /clear, compact, which may come mid-turn)
		// asks; a flush that finds a turn running keeps them for the Stop hook's.
		if nm.Owner == "terminal" && nm.Pane != "" && len(h.pending(name)) > 0 {
			return h.background("flush", name, "--settle")
		}
		return nil
	case "SessionEnd":
		if mine {
			adjust = ended
			h.removeMarker(name, m) // not one another process wrote since it was read
		}
		// the panel closed: the session continues in tmux (not after /clear: that started a new one). A panel
		// also starts and ends empty sessions on its own, so only one with a turn in it is handed over.
		if owner == "panel" && ev.Reason != "clear" && hasTurn(ev.Transcript) {
			return h.background("handover", name, "--wait-pid", strconv.Itoa(pid))
		}
	}
	return nil
}

func (h *Host) deliver(name, event string, out io.Writer) error {
	p := h.take(name)
	if len(p) == 0 {
		return nil
	}
	h.delivered(name, wakeIDs(p), "context")
	var b strings.Builder
	b.WriteString("While you were busy or someone else was at this session, these wake-ups arrived:\n")
	for _, x := range p {
		fmt.Fprintf(&b, "- (%s) %s\n", x.At, x.Text)
	}
	b.WriteString("Look at them after the current request.")
	return hookContext(out, event, b.String())
}

func hookContext(out io.Writer, event, text string) error {
	return json.NewEncoder(out).Encode(map[string]any{"hookSpecificOutput": map[string]any{
		"hookEventName": event, "additionalContext": text}})
}

func hasTurn(transcript string) bool {
	b, err := os.ReadFile(transcript)
	return err == nil && strings.Contains(strings.ReplaceAll(string(b), " ", ""), `"type":"user"`)
}

// endTerminalSide asks the program in tmux to end and waits for its process to go.
func (h *Host) endTerminalSide(name string, pid int) {
	for _, k := range h.Adapter.Exit() {
		h.keys(name, k...)
		h.wait(0.4)
	}
	for i := 0; i < 60 && alive(pid); i++ {
		h.wait(0.3)
	}
}

// ownPID is the session's own process: the nearest ancestor of the hook with the program's name.
func (h *Host) ownPID() int {
	if h.pid != nil {
		return h.pid()
	}
	p := os.Getppid()
	for i := 0; i < 12 && p > 1; i++ {
		if comm, err := os.ReadFile("/proc/" + strconv.Itoa(p) + "/comm"); err == nil && strings.TrimSpace(string(comm)) == h.Adapter.Process() {
			return p
		}
		stat, err := os.ReadFile("/proc/" + strconv.Itoa(p) + "/stat")
		if err != nil {
			break
		}
		f := strings.Fields(string(stat[strings.LastIndexByte(string(stat), ')')+1:]))
		if len(f) < 2 {
			break
		}
		p, _ = strconv.Atoi(f[1])
	}
	return os.Getppid()
}

// twice is the warning when one conversation runs in two processes at once. It names both, this one first, and
// where each runs, so the session reading it can tell which of the two it is (S8 D28: a lane read the other pid
// as its own).
func twice(pid int, owner string, other *Marker) string {
	return fmt.Sprintf("WARNING: this conversation is open twice, and both processes write it. "+
		"This one (you): pid %d, %s%s. The other: pid %d, %s%s, since %s. "+
		"Do nothing here until one of them is closed; a person decides which.",
		pid, owner, where(pid), other.PID, other.Owner, where(other.PID), other.Since)
}
