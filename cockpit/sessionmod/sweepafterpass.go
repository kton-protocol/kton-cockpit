package sessionmod

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/kton-protocol/kton-cockpit/cockpit/listenmod"
)

// The host listener (`listen run`) sweeps the takes after its passes (SPEC §12.7): a window refreshes its take
// every 30 s, and a take not refreshed within its TTL is released without anyone running `session sweep`.
// Registering starts nothing: only `listen run` calls it, after a pass, at most every sweepEvery.

// sweepAfterPassName is the name of the sweep in a pass line's afterPass.
const sweepAfterPassName = "session.sweep"

// sweepEvery is how often the host listener sweeps: as often as a window refreshes its take.
const sweepEvery = 30 * time.Second

func init() { registerSweep(listenmod.AfterPassResult) }

// registerSweep registers the sweep after a pass with reg: hostSweep under sweepAfterPassName, every sweepEvery.
// Its result is the pass line's afterPass result ("released N, left held M"); a sweep that failed, or one that
// left an expired take held (a docker error keeps the take, as `session sweep` does), is its error too, with why.
func registerSweep(reg func(name string, every time.Duration, f func(context.Context) (string, error))) {
	reg(sweepAfterPassName, sweepEvery, hostSweep)
}

// openSweepHost opens the host the listener sweeps, as `session sweep` without --home does; a test opens its own.
var openSweepHost = func(home string) (*Host, error) { return Open(home, ClaudeAdapter{}) }

// hostSweep is the work registered after a pass: one sweep of DefaultHome ($KTON_SESSION_HOME, else
// ~/.local/state/kton-session), and what it did in a few words. In a window it does nothing (the sweep is the
// host's; a window's listener is not the host's), and a panic is turned into an error. Released takes are logged
// to state/sweep.log by Sweep, as for the verb.
func hostSweep(ctx context.Context) (res string, err error) {
	defer func() {
		if p := recover(); p != nil {
			res, err = "", fmt.Errorf("session.sweep: panicked: %v", p)
		}
	}()
	if NoStart() {
		return "in a window: the sweep is the host's", nil
	}
	h, err := openSweepHost(DefaultHome())
	if err != nil {
		return "", fmt.Errorf("session.sweep: %w", err)
	}
	r, err := h.Sweep(ctx)
	res = sweepSummary(r)
	if err != nil {
		return res, fmt.Errorf("session.sweep: %w (%s)", err, res)
	}
	if len(r.Skipped) > 0 {
		why := make([]string, 0, len(r.Skipped))
		for _, s := range r.Skipped {
			why = append(why, fmt.Sprintf("%s (take %s): %s", s.Node, s.Take, s.Reason))
		}
		return res, fmt.Errorf("%s: %s", res, strings.Join(why, "; "))
	}
	return res, nil
}

// sweepSummary is a sweep's counts: "released N, left held M", ", views gone G, handed back B" when it found a view
// gone, ", released a conversation take that held nothing: <nodes>" when it released one (sweepHeldNothing), and
// ", delivered kept wakes to <names>" when it typed kept wakes.
func sweepSummary(r SweepReport) string {
	out := fmt.Sprintf("released %d, left held %d", len(r.Released), len(r.Skipped))
	if len(r.Gone) > 0 { // only when the sweep found a view gone: the pass line stays as it was otherwise
		back := 0
		for _, g := range r.Gone {
			if g.HandedBack {
				back++
			}
		}
		out += fmt.Sprintf(", views gone %d, handed back %d", len(r.Gone), back)
	}
	if len(r.HeldNothing) > 0 { // only when it released one, as for views gone
		names := make([]string, 0, len(r.HeldNothing))
		for _, x := range r.HeldNothing {
			names = append(names, x.Node)
		}
		out += fmt.Sprintf(", released a conversation take that held nothing: %s", strings.Join(names, " "))
	}
	if len(r.Delivered) > 0 { // only when it typed kept wakes, as for views gone
		out += fmt.Sprintf(", delivered kept wakes to %s", strings.Join(r.Delivered, " "))
	}
	return out
}
