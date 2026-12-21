//go:build unix

package sessionmod

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

func alive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

// detach lets a command outlive the hook that starts it.
func detach(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} }

// writable: this process may write dir (a window mounts an instance read-only).
func writable(dir string) bool { return syscall.Access(dir, 2) == nil } // 2: W_OK

// where says where a process runs, from its environment: " in tmux <server> pane <pane>", " outside tmux", or ""
// when it can't be read (another user's process, or gone).
func where(pid int) string {
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/environ")
	if err != nil {
		return ""
	}
	var server, pane string
	for _, kv := range bytes.Split(b, []byte{0}) {
		k, v, _ := strings.Cut(string(kv), "=")
		switch k {
		case "TMUX": // socket path,server pid,session index
			sock, _, _ := strings.Cut(v, ",")
			server = filepath.Base(sock)
		case "TMUX_PANE":
			pane = v
		}
	}
	if server == "" {
		return " outside tmux"
	}
	return " in tmux " + server + " pane " + pane
}

// lockFile holds an exclusive flock on path (created if missing) until unlock runs. flock locks the open file, so
// two holders in one process exclude each other as two processes do.
func lockFile(path string) (unlock func(), err error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, err
	}
	for {
		if err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX); !errors.Is(err, syscall.EINTR) {
			break
		}
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	return func() { f.Close() }, nil // closing the file releases the lock
}

// cmdline is a process's command line, its arguments joined by spaces; ok is false when it can't be read (gone,
// another user's, or no /proc).
func cmdline(pid int) (string, bool) {
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/cmdline")
	if err != nil {
		return "", false
	}
	return strings.TrimRight(strings.ReplaceAll(string(b), "\x00", " "), " "), true
}

// signalLocal sends sig ("0", "TERM" or "KILL") to a process of this machine: nil when sent, errGone when there is
// no such process.
func signalLocal(pid int, sig string) error {
	s := map[string]syscall.Signal{"0": 0, "TERM": syscall.SIGTERM, "KILL": syscall.SIGKILL}
	n, ok := s[sig]
	if !ok || pid <= 0 {
		return errors.New("signal " + sig + " to pid " + strconv.Itoa(pid) + ": not sent")
	}
	err := syscall.Kill(pid, n)
	if errors.Is(err, syscall.ESRCH) {
		return errGone
	}
	return err
}
