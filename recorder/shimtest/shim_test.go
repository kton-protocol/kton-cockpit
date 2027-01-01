// Tests for libktontrace.so: each builds the shim and a small helper with gcc, runs one
// scenario with the shim preloaded, and checks the event log. Like the rest of the suite these
// do not skip: without gcc they fail, because a shim that is not built is not tested.
package shim_test

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/kton-protocol/kton-cockpit/recorder/watch"
)

// lastLog is the log of the latest run, for a test that reads it with the watcher.
var lastLog string

type event struct {
	pid, op, mode, path, extra string
}

func (e event) kv(k string) string {
	for _, f := range strings.Split(e.extra, ";") {
		if v, ok := strings.CutPrefix(f, k+"="); ok {
			return v
		}
	}
	return ""
}

func sum(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

var built struct{ dir, lib, ops string }

func build(t *testing.T) {
	t.Helper()
	if built.lib != "" {
		return
	}
	dir, err := os.MkdirTemp("", "ktontrace-test-")
	if err != nil {
		t.Fatal(err)
	}
	built.dir = dir
	built.lib = filepath.Join(dir, "libktontrace.so")
	built.ops = filepath.Join(dir, "ops")
	for _, c := range [][]string{
		{"gcc", "-shared", "-fPIC", "-O2", "-Wall", "-Wno-format-truncation", "-o", built.lib, "../shim/ktontrace.c", "-ldl"},
		{"gcc", "-O2", "-o", built.ops, "testdata/ops.c"},
	} {
		if out, err := exec.Command(c[0], c[1:]...).CombinedOutput(); err != nil {
			built.lib = ""
			t.Fatalf("%v: %v\n%s", c, err, out)
		}
	}
}

// run executes argv inside a fresh project dir with the shim preloaded and returns the events.
func run(t *testing.T, setup func(proj string), argv ...string) (string, []event) {
	t.Helper()
	build(t)
	proj, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if setup != nil {
		setup(proj)
	}
	logf := filepath.Join(t.TempDir(), "trace.tsv")
	lastLog = logf
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Dir = proj
	cmd.Env = append(os.Environ(), "LD_PRELOAD="+built.lib, "KTON_TRACE_LOG="+logf, "KTON_TRACE_HASH="+proj)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %v\n%s", argv, err, out)
	}
	b, err := os.ReadFile(logf)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimRight(string(b), "\n"), "\n")
	if lines[0] != "#ktontrace v3\thash="+proj {
		t.Fatalf("first line %q, want the format header naming the project", lines[0])
	}
	var evs []event
	for _, l := range lines[1:] {
		f := strings.SplitN(l, "\t", 10)
		if len(f) != 10 {
			t.Fatalf("malformed line %q", l)
		}
		evs = append(evs, event{pid: f[1], op: f[3], mode: f[4], path: f[5], extra: f[9]})
	}
	return proj, evs
}

func find(evs []event, op, path string) []event {
	var out []event
	for _, e := range evs {
		if e.op == op && e.path == path {
			out = append(out, e)
		}
	}
	return out
}

