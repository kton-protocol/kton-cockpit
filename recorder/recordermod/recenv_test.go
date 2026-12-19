package recordermod

import (
	"bytes"
	"context"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// envLayout is a prefix with a stand-in shim (a file; the dynamic loader skips it, saying so on stderr) and a
// cache, both under folders whose names hold a space and a quote.
func envLayout(t *testing.T) (prefix, cache string, l recLayout) {
	t.Helper()
	prefix = filepath.Join(t.TempDir(), "it's a pre fix")
	cache = filepath.Join(t.TempDir(), "ca che")
	l = layoutOf(prefix, cache)
	put(t, l.shim, "not a library")
	return prefix, cache, l
}

// evalIn runs sh with environ, evaluates lines and answers the environment sh then has (env's output).
func evalIn(t *testing.T, environ []string, lines string) map[string]string {
	t.Helper()
	cmd := exec.Command("/bin/sh", "-c", `eval "$1"; exec /usr/bin/env`, "sh", lines)
	cmd.Env = environ
	out, err := cmd.Output() // stdout only: the stand-in shim makes the loader complain on stderr
	if err != nil {
		t.Fatalf("eval: %v\n%s", err, lines)
	}
	m := map[string]string{}
	for _, l := range strings.Split(strings.TrimSuffix(string(out), "\n"), "\n") {
		k, v, _ := strings.Cut(l, "=")
		switch k {
		case "_", "PWD", "OLDPWD", "SHLVL":
			continue
		}
		m[k] = v
	}
	return m
}

func environOf(m map[string]string) []string {
	var out []string
	for _, k := range slices.Sorted(maps.Keys(m)) {
		out = append(out, k+"="+m[k])
	}
	return out
}

// recorder env prints only export lines, one per variable, each value quoted for sh: evaluated by sh, paths with
// a space and a quote come out as they are.
func TestRecorderEnvPrintsOnlyExports(t *testing.T) {
	prefix, cache, l := envLayout(t)
	t.Setenv("XDG_CACHE_HOME", cache)
	t.Setenv("LD_PRELOAD", "")
	t.Setenv("PATH", "/usr/bin:/bin")
	out := capture(t, func() error { return cmdEnv(context.Background(), []string{"--prefix", prefix}) })
	line := regexp.MustCompile(`^export [A-Z_]+='([^']|'\\'')*'$`)
	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	if len(lines) != 6 {
		t.Fatalf("%d lines:\n%s", len(lines), out)
	}
	for _, s := range lines {
		if !line.MatchString(s) {
			t.Errorf("not an export line: %q", s)
		}
	}
	got := evalIn(t, []string{"PATH=/usr/bin:/bin", "HOME=" + t.TempDir()}, out)
	k := filepath.Join(cache, "kton-cockpit")
	for name, want := range map[string]string{
		"KTON_TRACE_LOG":  filepath.Join(k, "trace", "shell-%p.tsv"),
		"KTON_TRACE_HASH": "@" + filepath.Join(k, "watched"),
		"R_PROFILE_USER":  filepath.Join(prefix, "share", "kton", "r", "Rprofile-kton.R"),
		"KTON_R_HOME":     filepath.Join(prefix, "share", "kton", "r"),
		"LD_PRELOAD":      l.shim,
		"PATH":            filepath.Join(prefix, "bin") + ":/usr/bin:/bin",
	} {
		if got[name] != want {
			t.Errorf("%s=%q, want %q", name, got[name], want)
		}
	}
	if st, err := os.Stat(filepath.Join(k, "trace")); err != nil || !st.IsDir() {
		t.Errorf("no trace folder: %v", err)
	}
}

// Evaluating recorder env in a shell that evaluated it already changes nothing: the shim and bin stay once.
func TestRecorderEnvTwiceChangesNothing(t *testing.T) {
	_, _, l := envLayout(t)
	vars := l.vars("shell-%p.tsv")
	env0 := []string{"PATH=/usr/bin:/bin", "HOME=" + t.TempDir()}
	lines1 := envLines(env0, vars)
	env1 := evalIn(t, env0, lines1)
	lines2 := envLines(environOf(env1), vars)
	env2 := evalIn(t, environOf(env1), lines2)
	if lines1 != lines2 {
		t.Errorf("the second time printed other lines:\n%s\n---\n%s", lines1, lines2)
	}
	if !maps.Equal(env1, env2) {
		t.Errorf("the second evaluation changed the environment:\n%v\n%v", env1, env2)
	}
	if n := strings.Count(env2["PATH"], l.bin); n != 1 || strings.Count(env2["LD_PRELOAD"], l.shim) != 1 {
		t.Errorf("PATH %q LD_PRELOAD %q", env2["PATH"], env2["LD_PRELOAD"])
	}
}

// A library the person preloads stays, after the shim; a ktontrace shim preloaded already (another install's)
// is not added to.
func TestRecorderEnvKeepsForeignLDPreload(t *testing.T) {
	_, _, l := envLayout(t)
	vars := l.vars("shell-%p.tsv")
	got := evalIn(t, []string{"PATH=/usr/bin:/bin"}, envLines([]string{"LD_PRELOAD=/opt/x/libother.so"}, vars))
	if got["LD_PRELOAD"] != l.shim+":/opt/x/libother.so" {
		t.Errorf("LD_PRELOAD %q", got["LD_PRELOAD"])
	}
	other := "/opt/y/libktontrace.so /opt/x/libother.so"
	if v := getenvIn(buildEnv([]string{"LD_PRELOAD=" + other}, vars, false), "LD_PRELOAD"); v != other {
		t.Errorf("a shim preloaded already: LD_PRELOAD %q", v)
	}
}

// cockpitEnv is an environment for the built cockpit: a home and cache of the test's own, the person's recorder
// variables left out, PATH as given.
func cockpitEnv(t *testing.T, cache, path string, more ...string) []string {
	t.Helper()
	var env []string
	for _, kv := range probeEnviron() {
		if k, _, _ := strings.Cut(kv, "="); k != "PATH" && k != "KTON_R" && k != "KTON_PREFIX" {
			env = append(env, kv)
		}
	}
	return append(env, append([]string{"HOME=" + t.TempDir(), "XDG_CACHE_HOME=" + cache, "PATH=" + path}, more...)...)
}

// A program started by recorder exec runs under the real shim (no shell in between) and its read is recorded,
// hashed, into the shell log in the trace folder ktonwatch follows.
func TestRecorderExecRecordsUnderShim(t *testing.T) {
	shim := realShim(t)
	cockpitBin := theCockpit(t)
	prefix, cache := t.TempDir(), t.TempDir() // no space: the dynamic loader splits LD_PRELOAD at spaces
	b, _ := os.ReadFile(shim)
	put(t, layoutOf(prefix, cache).shim, string(b))
	work, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(work, "in.txt"), "recorded\n")
	put(t, filepath.Join(cache, "kton-cockpit", "watched"), work+"\n") // what record on writes
	cmd := exec.Command(cockpitBin, "recorder", "exec", "--prefix", prefix, "--", "cat", "in.txt")
	cmd.Dir = work
	cmd.Env = cockpitEnv(t, cache, "/usr/bin:/bin")
	out, err := cmd.CombinedOutput()
	if err != nil || string(out) != "recorded\n" {
		t.Fatalf("recorder exec: %v\n%s", err, out)
	}
	logs, _ := filepath.Glob(filepath.Join(cache, "kton-cockpit", "trace", "shell-*.tsv"))
	var all strings.Builder
	read, shell := false, false
	for _, f := range logs {
		b, _ := os.ReadFile(f)
		all.Write(b)
		for _, l := range strings.Split(string(b), "\n") {
			c := strings.Split(l, "\t")
			if len(c) == 10 && c[3] == "open" && c[4] == "r" && c[5] == filepath.Join(work, "in.txt") && strings.HasPrefix(c[9], "sha256=") {
				read = true
			}
			if len(c) == 10 && c[3] == "exec" && regexp.MustCompile(`(^|/)(sh|bash|dash)'?( |$)`).MatchString(strings.Trim(c[9], "'")) {
				shell = true
			}
		}
	}
	if !read || shell {
		t.Fatalf("read recorded %v, a shell %v, in %v:\n%s", read, shell, logs, all.String())
	}
}

