package sessionmod

import (
	"os"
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
	if _, err := r.List(); err == nil || !strings.Contains(err.Error(), "session.listing") {
		t.Fatalf("no list written yet: %v", err)
	}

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
