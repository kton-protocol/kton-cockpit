package sessionmod

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// Tests for `cockpit session host-config` (MH 18.12.: the cockpit writes the window's host config itself, in place
// of packages/workgroup/host-config.sh).

// kton checkout is a folder with .kton/cockpit.config.json, the mark CheckoutRoot looks for.
func ktonCheckout(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".kton"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".kton", "cockpit.config.json"), []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return root
}

func runHostConfig(t *testing.T, args ...string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	err := hostConfig(args, &out)
	return out.String(), err
}

func readHostJSON(t *testing.T, root string) map[string]any {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(root, ".kton", "local", "host.json"))
	if err != nil {
		t.Fatal(err)
	}
	var v map[string]any
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatalf("host.json is not JSON: %v\n%s", err, b)
	}
	return v
}

// A checkout without a host config gets exactly the file host-config.sh printed for the same arguments (golden,
// testdata/host-config/new.json), from the checkout's root even when run in a folder below it.
func TestHostConfig_WritesTheWorkgroupLines(t *testing.T) {
	root := ktonCheckout(t)
	sub := filepath.Join(root, "a", "b")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	out, err := runHostConfig(t, "--home", "/srv/kton-session", "--cockpit", "/opt/kton/bin/cockpit", "--dir", sub)
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(root, ".kton", "local", "host.json"))
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile(filepath.Join("testdata", "host-config", "new.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("host.json:\n%s\nwant (testdata/host-config/new.json):\n%s", got, want)
	}
	if _, err := os.Stat(filepath.Join(sub, ".kton")); err == nil {
		t.Error("wrote a .kton in the folder below the checkout's root")
	}
	for _, line := range []string{
		"wrote " + filepath.Join(root, ".kton", "local", "host.json"),
		"  workgroup/sessions: KTON_SESSION_HOME=/srv/kton-session /opt/kton/bin/cockpit session list --json",
		"  workgroup/start: KTON_SESSION_HOME=/srv/kton-session /opt/kton/bin/cockpit session start '${name}'",
		"  workgroup/stop: KTON_SESSION_HOME=/srv/kton-session /opt/kton/bin/cockpit session stop '${name}'",
		"  workgroup/attach: KTON_SESSION_HOME=/srv/kton-session /opt/kton/bin/cockpit session attach '${name}'",
	} {
		if !strings.Contains(out, line+"\n") {
			t.Errorf("output lacks %q:\n%s", line, out)
		}
	}
	// --print answers the same bytes and writes nothing
	fresh := ktonCheckout(t)
	printed, err := runHostConfig(t, "--home", "/srv/kton-session", "--cockpit", "/opt/kton/bin/cockpit", "--dir", fresh, "--print")
	if err != nil {
		t.Fatal(err)
	}
	if printed != string(want) {
		t.Errorf("--print:\n%s\nwant:\n%s", printed, want)
	}
	if _, err := os.Stat(filepath.Join(fresh, ".kton", "local")); err == nil {
		t.Error("--print wrote the file")
	}
	// the window runs the lines from its own folder: a relative home or cockpit path is written absolute, a bare
	// command name stays one (the window finds it on PATH)
	t.Chdir(t.TempDir())
	wd, _ := os.Getwd()
	printed, err = runHostConfig(t, "--home", "rel/home", "--cockpit", "cockpit", "--dir", fresh, "--print")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(printed, `"KTON_SESSION_HOME": "`+filepath.Join(wd, "rel", "home")+`"`) || !strings.Contains(printed, `"cockpit",`) {
		t.Errorf("relative home and bare cockpit:\n%s", printed)
	}
	printed, err = runHostConfig(t, "--home", "/h", "--cockpit", "./bin/cockpit", "--dir", fresh, "--print")
	if err != nil || !strings.Contains(printed, `"`+filepath.Join(wd, "bin", "cockpit")+`"`) {
		t.Errorf("a relative cockpit path: %v\n%s", err, printed)
	}
}