// fakeR puts a program named name in a folder of its own that says how it was started: its arguments, its pid
// and the recorder's variables.
func fakeR(t *testing.T, dir, name string) {
	t.Helper()
	put(t, filepath.Join(dir, name), "#!/bin/sh\necho \"prog="+name+"\"\necho \"args=$*\"\necho \"pid=$$\"\n"+
		"for v in R_PROFILE_USER KTON_R_HOME KTON_TRACE_HASH KTON_TRACE_LOG LD_PRELOAD; do eval \"echo $v=\\$$v\"; done\n")
	if err := os.Chmod(filepath.Join(dir, name), 0o755); err != nil {
		t.Fatal(err)
	}
}

// runR starts the built cockpit's recorder r with args and more variables; it answers what the stand-in R said,
// by name, its stderr, and the started process's pid.
func runR(t *testing.T, withShim bool, more []string, args ...string) (map[string]string, string, int, error) {
	t.Helper()
	cockpitBin := theCockpit(t)
	prefix, cache := filepath.Join(t.TempDir(), "pre fix"), t.TempDir()
	if withShim {
		put(t, layoutOf(prefix, cache).shim, "not a library")
	}
	bin := t.TempDir()
	fakeR(t, bin, "R")
	fakeR(t, bin, "radian")
	cmd := exec.Command(cockpitBin, append([]string{"recorder", "r", "--prefix", prefix}, args...)...)
	cmd.Env = cockpitEnv(t, cache, bin+":/usr/bin:/bin", more...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	err := cmd.Wait()
	said := map[string]string{"prefix": prefix, "cache": cache}
	for _, l := range strings.Split(stdout.String(), "\n") {
		if k, v, ok := strings.Cut(l, "="); ok {
			said[k] = v
		}
	}
	return said, stderr.String(), cmd.Process.Pid, err
}

// recorder r becomes R (the same process) with the arguments, R's profile and hooks, the shim, and the hash
// folders record on lists (R is recorded as every other program).
func TestRecorderRExecsRWithProfile(t *testing.T) {
	said, stderr, pid, err := runR(t, true, nil, "--", "--no-save", "-q")
	if err != nil {
		t.Fatalf("%v\n%s", err, stderr)
	}
	share := filepath.Join(said["prefix"], "share", "kton")
	k := filepath.Join(said["cache"], "kton-cockpit")
	for name, want := range map[string]string{
		"prog":            "R",
		"args":            "--no-save -q",
		"pid":             strconv.Itoa(pid),
		"R_PROFILE_USER":  filepath.Join(share, "r", "Rprofile-kton.R"),
		"KTON_R_HOME":     filepath.Join(share, "r"),
		"KTON_TRACE_HASH": "@" + filepath.Join(k, "watched"),
		"KTON_TRACE_LOG":  filepath.Join(k, "trace", "r-%p.tsv"),
		"LD_PRELOAD":      filepath.Join(said["prefix"], "lib", "kton", "libktontrace.so"),
	} {
		if said[name] != want {
			t.Errorf("%s=%q, want %q", name, said[name], want)
		}
	}
}

// KTON_R names the R to start (radian, say).
func TestRecorderRHonoursKTON_R(t *testing.T) {
	said, stderr, _, err := runR(t, true, []string{"KTON_R=radian"}, "--", "x")
	if err != nil || said["prog"] != "radian" || said["args"] != "x" {
		t.Fatalf("%v %v\n%s", err, said, stderr)
	}
}

// What the caller set is kept (the extension's reproduction sets KTON_TRACE_HASH to its folder); the shim is still
// put in front of a library the caller preloads.
func TestRecorderRKeepsGivenTraceHash(t *testing.T) {
	said, stderr, _, err := runR(t, true, []string{"KTON_TRACE_HASH=/given/dir", "R_PROFILE_USER=/given/Rprofile", "LD_PRELOAD=/opt/x/libother.so"})
	if err != nil {
		t.Fatalf("%v\n%s", err, stderr)
	}
	shim := filepath.Join(said["prefix"], "lib", "kton", "libktontrace.so")
	if said["KTON_TRACE_HASH"] != "/given/dir" || said["R_PROFILE_USER"] != "/given/Rprofile" || said["LD_PRELOAD"] != shim+":/opt/x/libother.so" {
		t.Fatalf("%v", said)
	}
}

// Without an installed shim recorder r starts nothing and says what to run; nothing is built here.
func TestRecorderRRefusesWithoutShim(t *testing.T) {
	said, stderr, _, err := runR(t, false, nil, "--", "--no-save")
	if err == nil || said["prog"] != "" || !strings.Contains(stderr, "run cockpit recorder install") {
		t.Fatalf("%v %v\n%s", err, said, stderr)
	}
}
