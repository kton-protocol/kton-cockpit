package sessionmod

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"

	"github.com/kton-protocol/kton-cockpit/cockpit/module"
)

// RuleWake is the action session.wake (ADR-026 amendment A1): a listen-rule names the session it wakes in its
// hole, one rule per session. The wake carries no order, only the config's look line (P1, layer 1): the
// session reads what is open at its turn. One look waits per session: a call while one is pending joins it
// (N2), so a pass with many matching claims types one line. It answers at once (A1.4): the look is kept, and a
// flush in the background delivers it if the session runs and is idle; a session that isn't running keeps it for
// its next start (no wake starts a session a person stopped). The hole is a fixed parameter of the rule; the
// value the rule takes from the claim is not used. It says and publishes nothing.
//
// An error only for a wake that can never be delivered: no session named, an unknown one, no look line.
func (h *Host) RuleWake(name string) (joined string, err error) { return h.wakeAbout(name, Newest{}) }

// wakeAbout is RuleWake with what the matched claim says the wake is about (its area, subject and thread,
// SPEC §12.9): kept on the look, which session list shows as newest. A call that joins the look gives it its own, so
// the look says what the latest call is about (none: it says nothing).
func (h *Host) wakeAbout(name string, about Newest) (joined string, err error) {
	if name == "" {
		return "", errors.New("session.wake: the rule names no session (its hole)")
	}
	if _, err := h.session(name); err != nil {
		return "", err
	}
	if h.Config.Look == "" {
		return "", fmt.Errorf("session.wake: %s/config.json has no look line", h.Home)
	}
	// a wake of a closed lane is refused, not kept (ADR-035 section 2, point 4): the listen-ran says why
	if _, err := h.laneGate(name, false); err != nil {
		return "", err
	}
	for _, p := range h.pending(name) {
		if p.Why == whyRule && p.ID != "" {
			return p.ID, h.setAbout(name, p.ID, about)
		}
	}
	id := newID()
	look := Pending{Text: h.Config.Look, Why: whyRule, At: now(), ID: id, Area: about.Area, Subject: about.Subject, Thread: about.Thread}
	if err := h.keepPending(name, look); err != nil {
		return "", err
	}
	if err := h.background("flush", name); err != nil {
		return "", fmt.Errorf("session.wake: kept, but no flush could start: %w", err)
	}
	return id, nil
}

func ruleWake(_ context.Context, _ string, in module.ActionInput) (module.ActionResult, error) {
	h, err := Open(DefaultHome(), ClaudeAdapter{})
	if err != nil {
		return module.ActionResult{}, err
	}
	return h.wakeAction(in)
}

// wakeAction is session.wake on h: the session its hole names is woken, about what the matched claim's fields say.
func (h *Host) wakeAction(in module.ActionInput) (module.ActionResult, error) {
	joined, err := h.wakeAbout(in.Hole, aboutOf(in.Fields))
	if err != nil {
		return module.ActionResult{}, err
	}
	return module.ActionResult{State: module.ActionQueued, Joined: joined,
		Detail: map[string]string{"session": in.Hole, "claim": in.Claim}}, nil
}

// aboutOf is what a claim's fields say a wake is about: its area, subject and thread, each only when the field is
// a string (the listener hands a string field as the statement holds it); a missing or other field says nothing.
func aboutOf(fields map[string]any) Newest {
	str := func(k string) string {
		s, _ := fields[k].(string)
		return s
	}
	return Newest{Area: str("area"), Subject: str("subject"), Thread: str("thread")}
}

// setAbout gives the kept wake with this id what about says, rewriting the kept wakes whole (renamed into place)
// under the kept-wakes lock, so a wake kept meanwhile is not lost. Nothing changes when they already say it, or when
// the wake is gone (taken by a flush or a prompt meanwhile).
func (h *Host) setAbout(name, id string, about Newest) error {
	unlock, err := h.lockPending(name)
	if err != nil {
		return err
	}
	defer unlock()
	p := h.pending(name)
	i := slices.IndexFunc(p, func(x Pending) bool { return x.ID == id })
	if i < 0 || (Newest{Area: p[i].Area, Subject: p[i].Subject, Thread: p[i].Thread}) == about {
		return nil
	}
	p[i].Area, p[i].Subject, p[i].Thread = about.Area, about.Subject, about.Thread
	var b bytes.Buffer
	for _, x := range p {
		line, _ := json.Marshal(x)
		b.Write(append(line, '\n'))
	}
	tmp := h.pendingPath(name) + ".tmp"
	if err := os.WriteFile(tmp, b.Bytes(), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, h.pendingPath(name))
}

// WakeState is where a wake with an id stands (the id a listen-ran names as joined): kept for a session, or
// delivered to it, when and how.
type WakeState struct {
	Wake        string `json:"wake"`
	Session     string `json:"session"`
	State       string `json:"state"` // "kept" or "delivered"
	Why         string `json:"why,omitempty"`
	KeptAt      string `json:"keptAt,omitempty"`
	DeliveredAt string `json:"deliveredAt,omitempty"`
	How         string `json:"how,omitempty"` // "typed" or "context"
}

// Wakes lists the wakes with ids of every session of the instance: kept ones first, then delivered ones,
// newest delivery last. With id, only that wake; an id the instance never saw is session.wake-unknown.
func (h *Host) Wakes(id string) ([]WakeState, error) {
	var out []WakeState
	for _, name := range h.Config.names() {
		for _, p := range h.pending(name) {
			for _, w := range wakeIDs([]Pending{p}) {
				out = append(out, WakeState{Wake: w, Session: name, State: "kept", Why: p.Why, KeptAt: p.At})
			}
		}
		f, err := os.Open(h.deliveredPath(name))
		if err != nil {
			continue
		}
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			var d Delivered
			if json.Unmarshal(sc.Bytes(), &d) == nil {
				for _, w := range d.IDs {
					out = append(out, WakeState{Wake: w, Session: name, State: "delivered", DeliveredAt: d.At, How: d.How})
				}
			}
		}
		f.Close()
	}
	if id == "" {
		return out, nil
	}
	var one []WakeState
	for _, w := range out {
		if w.Wake == id {
			one = append(one, w)
		}
	}
	if len(one) == 0 {
		return nil, fmt.Errorf("session.wake-unknown: no session of %s kept or delivered the wake %s", h.Home, id)
	}
	return one, nil
}