// Merging keeps every other entry: other top-level keys, other ids under sources and actions. Only the four
// workgroup ids are set (an old line for one of them is replaced).
func TestHostConfig_KeepsForeignEntries(t *testing.T) {
	root := ktonCheckout(t)
	old := `{
 "reviewsWaiting": {"lane/reviews": {"repos": [{"lane": "x", "dir": "/r", "branch": "main"}]}},
 "sources": {"other/rows": {"argv": ["cat", "/m/list.json"]}, "workgroup/sessions": {"argv": ["old"]}},
 "actions": {"other/do": {"argv": ["git", "status"], "env": {"A": "1"}, "cwd": "/w"}},
 "comment": "kept"
}`
	path := filepath.Join(root, ".kton", "local", "host.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := runHostConfig(t, "--home", "/h", "--cockpit", "/c", "--dir", root); err != nil {
		t.Fatal(err)
	}
	got := readHostJSON(t, root)
	var was map[string]any
	if err := json.Unmarshal([]byte(old), &was); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"reviewsWaiting", "comment"} {
		if !reflect.DeepEqual(got[k], was[k]) {
			t.Errorf("%s: %v, want it kept: %v", k, got[k], was[k])
		}
	}
	src, act := got["sources"].(map[string]any), got["actions"].(map[string]any)
	if !reflect.DeepEqual(src["other/rows"], was["sources"].(map[string]any)["other/rows"]) {
		t.Errorf("sources other/rows: %v, want kept", src["other/rows"])
	}
	if !reflect.DeepEqual(act["other/do"], was["actions"].(map[string]any)["other/do"]) {
		t.Errorf("actions other/do: %v, want kept", act["other/do"])
	}
	if len(src) != 2 || len(act) != 4 || len(got) != 4 {
		t.Errorf("sources %d, actions %d, keys %d; want 2, 4, 4: %v", len(src), len(act), len(got), got)
	}
	want := []any{"/c", "session", "list", "--json"}
	if s := src["workgroup/sessions"].(map[string]any); !reflect.DeepEqual(s["argv"], want) {
		t.Errorf("workgroup/sessions argv %v, want the old line replaced by %v", s["argv"], want)
	}
	for _, id := range []string{"workgroup/start", "workgroup/stop", "workgroup/attach"} {
		if _, ok := act[id]; !ok {
			t.Errorf("actions lacks %s", id)
		}
	}
}

// A second run with the same arguments changes nothing: not the bytes, and the file is not even rewritten.
func TestHostConfig_SecondRunChangesNothing(t *testing.T) {
	root := ktonCheckout(t)
	args := []string{"--home", "/h", "--cockpit", "/c", "--dir", root}
	if _, err := runHostConfig(t, args...); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, ".kton", "local", "host.json")
	first, _ := os.ReadFile(path)
	past := time.Now().Add(-time.Hour).Truncate(time.Second)
	if err := os.Chtimes(path, past, past); err != nil {
		t.Fatal(err)
	}
	out, err := runHostConfig(t, args...)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "unchanged") || strings.Contains(out, "wrote ") {
		t.Errorf("second run says %q, want unchanged", out)
	}
	second, _ := os.ReadFile(path)
	st, _ := os.Stat(path)
	if !bytes.Equal(first, second) || !st.ModTime().Equal(past) {
		t.Errorf("second run rewrote the file (mtime %v, want %v)", st.ModTime(), past)
	}
	// another home does change it
	out, err = runHostConfig(t, "--home", "/h2", "--cockpit", "/c", "--dir", root)
	if err != nil || !strings.Contains(out, "wrote ") {
		t.Errorf("a new home: %q %v, want written", out, err)
	}
}

