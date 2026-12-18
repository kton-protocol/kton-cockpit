// Package noscripts holds one rule: no script lives in this repository outside tests, examples and docs
// (MH 18.12.: "no scripts in the lane system. Untraceable helper scripts make it fragile; the cockpit does the
// work (Go first, then CLI/MCP)"). A script on a release's install or run path is work the cockpit should do;
// until it does, it is listed in allowed below with the reason it is still here, and the entry goes when the
// cockpit replaces it. An entry whose file is gone, or is no script any more, fails the test as well, so the
// list only shrinks.
//
// Stdlib only, and outside every module but the root's: the recorder is its own module (recorder/go.mod), so
// a test inside it would not see the root; this one reads the whole tree from the root, recorder/ included.
package noscripts

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"testing"
)

// exemptDirs: where scripts may live without a reason (tests, examples, docs, acceptance walkthroughs and CI).
var exemptDirs = []string{
	".github/",
	"acceptance/",
	"docs/",
	"examples/",
	"extension/test/",
	"recorder/demo/",
	"recorder/shimtest/",
	"uat/",
}

// allowed: the scripts outside those places that are still here, each with why and what replaces it.
// Nothing is added here: a new script is work the cockpit does, or it moves to a test, an example or the docs.
// A PR that deletes one of these files deletes its line in the same PR.
var allowed = map[string]string{
	// (A) install path, until the cockpit does it
	"recorder/build.sh":         "gcc + go build of shim and ktonwatch, by hand only since #877; `cockpit recorder install` builds the shim and ktonwatch is `cockpit ktonwatch`, so it goes",
	"recorder/positron/pack.py": "packs the recorder VSIX (ci.yml, release.yml); goes with a Go packer (cmd/packvsix) or vsce",
	"recorder/r/kton-R":         "starts R under the shim; goes with `cockpit recorder r`",
	// (A) language hooks: they run inside R and Python, so they stay in those languages; embedded in the cockpit
	"recorder/r/Rprofile-kton.R":     "R hook, runs in the user's R; embedded (recorder/sources.go)",
	"recorder/r/kton-trace.R":        "R hook, runs in the user's R; embedded (recorder/sources.go)",
	"recorder/r/ktonrec/R/ktonrec.R": "R hook, runs in the user's R; embedded (recorder/sources.go)",
	"recorder/python/50-kton.py":     "IPython startup hook; embedded (recorder/sources.go)",
	"recorder/python/ktonrec.py":     "Python hook; embedded (recorder/sources.go)",
	"recorder/python/ktonpharmpy.py": "pharmpy hook; embedded (recorder/sources.go)",
	// (B) maintainer tooling outside .github
	"extension/scripts/vendor-kton-web.mjs": "build tooling of the npm-built extension (node is its toolchain already): re-vendors kton-web at a pinned commit and checks PIN.json, run only by a developer (node scripts/vendor-kton-web.mjs <kton-web checkout>; npm test imports its --check, extension/test/composition.test.ts); on no install or run path, the release carries the vendored files; ui-shell 18.12.",
	"recorder/shim/probe.sh":                "the L1 probe for ci.yml; moves under .github or into a Go test",
	"recorder/workgroup/pack.py":            "packs the retired workgroup extension; delete with it",
	// (C) a walkthrough in a package folder
	"recorder/workgroup/package/walkthrough.sh": "owner-wake walkthrough; moves to examples/ or acceptance/",
}

// Rule 1: a file run as a script by its name. .js and .ts are not counted: editor and webview code is run by
// the editor, and a node script outside a bundle uses .mjs, .cjs or a shebang.
var scriptExt = map[string]bool{
	".sh": true, ".bash": true, ".zsh": true, ".ksh": true, ".py": true, ".r": true, ".pl": true, ".rb": true,
	".ps1": true, ".psm1": true, ".bat": true, ".cmd": true, ".mjs": true, ".cjs": true,
}

// Rule 4: a command line in JSON that hands a string to a shell or an interpreter.
var (
	interpreters = map[string]bool{"sh": true, "bash": true, "dash": true, "zsh": true, "ksh": true,
		"python": true, "python3": true, "node": true, "Rscript": true, "R": true, "perl": true, "ruby": true,
		"pwsh": true, "powershell": true, "cmd": true, "cmd.exe": true}
	prose  = map[string]bool{"description": true, "markdownDescription": true, "$comment": true, "title": true}
	shellC = regexp.MustCompile(`(^|[\s/"'])(sh|bash|dash|zsh)\s+-[a-z]*c\b`)
)

