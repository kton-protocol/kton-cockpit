package sessionmod

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

func TestSweepAnInspectThatFailsLeavesTheTakeHeld(t *testing.T) {
	h, d := sweepHost(t)
	d.procs["kton-wb"] = map[int]bool{4242: true}
	fake := d.run
	h.docker = func(ctx context.Context, args ...string) (string, error) {
		if len(args) > 0 && args[0] == "inspect" {
			return "permission denied while trying to connect to the Docker daemon socket", fmt.Errorf("exit status 1")
		}
		return fake(ctx, args...)
	}
	writeJSON(h.markerPath("b"), &Marker{Owner: "panel", PID: 4242, Since: now(), Container: "kton-wb", ContainerID: oldContainerID})
	h.TakeNode("h", "")
	h.RefreshTake("h", "", 30)
	expire(t, h, "h", 300)
	r, err := h.Sweep(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Released) != 0 || len(r.Skipped) != 1 || !strings.Contains(r.Skipped[0].Reason, "permission denied") {
		t.Fatalf("report %+v", r)
	}
	if _, ok := takeOf(t, h, "h"); !ok {
		t.Fatal("the take was released though docker could not tell whether the window was recreated")
	}
	if m := h.marker("b"); m == nil || m.Owner != "panel" {
		t.Fatalf("the marker was removed: %+v", m)
	}
	if !d.procs["kton-wb"][4242] {
		t.Fatal("the window process was signalled")
	}
}
