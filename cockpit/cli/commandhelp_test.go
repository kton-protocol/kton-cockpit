package cli

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit/module"
	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
)

// `cockpit <command> --help` prints that command's usage and runs nothing: `init --help` used to
// scaffold the current directory and `mcp --help` to start the server.
func TestCommandHelp_AnswersBeforeTheCommandRuns(t *testing.T) {
	for _, c := range []string{"mcp", "init", "show", "doctor", "scope", "run", "keygen", "pin", "trust",
		"federation", "sync", "config", "index", "asif", "version", "serve"} {
		for _, flag := range []string{"--help", "-h", "help"} {
			help, ok := helpFor([]string{c, flag})
			if !ok {
				t.Fatalf("%s %s: not answered as help, the command would run", c, flag)
			}
			if !strings.Contains(help, "cockpit "+c) || strings.Contains(help, "cockpit - kton-cockpit") {
				t.Errorf("%s %s: want the command's own lines, got:\n%s", c, flag, help)
			}
		}
	}
	// The verbs answer with their fields, from the request types their JSON form is parsed into.
	for _, args := range [][]string{{"ask", "--help"}, {"publish", "-h"}, {"say", "help"}, {"say", "describes", "help"}, {"help", "ask"}} {
		if h, ok := helpFor(args); !ok || !strings.Contains(h, "usage: cockpit "+strings.TrimPrefix(args[0]+args[1], "help")) && !strings.Contains(h, "fields of the JSON form") {
			t.Errorf("%v: want the verb's fields, got ok=%v:\n%s", args, ok, h)
		}
	}
	// `shim` is asif's old word: its help is asif's.
	if h, ok := helpFor([]string{"shim", "help"}); !ok || !strings.Contains(h, "cockpit asif") {
		t.Errorf("shim help = %q", h)
	}
	// A command with other arguments runs; `help` further along, or as a flag's value, is an argument.
	for _, args := range [][]string{{"init"}, {"doctor", "--json"}, {"say", "describes", "x", "help"},
		{"run", "--dir", "help"}, {"run", "--dir", "d", "--", "tool", "help"}} {
		if _, ok := helpFor(args); ok {
			t.Errorf("%v: taken as command help", args)
		}
	}
}

// `help` means help in every verb (MH 15.12.): every command the binary lists in its usage (the core's
// table and the linked modules), answers `<command> help`, `<command> --help` and
// `cockpit help <command>` with exit 0 and its own usage, and runs nothing: `keygen help` used to make a
// key named "help", `init help` to scaffold, `show help` to try to serve at an address named "help".
func TestHelp_EveryCommandAnswersHelp(t *testing.T) {
	r := testrepo.New(t)
	keys := t.TempDir()
	cmd := func(args ...string) (string, string, int) {
		t.Helper()
		c := r.CockpitCommand(t, args...)
		c.Dir = t.TempDir() // not a repository: help must not need one
		c.Env = append(c.Env, "KTON_KEYS="+keys)
		var o, e strings.Builder
		c.Stdout, c.Stderr = &o, &e
		err := c.Run()
		code := 0
		if err != nil {
			code = c.ProcessState.ExitCode()
		}
		return o.String(), e.String(), code
	}
	_, usage, code := cmd("help") // the usage goes to stderr, as with no arguments
	if code != 0 || !strings.Contains(usage, "cockpit publish") {
		t.Fatalf("cockpit help: exit %d\n%s", code, usage)
	}
	var words []string
	for _, l := range strings.Split(usage, "\n") {
		if f := strings.Fields(l); len(f) >= 2 && strings.HasPrefix(l, "  cockpit ") && !slices.Contains(words, f[1]) {
			words = append(words, f[1])
		}
	}
	// The usage lists every word of the table (`shim`, the old word, aside) and every linked module.
	for w := range commands {
		if w != "shim" && !slices.Contains(words, w) {
			t.Errorf("%s runs but the usage does not list it", w)
		}
	}
	// The modules linked into this test answer from what they registered (the binary's are in its usage).
	for _, m := range module.All() {
		if h, ok := helpFor([]string{m.Name, "help"}); !ok || !strings.Contains(h, "operator commands of the "+m.Name+" module") {
			t.Errorf("module %s: help = %q", m.Name, h)
		}
	}
	words = append(words, "shim")
	for _, w := range words {
		want := "cockpit " + w
		if w == "shim" {
			want = "cockpit asif"
		}
		for _, args := range [][]string{{w, "help"}, {w, "--help"}, {"help", w}} {
			out, errOut, code := cmd(args...)
			if code != 0 || !strings.Contains(out, want) || strings.Contains(out, "cockpit - kton-cockpit") {
				t.Errorf("%v: exit %d, want %q in its own usage on stdout:\n%s%s", args, code, want, out, errOut)
			}
		}
	}
	// Subcommands: help in a subcommand's argument place is help, not a name.
	for _, args := range [][]string{{"scope", "seed", "help"}, {"trust", "add", "help"}, {"federation", "add", "help"},
		{"run", "new", "help"}, {"workflow", "run", "help"}, {"index", "status", "help"}} {
		out, errOut, code := cmd(args...)
		if code != 0 || !strings.Contains(out, "cockpit "+args[0]) {
			t.Errorf("%v: exit %d, want the command's usage:\n%s%s", args, code, out, errOut)
		}
	}
	if ents, _ := os.ReadDir(keys); len(ents) != 0 {
		t.Errorf("a help wrote keys: %v", ents)
	}
	if _, err := os.Stat(filepath.Join(r.Root, ".kton", "nekton")); err != nil {
		t.Fatal(err)
	}
}