// Rule 5: make and its friends.
var makeNames = map[string]bool{"Makefile": true, "GNUmakefile": true, "makefile": true, "justfile": true}

const refusal = "a script outside tests, examples and docs: %s; the cockpit does this work (a command or a flag), " +
	"or the file moves to a test, an example or the docs; until then, allowed in noscripts_test.go with the reason"

const staleGone = "allowed lists %s, which is no longer in the repository: remove its line from allowed in " +
	"internal/noscripts/noscripts_test.go (the PR that deletes a script deletes its line; if another PR deleted " +
	"the file first, the PR that lands second just deletes the line)"

const staleNoScript = "allowed lists %s, which is no script any more: remove its line from allowed in " +
	"internal/noscripts/noscripts_test.go"

const staleExempt = "allowed lists %s, which is under a place where scripts need no reason: remove its line from " +
	"allowed in internal/noscripts/noscripts_test.go"

func TestNoScripts_NoScriptOutsideTestsExamplesAndDocs(t *testing.T) {
	root := repoRoot(t)
	r, err := check(root, allowed)
	if err != nil {
		t.Fatal(err)
	}
	if r.files < 100 {
		t.Fatalf("read %d files under %s (%s); this check verified nothing", r.files, root, r.source)
	}
	report(t, r)
	t.Logf("%s: %d files read, %d scripts outside the exempt places, each in allowed",
		r.source, r.files, len(r.listed))
}

// report turns a result into test failures with the messages the rule names.
func report(t *testing.T, r result) {
	t.Helper()
	for _, f := range r.unlisted {
		t.Errorf(refusal, f)
	}
	for _, p := range r.gone {
		t.Errorf(staleGone, p)
	}
	for _, p := range r.noScript {
		t.Errorf(staleNoScript, p)
	}
	for _, p := range r.exempt {
		t.Errorf(staleExempt, p)
	}
}

type result struct {
	source   string   // "git ls-files" or "directory walk"
	files    int      // files read
	listed   []string // scripts that allowed names
	unlisted []string // scripts it does not name, each "path (why)"
	gone     []string // allowed entries with no file
	noScript []string // allowed entries whose file is no script
	exempt   []string // allowed entries in an exempt place
}

// file is one path relative to the root, slash-separated, and whether it is executable.
type file struct {
	path string
	exec bool
}

// check applies the rule to the tree at root with the given allowlist.
func check(root string, allowed map[string]string) (result, error) {
	files, source, err := listFiles(root)
	if err != nil {
		return result{}, err
	}
	r := result{source: source, files: len(files)}
	present := map[string]bool{}
	scripts := map[string]bool{}
	for _, f := range files {
		present[f.path] = true
		why := scriptWhy(root, f)
		if why == "" {
			continue
		}
		scripts[f.path] = true
		if exemptPath(f.path) {
			continue
		}
		if _, ok := allowed[f.path]; ok {
			r.listed = append(r.listed, f.path)
			continue
		}
		r.unlisted = append(r.unlisted, f.path+" ("+why+")")
	}
	for p := range allowed {
		switch {
		case !present[p]:
			r.gone = append(r.gone, p)
		case exemptPath(p):
			r.exempt = append(r.exempt, p)
		case !scripts[p]:
			r.noScript = append(r.noScript, p)
		}
	}
	for _, s := range [][]string{r.listed, r.unlisted, r.gone, r.noScript, r.exempt} {
		sort.Strings(s)
	}
	return r, nil
}

// listFiles reads the files of the tree: from the git index when root is the top of a git work tree (what CI
// checks out, with the mode git records, 100755), otherwise by walking the directory, with the file system's
// executable bit. The walk skips what git would not hold: .git, node_modules, vendor, bin and .work.
func listFiles(root string) ([]file, string, error) {
	if files, ok := gitFiles(root); ok {
		return files, "git ls-files", nil
	}
	var files []file
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			switch d.Name() {
			case ".git", "node_modules", "vendor", "bin", ".work":
				if p != root {
					return filepath.SkipDir
				}
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		files = append(files, file{path: filepath.ToSlash(rel), exec: info.Mode().Perm()&0o111 != 0})
		return nil
	})
	return files, "directory walk", err
}