// A path with spaces (or a quote) is one argv element and one env value as it is; the printed line quotes it so a
// shell reads it back as the same word.
func TestHostConfig_PathsWithSpaces(t *testing.T) {
	root := ktonCheckout(t)
	home, cockpit := "/srv/kton session/it's", "/opt/my tools/cockpit"
	out, err := runHostConfig(t, "--home", home, "--cockpit", cockpit, "--dir", root)
	if err != nil {
		t.Fatal(err)
	}
	src := readHostJSON(t, root)["sources"].(map[string]any)["workgroup/sessions"].(map[string]any)
	if !reflect.DeepEqual(src["argv"], []any{cockpit, "session", "list", "--json"}) ||
		!reflect.DeepEqual(src["env"], map[string]any{"KTON_SESSION_HOME": home}) {
		t.Errorf("workgroup/sessions %v, want the paths as single elements", src)
	}
	line := `KTON_SESSION_HOME='/srv/kton session/it'\''s' '/opt/my tools/cockpit' session list --json`
	if !strings.Contains(out, "workgroup/sessions: "+line+"\n") {
		t.Errorf("output lacks %q:\n%s", line, out)
	}
	// the shell reads the printed words back as they were
	sh, err := exec.Command("sh", "-c", "printf '%s\\n' "+strings.TrimPrefix(line, "KTON_SESSION_HOME=")).Output()
	if err != nil {
		t.Fatal(err)
	}
	if want := home + "\n" + cockpit + "\nsession\nlist\n--json\n"; string(sh) != want {
		t.Errorf("sh reads %q, want %q", sh, want)
	}
}

// Outside a kton checkout it refuses with the reason and writes nothing; a host config that is not a JSON object,
// or whose sources or actions is not an object, is refused and left as it is.
func TestHostConfig_Refuses(t *testing.T) {
	plain := t.TempDir()
	_, err := runHostConfig(t, "--home", "/h", "--cockpit", "/c", "--dir", plain)
	if err == nil || !strings.Contains(err.Error(), "is not in a kton checkout (no .kton/cockpit.config.json here or above)") {
		t.Errorf("outside a checkout: %v, want the refusal", err)
	}
	if _, err := os.Stat(filepath.Join(plain, ".kton")); err == nil {
		t.Error("wrote a .kton outside a checkout")
	}
	if _, err := runHostConfig(t, "--dir", plain, "extra"); err == nil || !strings.Contains(err.Error(), "takes no arguments") {
		t.Errorf("an argument: %v, want refused", err)
	}
	for _, bad := range []string{`[1]`, `not json`, `null`, `{"sources": []}`, `{"actions": "x"}`} {
		root := ktonCheckout(t)
		path := filepath.Join(root, ".kton", "local", "host.json")
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(bad), 0o644); err != nil {
			t.Fatal(err)
		}
		_, err := runHostConfig(t, "--home", "/h", "--cockpit", "/c", "--dir", root)
		if err == nil || !strings.Contains(err.Error(), path) || !strings.Contains(err.Error(), "fix or remove it") {
			t.Errorf("host.json %s: %v, want refused naming the file", bad, err)
		}
		if b, _ := os.ReadFile(path); string(b) != bad {
			t.Errorf("host.json %s was changed to %s", bad, b)
		}
	}
}

