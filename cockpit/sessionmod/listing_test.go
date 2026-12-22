package sessionmod

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// reader is a second view of h's instance as a window has it: read-only, without h's tmux server.
func reader(t *testing.T, h *Host) *Host {
	t.Helper()
	r, err := Open(h.Home, h.Adapter)
	if err != nil {
		t.Fatal(err)
	}
	r.Config.Tmux = h.Config.Tmux + "-not-reachable"
	r.canWrite = func() bool { return false }
	return r
}

func TestReadOnlyReaderShowsTheHostsList(t *testing.T) {
	shows := ""
	h := host(t, fake{shows: &shows})
	if err := h.Adopt("a", t.TempDir(), ""); err != nil {
		t.Fatal(err)
	}
	r := reader(t, h) // a window process reads the config at each call; this one after the adopt
	os.Remove(h.listingPath())
	// no list yet is no sessions, not a fault (a person's machine with no session host; ui-dryrun bb5)
	if l, err := r.List(); err != nil || l == nil || len(l) != 0 {
		t.Fatalf("no list written yet: %v %+v", err, l)
	}
	if _, err := r.Who("a"); err == nil || !strings.Contains(err.Error(), "not in the host's list yet") {
		t.Fatalf("who with no list yet: %v", err)
	}
	// a list there but not JSON stays a fault
	if err := os.WriteFile(h.listingPath(), []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := r.List(); err == nil || !strings.Contains(err.Error(), "session.listing") {
		t.Fatalf("a list that is not JSON: %v", err)
	}
	os.Remove(h.listingPath())
	// and so does a list that is there but cannot be read (here a folder in its place)
	if err := os.Mkdir(h.listingPath(), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := r.List(); err == nil || !strings.Contains(err.Error(), "session.listing") {
		t.Fatalf("a list that cannot be read: %v", err)
	}
	os.Remove(h.listingPath())

	only := func(want string, running, busy bool) {
		t.Helper()
		l, err := r.List()
		if err != nil || len(l) != 1 {
			t.Fatalf("reader list: %v %+v", err, l)
		}
		st := l[0]
		if st.Name != "a" || st.State != want || st.Running != running || st.Busy != busy || st.Seen == "" {
			t.Fatalf("reader sees %+v, want %s running=%v busy=%v", st, want, running, busy)
		}
		if st.Dir != "" || st.ID != "" || st.Owner != "" || st.PID != 0 {
			t.Fatalf("reader sees host details: %+v", st)
		}
		if w, err := r.Who("a"); err != nil || w.State != want {
			t.Fatalf("reader who: %v %+v", err, w)
		}
	}

	pane, pid := started(t, h) // Start and the SessionStart hook write the list
	only("idle", true, false)
	// the hook knows the turn before the screen shows it (the screen says nothing here)
	hook(t, h, pid, pane, "UserPromptSubmit")
	only("busy", true, true)
	hook(t, h, pid, pane, "Stop")
	only("idle", true, false)

	// the reader never writes: its list call leaves the host's file as it is
	before, _ := os.ReadFile(h.listingPath())
	r.List()
	if after, _ := os.ReadFile(h.listingPath()); string(after) != string(before) {
		t.Fatal("the reader wrote the list")
	}

	h.keep("a", "look", whyRule)
	h.List() // a list on the host writes it too
	if l, _ := r.List(); l[0].Pending != 1 || l[0].Wakes != "1 waiting" {
		t.Fatalf("kept wake not in the reader's list: %+v", l)
	}

	hook(t, h, pid, pane, "SessionEnd")
	only("stopped", false, false)

	if _, err := r.Who("nobody"); err == nil || !strings.Contains(err.Error(), "session.unknown") {
		t.Fatalf("unknown session: %v", err)
	}
}

func TestWritableInstance(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes a read-only folder")
	}
	d := t.TempDir()
	if !writable(d) {
		t.Fatal("a temp folder is not writable")
	}
	os.Chmod(d, 0o555)
	defer os.Chmod(d, 0o755)
	if writable(d) {
		t.Fatal("a 0555 folder counts as writable")
	}
}

// Two processes write the list at once (two sessions ending a turn together) while a window reads it: every
// read finds a whole list (kton-review F1 on #492).
func TestTwoWritersOneReader(t *testing.T) {
	if home := os.Getenv("SESSIONMOD_WRITER_HOME"); home != "" {
		h := &Host{Home: home}
		n, _ := strconv.Atoi(os.Getenv("SESSIONMOD_WRITER_ROWS"))
		l := make([]State, n)
		for i := range l {
			l[i] = State{Name: fmt.Sprintf("session-%03d", i), State: "idle", Running: true}
		}
		for i := 0; i < 300; i++ {
			h.writeListing(l, "", nil)
		}
		return
	}
	home := t.TempDir()
	h := &Host{Home: home}
	h.writeListing(nil, "", nil)
	var writers []*exec.Cmd
	for _, rows := range []string{"3", "60"} {
		c := exec.Command(os.Args[0], "-test.run=^TestTwoWritersOneReader$")
		c.Env = append(os.Environ(), "SESSIONMOD_WRITER_HOME="+home, "SESSIONMOD_WRITER_ROWS="+rows)
		if err := c.Start(); err != nil {
			t.Fatal(err)
		}
		writers = append(writers, c)
	}
	done := make(chan error, len(writers))
	for _, c := range writers {
		go func(c *exec.Cmd) { done <- c.Wait() }(c)
	}
	reads, bad := 0, 0
	for finished := 0; finished < len(writers); {
		select {
		case err := <-done:
			if err != nil {
				t.Fatal(err)
			}
			finished++
		default:
			b, err := os.ReadFile(h.listingPath())
			if err != nil {
				t.Fatal(err)
			}
			var l listing
			if json.Unmarshal(b, &l) != nil {
				bad++
			}
			reads++
		}
	}
	if bad > 0 {
		t.Fatalf("%d of %d reads found an unreadable list", bad, reads)
	}
	if left, _ := filepath.Glob(filepath.Join(home, "state", ".list.json.*")); len(left) > 0 {
		t.Fatalf("temp files left: %v", left)
	}
}