// gitFiles lists the index when git is installed and root is the top of a work tree.
func gitFiles(root string) ([]file, bool) {
	if _, err := exec.LookPath("git"); err != nil {
		return nil, false
	}
	top, err := exec.Command("git", "-C", root, "rev-parse", "--show-toplevel").Output()
	if err != nil || !sameDir(strings.TrimSpace(string(top)), root) {
		return nil, false
	}
	out, err := exec.Command("git", "-C", root, "ls-files", "-s", "-z").Output()
	if err != nil {
		return nil, false
	}
	var files []file
	for _, rec := range bytes.Split(out, []byte{0}) {
		if len(rec) == 0 {
			continue
		}
		meta, p, _ := strings.Cut(string(rec), "\t")
		mode := strings.Fields(meta)[0]
		if mode == "160000" { // a submodule is another repository
			continue
		}
		files = append(files, file{path: p, exec: mode == "100755"})
	}
	return files, true
}

func sameDir(a, b string) bool {
	ia, err1 := os.Stat(a)
	ib, err2 := os.Stat(b)
	return err1 == nil && err2 == nil && os.SameFile(ia, ib)
}

// exemptPath: tests, examples, docs and CI; a test/, tests/ or testdata/ folder anywhere; and, by name, only the
// files a test runner picks up (*_test.go, test_*.py, *.test.js|ts|mjs|cjs). Any other script needs an exempt
// place: a name alone exempts nothing, or recorder/test_install.sh would pass as a test.
func exemptPath(p string) bool {
	for _, d := range exemptDirs {
		if strings.HasPrefix(p, d) {
			return true
		}
	}
	for _, d := range []string{"/test/", "/tests/", "/testdata/"} {
		if strings.Contains("/"+p, d) {
			return true
		}
	}
	b := path.Base(p)
	if strings.HasSuffix(b, "_test.go") || (strings.HasPrefix(b, "test_") && strings.HasSuffix(b, ".py")) {
		return true
	}
	for _, e := range []string{".test.js", ".test.ts", ".test.mjs", ".test.cjs"} {
		if strings.HasSuffix(b, e) {
			return true
		}
	}
	return false
}

// scriptWhy says which of the rules 1-5 makes f a script, or "" when none does.
func scriptWhy(root string, f file) string {
	base := path.Base(f.path)
	ext := strings.ToLower(path.Ext(f.path))
	if scriptExt[ext] { // rule 1
		return "extension " + ext
	}
	if makeNames[base] || ext == ".mk" { // rule 5
		return "make targets"
	}
	b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(f.path)))
	if err != nil {
		return ""
	}
	if bytes.HasPrefix(b, []byte("#!")) { // rule 2
		line, _, _ := bytes.Cut(b, []byte("\n"))
		return "shebang " + strings.TrimSpace(string(line))
	}
	if f.exec && !isBinary(b) { // rule 3
		return "executable bit on a text file"
	}
	if ext == ".json" && base != "package-lock.json" { // rule 4
		var v any
		if json.Unmarshal(b, &v) == nil {
			if w := inlineCommand(v); w != "" {
				return "inline command " + w
			}
		}
	}
	return ""
}

// inlineCommand finds an argv whose program is a shell or an interpreter, or a "sh -c" in any string outside
// the prose keys (a schema's words about a command are no command).
func inlineCommand(v any) string {
	switch x := v.(type) {
	case map[string]any:
		if a, ok := x["argv"].([]any); ok {
			if s := programOf(a); s != "" && interpreters[path.Base(s)] {
				return `argv ["` + s + `", ...]`
			}
		}
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			if prose[k] {
				continue
			}
			if w := inlineCommand(x[k]); w != "" {
				return w
			}
		}
	case []any:
		for _, e := range x {
			if w := inlineCommand(e); w != "" {
				return w
			}
		}
	case string:
		if m := shellC.FindString(x); m != "" {
			return strings.Trim(m, " \t\n/\"'") + " in a string"
		}
	}
	return ""
}