// The lines it writes run: the built cockpit (lanes preset) writes the file naming itself, and the mapped source
// line, run as the window runs it (argv, the env added), answers session list --json's array; a mapped act with
// its ${name} filled reaches the session command (not a usage error).
func TestHostConfig_TheMappedLinesRun(t *testing.T) {
	bin := lanesCockpit(t)
	root := ktonCheckout(t)
	iso := t.TempDir()
	sessionHome := filepath.Join(iso, "session home")
	if err := os.MkdirAll(sessionHome, 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(bin, "session", "host-config", "--home", sessionHome)
	cmd.Dir = root
	cmd.Env = isolatedEnv(iso, "")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	cfg := readHostJSON(t, root)
	line := func(part, id string, fill string) *exec.Cmd {
		l := cfg[part].(map[string]any)[id].(map[string]any)
		var argv []string
		for _, a := range l["argv"].([]any) {
			argv = append(argv, strings.ReplaceAll(a.(string), "${name}", fill))
		}
		if argv[0] != bin {
			t.Fatalf("%s argv[0] %q, want the cockpit that wrote it %q", id, argv[0], bin)
		}
		c := exec.Command(argv[0], argv[1:]...)
		c.Dir = root
		c.Env = isolatedEnv(iso, "")
		for k, v := range l["env"].(map[string]any) {
			c.Env = append(c.Env, k+"="+v.(string))
		}
		return c
	}
	out, err := line("sources", "workgroup/sessions", "").Output()
	if err != nil {
		t.Fatalf("the mapped source line: %v", err)
	}
	var rows []map[string]any
	if err := json.Unmarshal(out, &rows); err != nil {
		t.Fatalf("the mapped source line does not answer a JSON array: %v\n%s", err, out)
	}
	if len(rows) != 0 {
		t.Errorf("an empty instance lists %v", rows)
	}
	out, err = line("actions", "workgroup/stop", "nobody").CombinedOutput()
	if err == nil || strings.Contains(string(out), "flag provided") || strings.Contains(string(out), "usage") ||
		!strings.Contains(string(out), "nobody") {
		t.Errorf("the mapped stop line for an unknown session: %v %s; want the session command's refusal naming it", err, out)
	}
}

// With machines in the home's config.json, the source lists every machine and every line says machines; the lines
// run as the window runs them, an act with --machine <name> appended reaching that machine over ssh (a fake ssh on
// PATH). Without machines the lines are as before (TestHostConfig_WritesTheWorkgroupLines).
func TestHostConfig_WithMachinesTheMarkedLinesRun(t *testing.T) {
	bin := lanesCockpit(t)
	root := ktonCheckout(t)
	iso := t.TempDir()
	sessionHome := filepath.Join(iso, "session home")
	if _, err := SetConfig(sessionHome, "machines", `[{"name":"buildhost","ssh":"buildhost"}]`); err != nil {
		t.Fatal(err)
	}
	env := func() []string {
		e := isolatedEnv(iso, "")
		for i, kv := range e {
			if strings.HasPrefix(kv, "PATH=") {
				e[i] = "PATH=" + fakeSSHDir(t) + string(os.PathListSeparator) + strings.TrimPrefix(kv, "PATH=")
			}
		}
		return append(e, "FAKE_SSH_EXIT=0")
	}
	cmd := exec.Command(bin, "session", "host-config", "--home", sessionHome)
	cmd.Dir, cmd.Env = root, env()
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if !strings.Contains(string(out), "session start '${name}' [--machine M]\n") {
		t.Errorf("the printed act line does not say it takes --machine:\n%s", out)
	}
	cfg := readHostJSON(t, root)
	run := func(part, id string, extra ...string) ([]byte, error) {
		l := cfg[part].(map[string]any)[id].(map[string]any)
		if l["machines"] != true {
			t.Errorf("%s does not say machines: %v", id, l)
		}
		var argv []string
		for _, a := range l["argv"].([]any) {
			argv = append(argv, strings.ReplaceAll(a.(string), "${name}", "lane-a"))
		}
		c := exec.Command(argv[0], append(argv[1:], extra...)...)
		c.Dir, c.Env = root, env()
		for k, v := range l["env"].(map[string]any) {
			c.Env = append(c.Env, k+"="+v.(string))
		}
		return c.CombinedOutput()
	}
	src := cfg["sources"].(map[string]any)["workgroup/sessions"].(map[string]any)
	if !reflect.DeepEqual(src["argv"], []any{bin, "session", "list", "--json", "--machines"}) {
		t.Errorf("source argv %v", src["argv"])
	}
	out, err = run("sources", "workgroup/sessions")
	var list MachinesList
	if err != nil || json.Unmarshal(out, &list) != nil || len(list.Machines) != 2 || list.Machines[1].Machine != "buildhost" ||
		!strings.Contains(string(list.Machines[1].Sessions), `"lane-a"`) {
		t.Fatalf("the source line: %v\n%s", err, out)
	}
	out, err = run("actions", "workgroup/stop", "--machine", "buildhost")
	if err != nil || string(out) != "lane-a: stopped\n" {
		t.Errorf("stop --machine buildhost: %v %q", err, out)
	}
	for _, id := range []string{"workgroup/start", "workgroup/attach"} {
		if out, err := run("actions", id, "--machine", "elsewhere"); err == nil || !strings.Contains(string(out), `session.machine: no machine "elsewhere"`) {
			t.Errorf("%s --machine elsewhere: %v %s", id, err, out)
		}
	}
}
