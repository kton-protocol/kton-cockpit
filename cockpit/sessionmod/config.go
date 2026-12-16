// Package sessionmod is the session module (cockpit-runtime's PLAN-session-module.md, MH 03.12.2026): named
// sessions, each a program running in a folder in its own tmux session, with one owner at a time and a queue
// of wakes kept pending while the session is busy, held or watched.
//
// The core knows nothing of lanes, orders or areas: a session's lane it only reads through lane@1's named queries
// (lane.go), never naming the package's terms. It speaks Claude Code's hook protocol (hook.go: the
// events SessionStart, UserPromptSubmit, Stop and SessionEnd, the fields hook_event_name, session_id,
// transcript_path and reason, the reply hookSpecificOutput.additionalContext, a turn in the transcript as
// "type":"user"), and the command line always uses ClaudeAdapter. Everything else a program needs (how it
// starts and resumes, where its transcript is, how it ends, which process is a panel, trust) is the Adapter;
// Claude Code's is in claude.go. The module is never in cockpit/defaults: a preset links it (the lanes preset, presets/lanes/cockpit; ADR-033).
//
// State of one instance lives in its home folder:
//
//	config.json        the sessions (name → folder, program session id) and the protected ones; with "lanes",
//	                   the repository whose signed lane claims say each session's lane (lane.go), and with
//	                   "lanesTier" the lead's tier, the only one whose claims count
//	state/<name>.json  the owner marker: which process runs the session, its tmux pane, busy or idle
//	state/<name>.pending  wakes kept for the session's next turn, one JSON line each
//
// One instance per person per machine: each has its own home and its own tmux server (config "tmux").
package sessionmod

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
)

// Config is an instance's config.json.
type Config struct {
	Tmux      string   `json:"tmux,omitempty"`      // the tmux server (tmux -L); default "kton-session"
	Protected []string `json:"protected,omitempty"` // sessions never stopped or made fresh
	// Look is the line a listen-rule's wake types (session.wake): it carries no order, only "look" (P1: the
	// core holds no such text). Without it the action refuses.
	Look     string              `json:"look,omitempty"`
	Sessions map[string]*Session `json:"sessions"`
	// Tree is the control tree's groups (tree.go); without it every session hangs under the root "local".
	Tree *TreeConfig `json:"tree,omitempty"`
	// Env is the environment every session of this home runs with, on top of the caller's: tmux starts it with
	// these (new-session -e), and session open hands them to the window that opens it (a window has its own
	// HOME and PATH; the session needs the home's, e.g. HOME and PATH for its keys and tools; ui-dryrun 15.12.).
	Env map[string]string `json:"env,omitempty"`
	// Lanes is the repository (a folder; relative: the home's) whose lane@1 claims say what each session's lane
	// is (lane.go, ADR-035 section 2). Empty: every session runs from this file alone, as before.
	Lanes string `json:"lanes,omitempty"`
	// LanesTier is the lead's tier in that repository's trust configuration (a folder name under .kton/keys, e.g.
	// "leads"): only lane claims its keys signed count; one another trusted tier signed is ignored and reported
	// (MH 16.12.). ADR-035 fixes no lead tier, so with "lanes" and without it start and wake refuse (session.lane)
	// rather than guess one.
	LanesTier string `json:"lanesTier,omitempty"`
}

// Session is one named session.
type Session struct {
	Dir      string   `json:"dir"`
	ID       string   `json:"id,omitempty"`       // the program's session id; empty until started or adopted
	Previous []string `json:"previous,omitempty"` // ids it had before a fresh start, newest last
	Args     []string `json:"args,omitempty"`     // extra program arguments
}

// DefaultHome is $KTON_SESSION_HOME, else ~/.local/state/kton-session.
func DefaultHome() string {
	if h := os.Getenv("KTON_SESSION_HOME"); h != "" {
		return h
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".local", "state", "kton-session")
}

func readConfig(home string) (*Config, error) {
	c := &Config{Sessions: map[string]*Session{}}
	b, err := os.ReadFile(filepath.Join(home, "config.json"))
	if errors.Is(err, os.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, c); err != nil {
		return nil, fmt.Errorf("%s: %w", filepath.Join(home, "config.json"), err)
	}
	if c.Sessions == nil {
		c.Sessions = map[string]*Session{}
	}
	return c, nil
}

func writeJSON(path string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	// a temp file of its own: two processes writing one file at once (two hooks, list.json) never share one
	f, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	_, werr := f.Write(append(b, '\n'))
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	if werr == nil {
		werr = os.Chmod(f.Name(), 0o644)
	}
	if werr == nil {
		werr = os.Rename(f.Name(), path)
	}
	if werr != nil {
		os.Remove(f.Name())
	}
	return werr
}

func (c *Config) names() []string {
	var out []string
	for n := range c.Sessions {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

func (c *Config) protected(name string) bool {
	for _, p := range c.Protected {
		if p == name {
			return true
		}
	}
	return false
}

// byID finds the session whose program session id is id.
func (c *Config) byID(id string) (string, *Session) {
	for n, s := range c.Sessions {
		if id != "" && s.ID == id {
			return n, s
		}
	}
	return "", nil
}