// wrappers run the program named after them, so an argv's program is the first element past them, their flags
// and NAME=value settings: ["/usr/bin/env", "python3", ...] runs python3, ["sudo", "bash", ...] runs bash.
var (
	wrappers = map[string]bool{"env": true, "sudo": true, "nice": true, "nohup": true, "exec": true, "command": true,
		"time": true}
	setting = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=`)
)

// programOf is the program an argv runs, or "" when it names none.
func programOf(argv []any) string {
	for _, e := range argv {
		s, ok := e.(string)
		if !ok {
			return ""
		}
		if wrappers[path.Base(s)] || strings.HasPrefix(s, "-") || setting.MatchString(s) {
			continue
		}
		return s
	}
	return ""
}

func isBinary(b []byte) bool { return bytes.IndexByte(b[:min(len(b), 8000)], 0) >= 0 }

// repoRoot is two directories above this file, so the test needs no git to find it.
func repoRoot(t *testing.T) string {
	t.Helper()
	_, f, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("could not locate this source file")
	}
	return filepath.Dir(filepath.Dir(filepath.Dir(f)))
}

// The rule run on a fixture tree: a clean tree passes (the negative control), and each of the rules 1-5 finds
// the one script added for it, with the reason it names.
func TestNoScripts_EachRuleFindsTheScriptAddedForIt(t *testing.T) {
	fixtureAllowed := map[string]string{"tools/keep.sh": "the fixture's one allowed script"}

	clean := fixture(t)
	r, err := check(clean, fixtureAllowed)
	if err != nil {
		t.Fatal(err)
	}
	if r.source != "directory walk" || r.files != len(baseFiles) {
		t.Fatalf("the clean fixture: read %d files by %s, want %d by directory walk", r.files, r.source, len(baseFiles))
	}
	if len(r.unlisted)+len(r.gone)+len(r.noScript)+len(r.exempt) != 0 || len(r.listed) != 1 {
		t.Fatalf("the clean fixture must pass with tools/keep.sh listed: %+v", r)
	}

	mutants := []struct {
		rule, path, body string
		mode             os.FileMode
		why              string
	}{
		{"1 extension", "tools/new.py", "print(1)\n", 0o644, "extension .py"},
		{"1 extension, upper case", "cmd/x/run.R", "1\n", 0o644, "extension .r"},
		{"1 extension, node", "extension/scripts/new.mjs", "1\n", 0o644, "extension .mjs"},
		{"2 shebang", "tools/runme", "#!/bin/sh\necho\n", 0o644, "shebang #!/bin/sh"},
		{"3 executable bit", "tools/plain", "echo hello\n", 0o755, "executable bit on a text file"},
		{"4 argv with a shell", "packages/x/host.json", `{"acts":{"a":{"argv":["sh","status.sh"]}}}`, 0o644, `inline command argv ["sh", ...]`},
		{"4 argv with an interpreter by path", "packages/x/src.json", `{"s":[{"argv":["/usr/bin/python3","-c","1"]}]}`, 0o644, `inline command argv ["/usr/bin/python3", ...]`},
		{"4 argv through env", "packages/x/envpy.json", `{"argv":["/usr/bin/env","python3","run.py"]}`, 0o644, `inline command argv ["python3", ...]`},
		{"4 argv through env with a setting", "packages/x/envsh.json", `{"argv":["env","-i","A=1","sh","-c","echo hi"]}`, 0o644, `inline command argv ["sh", ...]`},
		{"4 argv through sudo", "packages/x/sudo.json", `{"argv":["sudo","bash","x"]}`, 0o644, `inline command argv ["bash", ...]`},
		{"4 sh -c in a string", "packages/x/comp.json", `{"run":"bash -lc 'echo hi'"}`, 0o644, "inline command bash -lc in a string"},
		{"2 a test-like name is no exemption", "recorder/test_install.sh", "#!/bin/sh\n", 0o755, "extension .sh"},
		{"2 a .test. name is no exemption", "recorder/setup.test.sh", "#!/bin/sh\n", 0o755, "extension .sh"},
		{"2 test_ without .py is no exemption", "tools/test_run", "#!/bin/sh\n", 0o644, "shebang #!/bin/sh"},
		{"5 Makefile", "Makefile", "all:\n\techo\n", 0o644, "make targets"},
		{"5 justfile", "sub/justfile", "a:\n  echo\n", 0o644, "make targets"},
		{"5 .mk", "sub/rules.mk", "x := 1\n", 0o644, "make targets"},
	}
	for _, m := range mutants {
		t.Run(m.rule+" "+m.path, func(t *testing.T) {
			root := fixture(t)
			write(t, root, m.path, m.body, m.mode)
			r, err := check(root, fixtureAllowed)
			if err != nil {
				t.Fatal(err)
			}
			want := m.path + " (" + m.why + ")"
			if len(r.unlisted) != 1 || r.unlisted[0] != want {
				t.Fatalf("rule %s: found %q, want exactly [%q]", m.rule, r.unlisted, want)
			}
			if len(r.gone)+len(r.noScript)+len(r.exempt) != 0 {
				t.Fatalf("rule %s: a stale entry besides: %+v", m.rule, r)
			}
		})
	}

	// The same files in an exempt place, or as a test, are no finding.
	t.Run("exempt places", func(t *testing.T) {
		root := fixture(t)
		for _, p := range []string{"examples/new/run.sh", "docs/build.py", "acceptance/a/lauf.sh", ".github/x/images.sh",
			"uat/new.sh", "extension/test/e2e/seed.sh", "recorder/demo/new.py", "recorder/shimtest/x.py",
			"cockpit/x/testdata/fake.py", "recorder/python/test_new.py", "recorder/positron/new.test.mjs",
			"cockpit/x/test/run.sh", "recorder/tests/helper.sh"} {
			write(t, root, p, "#!/bin/sh\n", 0o755)
		}
		r, err := check(root, fixtureAllowed)
		if err != nil {
			t.Fatal(err)
		}
		if len(r.unlisted) != 0 {
			t.Fatalf("scripts in exempt places were found: %q", r.unlisted)
		}
	})
}

// The list only shrinks: an entry whose file is gone, is no script, or sits where no reason is needed fails.
func TestNoScripts_AStaleEntryInTheListFails(t *testing.T) {
	root := fixture(t)
	r, err := check(root, map[string]string{
		"tools/keep.sh":      "still a script",
		"tools/gone.sh":      "deleted by a PR",
		"README.md":          "no script",
		"examples/ex/run.sh": "exempt anyway",
	})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(r.gone, ",") != "tools/gone.sh" || strings.Join(r.noScript, ",") != "README.md" ||
		strings.Join(r.exempt, ",") != "examples/ex/run.sh" || strings.Join(r.listed, ",") != "tools/keep.sh" {
		t.Fatalf("stale entries: gone %q, no script %q, exempt %q, listed %q", r.gone, r.noScript, r.exempt, r.listed)
	}
	if len(r.unlisted) != 0 {
		t.Fatalf("unlisted %q", r.unlisted)
	}
}

// In a git work tree the index decides, as in CI: its mode, not the disk's, and only the files it holds.
func TestNoScripts_InAGitTreeTheIndexDecides(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Fatal("git is not installed; this test reads a git index")
	}
	root := fixture(t)
	write(t, root, "tools/plain", "echo hello\n", 0o644)
	write(t, root, "tools/untracked.sh", "echo\n", 0o644)
	for _, args := range [][]string{
		{"init", "-q"},
		{"add", "--", "."},
		{"rm", "-q", "--cached", "--", "tools/untracked.sh"},
		{"update-index", "--chmod=+x", "--", "tools/plain"},
	} {
		if out, err := exec.Command("git", append([]string{"-C", root}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	r, err := check(root, map[string]string{"tools/keep.sh": "listed"})
	if err != nil {
		t.Fatal(err)
	}
	if r.source != "git ls-files" || r.files != len(baseFiles)+1 {
		t.Fatalf("read %d files by %s, want %d by git ls-files", r.files, r.source, len(baseFiles)+1)
	}
	want := "tools/plain (executable bit on a text file)"
	if len(r.unlisted) != 1 || r.unlisted[0] != want {
		t.Fatalf("found %q, want exactly [%q] (the index's 100755, not the disk's 0644; the untracked script unseen)",
			r.unlisted, want)
	}
}

// baseFiles: a tree with no finding when tools/keep.sh is allowed. It holds what must NOT count: a binary with
// the executable bit, a schema whose description says "sh -c", an argv whose program is no interpreter, a
// package-lock.json, .js and .ts, Go, and scripts in exempt places.
var baseFiles = map[string]struct {
	body string
	mode os.FileMode
}{
	"README.md":                      {"# fixture\nrun `sh -c x`\n", 0o644},
	"go.mod":                         {"module fixture\n", 0o644},
	"cmd/x/main.go":                  {"package main\n", 0o644},
	"cmd/x/main_test.go":             {"package main\n", 0o644},
	"bin-tool":                       {"\x7fELF\x00\x00\x01", 0o755},
	"schema.json":                    {`{"properties":{"executor":{"description":"runs sh -c on the host","title":"bash -c"}}}`, 0o644},
	"packages/p/host.json":           {`{"acts":{"a":{"argv":["/usr/local/bin/cockpit","session","list"]}}}`, 0o644},
	"extension/package-lock.json":    {`{"x":"sh -c y"}`, 0o644},
	"extension/src/extension.ts":     {"spawn('/bin/sh')\n", 0o644},
	"recorder/positron/extension.js": {"require('child_process')\n", 0o644},
	"examples/ex/run.sh":             {"#!/bin/sh\n", 0o755},
	"tools/keep.sh":                  {"#!/bin/sh\n", 0o755},
}

func fixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	for p, f := range baseFiles {
		write(t, root, p, f.body, f.mode)
	}
	return root
}

func write(t *testing.T, root, p, body string, mode os.FileMode) {
	t.Helper()
	full := filepath.Join(root, filepath.FromSlash(p))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(body), mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(full, mode); err != nil { // the umask does not decide the fixture's bits
		t.Fatal(err)
	}
}
