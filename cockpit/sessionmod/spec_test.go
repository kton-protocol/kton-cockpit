package sessionmod

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Tests for what SPEC §12.9 says of the session module and no earlier test checked: the hook never fails the
// program's turn, the module keeps no state beyond its home folder, adopt --hooks refuses a settings file that
// exists, adopt trusts the folder, handover --wait-pid, and a wake that starts a stopped session.

// lanesCockpit builds the lanes preset, the build that links this module, into a temporary folder.
func lanesCockpit(t *testing.T) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "cockpit")
	build := exec.Command("go", "build", "-o", bin, "./presets/lanes/cockpit")
	build.Dir = filepath.Join("..", "..")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("building the lanes preset: %v\n%s", err, out)
	}
	return bin
}

// isolatedEnv is an environment whose HOME, XDG folders and TMPDIR all lie under root, with no session home
// named: DefaultHome is then root/home/.local/state/kton-session. tmux's sockets go to sockets, or with "" where
// the caller's go (a socket's path must stay short).
func isolatedEnv(root, sockets string) []string {
	var env []string
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		switch {
		case k == "HOME" || k == "TMPDIR" || k == "TMUX" || k == "TMUX_PANE" || k == "USER":
		case k == "TMUX_TMPDIR" && sockets != "":
		case strings.HasPrefix(k, "XDG_") || strings.HasPrefix(k, "KTON_"):
		default:
			env = append(env, kv)
		}
	}
	env = append(env,
		"HOME="+filepath.Join(root, "home"),
		"USER=spec-tester",
		"XDG_CONFIG_HOME="+filepath.Join(root, "xdg", "config"),
		"XDG_STATE_HOME="+filepath.Join(root, "xdg", "state"),
		"XDG_CACHE_HOME="+filepath.Join(root, "xdg", "cache"),
		"XDG_DATA_HOME="+filepath.Join(root, "xdg", "data"),
		"XDG_RUNTIME_DIR="+filepath.Join(root, "xdg", "run"),
		"TMPDIR="+filepath.Join(root, "tmp"),
	)
	if sockets != "" {
		env = append(env, "TMUX_TMPDIR="+sockets)
	}
	return env
}

