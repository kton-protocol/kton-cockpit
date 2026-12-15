//go:build linux

package sessionmod

import (
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"
)

// where reads a process's own environment: the tmux server (the socket's name) and pane it started in, or outside
// tmux, or nothing for a process it cannot read (S8 D28; test by kton-review on #526).
func TestWhereReadsTheProcessEnvironment(t *testing.T) {
	run := func(env ...string) int {
		t.Helper()
		cmd := exec.Command("sleep", "5")
		cmd.Env = env
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { cmd.Process.Kill(); cmd.Wait() })
		// until the child has exec'd sleep, /proc shows the environment it was forked with (this test's)
		for i := 0; i < 200; i++ {
			if b, _ := os.ReadFile("/proc/" + strconv.Itoa(cmd.Process.Pid) + "/cmdline"); strings.HasPrefix(string(b), "sleep") {
				break
			}
			time.Sleep(5 * time.Millisecond)
		}
		return cmd.Process.Pid
	}
	if got := where(run("TMUX=/tmp/tmux-1000/lanes,4242,0", "TMUX_PANE=%7")); got != " in tmux lanes pane %7" {
		t.Errorf("in tmux: %q", got)
	}
	if got := where(run("HOME=/nowhere")); got != " outside tmux" {
		t.Errorf("outside tmux: %q", got)
	}
	if got := where(1 << 30); got != "" {
		t.Errorf("a process that cannot be read: %q", got)
	}
}
