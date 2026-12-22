package sessionmod

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

// ClaudeAdapter runs Claude Code. Home is the user's home ("" = os.UserHomeDir).
type ClaudeAdapter struct{ Home string }

func (a ClaudeAdapter) home() string {
	if a.Home != "" {
		return a.Home
	}
	h, _ := os.UserHomeDir()
	return h
}

var notAlnum = regexp.MustCompile(`[^A-Za-z0-9]`)

// projects is Claude Code's folder of transcripts for dir.
func (a ClaudeAdapter) projects(dir string) string {
	return filepath.Join(a.home(), ".claude", "projects", notAlnum.ReplaceAllString(dir, "-"))
}

func (a ClaudeAdapter) Command(s Session, resume bool) []string {
	cmd := []string{"claude"}
	if resume {
		cmd = append(cmd, "--resume", s.ID)
	} else {
		cmd = append(cmd, "--session-id", s.ID)
	}
	return append(cmd, s.Args...)
}

func (a ClaudeAdapter) Transcript(s Session) string {
	return filepath.Join(a.projects(s.Dir), s.ID+".jsonl")
}

func (a ClaudeAdapter) Conversations(dir string) []string {
	files, _ := filepath.Glob(filepath.Join(a.projects(dir), "*.jsonl"))
	type f struct {
		id string
		t  int64
	}
	var fs []f
	for _, p := range files {
		if st, err := os.Stat(p); err == nil {
			fs = append(fs, f{strings.TrimSuffix(filepath.Base(p), ".jsonl"), st.ModTime().UnixNano()})
		}
	}
	sort.Slice(fs, func(i, j int) bool { return fs[i].t > fs[j].t })
	out := make([]string, len(fs))
	for i, x := range fs {
		out[i] = x.id
	}
	return out
}

// Claude Code keeps the folders a person has trusted in ~/.claude.json, projects.<dir>.hasTrustDialogAccepted.
func (a ClaudeAdapter) settings() string { return filepath.Join(a.home(), ".claude.json") }

func (a ClaudeAdapter) Trusted(dir string) bool {
	var c struct {
		Projects map[string]struct {
			Trusted bool `json:"hasTrustDialogAccepted"`
		} `json:"projects"`
	}
	b, err := os.ReadFile(a.settings())
	if err != nil || json.Unmarshal(b, &c) != nil {
		return false
	}
	return c.Projects[dir].Trusted
}

// Trust sets the folder's trust flag, keeping everything else in the file as it is. Running Claude Code
// processes rewrite the same file, so a write at the same moment can lose one side's change; it runs only
// at adopt, and Trusted is checked again at every start.
func (a ClaudeAdapter) Trust(dir string) error {
	all := map[string]any{}
	if b, err := os.ReadFile(a.settings()); err == nil {
		if err := json.Unmarshal(b, &all); err != nil {
			return err
		}
	}
	projects, _ := all["projects"].(map[string]any)
	if projects == nil {
		projects = map[string]any{}
	}
	p, _ := projects[dir].(map[string]any)
	if p == nil {
		p = map[string]any{}
	}
	p["hasTrustDialogAccepted"] = true
	projects[dir] = p
	all["projects"] = projects
	b, err := json.MarshalIndent(all, "", "  ")
	if err != nil {
		return err
	}
	mode := os.FileMode(0o600)
	if st, err := os.Stat(a.settings()); err == nil {
		mode = st.Mode().Perm()
	}
	tmp := a.settings() + ".kton-session.tmp"
	if err := os.WriteFile(tmp, b, mode); err != nil {
		return err
	}
	return os.Rename(tmp, a.settings())
}

func (a ClaudeAdapter) Process() string { return "claude" }

// Panel reads the session process's own command line: CLAUDE_CODE_ENTRYPOINT is inherited by any claude
// started from a panel's shell, so it can't tell them apart (P2, 03.12.).
func (a ClaudeAdapter) Panel(pid int) bool {
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/cmdline")
	return err == nil && strings.Contains(string(b), "/extensions/anthropic.claude-code")
}

func (a ClaudeAdapter) Exit() [][]string {
	return [][]string{{"Escape"}, {"-l", "/exit"}, {"Enter"}}
}

var (
	dim  = regexp.MustCompile(`\x1b\[2m.*?\x1b\[0m`) // Claude's suggestion, not input
	ansi = regexp.MustCompile(`\x1b\[[0-9;]*m`)
)