func write(t *testing.T, p, s string) {
	t.Helper()
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestShim_ReadIsHashedWhenOpened(t *testing.T) {
	proj, evs := run(t, func(p string) { write(t, filepath.Join(p, "in.csv"), "a,b\n1,2\n") }, opsPath(t), "read", "in.csv")
	o := find(evs, "open", filepath.Join(proj, "in.csv"))
	if len(o) != 1 || o[0].mode != "r" || o[0].kv("sha256") != sum("a,b\n1,2\n") {
		t.Fatalf("open of in.csv: %+v", o)
	}
}

// Review S1: a same-size rewrite that keeps the mtime used to hit the read's hash cache, and
// closew reported the old content.
func TestShim_ASameSizeRewriteIsHashedAfresh(t *testing.T) {
	proj, evs := run(t, func(p string) {
		f := filepath.Join(p, "data.csv")
		write(t, f, "aaaa")
		old := time.Now().Add(-time.Hour)
		if err := os.Chtimes(f, old, old); err != nil {
			t.Fatal(err)
		}
	}, opsPath(t), "read", "data.csv", "rewritekeep", "data.csv", "bbbb")
	p := filepath.Join(proj, "data.csv")
	if o := find(evs, "open", p); len(o) < 1 || o[0].kv("sha256") != sum("aaaa") {
		t.Fatalf("open of data.csv: %+v", o)
	}
	if c := find(evs, "closew", p); len(c) != 1 || c[0].kv("sha256") != sum("bbbb") {
		t.Fatalf("closew must name the bytes written, not the cached read: %+v", c)
	}
}

// Review S2: a tab in a path used to become a space and name another file.
func TestShim_ATabInAPathIsEscaped(t *testing.T) {
	proj, evs := run(t, nil, opsPath(t), "write", "a\tb", "x")
	if c := find(evs, "closew", filepath.Join(proj, `a\tb`)); len(c) != 1 || c[0].kv("sha256") != sum("x") {
		t.Fatalf("closew of a<TAB>b, written as a\\tb: %+v", evs)
	}
}

func TestShim_ANewFileIsMarkedNewAndHashedAtClose(t *testing.T) {
	proj, evs := run(t, nil, opsPath(t), "write", "out.csv", "x\n")
	p := filepath.Join(proj, "out.csv")
	o := find(evs, "open", p)
	if len(o) != 1 || o[0].kv("new") != "1" || o[0].kv("sha256") != "" {
		t.Fatalf("a created file must be marked new and not hashed as an input: %+v", o)
	}
	c := find(evs, "closew", p)
	if len(c) != 1 || c[0].kv("sha256") != sum("x\n") {
		t.Fatalf("closew: %+v", c)
	}
}

// Regression: pread on a write-only fd fails with EBADF, and closew used to vanish.
func TestShim_WriteOnlyFdIsStillHashedAtClose(t *testing.T) {
	proj, evs := run(t, nil, opsPath(t), "writeonly", "w.txt", "hello", "fopenw", "f.txt", "fopen")
	if c := find(evs, "closew", filepath.Join(proj, "w.txt")); len(c) != 1 || c[0].kv("sha256") != sum("hello") {
		t.Fatalf("closew w.txt: %+v", c)
	}
	if c := find(evs, "closew", filepath.Join(proj, "f.txt")); len(c) != 1 || c[0].kv("sha256") != sum("fopen") {
		t.Fatalf("closew f.txt: %+v", c)
	}
}

func TestShim_TruncatingAnExistingFileIsNotAnInput(t *testing.T) {
	proj, evs := run(t, func(p string) { write(t, filepath.Join(p, "t.txt"), "old") }, opsPath(t), "writeonly", "t.txt", "new")
	o := find(evs, "open", filepath.Join(proj, "t.txt"))
	if len(o) != 1 || o[0].kv("trunc") != "1" || o[0].kv("new") != "" {
		t.Fatalf("open: %+v", o)
	}
}

// The last close of a dup'd fd reports the content; the first close happened before the write.
func TestShim_DupKeepsTracking(t *testing.T) {
	proj, evs := run(t, nil, opsPath(t), "dupwrite", "d.txt", "via dup")
	c := find(evs, "closew", filepath.Join(proj, "d.txt"))
	if len(c) == 0 || c[len(c)-1].kv("sha256") != sum("via dup") {
		t.Fatalf("closew d.txt: %+v", c)
	}
}

// A shell's `> file`: the shell opens and closes the file empty, the program it starts writes
// into its stdout and never closes it. The exiting child reports the final content.
func TestShim_ShellRedirectReportsFinalContent(t *testing.T) {
	proj, evs := run(t, func(p string) { write(t, filepath.Join(p, "in.txt"), "line\n") }, "/bin/sh", "-c", "cat in.txt > out.txt")
	p := filepath.Join(proj, "out.txt")
	if inh := find(evs, "inherit", p); len(inh) != 1 {
		t.Fatalf("cat should report the inherited write fd: %+v", inh)
	}
	c := find(evs, "closew", p)
	if len(c) == 0 || c[len(c)-1].kv("sha256") != sum("line\n") {
		t.Fatalf("the last closew must carry the final content: %+v", c)
	}
}

func TestShim_RenameAndUnlinkUseCanonicalPaths(t *testing.T) {
	proj, evs := run(t, func(p string) {
		if err := os.Mkdir(filepath.Join(p, "real"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink("real", filepath.Join(p, "link")); err != nil {
			t.Fatal(err)
		}
		write(t, filepath.Join(p, "real", "a.tmp"), "x")
		write(t, filepath.Join(p, "gone.txt"), "y")
	}, opsPath(t), "rename", "link/a.tmp", "link/a.txt", "unlink", "gone.txt")
	r := find(evs, "rename", filepath.Join(proj, "real", "a.txt"))
	if len(r) != 1 || r[0].extra != filepath.Join(proj, "real", "a.tmp") {
		t.Fatalf("rename through a symlinked dir must log resolved paths: %+v", evs)
	}
	if u := find(evs, "unlink", filepath.Join(proj, "gone.txt")); len(u) != 1 {
		t.Fatalf("unlink: %+v", evs)
	}
}

func TestShim_AMissingInputIsLoggedAsOpenfail(t *testing.T) {
	proj, evs := run(t, nil, opsPath(t), "openfail", "missing.csv")
	if f := find(evs, "openfail", filepath.Join(proj, "missing.csv")); len(f) != 1 || f[0].kv("errno") != "2" {
		t.Fatalf("openfail: %+v", evs)
	}
}

func TestShim_LoopbackIsClassified(t *testing.T) {
	_, evs := run(t, nil, opsPath(t), "connect", "9")
	for _, e := range evs {
		if e.op == "connect" && strings.HasPrefix(e.path, "inet:127.0.0.1:") {
			if e.kv("class") != "loopback" {
				t.Fatalf("class: %+v", e)
			}
			return
		}
	}
	t.Fatalf("no connect event: %+v", evs)
}

// A statically linked program never loads the shim; the spawn line is all that is left of it.
func TestShim_SpawnIsLoggedEvenForAStaticProgram(t *testing.T) {
	build(t)
	static := filepath.Join(built.dir, "static")
	if out, err := exec.Command("gcc", "-static", "-O2", "-o", static, "testdata/ops.c").CombinedOutput(); err != nil {
		t.Fatalf("gcc -static: %v\n%s", err, out)
	}
	_, evs := run(t, nil, "/bin/sh", "-c", static+" read nothing")
	var spawnPid string
	for _, e := range evs {
		if e.op == "spawn" && e.path == static {
			spawnPid = e.pid
		}
		if spawnPid != "" && e.op == "exec" && e.pid == spawnPid {
			t.Fatalf("a static program cannot log its own exec: %+v", evs)
		}
	}
	if spawnPid == "" {
		t.Fatalf("no spawn for %s: %+v", static, evs)
	}
}

func opsPath(t *testing.T) string {
	build(t)
	return built.ops
}

// %p gives the first process its own log; its children write into the same one.
func TestShim_PidInLogNameIsExpandedOnce(t *testing.T) {
	build(t)
	dir := t.TempDir()
	cmd := exec.Command("/bin/sh", "-c", "cat /dev/null")
	cmd.Env = append(os.Environ(), "LD_PRELOAD="+built.lib, "KTON_TRACE_LOG="+filepath.Join(dir, "r-%p.tsv"), "KTON_TRACE_HASH="+dir)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	logs, _ := filepath.Glob(filepath.Join(dir, "r-*.tsv"))
	if len(logs) != 1 {
		t.Fatalf("want one log for sh and its child cat, got %v", logs)
	}
	b, _ := os.ReadFile(logs[0])
	if n := strings.Count(string(b), "\texec\t"); n != 2 {
		t.Fatalf("want sh and cat in the same log, %d exec lines:\n%s", n, b)
	}
}

// While PAUSED exists next to the log, the shim writes nothing (the switch in Positron).
func TestShim_PausedLogsNothing(t *testing.T) {
	build(t)
	dir := t.TempDir()
	logf := filepath.Join(dir, "trace.tsv")
	if err := os.WriteFile(filepath.Join(dir, "PAUSED"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(built.ops, "write", filepath.Join(dir, "x.txt"), "y")
	cmd.Env = append(os.Environ(), "LD_PRELOAD="+built.lib, "KTON_TRACE_LOG="+logf, "KTON_TRACE_HASH="+dir)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	b, _ := os.ReadFile(logf)
	if lines := strings.Split(strings.TrimSpace(string(b)), "\n"); len(lines) != 1 {
		t.Fatalf("only the header may be written while paused:\n%s", b)
	}
}

// Review R2 of #12: an argument with a space stays one argument in the exec line.
func TestShim_AnArgumentWithASpaceIsQuotedInTheExecLine(t *testing.T) {
	_, evs := run(t, nil, opsPath(t), "write", "run 1.lst", "x", "write", "it's", "y")
	for _, e := range evs {
		if e.op == "exec" {
			if e.mode != "q" {
				t.Fatalf("exec line in mode %q, want q (quoted)", e.mode)
			}
			// as logged: the v2 escaping doubles the backslash of '\''
			if !strings.HasSuffix(e.extra, ` write 'run 1.lst' x write 'it'\\''s' y`) {
				t.Fatalf("exec line %q", e.extra)
			}
			return
		}
	}
	t.Fatalf("no exec line: %+v", evs)
}

// The Python console's command boundaries (recorder/python/ktonrec.py): under the shim, each
// execution becomes a task with the files it touched, and the session says it is Python.
func TestShim_PythonConsoleCellsBecomeTasks(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("no python3")
	}
	py, _ := filepath.Abs("../python")
	fake, _ := filepath.Abs("testdata/ipython_fake.py")
	proj, _ := run(t, func(p string) { write(t, filepath.Join(p, "in.csv"), "a\n") }, "python3", "-I", "-B", fake, py)
	logs, _ := filepath.Glob(filepath.Join(filepath.Dir(lastLog), "*.tsv"))
	if len(logs) != 1 {
		t.Fatalf("logs %v", logs)
	}
	b, _ := os.ReadFile(logs[0])
	s := watch.NewSession("t", logs[0], &watch.Classifier{System: watch.DefaultSystem, Temp: watch.DefaultTemp})
	for _, l := range strings.Split(strings.TrimRight(string(b), "\n"), "\n") {
		s.Line(l)
	}
	if s.Language != "python" || s.Project != proj || len(s.Tasks) < 2 {
		t.Fatalf("session lang %q project %q tasks %d", s.Language, s.Project, len(s.Tasks))
	}
	t1, t2 := s.Tasks[0], s.Tasks[1]
	if t1.Expr != `%run -- "step1.py"` || len(t1.Inputs) != 1 || filepath.Base(t1.Inputs[0].Path) != "in.csv" ||
		len(t1.Outputs) != 1 || filepath.Base(t1.Outputs[0].Path) != "mid.csv" {
		t.Fatalf("cell 1: %q in %v out %v", t1.Expr, inPaths(t1.Inputs), outPaths(t1.Outputs))
	}
	if len(t2.Inputs) != 1 || filepath.Base(t2.Inputs[0].Path) != "mid.csv" || len(t2.Inputs[0].From) != 1 ||
		len(t2.Outputs) != 1 || filepath.Base(t2.Outputs[0].Path) != "out.csv" {
		t.Fatalf("cell 2: in %v out %v", inPaths(t2.Inputs), outPaths(t2.Outputs))
	}
}

func inPaths(xs []*watch.Input) (out []string) {
	for _, x := range xs {
		out = append(out, x.Path)
	}
	return out
}

func outPaths(xs []*watch.Output) (out []string) {
	for _, x := range xs {
		out = append(out, x.Path)
	}
	return out
}

// Review P2, P3, P5 of #15: the startup file starts the boundaries only under the shim, writes
// no bytecode of ktonrec while doing so, stays valid Python with a '"' or an emoji in the path,
// and a missing log costs the console nothing.
func TestShim_TheIPythonStartupFile(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("no python3")
	}
	startup, _ := filepath.Abs("../python/50-kton.py")
	fake, _ := filepath.Abs("testdata/startup_fake.py")
	inst := filepath.Join(t.TempDir(), `pre"fix🙂`, "python") // a quote and a non-BMP character in $PREFIX
	os.MkdirAll(inst, 0o755)
	src, _ := os.ReadFile("../python/ktonrec.py")
	os.WriteFile(filepath.Join(inst, "ktonrec.py"), src, 0o644)

	_, evs := run(t, nil, "python3", "-I", fake, startup, inst, "expect-start")
	var env, tasks int
	for _, e := range evs {
		switch e.op {
		case "ENV":
			env++
		case "TASK":
			tasks++
		}
	}
	if env != 1 || tasks != 1 {
		t.Fatalf("ENV %d TASK %d: one cell while the log was there, none while it was away", env, tasks)
	}
	if _, err := os.Stat(filepath.Join(inst, "__pycache__")); err == nil {
		t.Fatalf("ktonrec's bytecode was written at import")
	}
	cmd := exec.Command("python3", "-I", fake, startup, inst, "expect-nothing")
	cmd.Env = append(os.Environ(), "KTON_TRACE_LOG=", "LD_PRELOAD=")
	if out, err := cmd.CombinedOutput(); err != nil || len(out) > 0 {
		t.Fatalf("outside the shim it must do nothing and say nothing: %v %s", err, out)
	}
}

// After a reboot pids repeat: an old log with the same name stays the old session's, and the
// new process writes <pid>-2 (11.11.: a step was appended to an October session's log).
func TestShim_PidLogNameTakenGetsANewFile(t *testing.T) {
	build(t)
	dir := t.TempDir()
	b, err := os.ReadFile("/proc/sys/kernel/ns_last_pid")
	if err != nil {
		t.Skip("no ns_last_pid")
	}
	last, _ := strconv.Atoi(strings.TrimSpace(string(b)))
	for p := last + 1; p <= last+300; p++ {
		old := filepath.Join(dir, fmt.Sprintf("r-%d.tsv", p))
		if err := os.WriteFile(old, []byte("old\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		hour := time.Now().Add(-time.Hour) // an older process's log: last written before this one started
		if err := os.Chtimes(old, hour, hour); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command("/bin/sh", "-c", "cat /dev/null")
	cmd.Env = append(os.Environ(), "LD_PRELOAD="+built.lib, "KTON_TRACE_LOG="+filepath.Join(dir, "r-%p.tsv"), "KTON_TRACE_HASH="+dir)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	pid := cmd.ProcessState.Pid()
	if pid > last+300 {
		t.Skipf("pid %d past the prepared names", pid)
	}
	if old, _ := os.ReadFile(filepath.Join(dir, fmt.Sprintf("r-%d.tsv", pid))); string(old) != "old\n" {
		t.Fatalf("the old log was written to:\n%s", old)
	}
	nb, err := os.ReadFile(filepath.Join(dir, fmt.Sprintf("r-%d-2.tsv", pid)))
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(nb), "\texec\t"); n != 2 {
		t.Fatalf("want sh and cat in the new log, %d exec lines:\n%s", n, nb)
	}
}

// bash hands %p on unexpanded and runs its last command by exec, keeping its pid: the shim
// starts again in the same process and must continue its own log, not open <pid>-2.
func TestShim_ExecChainKeepsOneLog(t *testing.T) {
	build(t)
	dir := t.TempDir()
	cmd := exec.Command("/bin/bash", "-c", "cat /dev/null")
	cmd.Env = append(os.Environ(), "LD_PRELOAD="+built.lib, "KTON_TRACE_LOG="+filepath.Join(dir, "r-%p.tsv"), "KTON_TRACE_HASH="+dir)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	logs, _ := filepath.Glob(filepath.Join(dir, "r-*.tsv"))
	if len(logs) != 1 {
		t.Fatalf("want one log for bash and the cat it exec'd, got %v", logs)
	}
	b, _ := os.ReadFile(logs[0])
	if n := strings.Count(string(b), "\texec\t"); n != 2 {
		t.Fatalf("want bash and cat in the same log, %d exec lines:\n%s", n, b)
	}
}

// 12.11.: bash brings its own getenv(); with bash as the first process the header lost the hash
// prefix, so the log had no project and no hashes.
func TestShim_BashFirstKeepsTheHashPrefix(t *testing.T) {
	build(t)
	dir := t.TempDir()
	cmd := exec.Command("/bin/bash", "-c", "true")
	cmd.Env = append(os.Environ(), "LD_PRELOAD="+built.lib, "KTON_TRACE_LOG="+filepath.Join(dir, "r-%p.tsv"), "KTON_TRACE_HASH="+dir)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	logs, _ := filepath.Glob(filepath.Join(dir, "r-*.tsv"))
	b, _ := os.ReadFile(logs[0])
	if !strings.HasPrefix(string(b), "#ktontrace v3\thash="+dir+"\n") {
		t.Fatalf("header: %q", strings.SplitN(string(b), "\n", 2)[0])
	}
}

// KTON_TRACE_HASH=@<file>: the prefixes come from the file ktonwatch writes for its watched folders
// (MH 18.11.), and the header names them as if they had been given directly.
func TestShim_HashPrefixesFromAFile(t *testing.T) {
	build(t)
	proj, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(proj, "in.csv"), "a,b\n")
	prefixes := filepath.Join(t.TempDir(), "watched")
	write(t, prefixes, "/nowhere:"+proj+"\n")
	logf := filepath.Join(t.TempDir(), "trace.tsv")
	cmd := exec.Command("cat", "in.csv")
	cmd.Dir = proj
	cmd.Env = append(os.Environ(), "LD_PRELOAD="+built.lib, "KTON_TRACE_LOG="+logf, "KTON_TRACE_HASH=@"+prefixes)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	b, _ := os.ReadFile(logf)
	lines := strings.Split(string(b), "\n")
	if lines[0] != "#ktontrace v3\thash=/nowhere:"+proj {
		t.Fatalf("header %q", lines[0])
	}
	if !strings.Contains(string(b), proj+"/in.csv") || !strings.Contains(string(b), "sha256=") {
		t.Fatalf("the file under a prefix from the file is hashed:\n%s", b)
	}
}

// T31: a process an assistant's session started (KTON_AGENT set in its environment) says so in an agent line
// after its exec; without the variable there is none.
func TestShim_AnAgentsProcessSaysSo(t *testing.T) {
	build(t)
	for _, agent := range []string{"", "assistant"} {
		dir := t.TempDir()
		logf := filepath.Join(dir, "trace.tsv")
		cmd := exec.Command(built.ops, "write", filepath.Join(dir, "x.txt"), "y")
		cmd.Env = append(os.Environ(), "LD_PRELOAD="+built.lib, "KTON_TRACE_LOG="+logf, "KTON_TRACE_HASH="+dir, "KTON_AGENT="+agent)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		b, _ := os.ReadFile(logf)
		var execPID, agentPID, said string
		for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n")[1:] {
			f := strings.SplitN(l, "\t", 10)
			switch f[3] {
			case "exec":
				execPID = f[1]
			case "agent":
				agentPID, said = f[1], f[5]
			}
		}
		if agent == "" && said != "" {
			t.Errorf("no KTON_AGENT: an agent line %q", said)
		}
		if agent != "" && (said != agent || agentPID != execPID) {
			t.Errorf("KTON_AGENT=%s: agent line %q from pid %s (exec %s)", agent, said, agentPID, execPID)
		}
	}
}

// sed -i writes a temporary file it makes with mkostemp and renames it onto the file: its content was in no event,
// so nobody could tell what sed left (the file's version had no maker in any story).
func TestShim_SedInPlaceIsHashed(t *testing.T) {
	proj, evs := run(t, func(p string) { write(t, filepath.Join(p, "pk.txt"), "1\n2\n") }, "sed", "-i", "s/2/7/", "pk.txt")
	r := find(evs, "rename", filepath.Join(proj, "pk.txt"))
	if len(r) != 1 {
		t.Fatalf("the rename onto pk.txt: %+v", evs)
	}
	if o := find(evs, "open", r[0].extra); len(o) != 1 || o[0].kv("new") != "1" {
		t.Errorf("open of sed's temporary file: %+v", evs)
	}
	if c := find(evs, "closew", r[0].extra); len(c) != 1 || c[0].kv("sha256") != sum("1\n7\n") {
		t.Errorf("closew of sed's temporary file: %+v", evs)
	}
}

// The whole mkstemp family: each made, written, closed, renamed.
func TestShim_EveryMkstempIsHashed(t *testing.T) {
	names := []string{"mkstemp", "mkostemp", "mkstemps", "mkostemps", "mkstemp64", "mkostemp64", "mkstemps64", "mkostemps64"}
	var args []string
	for _, n := range names {
		args = append(args, n, n+".out", "by "+n)
	}
	proj, evs := run(t, nil, append([]string{opsPath(t)}, args...)...)
	for _, n := range names {
		r := find(evs, "rename", filepath.Join(proj, n+".out"))
		if len(r) != 1 {
			t.Errorf("%s: no rename: %+v", n, evs)
			continue
		}
		if c := find(evs, "closew", r[0].extra); len(c) != 1 || c[0].kv("sha256") != sum("by "+n) {
			t.Errorf("%s: closew %+v", n, c)
		}
	}
}

// `prog < file` typed in a shell that is not recorded: only the program itself can say what it read.
func TestShim_ARedirectedStdinIsAnInput(t *testing.T) {
	big := strings.Repeat("0123456789abcde\n", 1<<17) // 2 MB
	for name, c := range map[string]struct{ content, line, want string }{
		"read from its start":            {"3\n1\n", "%s read none < in.csv", "sha256=" + sum("3\n1\n")},
		"partly read":                    {"3\n1\n", "{ read x; %s read none; } < in.csv", "sha256=" + sum("3\n1\n")},
		"large":                          {big, "%s read none < in.csv", "unhashed=later"},
		"open for writing too":           {"3\n1\n", "%s read none <> in.csv", ""},
		"another handle may have leaked": {"3\n1\n", "%s read none 3< in.csv", ""},
	} {
		t.Run(name, func(t *testing.T) {
			ops := opsPath(t)
			proj, evs := run(t, func(p string) { write(t, filepath.Join(p, "in.csv"), c.content) },
				"/usr/bin/env", "-u", "LD_PRELOAD", "SHIM="+built.lib, "sh", "-c", "export LD_PRELOAD=$SHIM; "+fmt.Sprintf(c.line, "exec "+ops))
			var got []string
			for _, e := range find(evs, "open", filepath.Join(proj, "in.csv")) {
				got = append(got, e.mode+" "+e.extra)
			}
			want := []string{"r inherited=1;" + c.want}
			if c.want == "" {
				want = nil
			}
			if !slices.Equal(got, want) {
				t.Fatalf("got %q, want %q", got, want)
			}
		})
	}
}

// Each process a shell forks says which end of which pipe it holds, before anything else it does.
func TestShim_AForkSaysItsPipes(t *testing.T) {
	for name, c := range map[string]struct{ line, want string }{
		"a pipeline":              {"cat in | sort > out", "w1 cat | r0 sort"},
		"the errors go in too":    {"cat in 2>&1 | sort > out", "w1 w2 cat | r0 sort"},
		"as files":                {"diff <(cat in) <(sort in)", "w1 cat | w1 sort | r63 r62 diff"},
		"after another redirect":  {"sort < in > >(cat > out); sleep 0.2", "w1 sort | r0 cat | sleep"},
		"a loop":                  {"cat in | while read x; do : > out; done; sleep 0", "w1 cat | r0 | sleep"},
		"the shell's own output":  {"exec > >(cat > out); sort in; sort in | cat; exec > /dev/null; sleep 0.2", "cat | sort | w1 sort | cat | sleep"},
		"none":                    {"sort < in > out; sort in > out", "sort | sort"},
		"a named one is no pipe":  {"mkfifo p; sort < p > out & cat in > p; wait", "mkfifo | sort | cat"},
		"read by the shell alone": {"x=$(cat in); sleep 0", "w1 cat | sleep"},
	} {
		t.Run(name, func(t *testing.T) {
			_, evs := run(t, func(p string) { write(t, filepath.Join(p, "in"), "3\n1\n") }, "/usr/bin/env", "bash", "-c", "exec < /dev/null > /dev/null 2>&1; "+c.line+"; :") // the test reads its output through a pipe
			of, pipes := map[string][]string{}, map[string][]string{}
			var order []string
			for _, e := range evs {
				if e.pid == evs[0].pid || e.op != "pipe" && e.op != "spawn" {
					continue
				}
				if _, ok := of[e.pid]; !ok {
					order = append(order, e.pid)
					of[e.pid] = nil
				}
				if e.op == "spawn" {
					of[e.pid] = append(of[e.pid], filepath.Base(e.path))
					continue
				}
				of[e.pid] = append(of[e.pid], e.mode+e.kv("fd"))
				pipes[e.path] = append(pipes[e.path], e.mode)
			}
			var got []string
			for _, pid := range order {
				g := strings.Join(of[pid], " ")
				if name == "the shell's own output" { // whether the first cat says it depends on which of the two is faster
					g = strings.TrimPrefix(g, "r0 ")
				}
				got = append(got, g)
			}
			want := strings.Split(c.want, " | ")
			slices.Sort(got)
			slices.Sort(want)
			if !slices.Equal(got, want) {
				t.Errorf("got %q, want %q", got, want)
			}
			for id, ends := range pipes {
				if !strings.Contains(name, "shell") && !( // there it holds the other end itself
				slices.Contains(ends, "r") && slices.Contains(ends, "w")) {
					t.Errorf("%s has the ends %q, want both", id, ends)
				}
			}
		})
	}
}

func TestShim_WhatIsReadBelowProcIsNotLogged(t *testing.T) {
	_, evs := run(t, nil, opsPath(t), "read", "/proc/self/stat", "read", "/proc/version", "read", "/proc")
	for _, e := range evs {
		if strings.HasPrefix(e.path, "/proc") {
			t.Errorf("logged: %+v", e)
		}
	}
	if len(evs) != 1 {
		t.Errorf("%d events, want the exec alone: %+v", len(evs), evs)
	}
}

// A program that closes every handle it does not know gives the log's number to the next file it opens.
func TestShim_AProgramThatClosesTheLogsHandle(t *testing.T) {
	proj, evs := run(t, nil, opsPath(t), "closeall", "write", "out.csv", "data\n", "write", "two.csv", "more\n")
	for f, want := range map[string]string{"out.csv": "data\n", "two.csv": "more\n"} {
		p := filepath.Join(proj, f)
		if b, err := os.ReadFile(p); err != nil || string(b) != want {
			t.Errorf("%s holds %q (%v), want %q: the trace went into the program's file", f, b, err, want)
		}
		if c := find(evs, "closew", p); len(c) != 1 || c[0].kv("sha256") != sum(want) {
			t.Errorf("%s: %+v", f, c)
		}
	}
}

// A here-document too large for a pipe comes as a file bash has deleted already: no input.
func TestShim_AHereDocumentIsNoInput(t *testing.T) {
	build(t) // the command below names the library
	doc := strings.Repeat("0123456789abcde\n", 6000)
	_, evs := run(t, func(p string) {
		write(t, filepath.Join(p, "run.sh"), "read x <<EOF\n"+doc+"EOF\nexec "+opsPath(t)+" read none <<EOF\n"+doc+"EOF\n")
	}, "/usr/bin/env", "-u", "LD_PRELOAD", "SHIM="+built.lib, "sh", "-c", "export TMPDIR=$PWD; LD_PRELOAD=$SHIM exec bash run.sh")
	var ops bool
	for _, e := range evs {
		ops = ops || e.op == "exec" && strings.Contains(e.extra, "read none")
		if strings.Contains(e.extra, "inherited=1") {
			t.Errorf("logged: %+v", e)
		}
	}
	if !ops {
		t.Errorf("the program did not run: %+v", evs)
	}
}

func TestShim_TheLogOpenedAgainIsClosedAgain(t *testing.T) {
	proj, _ := run(t, nil, "python3", "-c", "import os\nos.closerange(3, 256)\n"+
		"n = lambda: len(os.listdir('/proc/self/fd'))\nbefore = n()\n"+
		"for i in range(40): open('f%d' % i, 'w').close()\n"+
		"after = n()\nopen('n', 'w').write(str(after - before))")
	if b, _ := os.ReadFile(filepath.Join(proj, "n")); string(b) != "0" {
		t.Errorf("%s more handles open, want none", b)
	}
}

// Python's subprocess closes them in the child, between the fork and the start of the program.
func TestShim_PythonsSubprocessNamesWhatItStarts(t *testing.T) {
	proj, evs := run(t, nil, "python3", "-c", "import os, subprocess\n"+
		"n = lambda: len(os.listdir('/proc/self/fd'))\nbefore = n()\n"+
		"for i in range(3): subprocess.run(['/bin/true', 'x'])\n"+
		"after = n()\nopen('n', 'w').write(str(after - before))")
	var n int
	for _, e := range find(evs, "spawn", "/bin/true") {
		if n++; !strings.Contains(";"+e.extra, ";cwd="+proj+";argv=/bin/true x") { // child=…; first where Python takes posix_spawn
			t.Errorf("the line says %q", e.extra)
		}
	}
	if n != 3 {
		t.Errorf("%d program starts named, want 3: %+v", n, evs)
	}
	if b, _ := os.ReadFile(filepath.Join(proj, "n")); strings.TrimSpace(string(b)) != "0" {
		t.Errorf("%s more handles open afterwards: the log was opened again and left open", b)
	}
}

// Every folder of a long list counts, and one that is cut ends with a whole name.
func TestShim_ALongListOfFolders(t *testing.T) {
	for name, c := range map[string]struct {
		fill   int // bytes of the list before the project
		hashed bool
	}{
		"5 kB":                     {5000, true},
		"as long as allowed":       {watch.MaxFolderList, true},
		"cut within the last name": {watch.MaxFolderList + 3, false},
	} {
		t.Run(name, func(t *testing.T) {
			build(t)
			proj, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			write(t, filepath.Join(proj, "in.csv"), "a\n")
			list := ""
			for i := 0; len(list) < c.fill-len(proj)-1; i++ {
				list += fmt.Sprintf("/a/%032d:", i)
			}
			if c.fill > 5000 { // to the byte: the list, its last name and the line's end
				list = "/" + strings.Repeat("a", 200) + list
				list = list[len(list)-(c.fill-len(proj)-1):]
				list = "/" + strings.ReplaceAll(list[1:8], ":", "a") + list[8:]
			}
			dir := t.TempDir()
			write(t, filepath.Join(dir, "watched"), list+proj+"\n")
			logf := filepath.Join(dir, "t.tsv")
			cmd := exec.Command(opsPath(t), "read", "in.csv")
			cmd.Dir = proj
			cmd.Env = append(os.Environ(), "LD_PRELOAD="+built.lib, "KTON_TRACE_LOG="+logf, "KTON_TRACE_HASH=@"+filepath.Join(dir, "watched"))
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("%v\n%s", err, out)
			}
			b, _ := os.ReadFile(logf)
			head, rest, _ := strings.Cut(string(b), "\n")
			if strings.Contains(rest, "sha256="+sum("a\n")) != c.hashed {
				t.Errorf("hashed: %v, want %v", !c.hashed, c.hashed)
			}
			want := strings.TrimSuffix(list, ":")
			if c.hashed {
				want = list + proj
			}
			if _, got, _ := strings.Cut(head, "hash="); got != want {
				t.Errorf("the header's list ends %q, want %q", got[max(0, len(got)-60):], want[max(0, len(want)-60):])
			}
		})
	}
}

// A program that reads from a pipe says so, and whether the process that started it may be what writes into it.
func TestShim_AProgramSaysWhetherItsStarterFeedsIt(t *testing.T) {
	build(t)
	for name, c := range map[string]struct {
		argv []string
		feed bool
		want string
	}{
		"fed by what started it":        {[]string{opsPath(t), "read", "none"}, true, "r fd=0;fed=1"},
		"fed by what started its shell": {[]string{"sh", "-c", "LD_PRELOAD=$SHIM " + opsPath(t) + " read none; :"}, true, "r fd=0;fed=1"},
		"fed by another program":        {[]string{"sh", "-c", "echo 1 | LD_PRELOAD=$SHIM " + opsPath(t) + " read none; :"}, false, "r fd=0"},
		"the starter only reads, too":   {[]string{"sh", "-c", "echo 1 | { LD_PRELOAD=$SHIM " + opsPath(t) + " read none; :; }"}, false, "r fd=0"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			cmd := exec.Command(c.argv[0], c.argv[1:]...)
			cmd.Dir = dir
			cmd.Env = append(os.Environ(), "SHIM="+built.lib, "KTON_TRACE_LOG="+filepath.Join(dir, "log-%p"))
			if c.feed {
				if c.argv[0] != "sh" { // a shell that is not recorded
					cmd.Env = append(cmd.Env, "LD_PRELOAD="+built.lib)
				}
				w, err := cmd.StdinPipe()
				if err != nil {
					t.Fatal(err)
				}
				defer w.Close()
			}
			if out, err := cmd.Output(); err != nil {
				t.Fatalf("%v\n%s", err, out)
			}
			logs, err := filepath.Glob(filepath.Join(dir, "log-*"))
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, l := range logs {
				b, err := os.ReadFile(l)
				if err != nil {
					t.Fatal(err)
				}
				for _, line := range strings.Split(string(b), "\n") {
					if strings.Contains(line, "\tends\tr\t") {
						said := line[strings.LastIndex(line, "\t")+1:]
						if at := strings.Index(said, ";of="); at >= 0 { // the process it got the pipe from, by its number
							said = said[:at] + strings.TrimLeft(said[at+4:], "0123456789")
						}
						got = append(got, "r "+said)
					}
				}
			}
			if g := strings.Join(got, ","); g != c.want {
				t.Errorf("says %q, want %q", g, c.want)
			}
		})
	}
}
