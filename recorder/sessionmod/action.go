package sessionmod

import (
	"context"
	"errors"
	"fmt"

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
