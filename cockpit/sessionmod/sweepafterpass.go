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

func init() { listenmod.AfterPass(sweepAfterPassName, sweepEvery, sweepAfterPass) }

// openSweepHost opens the host the listener sweeps, as `session sweep` without --home does; a test opens its own.
var openSweepHost = func(home string) (*Host, error) { return Open(home, ClaudeAdapter{}) }

// sweepAfterPass is the work registered after a pass: one sweep of the listener's session home. Its result goes
// to the pass line only as an error: a sweep that failed, or one that left an expired take held (a docker error
// keeps the take, as `session sweep` does), names the counts and why.
func sweepAfterPass(ctx context.Context) error {
	_, err := hostSweep(ctx)
	return err
}

// hostSweep sweeps DefaultHome ($KTON_SESSION_HOME, else ~/.local/state/kton-session) and says what it did in a
// few words. In a window it does nothing (the sweep is the host's; a window's listener is not the host's), and
// a panic is turned into an error. Released takes are logged to state/sweep.log by Sweep, as for the verb.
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

// sweepSummary is a sweep's counts: "released N, left held M".
func sweepSummary(r SweepReport) string {
	return fmt.Sprintf("released %d, left held %d", len(r.Released), len(r.Skipped))
}
