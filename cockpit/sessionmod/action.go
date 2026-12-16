package sessionmod

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"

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
func (h *Host) RuleWake(name string) (joined string, err error) {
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
			return p.ID, nil
		}
	}
	id := newID()
	if err := h.keepPending(name, Pending{Text: h.Config.Look, Why: whyRule, At: now(), ID: id}); err != nil {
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
	joined, err := h.RuleWake(in.Hole)
	if err != nil {
		return module.ActionResult{}, err
	}
	return module.ActionResult{State: module.ActionQueued, Joined: joined,
		Detail: map[string]string{"session": in.Hole, "claim": in.Claim}}, nil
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
