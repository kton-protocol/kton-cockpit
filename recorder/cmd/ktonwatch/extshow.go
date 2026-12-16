package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/kton-protocol/kton-cockpit/recorder/watch"
)

// A cockpit repository in a mode an extension provides (repo.mode "improve") cannot be read by the
// cockpit core built into ktonwatch, which refuses a mode it does not know. Its records are served by
// that mode's own binary, cockpit-<mode> (~/.local/bin, else PATH), as `cockpit-<mode> show` on a
// loopback port, or by a cockpit built with that mode's module (its `version --json` features list
// "<mode>.backend") as `cockpit <mode> show`, one per repository, started on the first request and proxied to. With improve the
// local registry is a cache of improve; the binary reads the person's improve sign-in itself (the one
// cockpit-improve login keeps; IMPROVE_* variables set for ktonwatch still win). A show older than
// extShowMaxAge is started again.
const extShowMaxAge = 4 * time.Minute

type extShow struct {
	cmd     *exec.Cmd
	proxy   *httputil.ReverseProxy
	started time.Time
	done    chan struct{}
	stderr  *bytes.Buffer
}

type extShows struct {
	mu sync.Mutex
	m  map[string]*extShow // repo → its show
}

func newExtShows() *extShows { return &extShows{m: map[string]*extShow{}} }

func (e *extShows) serve(w http.ResponseWriter, r *http.Request, prefix, repo, mode string) {
	s, err := e.get(repo, mode)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	http.StripPrefix(prefix, s.proxy).ServeHTTP(w, r)
}

func (e *extShows) get(repo, mode string) (*extShow, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if s := e.m[repo]; s != nil {
		select {
		case <-s.done: // ended: start again
		default:
			if time.Since(s.started) < extShowMaxAge {
				return s, nil
			}
			_ = s.cmd.Process.Kill()
		}
		delete(e.m, repo)
	}
	s, err := startExtShow(repo, mode)
	if err != nil {
		return nil, err
	}
	e.m[repo] = s
	return s, nil
}

func startExtShow(repo, mode string) (*extShow, error) {
	exe, pre, label := extCommand(mode)
	if exe == "" {
		return nil, fmt.Errorf("this repository is in mode %q; its records need cockpit-%s or a cockpit with the %s module, and neither is installed (~/.local/bin or PATH)", mode, mode, mode)
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	addr := l.Addr().String()
	l.Close()
	cmd := exec.Command(exe, append(pre, "show", addr)...)
	cmd.Dir = repo
	cmd.Env = extShowEnv()
	var stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stderr, &stderr
	setParentDeath(cmd)
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	s := &extShow{cmd: cmd, started: time.Now(), done: make(chan struct{}), stderr: &stderr}
	go func() { _ = cmd.Wait(); close(s.done) }()
	u, _ := url.Parse("http://" + addr)
	s.proxy = httputil.NewSingleHostReverseProxy(u)
	for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
		select {
		case <-s.done:
			msg := strings.TrimSpace(stderr.String())
			if strings.Contains(msg, "no improve credentials") {
				msg = "not signed in to improve: run \"kton: Sign in to improve\" in Positron (or " + label + " login), then open the graph again (" + msg + ")"
			}
			return nil, fmt.Errorf("%s show: %s", label, msg)
		default:
		}
		if c, err := net.DialTimeout("tcp", addr, 200*time.Millisecond); err == nil {
			c.Close()
			return s, nil
		}
	}
	_ = cmd.Process.Kill()
	return nil, fmt.Errorf("%s show did not start in 20 s", label)
}

// extShowEnv: ktonwatch's environment; the mode's binary signs in by itself (cockpit-improve login)
func extShowEnv() []string { return os.Environ() }

// extCommand: what runs a mode's commands: the cockpit (~/.local/bin, else PATH) as `cockpit <mode> …` when it
// lists "<mode>.backend" in its features, else cockpit-<mode> as before; exe "" when there is neither.
// pre goes before the command's own arguments; label is how it is named in messages.
func extCommand(mode string) (exe string, pre []string, label string) {
	if c := extBinary("cockpit"); c != "" && hasFeature(c, mode+".backend") {
		return c, []string{mode}, "cockpit " + mode
	}
	return extBinary("cockpit-" + mode), nil, "cockpit-" + mode
}

// hasFeature: whether `exe version --json` lists the feature word (false when it cannot be read)
func hasFeature(exe, word string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, exe, "version", "--json").Output()
	if err != nil {
		return false
	}
	var v struct {
		Features []string `json:"features"`
	}
	if json.Unmarshal(out, &v) != nil {
		return false
	}
	for _, f := range v.Features {
		if f == word {
			return true
		}
	}
	return false
}

func extBinary(name string) string {
	if home, err := os.UserHomeDir(); err == nil {
		p := filepath.Join(home, ".local", "bin", name)
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	if p, err := exec.LookPath(name); err == nil {
		return p
	}
	return ""
}

// repoMode: repo.mode of the repository's .kton/cockpit.config.json ("" when unreadable)
func repoMode(repo string) string {
	b, err := os.ReadFile(filepath.Join(repo, watch.ConfigFile))
	if err != nil {
		return ""
	}
	var c struct {
		Repo struct {
			Mode string `json:"mode"`
		} `json:"repo"`
	}
	if json.Unmarshal(b, &c) != nil {
		return ""
	}
	return c.Repo.Mode
}
