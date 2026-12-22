package sessionmod

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

// A window may read an instance but not control it: it mounts the instance read-only and has no tmux socket
// (a socket is control). Such a reader cannot see which sessions run, so the host side keeps the list it would
// show in state/list.json, and a reader that cannot write the instance shows that list instead of asking tmux.
// The list is written by the module itself, after every hook event and every operation that changes what List
// says; no process around the cockpit writes it.
//
// Accepted limits: a change no hook or operation sees (a terminal detached, a program that crashed, a dialog
// that opened) shows at the next hook event or operation; "seen" says when the list was written.

// listing is state/list.json.
type listing struct {
	At       string  `json:"at"`
	Sessions []State `json:"sessions"`
}

func (h *Host) listingPath() string { return filepath.Join(h.Home, "state", "list.json") }

// readOnly: this process may not write the instance, so it reads the host's list.
func (h *Host) readOnly() bool {
	if h.canWrite != nil {
		return !h.canWrite()
	}
	return !writable(h.Home)
}

// shown is what a reader without the host sees of a session: no folder, conversation id, owner or pid.
func shown(st State) State {
	return State{Name: st.Name, Running: st.Running, Busy: st.Busy, Attached: st.Attached, Pending: st.Pending,
		Protect: st.Protect, State: st.State, Waiting: st.Waiting, Wakes: st.Wakes, Status: st.Status, Newest: st.Newest}
}

// writeListing writes l as the list a reader shows, adjust first changing the named session (a hook knows its
// own session's turn before the screen shows it). A failure leaves the last list; the next refresh writes it.
func (h *Host) writeListing(l []State, name string, adjust func(*State)) {
	out := make([]State, 0, len(l))
	for _, st := range l {
		if adjust != nil && st.Name == name {
			adjust(&st)
			st.Status = statusOf(st)
		}
		out = append(out, shown(st))
	}
	_ = writeJSON(h.listingPath(), listing{At: now(), Sessions: out})
}

// refresh writes the list again after an operation or hook event; nothing on a read-only instance.
func (h *Host) refresh(name string, adjust func(*State)) {
	if h.readOnly() {
		return
	}
	if l, err := h.live(); err == nil {
		h.writeListing(l, name, adjust)
	}
}

// fromListing is the host's list, each session with the time it was written. No list yet is no sessions: a
// person's machine with no session host has none, and that is not a fault (ui-dryrun bb5); a list there but not
// readable or not JSON is one.
func (h *Host) fromListing() ([]State, error) {
	b, err := os.ReadFile(h.listingPath())
	if os.IsNotExist(err) {
		return []State{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("session.listing: this instance is read-only and its list cannot be read (%s): %w", h.listingPath(), err)
	}
	var l listing
	if err := json.Unmarshal(b, &l); err != nil {
		return nil, fmt.Errorf("session.listing: %s: %w", h.listingPath(), err)
	}
	for i := range l.Sessions {
		l.Sessions[i].Seen = l.At
	}
	if l.Sessions == nil {
		l.Sessions = []State{}
	}
	return l.Sessions, nil
}

// turn sets a session's busy flag and state word as a hook event says, when the screen has not caught up.
func turn(busy bool) func(*State) {
	return func(st *State) {
		st.Busy = busy
		switch {
		case busy && st.State == "idle":
			st.State = "busy"
		case !busy && st.State == "busy":
			st.State = "idle"
		}
	}
}

// ended is a session whose program ends with this hook event.
func ended(st *State) {
	st.Running, st.Busy, st.Attached, st.State = false, false, 0, "stopped"
}
