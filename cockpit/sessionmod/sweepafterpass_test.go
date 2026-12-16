package sessionmod

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit/listenmod"
)

// afterPassHost is sweepHost, opened by the registered sweep for the home KTON_SESSION_HOME names.
func afterPassHost(t *testing.T) (*Host, *fakeDocker) {
	t.Helper()
	h, d := sweepHost(t)
	t.Setenv("KTON_SESSION_HOME", h.Home)
	old := openSweepHost
	openSweepHost = func(home string) (*Host, error) {
		if home != h.Home {
			return nil, fmt.Errorf("opened %s, not the home KTON_SESSION_HOME names", home)
		}
		return h, nil
	}
	t.Cleanup(func() { openSweepHost = old })
	return h, d
}

// The sweep is registered after a pass under session.sweep: registering the name again is refused.
func TestSweepIsRegisteredAfterAPass(t *testing.T) {
	defer func() {
		p := recover()
		if p == nil || !strings.Contains(fmt.Sprint(p), "registered twice") {
			t.Fatalf("session.sweep is not registered: %v", p)
		}
	}()
	listenmod.AfterPass(sweepAfterPassName, sweepEvery, func(context.Context) error { return nil })
}

func TestAfterPassSweepReleasesAnExpiredTake(t *testing.T) {
	h, d := afterPassHost(t)
	d.procs["c0ffee"] = map[int]bool{4242: true}
	writeJSON(h.markerPath("b"), &Marker{Owner: "panel", PID: 4242, Since: now(), Container: "c0ffee"})
	h.TakeNode("h", "")
	h.RefreshTake("h", "", 30)
	expire(t, h, "h", 31)
	if err := sweepAfterPass(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, ok := takeOf(t, h, "h"); ok {
		t.Fatal("the expired take was not released")
	}
	if d.procs["c0ffee"][4242] {
		t.Fatal("the window's process still runs")
	}
	if l := sweepLog(t, h); len(l) != 1 || l[0].Node != "h" {
		t.Fatalf("sweep.log %+v", l)
	}
}

func TestAfterPassSweepKeepsAFreshTake(t *testing.T) {
	h, d := afterPassHost(t)
	d.procs["c0ffee"] = map[int]bool{4242: true}
	writeJSON(h.markerPath("b"), &Marker{Owner: "panel", PID: 4242, Since: now(), Container: "c0ffee"})
	h.TakeNode("h", "")
	h.RefreshTake("h", "", 30)
	res, err := hostSweep(context.Background())
	if err != nil || res != "released 0, left held 0" {
		t.Fatalf("result %q, %v", res, err)
	}
	if _, ok := takeOf(t, h, "h"); !ok {
		t.Fatal("a fresh take was released")
	}
	if len(d.calls) != 0 || !d.procs["c0ffee"][4242] {
		t.Fatalf("docker %v", d.calls)
	}
	if l := sweepLog(t, h); len(l) != 0 {
		t.Fatalf("sweep.log %+v", l)
	}
}

func TestAfterPassSweepResultText(t *testing.T) {
	h, d := afterPassHost(t)
	d.procs["c0ffee"] = map[int]bool{4242: true}
	writeJSON(h.markerPath("b"), &Marker{Owner: "panel", PID: 4242, Since: now(), Container: "c0ffee"})
	h.TakeNode("h", "")
	h.RefreshTake("h", "", 30)
	expire(t, h, "h", 31)
	if res, err := hostSweep(context.Background()); err != nil || res != "released 1, left held 0" {
		t.Fatalf("result %q, %v", res, err)
	}
}

// A docker error leaves the take held, and the pass line says so: the counts and why.
func TestAfterPassSweepReportsATakeLeftHeld(t *testing.T) {
	h, _ := afterPassHost(t)
	h.docker = func(context.Context, ...string) (string, error) {
		return "Cannot connect to the Docker daemon", fmt.Errorf("exit status 1")
	}
	writeJSON(h.markerPath("b"), &Marker{Owner: "panel", PID: 4242, Since: now(), Container: "c0ffee"})
	h.TakeNode("h", "")
	h.RefreshTake("h", "", 30)
	expire(t, h, "h", 31)
	err := sweepAfterPass(context.Background())
	if err == nil || !strings.HasPrefix(err.Error(), "released 0, left held 1: h (take ") ||
		!strings.Contains(err.Error(), "Cannot connect to the Docker daemon") {
		t.Fatalf("error %v", err)
	}
	if _, ok := takeOf(t, h, "h"); !ok {
		t.Fatal("the take was released though docker failed")
	}
}

func TestAfterPassSweepNeverPanics(t *testing.T) {
	afterPassHost(t)
	openSweepHost = func(string) (*Host, error) { panic("boom") }
	if err := sweepAfterPass(context.Background()); err == nil || !strings.Contains(err.Error(), "panicked: boom") {
		t.Fatalf("error %v", err)
	}
}

// In a window the listener is not the host's: the registered sweep does nothing and fails nothing.
func TestAfterPassSweepDoesNothingInAWindow(t *testing.T) {
	h, d := afterPassHost(t)
	h.TakeNode("h", "")
	h.RefreshTake("h", "", 30)
	expire(t, h, "h", 300)
	t.Setenv(noStartEnv, "1")
	if err := sweepAfterPass(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, ok := takeOf(t, h, "h"); !ok || len(d.calls) != 0 {
		t.Fatalf("a window's listener swept: docker %v", d.calls)
	}
}