// The hook never fails the program's turn (module.go, cmdHook): whatever goes wrong, `cockpit session hook` ends
// 0, says why on stderr and prints nothing on stdout, which the program would read as the hook's answer.
func TestTheHookNeverFailsTheTurn(t *testing.T) {
	bin := lanesCockpit(t)
	root := t.TempDir()
	sockets := t.TempDir()
	for _, d := range []string{"home", "tmp", "cwd"} {
		if err := os.MkdirAll(filepath.Join(root, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	const id = "11111111-2222-3333-4444-555555555555"
	config := `{"tmux":"kton-session-spec-test","sessions":{"a":{"dir":"` + filepath.Join(root, "cwd") + `","id":"` + id + `"}}}`
	// a session the instance knows whose state folder cannot be made: the marker cannot be written, so Hook errs
	stuck := filepath.Join(root, "stuck")
	if err := os.MkdirAll(stuck, 0o755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(stuck, "config.json"), []byte(config), 0o644)
	os.WriteFile(filepath.Join(stuck, "state"), []byte("a file where the state folder goes\n"), 0o644)
	// a home whose config.json is not JSON
	broken := filepath.Join(root, "broken")
	os.MkdirAll(broken, 0o755)
	os.WriteFile(filepath.Join(broken, "config.json"), []byte("{not json"), 0o644)

	start := `{"hook_event_name":"SessionStart","session_id":"` + id + `"}`
	for name, c := range map[string]struct {
		args  []string
		stdin string
	}{
		"the event is not JSON":         {[]string{"--home", stuck}, "this is not an event"},
		"no event at all":               {[]string{"--home", stuck}, ""},
		"the home's config is not JSON": {[]string{"--home", broken}, start},
		"an unknown flag":               {[]string{"--no-such-flag", "--home", stuck}, start},
		"the marker cannot be written":  {[]string{"--home", stuck}, start},
	} {
		t.Run(name, func(t *testing.T) {
			cmd := exec.Command(bin, append([]string{"session", "hook"}, c.args...)...)
			cmd.Env = isolatedEnv(root, sockets)
			cmd.Dir = filepath.Join(root, "cwd")
			cmd.Stdin = strings.NewReader(c.stdin)
			var out, errOut bytes.Buffer
			cmd.Stdout, cmd.Stderr = &out, &errOut
			err := cmd.Run()
			var exit *exec.ExitError
			if errors.As(err, &exit) {
				t.Fatalf("the hook ended %d (stderr %q): it must end 0", exit.ExitCode(), errOut.String())
			}
			if err != nil {
				t.Fatal(err)
			}
			if out.Len() != 0 {
				t.Errorf("the hook printed %q on stdout; the program reads stdout as the hook's answer", out.String())
			}
			if errOut.Len() == 0 {
				t.Errorf("the hook failed silently: nothing on stderr")
			}
		})
	}
}

// snapshot is every file and folder under root with a hash of what it holds, except the folders skip names.
func snapshot(t *testing.T, root string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			out[p] = "dir"
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		out[p] = fmt.Sprintf("%x", sha256.Sum256(b))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// fakeClaude is a stand-in for Claude Code on PATH: it calls the module's hook at its start, as Claude Code's
// SessionStart hook does, shows an empty prompt, appends every line typed to its transcript under
// ~/.claude/projects, and ends at /exit.
const fakeClaude = `#!/bin/sh
id="$2"
proj="$HOME/.claude/projects/$(pwd | sed 's/[^A-Za-z0-9]/-/g')"
mkdir -p "$proj"
t="$proj/$id.jsonl"
printf '{"hook_event_name":"SessionStart","session_id":"%s","transcript_path":"%s"}\n' "$id" "$t" | "$SPEC_COCKPIT" session hook >/dev/null 2>&1
printf '\342\235\257\n'
while IFS= read -r l; do
	case "$l" in *"/exit"*) exit 0 ;; esac
	printf '{"type":"user","text":"%s"}\n' "$l" >> "$t"
	printf '\342\235\257\n'
done
`

// The module keeps no state beyond its home folder (SPEC §12.9, the instance): its verbs, run as a person, a
// listener and the program's hook run them, with HOME, the XDG folders, TMPDIR and the working folder all in one
// temporary tree, write nothing in that tree outside the session home but the program's own files: the trust
// flag adopt sets in ~/.claude.json and the transcript the program (here a stand-in) writes. tmux's socket is
// tmux's, where the tests' sockets go.
func TestTheVerbsWriteNothingOutsideTheSessionHome(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Fatal("the session module runs tmux: install tmux to run its tests")
	}
	bin := lanesCockpit(t)
	root := t.TempDir()
	fakebin := t.TempDir()
	if err := os.WriteFile(filepath.Join(fakebin, "claude"), []byte(fakeClaude), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{"home", "tmp", "cwd", "work/a", "xdg/config", "xdg/state", "xdg/cache", "xdg/data", "xdg/run"} {
		if err := os.MkdirAll(filepath.Join(root, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	home := filepath.Join(root, "home", ".local", "state", "kton-session") // DefaultHome under this HOME
	dir := filepath.Join(root, "work", "a")
	const id = "11111111-2222-3333-4444-555555555555"
	program := []string{ // the program's own files
		filepath.Join(root, "home", ".claude.json"),
		ClaudeAdapter{Home: filepath.Join(root, "home")}.Transcript(Session{Dir: dir, ID: id}),
	}
	tmuxName := fmt.Sprintf("kton-session-spec-test-%d", os.Getpid())
	env := append(isolatedEnv(root, ""), "PATH="+fakebin+string(os.PathListSeparator)+os.Getenv("PATH"), "SPEC_COCKPIT="+bin)
	t.Cleanup(func() {
		k := exec.Command("tmux", "-L", tmuxName, "kill-server")
		k.Env = env
		k.Run()
		os.Remove(testSocket(tmuxName))
	})
	before := snapshot(t, root)

	run := func(stdin string, extraEnv []string, args ...string) string {
		t.Helper()
		cmd := exec.Command(bin, append([]string{"session"}, args...)...)
		cmd.Env = append(append([]string(nil), env...), extraEnv...)
		cmd.Dir = filepath.Join(root, "cwd")
		cmd.Stdin = strings.NewReader(stdin)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("session %s: %v\n%s", strings.Join(args, " "), err, out)
		}
		return string(out)
	}
	event := func(name string) string {
		return `{"hook_event_name":"` + name + `","session_id":"` + id + `"}`
	}
	// the instance's own tmux server, so that no verb reaches another one
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "config.json"), []byte(`{"tmux":"`+tmuxName+`","sessions":{}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	run("", nil, "adopt", "a", dir, id)
	run("", nil, "list")
	run("", nil, "list", "--json")
	run("", nil, "who", "a")
	run("", nil, "tree")
	run("", nil, "take", "a", "--as", "spec-tester")
	run("", nil, "take", "a", "--refresh", "--as", "spec-tester", "--ttl", "3600")
	run("", nil, "sweep")
	run("", nil, "sweep", "--json")
	run("", nil, "release", "a")
	run(event("SessionStart"), nil, "hook")
	run(event("UserPromptSubmit"), nil, "hook")
	run(event("Stop"), nil, "hook")
	run(event("SessionEnd"), nil, "hook")
	if out := run("", []string{"KTON_SESSION_NO_START=1"}, "wake", "a", "look"); !strings.Contains(out, "queued: could not start") {
		t.Fatalf("the wake in a window was not kept: %s", out)
	}
	if out := run("", nil, "flush", "a"); !strings.Contains(out, "kept: 1 pending") {
		t.Fatalf("flush of a session not running: %s", out)
	}
	run("", nil, "start", "a")
	if out := run("", nil, "wake", "a", "look again"); !strings.Contains(out, "a: arrived") {
		t.Fatalf("the wake into the running session: %s", out)
	}
	run("", nil, "wakes")
	run("", nil, "list")
	if out := run("", nil, "stop", "a"); !strings.Contains(out, "a: stopped") {
		t.Fatalf("stop: %s", out)
	}
	run("", nil, "list")

	after := snapshot(t, root)
	under := func(p, d string) bool { return p == d || strings.HasPrefix(p, d+string(filepath.Separator)) }
	allowed := func(p, kind string) bool {
		if under(p, home) {
			return true
		}
		for _, f := range append([]string{home}, program...) {
			if p == f || kind == "dir" && strings.HasPrefix(f, p+string(filepath.Separator)) {
				return true // the file, or a folder made on the way to it
			}
		}
		return false
	}
	for p, h := range after {
		if before[p] != h && !allowed(p, h) {
			t.Errorf("written outside the session home: %s", p)
		}
	}
	for p := range before {
		if _, ok := after[p]; !ok {
			t.Errorf("removed outside the session home: %s", p)
		}
	}
	// the run did write the instance where it lives, and the program did run
	for _, f := range append([]string{filepath.Join(home, "config.json"), filepath.Join(home, "state", "list.json"),
		filepath.Join(home, "state", "takes.json"), filepath.Join(home, "state", "a.json")}, program...) {
		if _, err := os.Stat(f); err != nil {
			t.Errorf("not written: %v", err)
		}
	}
}

// adopt --hooks writes the hook settings into the session's folder, and refuses a settings.local.json that is
// there already: that file is left as it was, and the refusal carries the settings to add by hand.
func TestAdoptHooksRefusesAnExistingSettingsFile(t *testing.T) {
	t.Setenv("HOME", t.TempDir()) // adopt trusts the folder in ~/.claude.json
	t.Setenv("KTON_SESSION_HOME", "")
	home := t.TempDir()
	if err := os.WriteFile(filepath.Join(home, "config.json"), []byte(`{"tmux":"kton-session-spec-test-`+strconv.Itoa(os.Getpid())+`","sessions":{}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	adopt := func(args ...string) error {
		t.Helper()
		r, w, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		old := os.Stdout
		os.Stdout = w
		err = cmdAdopt(t.Context(), args)
		w.Close()
		os.Stdout = old
		r.Close()
		return err
	}

	fresh := t.TempDir()
	if err := adopt("a", fresh, "--hooks", "--home", home); err != nil {
		t.Fatalf("adopt --hooks into a folder with no settings: %v", err)
	}
	h, err := Open(home, ClaudeAdapter{})
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(fresh, ".claude", "settings.local.json"))
	if err != nil || !bytes.Equal(b, HookSettings(hookCommand(h))) {
		t.Fatalf("the settings written: %v\n%s", err, b)
	}

	dir := t.TempDir()
	settings := filepath.Join(dir, ".claude", "settings.local.json")
	os.MkdirAll(filepath.Dir(settings), 0o755)
	mine := []byte(`{"permissions":{"allow":["Bash(ls)"]}}` + "\n")
	if err := os.WriteFile(settings, mine, 0o644); err != nil {
		t.Fatal(err)
	}
	err = adopt("b", dir, "--hooks", "--home", home)
	if err == nil || !strings.HasPrefix(err.Error(), "session.hooks: ") {
		t.Fatalf("adopt --hooks over an existing settings file: %v", err)
	}
	if !strings.Contains(err.Error(), string(HookSettings(hookCommand(h)))) {
		t.Errorf("the refusal does not carry the hook settings to add: %v", err)
	}
	if b, _ := os.ReadFile(settings); !bytes.Equal(b, mine) {
		t.Fatalf("the existing settings were changed:\n%s", b)
	}
}

// adopt trusts the folder (P3): a folder the program would ask about is made trusted in the program's own
// settings (Claude Code: ~/.claude.json, projects.<dir>.hasTrustDialogAccepted), everything else there kept, so
// a start never stops at the trust question; a folder that cannot be trusted is refused with session.untrusted
// and not adopted.
func TestAdoptTrustsTheFolder(t *testing.T) {
	h := host(t, fake{})
	user := t.TempDir()
	h.Adapter = ClaudeAdapter{Home: user}
	settings := filepath.Join(user, ".claude.json")
	if err := os.WriteFile(settings, []byte(`{"numStartups":7,"projects":{"/elsewhere":{"hasTrustDialogAccepted":false,"x":1}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if h.Adapter.Trusted(dir) {
		t.Fatal("trusted before adopt")
	}
	if err := h.Adopt("a", dir, ""); err != nil {
		t.Fatal(err)
	}
	if !h.Adapter.Trusted(dir) {
		t.Fatal("adopt did not trust the folder")
	}
	var c struct {
		NumStartups int                       `json:"numStartups"`
		Projects    map[string]map[string]any `json:"projects"`
	}
	b, _ := os.ReadFile(settings)
	if err := json.Unmarshal(b, &c); err != nil {
		t.Fatal(err)
	}
	if c.NumStartups != 7 || c.Projects["/elsewhere"]["x"] != float64(1) || c.Projects[dir]["hasTrustDialogAccepted"] != true {
		t.Fatalf("the program's settings after adopt: %s", b)
	}

	// settings the adapter cannot read: no trust, no session
	if err := os.WriteFile(settings, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	other := t.TempDir()
	if err := h.Adopt("b", other, ""); err == nil || !strings.HasPrefix(err.Error(), "session.untrusted: ") {
		t.Fatalf("adopt of a folder that cannot be trusted: %v", err)
	}
	if h.Config.Sessions["b"] != nil {
		t.Fatalf("a folder that could not be trusted was adopted: %+v", h.Config.Sessions["b"])
	}
}

// handover --wait-pid P waits for the process P (the panel that closed) to end before it starts the session in
// tmux, so that two processes never run one conversation; the panel's SessionEnd hands back with its own pid.
func TestHandoverWaitsForThePanelsProcess(t *testing.T) {
	h := host(t, fake{})
	if err := h.Adopt("a", t.TempDir(), "11111111-2222-3333-4444-555555555555"); err != nil {
		t.Fatal(err)
	}
	if _, o, pos, err := parse("handover", []string{"a", "--wait-pid", "4242", "--home", h.Home}); err != nil || o.waitPID != 4242 || len(pos) != 1 {
		t.Fatalf("handover's --wait-pid: %+v %v %v", o, pos, err)
	}
	panel := exec.Command("sleep", "60")
	if err := panel.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { panel.Process.Kill(); panel.Wait() })
	waits := 0
	h.sleep = func(float64) {
		waits++
		if _, _, up := h.pane("a"); up {
			t.Errorf("started in tmux while the panel's process %d still runs", panel.Process.Pid)
		}
		if waits == 3 { // the panel ends
			panel.Process.Kill()
			panel.Wait()
		}
	}
	if err := h.Handover("a", panel.Process.Pid); err != nil {
		t.Fatal(err)
	}
	if waits < 3 {
		t.Fatalf("handover waited %d times, not until the panel's process ended", waits)
	}
	if _, _, up := h.pane("a"); !up {
		t.Fatal("not in tmux after the panel's process ended")
	}
}

// A panel that closes a session with a turn in it hands it back to tmux: its SessionEnd runs `session handover
// <name> --wait-pid <the panel's pid> --home <home>` in the background.
func TestAPanelsSessionEndHandsBackWithItsPid(t *testing.T) {
	const panelPID = 4243
	h := host(t, fake{panel: panelPID})
	if err := h.Adopt("a", t.TempDir(), "11111111-2222-3333-4444-555555555555"); err != nil {
		t.Fatal(err)
	}
	args := filepath.Join(t.TempDir(), "args")
	exe := filepath.Join(t.TempDir(), "rec")
	if err := os.WriteFile(exe, []byte("#!/bin/sh\nprintf '%s\\n' \"$@\" > '"+args+".tmp' && mv '"+args+".tmp' '"+args+"'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	h.Exe = exe
	f := h.Adapter.(fake)
	if err := os.WriteFile(f.real(*h.Config.Sessions["a"]), []byte(`{"type":"user","message":"hello"}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	hook(t, h, panelPID, "", "SessionStart")
	hook(t, h, panelPID, "", "SessionEnd")
	var b []byte
	for i := 0; i < 100; i++ {
		var err error
		if b, err = os.ReadFile(args); err == nil {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if want := "session\nhandover\na\n--wait-pid\n" + strconv.Itoa(panelPID) + "\n--home\n" + h.Home + "\n"; string(b) != want {
		t.Fatalf("the panel's SessionEnd ran %q, want %q", b, want)
	}
	if h.marker("a") != nil {
		t.Fatal("the panel's marker stayed after its SessionEnd")
	}
}

// `session wake` starts a session that is not running, also one a person stopped, and types the wake once its
// SessionStart hook has written the marker. (Flush and the action session.wake never start one:
// TestFlushKeepsForStopped.)
func TestAWakeStartsAStoppedSession(t *testing.T) {
	h := host(t, fake{})
	if err := h.Adopt("a", t.TempDir(), ""); err != nil {
		t.Fatal(err)
	}
	// the program's SessionStart hook runs once a new pane is up, as the real program's does
	h.sleep = func(sec float64) {
		if pane, pid, up := h.pane("a"); up {
			if m := h.marker("a"); m == nil || m.PID != pid {
				hook(t, h, pid, pane, "SessionStart")
			}
		}
		time.Sleep(time.Duration(min(sec, 0.5) * float64(time.Second)))
	}
	if r, err := h.Wake("a", "first look"); err != nil || r != "arrived" {
		t.Fatalf("wake of a session never started = %q, %v", r, err)
	}
	if _, _, up := h.pane("a"); !up {
		t.Fatal("the wake did not start the session")
	}
	h.wait(0.5)
	if r, err := h.Stop("a"); err != nil || r != "stopped" {
		t.Fatalf("stop = %q, %v", r, err)
	}
	if st, _ := h.Who("a"); st.Running {
		t.Fatalf("running after stop: %+v", st)
	}
	if r, err := h.Wake("a", "second look"); err != nil || r != "arrived" {
		t.Fatalf("wake of a stopped session = %q, %v", r, err)
	}
	if _, _, up := h.pane("a"); !up {
		t.Fatal("the wake did not start the stopped session")
	}
	b, _ := os.ReadFile(h.Adapter.Transcript(*h.Config.Sessions["a"]))
	if !strings.Contains(string(b), "first look") || !strings.Contains(string(b), "second look") {
		t.Fatalf("transcript %q", b)
	}
	if p := h.pending("a"); len(p) != 0 {
		t.Fatalf("kept although it arrived: %+v", p)
	}
}
