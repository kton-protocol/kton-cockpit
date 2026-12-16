package sessionmod

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

func TestSweep_AProcessThatCannotBeEndedLeavesTheTakeHeld(t *testing.T) {
	h, _ := sweepHost(t)
	h.docker = func(_ context.Context, args ...string) (string, error) {
		if len(args) == 5 && args[3] == "-0" {
			return "", nil
		}
		return "kill: can't kill pid 4242: Operation not permitted", fmt.Errorf("exit status 1")
	}
	writeJSON(h.markerPath("b"), &Marker{Owner: "panel", PID: 4242, Since: now(), Container: "c0ffee"})
	h.TakeNode("h", "")
	h.RefreshTake("h", "", 30)
	expire(t, h, "h", 300)
	r, err := h.Sweep(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Released) != 0 || len(r.Skipped) != 1 || !strings.Contains(r.Skipped[0].Reason, "not permitted") {
		t.Fatalf("report %+v", r)
	}
	if _, ok := takeOf(t, h, "h"); !ok {
		t.Fatal("the take was released while its window process still runs")
	}
	if m := h.marker("b"); m == nil || m.Owner != "panel" {
		t.Fatalf("the marker of a process still running was removed: %+v", m)
	}
}

func TestRefreshTake_RefusesANegativeTTL(t *testing.T) {
	h, _ := sweepHost(t)
	h.TakeNode("h", "")
	if _, err := h.RefreshTake("h", "", -5); err == nil || !strings.Contains(err.Error(), "session.ttl") {
		t.Fatalf("a negative ttl: %v", err)
	}
	if x, ok := takeOf(t, h, "h"); !ok || x.RefreshedAt != "" {
		t.Fatalf("a refused refresh changed the take: %+v", x)
	}
}