// InputEmpty expects the pane captured with escapes (capture-pane -e): the input line after the last ❯ holds
// no typed text and no queued message is waiting. Ghost text is not typed: Claude Code's placeholder and its
// suggested next prompt, and the completion it shows after typed text, are drawn dim or grey, and only text in
// normal intensity and colour counts (ghost reads by style, so typed text followed by a ghost completion is typed).
func (a ClaudeAdapter) InputEmpty(screen string) bool {
	if strings.Contains(strings.ToLower(plain(screen)), "edit queued messages") {
		return false
	}
	last, found := "", false
	for _, l := range strings.Split(screen, "\n") {
		if strings.HasPrefix(strings.TrimSpace(strings.ReplaceAll(ansi.ReplaceAllString(l, ""), "\u00a0", " ")), "❯") {
			last, found = l, true
		}
	}
	return found && !typed(last)
}

// typed says whether the input line (with its escapes) shows a visible character after its ❯ in a style that is
// not ghost text. A style lasts to the end of the line: Claude Code cuts a ghost text that does not fit with "…" at
// the last column, and tmux's capture then writes no reset on that line (the next line opens with it; bb4 on
// v0.5.44: a terminal attached narrower than the window cut the suggestion, and the wake was kept). tmux also merges
// a cell's attributes into one sequence ("\x1b[2;7m"), so each sequence is read code by code.
func typed(line string) bool {
	var faint, grey, prompt bool
	for i := 0; i < len(line); {
		if m := ansi.FindStringIndex(line[i:]); m != nil && m[0] == 0 {
			codes := strings.Split(line[i+2:i+m[1]-1], ";")
			for j := 0; j < len(codes); j++ {
				switch n, _ := strconv.Atoi(codes[j]); {
				case n == 0:
					faint, grey = false, false
				case n == 2:
					faint = true
				case n == 22:
					faint = false
				case n == 90:
					grey = true
				case n == 39 || (n >= 30 && n <= 37) || (n >= 91 && n <= 97):
					grey = false
				case (n == 38 || n == 48) && j+2 < len(codes) && codes[j+1] == "5":
					if c, _ := strconv.Atoi(codes[j+2]); n == 38 {
						grey = c == 8 || (c >= 238 && c <= 250)
					}
					j += 2
				case (n == 38 || n == 48) && j+4 < len(codes) && codes[j+1] == "2":
					r, _ := strconv.Atoi(codes[j+2])
					g, _ := strconv.Atoi(codes[j+3])
					b, _ := strconv.Atoi(codes[j+4])
					if n == 38 {
						grey = max(r, g, b)-min(r, g, b) <= 16 && r >= 80 && r <= 208
					}
					j += 4
				}
			}
			i += m[1]
			continue
		}
		r, size := utf8.DecodeRuneInString(line[i:])
		i += size
		switch {
		case !prompt:
			prompt = r == '❯'
		case r == ' ' || r == '\u00a0' || r == '\t':
		case !faint && !grey:
			return true
		}
	}
	return false
}

// plain is the pane's text without escapes and suggestions.
func plain(screen string) string {
	return strings.ReplaceAll(ansi.ReplaceAllString(dim.ReplaceAllString(screen, ""), ""), "\u00a0", " ")
}

// Working: Claude Code shows "esc to interrupt" in its status line during a turn.
func (a ClaudeAdapter) Working(screen string) bool {
	return strings.Contains(strings.ToLower(plain(screen)), "esc to interrupt")
}

// Idle: an empty prompt and no turn running, and no dialog (a dialog has no ❯ input line).
func (a ClaudeAdapter) Idle(screen string) bool {
	return !a.Working(screen) && strings.Contains(plain(screen), "❯") && a.InputEmpty(screen)
}

// dialogKeys is the key line of Claude Code's dialogs, in either order: "Enter to confirm · Esc to cancel",
// "Enter to review & send · Esc to discard and exit", "Esc to exit · To add it, press ↓ to Yes, then Enter".
var dialogKeys = regexp.MustCompile(`(?i)enter to [^\n·]+·\s*esc to (cancel|discard|exit|go back)|` +
	`esc to (cancel|discard|exit|go back)[^\n]*·[^\n]*\benter\b`)

// Dialog: the key line of a dialog and no turn running.
func (a ClaudeAdapter) Dialog(screen string) bool {
	return !a.Working(screen) && dialogKeys.MatchString(plain(screen))
}

func (a ClaudeAdapter) KeepsTasks(screen string) bool {
	return strings.Contains(screen, "Exit and stop tasks")
}

// HookSettings is the .claude/settings.local.json that makes Claude Code in a session's folder call the
// module's hook (command is the full hook command line).
func HookSettings(command string) []byte {
	h := []map[string]any{{"hooks": []map[string]any{{"type": "command", "command": command, "timeout": 30}}}}
	b, _ := json.MarshalIndent(map[string]any{"hooks": map[string]any{
		"SessionStart": h, "UserPromptSubmit": h, "Stop": h, "StopFailure": h, "SessionEnd": h,
	}}, "", "  ")
	return append(b, '\n')
}
