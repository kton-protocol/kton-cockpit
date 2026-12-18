package sessionmod

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// Tests for `session config` (configcmd.go): the instance's config.json set and read without opening it.

// sessionConfig runs `session config args… --home home` and returns what it printed.
func sessionConfig(t *testing.T, home string, args ...string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	err := runConfig(&out, append(args, "--home", home))
	return out.String(), err
}

func mustSessionConfig(t *testing.T, home string, args ...string) string {
	t.Helper()
	out, err := sessionConfig(t, home, args...)
	if err != nil {
		t.Fatalf("session config %v: %v", args, err)
	}
	return out
}

func writeHomeConfig(t *testing.T, home, doc string) {
	t.Helper()
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "config.json"), []byte(doc), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readHomeConfig(t *testing.T, home string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(home, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestSessionConfigSetsAndPrintsEachTextKey(t *testing.T) {
	home := t.TempDir()
	for key, val := range map[string]string{
		"tmux":      "kton-test",
		"look":      "look: something new may be waiting for you",
		"lanes":     "lanes",
		"lanesTier": "leads",
	} {
		if out := mustSessionConfig(t, home, key, val); out != key+" = "+mustJSON(t, val)+"\n" {
			t.Errorf("set %s: printed %q", key, out)
		}
		if out := mustSessionConfig(t, home, key); out != mustJSON(t, val)+"\n" {
			t.Errorf("get %s: printed %q, want %s", key, out, mustJSON(t, val))
		}
	}
	// a JSON string is unquoted, as the value it says
	mustSessionConfig(t, home, "look", `"quoted look"`)
	if out := mustSessionConfig(t, home, "look"); out != `"quoted look"`+"\n" {
		t.Errorf("a JSON string: %q", out)
	}
	// a value may begin with "-": only --home, --json and --unset are flags
	mustSessionConfig(t, home, "lanesTier", "--leads")
	if out := mustSessionConfig(t, home, "lanesTier"); out != `"--leads"`+"\n" {
		t.Errorf("a value with a dash: %q", out)
	}
	mustSessionConfig(t, home, "lanesTier", "leads")
	all := mustSessionConfig(t, home)
	for _, want := range []string{`tmux                   "kton-test"`, `look                   "quoted look"`, `lanes                  "lanes"`, `lanesTier              "leads"`, "protected              not set", "env                    not set", "tree                   not set"} {
		if !strings.Contains(all, want) {
			t.Errorf("session config does not show %q:\n%s", want, all)
		}
	}
	mustSessionConfig(t, home, "tmux", "--unset")
	if out := mustSessionConfig(t, home, "tmux"); out != "not set (default kton-session)\n" {
		t.Errorf("after --unset: %q", out)
	}
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestSessionConfigTakesListsAndObjectsAsJSON(t *testing.T) {
	home := t.TempDir()
	writeHomeConfig(t, home, `{"sessions":{"a":{"dir":"/w/a","id":"11111111-1111-4111-8111-111111111111"}}}`)
	mustSessionConfig(t, home, "protected", `["a","b"]`)
	mustSessionConfig(t, home, "env", `{"HOME":"/h","PATH":"/bin"}`)
	mustSessionConfig(t, home, "env.PATH", "/usr/bin:/bin")
	mustSessionConfig(t, home, "tree", `{"root":"here","nodes":[{"node":"g"},{"node":"a","parent":"g","session":"a"}]}`)
	mustSessionConfig(t, home, "sessions.a.args", `["--model","opus"]`)

	var c Config
	if err := json.Unmarshal(readHomeConfig(t, home), &c); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(c.Protected, []string{"a", "b"}) {
		t.Errorf("protected = %v", c.Protected)
	}
	if !reflect.DeepEqual(c.Env, map[string]string{"HOME": "/h", "PATH": "/usr/bin:/bin"}) {
		t.Errorf("env = %v", c.Env)
	}
	if c.Tree == nil || c.Tree.Root != "here" || len(c.Tree.Nodes) != 2 || c.Tree.Nodes[1].Session != "a" {
		t.Errorf("tree = %+v", c.Tree)
	}
	if s := c.Sessions["a"]; s == nil || !reflect.DeepEqual(s.Args, []string{"--model", "opus"}) || s.Dir != "/w/a" {
		t.Errorf("session a = %+v", s)
	}
	if out := mustSessionConfig(t, home, "protected"); out != "[\n  \"a\",\n  \"b\"\n]\n" {
		t.Errorf("get protected: %q", out)
	}
	if out := mustSessionConfig(t, home); !strings.Contains(out, `sessions.a.args        ["--model","opus"]`) {
		t.Errorf("session config does not show a's args:\n%s", out)
	}
}

func TestSessionConfigRefusesAnUnknownKey(t *testing.T) {
	home := t.TempDir()
	doc := `{"look":"x","sessions":{"a":{"dir":"/w/a"}}}`
	writeHomeConfig(t, home, doc)
	for key, want := range map[string]string{
		"lane":            "config.json has tmux, protected, look, sessions.<name>, tree, env.<name>, lanes, lanesTier",
		"tree.rooot":      "tree has tree.root, tree.machine, tree.nodes",
		"tree.nodes.0":    "tree.nodes is set as a whole",
		"env.HOME.x":      "env.HOME is set as a whole",
		"sessions.a.dirr": "sessions.a has sessions.a.dir, sessions.a.id, sessions.a.previous, sessions.a.args",
		"look.":           "is not a key",
	} {
		_, err := sessionConfig(t, home, key, "v")
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("set %s: %v, want it refused naming %q", key, err, want)
		}
		if _, err := sessionConfig(t, home, key); err == nil {
			t.Errorf("get %s: not refused", key)
		}
	}
	if got := string(readHomeConfig(t, home)); got != doc {
		t.Errorf("config.json changed: %s", got)
	}
}

func TestSessionConfigRefusesAWrongType(t *testing.T) {
	home := t.TempDir()
	doc := `{"sessions":{"a":{"dir":"/w/a"}}}`
	writeHomeConfig(t, home, doc)
	for _, kv := range [][2]string{
		{"protected", "a"},            // a list, not text
		{"protected", `{"a":1}`},      // a list, not an object
		{"env", `["HOME"]`},           // an object, not a list
		{"env", `{"HOME":1}`},         // of text
		{"tree", `"x"`},               // an object
		{"tree", `{"nodes":"x"}`},     // its nodes a list
		{"sessions.a.args", "5"},      // a list
		{"sessions.a.args", "--fast"}, // a list, as JSON
	} {
		if _, err := sessionConfig(t, home, kv[0], kv[1]); err == nil || !strings.HasPrefix(err.Error(), "session.config: "+kv[0]+" takes ") {
			t.Errorf("set %s %s: %v, want it refused for its type", kv[0], kv[1], err)
		}
	}
	if got := string(readHomeConfig(t, home)); got != doc {
		t.Errorf("config.json changed: %s", got)
	}
}

func TestSessionConfigKeepsSessionsToTheModule(t *testing.T) {
	home := t.TempDir()
	doc := `{"sessions":{"a":{"dir":"/w/a","id":"x"}}}`
	writeHomeConfig(t, home, doc)
	for _, kv := range [][2]string{
		{"sessions", `{}`},
		{"sessions.b", `{"dir":"/w/b"}`},
		{"sessions.a.dir", "/elsewhere"},
		{"sessions.a.id", "y"},
		{"sessions.a.previous", `["z"]`},
	} {
		if _, err := sessionConfig(t, home, kv[0], kv[1]); err == nil || !strings.Contains(err.Error(), "the module's") {
			t.Errorf("set %s: %v, want it refused as the module's", kv[0], err)
		}
	}
	if _, err := sessionConfig(t, home, "sessions.a", "--unset"); err == nil {
		t.Error("unset sessions.a: not refused")
	}
	if _, err := sessionConfig(t, home, "sessions.b.args", `["x"]`); err == nil || !strings.HasPrefix(err.Error(), "session.unknown:") {
		t.Errorf("args of a session the home has not: %v", err)
	}
	if got := string(readHomeConfig(t, home)); got != doc {
		t.Errorf("config.json changed: %s", got)
	}
	mustSessionConfig(t, home, "sessions.a.args", `["--x"]`)
	mustSessionConfig(t, home, "sessions.a.args", "--unset")
	if out := mustSessionConfig(t, home, "sessions.a.args"); out != "not set\n" {
		t.Errorf("a's args after --unset: %q", out)
	}
}

func TestSessionConfigKeepsTheOtherKeys(t *testing.T) {
	home := t.TempDir()
	doc := `{
  "look": "look",
  "custom": {"kept": [1, 2]},
  "sessions": {
    "a": {"dir": "/w/a", "id": "11111111-1111-4111-8111-111111111111", "previous": ["p"], "note": "a field this build does not know"}
  },
  "env": {"HOME": "/h"}
}`
	writeHomeConfig(t, home, doc)
	mustSessionConfig(t, home, "tmux", "kton-other")
	mustSessionConfig(t, home, "env.PATH", "/bin")
	mustSessionConfig(t, home, "sessions.a.args", `["--x"]`)
	mustSessionConfig(t, home, "lanes", "--unset") // not set: no change

	b := readHomeConfig(t, home)
	var got, want map[string]any
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	json.Unmarshal([]byte(doc), &want)
	want["tmux"] = "kton-other"
	want["env"].(map[string]any)["PATH"] = "/bin"
	want["sessions"].(map[string]any)["a"].(map[string]any)["args"] = []any{"--x"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("config.json is\n%s\nwant every other key as it was", b)
	}
	// in their order, the new one last
	s := string(b)
	if !(strings.Index(s, `"look"`) < strings.Index(s, `"custom"`) && strings.Index(s, `"custom"`) < strings.Index(s, `"sessions"`) &&
		strings.Index(s, `"sessions"`) < strings.Index(s, `"env"`) && strings.Index(s, `"env"`) < strings.Index(s, `"tmux"`)) {
		t.Errorf("the keys changed order:\n%s", s)
	}
	if out := mustSessionConfig(t, home); !strings.Contains(out, "kept, not a setting of this build: custom") {
		t.Errorf("session config does not name the key it keeps:\n%s", out)
	}
	if ents, _ := os.ReadDir(home); len(ents) != 1 {
		t.Errorf("the home has %d entries, want config.json alone (no temp file left)", len(ents))
	}
}

func TestSessionConfigInAFreshHome(t *testing.T) {
	home := filepath.Join(t.TempDir(), "not", "yet")
	if out := mustSessionConfig(t, home, "look"); out != "not set\n" {
		t.Errorf("get in a fresh home: %q", out)
	}
	if _, err := os.Stat(home); !os.IsNotExist(err) {
		t.Errorf("reading made the home: %v", err)
	}
	mustSessionConfig(t, home, "look", "--unset")
	if _, err := os.Stat(home); !os.IsNotExist(err) {
		t.Errorf("unsetting what is not set made the home: %v", err)
	}
	mustSessionConfig(t, home, "look", "look: new")
	if got := string(readHomeConfig(t, home)); got != "{\n  \"look\": \"look: new\"\n}\n" {
		t.Errorf("config.json in a fresh home: %q", got)
	}
	if out := mustSessionConfig(t, home, "--json"); out != "{\n  \"look\": \"look: new\"\n}\n" {
		t.Errorf("--json: %q", out)
	}
}

// What session config sets is what the module then reads: Open (every verb's start: start, wake, lanes), the
// adapter's command line, and the rule's wake.
func TestSessionConfigRoundTripsThroughTheLoader(t *testing.T) {
	home := t.TempDir()
	writeHomeConfig(t, home, `{"sessions":{"a":{"dir":"/w/a","id":"11111111-1111-4111-8111-111111111111"}}}`)
	for _, kv := range [][2]string{
		{"tmux", "kton-rt"},
		{"look", "look: rt"},
		{"lanes", "lanes"},
		{"lanesTier", "leads"},
		{"protected", `["a"]`},
		{"env", `{"HOME":"/home/rt"}`},
		{"tree", `{"root":"rt"}`},
		{"sessions.a.args", `["--model","opus"]`},
	} {
		mustSessionConfig(t, home, kv[0], kv[1])
	}
	h, err := Open(home, ClaudeAdapter{})
	if err != nil {
		t.Fatal(err)
	}
	c := h.Config
	if c.Tmux != "kton-rt" || c.Look != "look: rt" || c.Lanes != "lanes" || c.LanesTier != "leads" ||
		!c.protected("a") || c.Env["HOME"] != "/home/rt" || c.Tree == nil || c.Tree.Root != "rt" {
		t.Errorf("Open read %+v", c)
	}
	if h.lanesDir() != filepath.Join(home, "lanes") {
		t.Errorf("lanes read as %s", h.lanesDir())
	}
	if a, ok := h.Adapter.(ClaudeAdapter); !ok || a.Home != "/home/rt" {
		t.Errorf("the adapter does not look under env's HOME: %+v", h.Adapter)
	}
	cmd := h.Adapter.Command(*c.Sessions["a"], true)
	if want := []string{"claude", "--resume", "11111111-1111-4111-8111-111111111111", "--model", "opus"}; !reflect.DeepEqual(cmd, want) {
		t.Errorf("start would run %v, want %v", cmd, want)
	}
}
