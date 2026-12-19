package recordermod

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"debug/elf"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// probeResult is what a probe ran and saw: the row's "probe" field in doctor --json.
type probeResult struct {
	Ran bool   `json:"ran"`
	MS  int64  `json:"ms"`
	Saw string `json:"saw,omitempty"` // the line that proves it, or what was missing
	// not in the JSON: the verdict the row takes from it
	ok      bool
	timeout bool
	why     string // when not ok: the reason, for the row
	note    string // when ok: what else the probe found out (Python: no IPython kernel here)
}

// The budgets: L1 runs cat (milliseconds); R starts R and runs ~/.Rprofile (half a second here, a cold start
// or a heavy profile takes longer); Python starts python3 once. Over the budget a row stays "ready", never "no".
const (
	probeBudget       = 3 * time.Second
	probeBudgetR      = 10 * time.Second
	probeBudgetPython = 5 * time.Second
)

// probeText is what the probe file holds; its sha256 must come back in the shim's log.
const probeText = "kton doctor probe\n"

// shimRun is one program run under the shim in a temp folder of its own, with its own log and hash folder,
// so nothing of the person's recordings is touched: the log never lies in the trace folder ktonwatch
// follows, and the folder is removed again.
type shimRun struct {
	shim   string
	budget time.Duration
	argv   []string
	env    []string          // more variables
	files  map[string]string // more files in the folder, by name
	check  func(log, dir string) (saw string, ok bool)
	after  func(stdout string) string // a note from what the program printed, when it passed
	what   string                     // the program, for the reasons
}

func (s shimRun) run(ctx context.Context) probeResult {
	start := time.Now()
	r := probeResult{}
	tmp, err := os.MkdirTemp("", "kton-doctor-probe-")
	if err != nil {
		r.why = "no temp folder for the probe: " + err.Error()
		return r
	}
	defer os.RemoveAll(tmp)
	if real, err := filepath.EvalSymlinks(tmp); err == nil {
		tmp = real
	}
	files := map[string]string{"probe.txt": probeText}
	for k, v := range s.files {
		files[k] = v
	}
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(tmp, name), []byte(text), 0o644); err != nil {
			r.why = "cannot write the probe's files: " + err.Error()
			return r
		}
	}
	logf := filepath.Join(tmp, "trace.tsv")
	ctx, cancel := context.WithTimeout(ctx, s.budget)
	defer cancel()
	cmd := exec.CommandContext(ctx, s.argv[0], s.argv[1:]...)
	cmd.Dir = tmp
	// the recorder's environment builder (recorder env, exec, r) sets the shim, with the probe's own log and hash
	cmd.Env = append(buildEnv(probeEnviron(), []envVar{
		{name: "LD_PRELOAD", value: s.shim, prepend: true},
		{name: "KTON_TRACE_LOG", value: logf},
		{name: "KTON_TRACE_HASH", value: tmp},
	}, false), s.env...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	cmd.WaitDelay = time.Second
	r.Ran = true
	runErr := cmd.Run()
	r.MS = time.Since(start).Milliseconds()
	if ctx.Err() == context.DeadlineExceeded {
		r.timeout = true
		r.why = fmt.Sprintf("the probe timed out (%s did not finish in %s)", s.what, s.budget)
		return r
	}
	errLine := oneLine(stderr.String())
	if strings.Contains(stderr.String(), "cannot be preloaded") {
		r.why = "the dynamic loader refused the shim: " + errLine
		return r
	}
	b, err := os.ReadFile(logf)
	if err != nil {
		r.why = "the shim did not load: " + s.what + " ran and wrote no log"
		if runErr != nil {
			r.why += " (" + runErr.Error() + ")"
		}
		if errLine != "" {
			r.why += ": " + errLine
		}
		return r
	}
	r.Saw, r.ok = s.check(string(b), tmp)
	if !r.ok {
		r.why = s.what + " ran under the shim, but " + r.Saw
		if runErr != nil {
			r.why += " (" + runErr.Error() + ")"
		}
		if errLine != "" {
			r.why += ": " + errLine
		}
		return r
	}
	if s.after != nil {
		r.note = s.after(stdout.String())
	}
	return r
}

func probeSum() string {
	sum := sha256.Sum256([]byte(probeText))
	return hex.EncodeToString(sum[:])
}

// probeShim runs one small dynamically linked program (cat of a temp file) under the shim at shim, and says
// whether the shim recorded the read with the file's sha256 (L1).
func probeShim(ctx context.Context, shim string) probeResult {
	prog, args := probeProgram()
	if prog == "" {
		return probeResult{why: "no dynamically linked cat or sh here to run under the shim (a static program is invisible to it)"}
	}
	return shimRun{shim: shim, budget: probeBudget, argv: append([]string{prog}, args...), what: prog,
		check: func(log, dir string) (string, bool) {
			return checkProbeLog(log, dir, filepath.Join(dir, "probe.txt"), probeSum(), "")
		}}.run(ctx)
}

// probeR runs Rscript under the shim with the installed R profile (L2): it must write ENV and TASK lines
// around the read of the probe file. The profile sources the person's ~/.Rprofile, as every recorded R does.
func probeR(ctx context.Context, rscript, shim, rdir string) probeResult {
	return shimRun{shim: shim, budget: probeBudgetR, what: "Rscript",
		argv: []string{rscript, "-e", `invisible(readLines("probe.txt"))`},
		env:  []string{"R_PROFILE_USER=" + filepath.Join(rdir, "Rprofile-kton.R"), "KTON_R_HOME=" + rdir},
		check: func(log, dir string) (string, bool) {
			return checkProbeLog(log, dir, filepath.Join(dir, "probe.txt"), probeSum(), "R")
		}}.run(ctx)
}

