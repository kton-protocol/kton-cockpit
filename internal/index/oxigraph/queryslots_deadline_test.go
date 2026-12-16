package oxigraph

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// slotHelperEnv, set, makes TestQuerySlots_HelperProcess a cockpit that sends one query with a short timeout to the
// daemon at its value ("<url> <dir>") and exits as soon as it is answered: a one-shot `cockpit ask` that timed out.
const slotHelperEnv = "KTON_TEST_SLOT_HELPER"

func TestQuerySlots_HelperProcess(t *testing.T) {
	v := os.Getenv(slotHelperEnv)
	if v == "" {
		return
	}
	url, dir, _ := strings.Cut(v, " ")
	querySlots = 1
	d := &Daemon{URL: url, Dir: dir}
	_, err := d.query(context.Background(), askForm, 100*time.Millisecond)
	if !errors.Is(err, ErrTimeout) {
		os.Exit(3)
	}
	os.Exit(0) // its query still at the engine; the detached request dies with the process
}

// kton-review on #752: a one-shot cockpit whose query timed out exits, and its flock goes with it, while the engine
// still evaluates the query. Its slot stays taken all the same (the deadline in its file), until a start, restart or
// stop of the daemon, which ends every evaluation, empties it.
func TestQuerySlots_ASlotOutlivesAProcessThatExitsWithItsQueryAtTheEngine(t *testing.T) {
	withSlots(t, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(2 * time.Second):
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()
	dir := t.TempDir()
	cmd := exec.Command(os.Args[0], "-test.run=^TestQuerySlots_HelperProcess$")
	cmd.Env = append(os.Environ(), slotHelperEnv+"="+srv.URL+" "+dir)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("the helper cockpit: %v\n%s", err, out)
	}
	d := &Daemon{URL: srv.URL, Dir: dir}
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	if _, err := d.querySlot(ctx, "/query"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("the slot of a process that exited with its query at the engine was free (err %v)", err)
	}
	engine, _ := fakeEngine(t)
	if err := clearStore(context.Background(), engine, dir); err != nil {
		t.Fatal(err)
	}
	ctx2, cancel2 := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel2()
	release, err := d.querySlot(ctx2, "/query")
	if err != nil {
		t.Fatalf("the daemon's removal did not empty the slot's deadline: %v", err)
	}
	release()
}

// A slot taken names its deadline in its file and empties it when let go; a deadline past, unreadable, or further off
// than abandonedWait is ignored, so no file wedges a slot.
func TestQuerySlots_OnlyADeadlineToComeKeepsAFreeSlotTaken(t *testing.T) {
	withSlots(t, 1)
	d := &Daemon{URL: "http://127.0.0.1:1", Dir: t.TempDir()}
	path := QuerySlotFile(d.Dir, 0)
	release, err := d.querySlot(context.Background(), "/query")
	if err != nil {
		t.Fatal(err)
	}
	if !slotBusyUntil(path, time.Now()) {
		t.Fatal("a slot taken names no deadline to come in its file")
	}
	release()
	if b, _ := os.ReadFile(path); len(b) != 0 {
		t.Fatalf("a slot let go still says %q", b)
	}
	now := time.Now()
	for name, content := range map[string]string{
		"past":        now.Add(-time.Second).UTC().Format(time.RFC3339Nano),
		"unreadable":  "soon",
		"too far off": now.Add(abandonedWait + slotSkew + time.Hour).UTC().Format(time.RFC3339Nano),
	} {
		if err := os.WriteFile(path, []byte(content+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
		release, err := d.querySlot(ctx, "/query")
		cancel()
		if err != nil {
			t.Errorf("a %s deadline kept the slot taken: %v", name, err)
			continue
		}
		release()
	}
	if err := os.WriteFile(path, []byte(now.Add(time.Minute).UTC().Format(time.RFC3339Nano)+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	if _, err := d.querySlot(ctx, "/query"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("a deadline to come did not keep the slot taken (err %v)", err)
	}
}
