package host

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit/executor"
)

const opts = `{"name":"test-box"}`

// checkout is a repository root with files, and a TMPDIR outside it the test can look into.
func checkout(t *testing.T, files map[string]string) (root, tmp string) {
	t.Helper()
	root, tmp = t.TempDir(), t.TempDir()
	t.Setenv("TMPDIR", tmp)
	for p, body := range files {
		write(t, filepath.Join(root, p), body)
	}
	return root, tmp
}

func write(t *testing.T, p, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func step(root, cmd string, paths ...string) executor.Step {
	return executor.Step{Root: root, Network: true, Hide: []string{".kton", ".git"}, HideFiles: []string{"cockpit.config.json"},
		Paths: paths, Cmd: cmd, Options: json.RawMessage(opts)}
}

func run(t *testing.T, s executor.Step) executor.Result {
	t.Helper()
	res, err := Executor{}.Run(context.Background(), s)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func TestRegisteredAndNeedsNoImage(t *testing.T) {
	if e, ok := executor.Lookup(Name); !ok || e != (Executor{}) {
		t.Fatalf("host is not registered: %v %v", e, ok)
	}
	if !executor.NeedsNoImage(Name) || executor.NeedsNoImage("") {
		t.Fatal("host runs without an image, container does not")
	}
}

// Options are name, required, and env, a list of variable names; nothing else.
func TestValidate_TakesANameAndEnvNamesOnly(t *testing.T) {
	for _, ok := range []string{`{"name":"ci-box"}`, `{"name":"vm.1_a-b","env":["SSH_AUTH_SOCK"]}`} {
		if err := (Executor{}).Validate(json.RawMessage(ok)); err != nil {
			t.Errorf("%s: %v", ok, err)
		}
	}
	for _, bad := range []string{``, `null`, `{}`, `{"env":["X"]}`, `{"name":""}`, `{"name":"a b"}`, `{"name":"x","env":["1X"]}`,
		`{"name":"x","env":["A=B"]}`, `{"name":"x","shell":"bash"}`} {
		if err := (Executor{}).Validate(json.RawMessage(bad)); err == nil {
			t.Errorf("%s: want refused", bad)
		}
	}
}

// A run writes a new output, edits a file and deletes another: the first two come back, the deletion
// is reported, and the record names host:<configured name>.
func TestRun_WhatTheCommandWroteComesBackAndADeletionIsReported(t *testing.T) {
	root, _ := checkout(t, map[string]string{"in/a.txt": "ada\n", "in/b.txt": "old\n", "in/c.txt": "gone\n"})
	res := run(t, step(root, "cat in/a.txt > out/new.txt && echo new > in/b.txt && rm in/c.txt && echo said",
		"in/a.txt", "in/b.txt", "in/c.txt", "out/"))
	if got := read(t, filepath.Join(root, "out/new.txt")); got != "ada\n" {
		t.Errorf("out/new.txt: %q", got)
	}
	if got := read(t, filepath.Join(root, "in/b.txt")); got != "new\n" {
		t.Errorf("the edit did not come back: %q", got)
	}
	if !slices.Equal(res.Removed, []string{"in/c.txt"}) {
		t.Errorf("Removed %v, want [in/c.txt]", res.Removed)
	}
	if _, err := os.Stat(filepath.Join(root, "in/c.txt")); err != nil {
		t.Errorf("a deletion is reported, not carried out: %v", err)
	}
	if res.Image != "host:test-box" || res.Stdout != "said" {
		t.Errorf("Image %q Stdout %q", res.Image, res.Stdout)
	}
}

// Only what the step declares is in the copy: an undeclared file next to an input, or under a base of
// ".", is absent, and an untouched directory of the checkout is not copied at all.
func TestRun_OnlyWhatTheStepDeclaresIsCopied(t *testing.T) {
	files := map[string]string{"in/a.txt": "ada\n", "in/undeclared.txt": "no\n", "top.txt": "no\n"}
	for i := range 300 {
		files[filepath.Join("big", "node_modules", "f"+strings.Repeat("x", i%7)+string(rune('a'+i%26))+string(rune('a'+i/26)))] = strings.Repeat("z", 1000)
	}
	root, _ := checkout(t, files)
	run(t, step(root, `test -e in/a.txt && echo a > out/seen; test -e in/undeclared.txt && echo undeclared >> out/seen; `+
		`test -e top.txt && echo top >> out/seen; test -e big && echo big >> out/seen; find . -type f | wc -l > out/count`,
		"./", "in/", "in/a.txt", "out/"))
	if got := read(t, filepath.Join(root, "out/seen")); got != "a\n" {
		t.Errorf("the copy held %q, want only the declared input", got)
	}
	// in/a.txt, the emptied cockpit.config.json, out/seen (out/count is written while find runs).
	if got := strings.TrimSpace(read(t, filepath.Join(root, "out/count"))); got != "3" && got != "4" {
		t.Errorf("the copy held %s files; a copy of the whole checkout holds over 300", got)
	}
}

// What the command writes under a hidden directory or into a hidden file is dropped, and it finds
// them present and empty, even where the step declares a path in them.
func TestRun_AWriteToAHiddenPathIsDropped(t *testing.T) {
	root, _ := checkout(t, map[string]string{".kton/local/secret": "s\n", "cockpit.config.json": "{}\n"})
	run(t, step(root, `test -d .kton && test -d .git && echo present > out/n; ls -A .kton | wc -l >> out/n; wc -c < cockpit.config.json >> out/n; `+
		`echo x > .kton/planted; mkdir -p .git/hooks && echo y > .git/hooks/pre-commit; echo z > cockpit.config.json`,
		"out/", ".kton/local/secret", "cockpit.config.json"))
	if got := strings.Fields(read(t, filepath.Join(root, "out/n"))); !slices.Equal(got, []string{"present", "0", "0"}) {
		t.Errorf("the hidden paths were not empty: %v", got)
	}
	for _, p := range []string{".kton/planted", ".git/hooks/pre-commit"} {
		if _, err := os.Stat(filepath.Join(root, p)); err == nil {
			t.Errorf("%s reached the checkout", p)
		}
	}
	if got := read(t, filepath.Join(root, "cockpit.config.json")); got != "{}\n" {
		t.Errorf("the configuration was rewritten: %q", got)
	}
}

// A failed run copies nothing back, and the copy is gone either way.
func TestRun_AFailedRunCopiesNothingBack(t *testing.T) {
	root, tmp := checkout(t, map[string]string{"in/a.txt": "ada\n"})
	_, err := Executor{}.Run(context.Background(), step(root, "echo x > out/a; echo changed > in/a.txt; exit 3", "in/a.txt", "out/"))
	if err == nil || !strings.Contains(err.Error(), "host:test-box") {
		t.Fatalf("want the failure, naming where it ran: %v", err)
	}
	if _, serr := os.Stat(filepath.Join(root, "out/a")); serr == nil {
		t.Error("a failed run's output reached the checkout")
	}
	if got := read(t, filepath.Join(root, "in/a.txt")); got != "ada\n" {
		t.Errorf("a failed run's edit reached the checkout: %q", got)
	}
	run(t, step(root, "true", "in/a.txt"))
	if left, _ := os.ReadDir(tmp); len(left) != 0 {
		t.Errorf("the copies were left behind: %v", left)
	}
}

// What host cannot do as asked is refused before anything runs.
func TestRun_RefusesWhatItCannotDo(t *testing.T) {
	root, _ := checkout(t, nil)
	marker := filepath.Join(t.TempDir(), "ran")
	cmd := "touch " + marker
	for name, s := range map[string]executor.Step{
		"an image": func() executor.Step {
			s := step(root, cmd)
			s.Image = "oci://x@sha256:" + strings.Repeat("a", 64)
			return s
		}(),
		"network off": func() executor.Step { s := step(root, cmd); s.Network = false; return s }(),
		"a read-only": func() executor.Step {
			s := step(root, cmd)
			s.ReadOnly = []executor.Mount{{Host: "/etc/hosts", At: "/l"}}
			return s
		}(),
		"no name":        func() executor.Step { s := step(root, cmd); s.Options = json.RawMessage(`{"env":[]}`); return s }(),
		"a declared ../": step(root, cmd, "../x"),
	} {
		if _, err := (Executor{}).Run(context.Background(), s); err == nil {
			t.Errorf("%s: want refused", name)
		}
		if _, err := os.Stat(marker); err == nil {
			t.Fatalf("%s: the command ran", name)
		}
	}
	t.Setenv("TMPDIR", filepath.Join(root, "tmp"))
	if err := os.Mkdir(filepath.Join(root, "tmp"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := (Executor{}).Run(context.Background(), step(root, cmd)); err == nil || !strings.Contains(err.Error(), "inside the repository") {
		t.Errorf("a copy inside the checkout: want refused: %v", err)
	}
}

// The command gets PATH, HOME, LANG, TMPDIR and the named variables; nothing else of the cockpit's.
func TestRun_TheEnvironmentIsTheFourAndTheNamedOnes(t *testing.T) {
	root, _ := checkout(t, nil)
	t.Setenv("HOST_TEST_PASSED", "yes")
	t.Setenv("HOST_TEST_WITHHELD", "no")
	t.Setenv("LANG", "C.UTF-8")
	s := step(root, "env > out/env", "out/")
	s.Options = json.RawMessage(`{"name":"test-box","env":["HOST_TEST_PASSED","HOST_TEST_UNSET"]}`)
	run(t, s)
	env := read(t, filepath.Join(root, "out/env"))
	for _, want := range []string{"HOST_TEST_PASSED=yes", "LANG=C.UTF-8", "PATH=", "HOME=", "TMPDIR="} {
		if !strings.Contains(env, want) {
			t.Errorf("missing %s in\n%s", want, env)
		}
	}
	if strings.Contains(env, "HOST_TEST_WITHHELD") || strings.Contains(env, "HOST_TEST_UNSET") {
		t.Errorf("a variable not named reached the command:\n%s", env)
	}
}

// A declared link into a hidden path, relative or by the checkout's absolute path, is copied as a
// link and resolves to the emptied path: the command reading through it sees nothing.
func TestRun_ALinkIntoAHiddenPathSeesTheEmptiedPath(t *testing.T) {
	root, _ := checkout(t, map[string]string{".kton/local/secret.txt": "secret\n", ".git/config": "[core]\n"})
	for name, target := range map[string]string{"cfg": ".kton/local", "g": ".git", "abs": filepath.Join(root, ".kton", "local")} {
		if err := os.Symlink(target, filepath.Join(root, name)); err != nil {
			t.Fatal(err)
		}
	}
	run(t, step(root, `cat cfg/secret.txt g/config abs/secret.txt > out/seen 2>/dev/null; ls -A cfg g abs >> out/seen; true`,
		"cfg", "g", "abs", "out/"))
	if got := read(t, filepath.Join(root, "out/seen")); strings.Contains(got, "secret") || strings.Contains(got, "core") {
		t.Errorf("a link reached the hidden content: %q", got)
	}
	if fi, err := os.Lstat(filepath.Join(root, "cfg")); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Errorf("the checkout's link was replaced: %v", err)
	}
}

// A link the command makes comes back as a link, wherever it points, and nothing is written through
// a link on the way back: into a hidden path or outside the checkout.
func TestRun_LinksComeBackAsLinksAndNothingIsWrittenThroughOne(t *testing.T) {
	root, _ := checkout(t, map[string]string{".kton/local/keep": "k\n"})
	outside := t.TempDir()
	run(t, step(root, "ln -s "+outside+" out/escape && ln -s ../.kton/local out/inhidden", "out/"))
	for name, want := range map[string]string{"out/escape": outside, "out/inhidden": "../.kton/local"} {
		got, err := os.Readlink(filepath.Join(root, name))
		if err != nil || got != want {
			t.Errorf("%s: %q %v, want a link to %s", name, got, err, want)
		}
	}
	if left, _ := os.ReadDir(outside); len(left) != 0 {
		t.Errorf("something was written outside: %v", left)
	}
	if left, _ := os.ReadDir(filepath.Join(root, ".kton/local")); len(left) != 1 {
		t.Errorf("something was written into the hidden path: %v", left)
	}

	// A link in the checkout the step did not declare is not in the copy; a directory the command makes
	// there is not written back through it.
	for name, target := range map[string]string{"d": outside, "h": ".kton/local"} {
		if err := os.Symlink(target, filepath.Join(root, name)); err != nil {
			t.Fatal(err)
		}
		_, err := Executor{}.Run(context.Background(), step(root, "mkdir "+name+" && echo x > "+name+"/f"))
		if err == nil {
			t.Errorf("%s: want the copy-back refused at the link", name)
		}
	}
	if left, _ := os.ReadDir(outside); len(left) != 0 {
		t.Errorf("something was written through a link outside: %v", left)
	}
	if _, err := os.Stat(filepath.Join(root, ".kton/local/f")); err == nil {
		t.Error("something was written through a link into the hidden path")
	}
}

// A link to a hidden FILE is copied as a link, never followed: following it would bring the hidden file's
// content into the copy under the link's name (kton-review N1 on #496).
func TestRun_ALinkToAHiddenFileIsNotFollowed(t *testing.T) {
	root, _ := checkout(t, map[string]string{".kton/local/secret.txt": "secret\n", "cockpit.config.json": "{\"k\":1}\n"})
	for name, target := range map[string]string{"key": ".kton/local/secret.txt", "conf": "cockpit.config.json"} {
		if err := os.Symlink(target, filepath.Join(root, name)); err != nil {
			t.Fatal(err)
		}
	}
	run(t, step(root, `cat key conf > out/seen 2>/dev/null; true`, "key", "conf", "out/"))
	if got := read(t, filepath.Join(root, "out/seen")); strings.Contains(got, "secret") || strings.Contains(got, "\"k\"") {
		t.Errorf("a link to a hidden file was followed: %q", got)
	}
}

// An absolute link that names the checkout by another spelling (a symlinked parent) is retargeted into the
// copy as well, so a link to a hidden path still sees the emptied one (kton-review on #496).
func TestRun_AnAbsoluteLinkThroughAnotherSpellingIsRetargeted(t *testing.T) {
	root, _ := checkout(t, map[string]string{".kton/local/secret.txt": "secret\n"})
	alias := filepath.Join(t.TempDir(), "alias")
	if err := os.Symlink(root, alias); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(alias, ".kton/local/secret.txt"), filepath.Join(root, "key")); err != nil {
		t.Fatal(err)
	}
	run(t, step(root, `cat key > out/seen 2>/dev/null; true`, "key", "out/"))
	if got := read(t, filepath.Join(root, "out/seen")); strings.Contains(got, "secret") {
		t.Errorf("an absolute link through another spelling reached the hidden file: %q", got)
	}
}