// pyDriver runs the installed IPython startup file as IPython does (exec with get_ipython), with a stand-in
// shell, then one "cell" that reads probe.txt; it prints which of IPython and ipykernel can be imported.
const pyDriver = `import importlib.util, sys
class Shell:
    cbs = []
    def register(self, name, cb):
        self.cbs.append(cb)
ip = Shell()
ip.events = ip
src = open(sys.argv[1], encoding="utf-8").read()
exec(compile(src, "50-kton.py", "exec"), {"get_ipython": lambda: ip, "__name__": "__main__"})
open("probe.txt").read()
info = type("Info", (), {"raw_cell": "open('probe.txt').read()"})()
res = type("Result", (), {"info": info, "success": True})()
for cb in ip.cbs:
    cb(res)
print(",".join(m for m in ("IPython", "ipykernel") if importlib.util.find_spec(m)))
`

// probePython runs python3 under the shim with the installed startup file and a stand-in IPython (L2): it must
// write ENV (lang=python) and TASK lines around the read of the probe file. The note says whether a real
// console can load it: the hook runs only in an IPython kernel (ipykernel).
func probePython(ctx context.Context, python, shim, startup string) probeResult {
	return shimRun{shim: shim, budget: probeBudgetPython, what: "python3",
		argv:  []string{python, "-I", "driver.py", startup},
		files: map[string]string{"driver.py": pyDriver},
		check: func(log, dir string) (string, bool) {
			return checkProbeLog(log, dir, filepath.Join(dir, "probe.txt"), probeSum(), "python")
		},
		after: func(out string) string {
			if !strings.Contains(out, "ipykernel") {
				return "ipykernel cannot be imported by this python3, so a console here is not an IPython kernel: python scripts are recorded by L1 without command boundaries"
			}
			return ""
		}}.run(ctx)
}

// checkProbeLog: the v3 header with the probe's hash folder, an exec line (L1) or an ENV and a TASK line of
// the hook for lang (L2), and an `open r` of the probe file with its sha256. It answers the line that proves
// it, or what was missing.
func checkProbeLog(log, hashDir, file, sum, lang string) (string, bool) {
	sc := bufio.NewScanner(strings.NewReader(log))
	sc.Buffer(make([]byte, 64*1024), 1<<20)
	first := true
	exec, env, task, opened := false, false, false, false
	for sc.Scan() {
		l := sc.Text()
		if first {
			first = false
			if l != "#ktontrace v3\thash="+hashDir {
				return "its log starts with " + strings.ReplaceAll(oneLine(l), "\t", " ") + ", not the v3 header", false
			}
			continue
		}
		f := strings.Split(l, "\t")
		if len(f) < 6 {
			continue
		}
		switch {
		case f[3] == "exec":
			exec = true
		case f[3] == "ENV":
			env = lang != "python" || strings.Contains(l, "lang=python")
		case f[3] == "TASK":
			task = true
		case f[3] == "open" && f[4] == "r" && f[5] == file:
			if f[len(f)-1] != "sha256="+sum {
				return "the read of the probe file has no matching sha256 (" + f[len(f)-1] + ")", false
			}
			opened = true
		}
	}
	switch {
	case first:
		return "its log is empty", false
	case lang == "" && !exec:
		return "its log has no exec line", false
	case !opened:
		return "its log does not have the read of the probe file", false
	case lang != "" && !env:
		return "the " + lang + " hook did not start (no ENV line in the log)", false
	case lang != "" && !task:
		return "the " + lang + " hook wrote no command boundary (no TASK line in the log)", false
	case lang != "":
		return "ENV, TASK and open r probe.txt sha256=" + sum[:12] + "…", true
	}
	return "open r probe.txt sha256=" + sum[:12] + "…", true
}

// probeProgram is the program the L1 probe runs: cat, else sh, whichever is dynamically linked (the shim
// enters only those; busybox and Go programs are static).
func probeProgram() (string, []string) {
	for _, p := range []string{"/bin/cat", "/usr/bin/cat"} {
		if dynamic(p) {
			return p, []string{"probe.txt"}
		}
	}
	for _, p := range []string{"/bin/sh", "/usr/bin/sh"} {
		if dynamic(p) {
			return p, []string{"-c", "read x < probe.txt"}
		}
	}
	return "", nil
}

// dynamic: the file is an ELF program with an interpreter (PT_INTERP), so LD_PRELOAD applies to it.
func dynamic(path string) bool {
	f, err := elf.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	for _, p := range f.Progs {
		if p.Type == elf.PT_INTERP {
			return true
		}
	}
	return false
}

// probeEnviron is this process's environment without what would change the probe: another preload, and the
// recorder's own variables (a doctor run inside a recorded terminal must not write into that recording).
func probeEnviron() []string {
	var out []string
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		if k == "LD_PRELOAD" || strings.HasPrefix(k, "KTON_TRACE") || k == "R_PROFILE_USER" || k == "KTON_R_HOME" {
			continue
		}
		out = append(out, kv)
	}
	return out
}

func oneLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	if len(s) > 200 {
		s = s[:200] + "…"
	}
	return s
}

var errNoCompiler = errors.New("no C compiler (cc or gcc) on the path")
