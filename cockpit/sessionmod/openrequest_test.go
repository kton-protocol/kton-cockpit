package sessionmod

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
	"time"
)

// openRequestHost is an instance with sessions a (in folder da) and b (in db), its clock at *at.
func openRequestHost(t *testing.T, at *time.Time) (*Host, string, string) {
	t.Helper()
	h, err := Open(t.TempDir(), ClaudeAdapter{})
	if err != nil {
		t.Fatal(err)
	}
	da, db := filepath.Join(t.TempDir(), "da"), filepath.Join(t.TempDir(), "db")
	h.Config.Sessions["a"] = &Session{Dir: da}
	h.Config.Sessions["b"] = &Session{Dir: db}
	if err := h.save(); err != nil {
		t.Fatal(err)
	}
	h.clock = func() time.Time { return *at }
	return h, da, db
}

// A request names the session and its folder; a claim by that folder takes it once; another folder gets none; an
// unknown session is refused.
func TestOpenRequestRecordAndClaimOnce(t *testing.T) {
	at := time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC)
	h, da, db := openRequestHost(t, &at)
	r, err := h.RequestOpen("a")
	if err != nil || r != (OpenRequest{Session: "a", Dir: da, At: "2026-12-22T09:00:00Z"}) {
		t.Fatalf("request: %+v %v", r, err)
	}
	if got, err := h.ClaimOpen(db); err != nil || got != nil {
		t.Fatalf("another folder claimed %+v %v", got, err)
	}
	at = at.Add(100 * time.Second)
	if got, err := h.ClaimOpen(da + "/"); err != nil || got == nil || *got != r {
		t.Fatalf("claim: %+v %v", got, err)
	}
	if got, _ := h.ClaimOpen(da); got != nil {
		t.Fatalf("claimed twice: %+v", got)
	}
	if _, err := h.RequestOpen("nope"); err == nil {
		t.Fatal("a request for an unknown session")
	}
}

// A request older than 120 s is never claimed and is removed.
func TestOpenRequestExpires(t *testing.T) {
	at := time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC)
	h, da, _ := openRequestHost(t, &at)
	if _, err := h.RequestOpen("a"); err != nil {
		t.Fatal(err)
	}
	at = at.Add(121 * time.Second)
	if got, err := h.ClaimOpen(da); err != nil || got != nil {
		t.Fatalf("an expired request claimed: %+v %v", got, err)
	}
	if left, _ := filepath.Glob(filepath.Join(h.openRequestDir(), "*")); len(left) != 0 {
		t.Fatalf("expired request left: %v", left)
	}
}

// Of many windows claiming at once only one gets the request.
func TestOpenRequestOnlyOneClaimWins(t *testing.T) {
	at := time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC)
	h, da, _ := openRequestHost(t, &at)
	for round := 0; round < 20; round++ {
		if _, err := h.RequestOpen("a"); err != nil {
			t.Fatal(err)
		}
		var wg sync.WaitGroup
		var mu sync.Mutex
		won := 0
		for i := 0; i < 8; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				// each window is its own process with its own instance
				w, err := Open(h.Home, ClaudeAdapter{})
				if err != nil {
					t.Error(err)
					return
				}
				w.clock = h.clock
				if r, err := w.ClaimOpen(da); err == nil && r != nil {
					mu.Lock()
					won++
					mu.Unlock()
				}
			}()
		}
		wg.Wait()
		if won != 1 {
			t.Fatalf("round %d: %d claims won", round, won)
		}
	}
}

// The command: a request answers it as JSON, a claim the request or {} (exit 0 either way); --machine forwards
// it over ssh as start does; a wrong use is refused.
func TestOpenRequestCommandAndForwarding(t *testing.T) {
	at := time.Now().UTC().Truncate(time.Second)
	h, da, _ := openRequestHost(t, &at)
	h.clock = nil
	run := func(args ...string) (string, error) {
		var b bytes.Buffer
		err := runOpenRequest(&b, append(args, "--home", h.Home))
		return b.String(), err
	}
	out, err := run("a")
	var r OpenRequest
	if err != nil || json.Unmarshal([]byte(out), &r) != nil || r.Session != "a" || r.Dir != da {
		t.Fatalf("request: %q %v", out, err)
	}
	if out, err := run("--claim", "--dir", "/elsewhere", "--json"); err != nil || out != "{}\n" {
		t.Fatalf("claim of another folder: %q %v", out, err)
	}
	out, err = run("--claim", "--dir", da, "--json")
	var got OpenRequest
	if err != nil || json.Unmarshal([]byte(out), &got) != nil || got != r {
		t.Fatalf("claim: %q %v", out, err)
	}
	for _, bad := range [][]string{{}, {"a", "--claim", "--dir", da}, {"--claim"}, {"a", "b"}} {
		if _, err := run(bad...); err == nil {
			t.Errorf("%v not refused", bad)
		}
	}
	h.Config.Machines = []Machine{{Name: "buildhost", SSH: "buildhost"}}
	if err := h.save(); err != nil {
		t.Fatal(err)
	}
	var ran []string
	old := sshRun
	sshRun = func(argv []string) (int, error) { ran = argv; return 0, nil }
	t.Cleanup(func() { sshRun = old })
	if err := forwardable("open-request", cmdOpenRequest)(context.Background(), []string{"lane-a", "--machine", "buildhost", "--home", h.Home}); err != nil {
		t.Fatal(err)
	}
	if want := []string{"ssh", "-o", "BatchMode=yes", "buildhost", "cockpit", "session", "open-request", "lane-a"}; !reflect.DeepEqual(ran, want) {
		t.Fatalf("forwarded %q, want %q", ran, want)
	}
	if _, err := os.Stat(filepath.Join(h.openRequestDir(), "lane-a.json")); err == nil {
		t.Fatal("the forwarded request was recorded here")
	}
}
