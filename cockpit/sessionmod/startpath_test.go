package sessionmod

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// runs is the fake program with another command line.
type runs struct {
	fake
	cmd []string
}

func (r runs) Command(Session, bool) []string { return r.cmd }

// startHost is a test instance (its own tmux server) whose program is cmd, with session a adopted.
func startHost(t *testing.T, cmd ...string) *Host {
	t.Helper()
	h := host(t, fake{})
	h.Adapter = runs{h.Adapter.(fake), cmd}
	if err := h.Adopt("a", t.TempDir(), ""); err != nil {
		t.Fatal(err)
	}
	return h
}

// A command over ssh gets a PATH without ~/.local/bin, where the program is installed: start finds it there (in
// the session's HOME), runs it by its path and gives the session a PATH with that folder.
func TestStartFindsTheProgramInLocalBin(t *testing.T) {
	// the program is this test binary under the agent's name (TestMain keeps it up): a copied or linked system
	// tool may refuse a name not its own (a multi-call coreutils does)
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	h := startHost(t, "kton-test-agent")
	home := t.TempDir()
	bin := filepath.Join(home, ".local", "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(self, filepath.Join(bin, "kton-test-agent")); err != nil {
		t.Fatal(err)
	}
	h.Config.Env = map[string]string{"HOME": home, "PATH": "/nonexistent"}
	h.sleep = func(float64) {}
	if err := h.Start("a", false); err != nil {
		t.Fatalf("start: %v", err)
	}
	if _, _, up := h.pane("a"); !up {
		t.Fatal("not running")
	}
	cmd, _ := h.tmux("display-message", "-p", "-t", "=a:", "#{pane_start_command}")
	if !strings.Contains(cmd, filepath.Join(bin, "kton-test-agent")) {
		t.Errorf("tmux runs %q, want the program by its path", cmd)
	}
	path, _ := h.tmux("show-environment", "-t", "=a", "PATH")
	if path != "PATH=/nonexistent:"+bin {
		t.Errorf("the session's %s, want the program's folder added", path)
	}
	if v, _ := h.tmux("show-options", "-w", "-v", "-t", "=a:", "remain-on-exit"); v == "on" {
		t.Error("remain-on-exit stays on after the start")
	}
}

// A program found nowhere is refused before anything starts.
func TestStartRefusesAProgramNotFound(t *testing.T) {
	h := startHost(t, "kton-test-no-such-agent")
	h.Config.Env = map[string]string{"HOME": t.TempDir(), "PATH": t.TempDir()}
	err := h.Start("a", false)
	if err == nil || !strings.Contains(err.Error(), "session.program: kton-test-no-such-agent is not on the PATH") {
		t.Fatalf("start: %v", err)
	}
	if _, err := h.tmux("has-session", "-t", "=a"); err == nil {
		t.Fatal("a tmux session was started")
	}
}

// A program that ends as it starts fails the start with what it printed, and its tmux session goes.
func TestStartFailsWhenTheProgramEndsAtOnce(t *testing.T) {
	h := startHost(t, "sh", "-c", "echo agent-said-no; exit 3")
	err := h.Start("a", false)
	if err == nil || !strings.Contains(err.Error(), "session.start: a ended as it started: agent-said-no") {
		t.Fatalf("start: %v", err)
	}
	if _, err := h.tmux("has-session", "-t", "=a"); err == nil {
		t.Fatal("the dead session was left")
	}
}
