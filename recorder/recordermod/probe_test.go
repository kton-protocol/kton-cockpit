package recordermod

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// realShim builds the shim from the source the cockpit carries into the test's temp folder. It skips, saying
// why, where the shim cannot exist: not Linux, or no C compiler (CI has both, and its suite allows no skip).
func realShim(t *testing.T) string {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Skip("the shim is Linux only")
	}
	if _, err := exec.LookPath("cc"); err != nil {
		if _, err := exec.LookPath("gcc"); err != nil {
			t.Skip("no C compiler (cc or gcc) to build the shim")
		}
	}
	in := installer{goarch: runtime.GOARCH, lookPath: exec.LookPath}
	b, _, err := in.buildShim(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	shim := filepath.Join(t.TempDir(), "libktontrace.so")
	if err := os.WriteFile(shim, b, 0o755); err != nil {
		t.Fatal(err)
	}
	return shim
}

// The L1 probe with the real shim: cat of a temp file is recorded with its sha256, in milliseconds, and the
// probe's temp folder is gone afterwards. A library that is not the shim loads and records nothing: the probe
// says the shim did not load. A file that is no library is refused by the loader, with its message.
func TestProbeShimWithTheRealShim(t *testing.T) {
	shim := realShim(t)
	before, _ := filepath.Glob(filepath.Join(os.TempDir(), "kton-doctor-probe-*"))
	start := time.Now()
	r := probeShim(context.Background(), shim)
	if !r.ok || !r.Ran || !strings.HasPrefix(r.Saw, "open r probe.txt sha256=") {
		t.Fatalf("probe %+v", r)
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Fatalf("the probe took %s; the doctor's budget is 2 s", d)
	}
	after, _ := filepath.Glob(filepath.Join(os.TempDir(), "kton-doctor-probe-*"))
	if len(after) > len(before) {
		t.Fatalf("the probe left %v", after)
	}

	dir := t.TempDir()
	other := filepath.Join(dir, "libother.so")
	src := filepath.Join(dir, "other.c")
	if err := os.WriteFile(src, []byte("int kton_not_the_shim(void) { return 1; }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cc, _ := exec.LookPath("cc")
	if cc == "" {
		cc, _ = exec.LookPath("gcc")
	}
	if out, err := exec.Command(cc, "-shared", "-fPIC", "-o", other, src).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if r := probeShim(context.Background(), other); r.ok || !strings.Contains(r.why, "the shim did not load") {
		t.Fatalf("another library %+v", r)
	}
	notLib := filepath.Join(dir, "libtext.so")
	os.WriteFile(notLib, []byte("not a library\n"), 0o644)
	if r := probeShim(context.Background(), notLib); r.ok || r.why == "" {
		t.Fatalf("not a library %+v", r)
	}
}

// The Python probe with the real shim and the startup file install writes: ENV (lang=python), TASK and the
// read; the note says whether ipykernel is there.
func TestProbePythonWithTheRealShim(t *testing.T) {
	shim := realShim(t)
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("no python3")
	}
	in := testInstaller(t)
	in.probe = func(context.Context, string) probeResult { return probeResult{ok: true} }
	if _, err := in.install(context.Background(), shim, false); err != nil {
		t.Fatal(err)
	}
	startup := filepath.Join(in.home, ".ipython", "profile_default", "startup", "50-kton.py")
	r := probePython(context.Background(), python, shim, startup)
	if !r.ok || !strings.HasPrefix(r.Saw, "ENV, TASK and open r probe.txt") {
		t.Fatalf("python probe %+v", r)
	}
}

// checkProbeLog refuses a log without the v3 header, without exec, without the read, or with another sha256;
// for a hook it needs ENV (lang=python for Python) and TASK.
func TestCheckProbeLog(t *testing.T) {
	sum := probeSum()
	head := "#ktontrace v3\thash=/t\n"
	exec := "1\t2\t1\texec\tq\t/t\t0\t0\t0\t/bin/cat probe.txt\n"
	open := "1\t2\t1\topen\tr\t/t/probe.txt\t18\t0\t0\tsha256=" + sum + "\n"
	for _, c := range []struct {
		log, lang, want string
		ok              bool
	}{
		{head + exec + open, "", "open r probe.txt", true},
		{"", "", "empty", false},
		{"#ktontrace v2\thash=/t\n" + exec + open, "", "not the v3 header", false},
		{head + open, "", "no exec line", false},
		{head + exec, "", "does not have the read", false},
		{head + exec + strings.Replace(open, sum, strings.Repeat("0", 64), 1), "", "no matching sha256", false},
		{head + open + "1\t2\t0\tENV\t-\t/usr\t0\t0\t0\tproject=/t;lang=python\n" + "1\t2\t0\tTASK\tok\t1\t0\t0\t0\tx\n", "python", "ENV, TASK", true},
		{head + open + "1\t2\t0\tENV\t-\t/usr\t0\t0\t0\tproject=/t\n" + "1\t2\t0\tTASK\tok\t1\t0\t0\t0\tx\n", "python", "did not start", false},
		{head + open + "1\t2\t0\tENV\t-\t/usr\t0\t0\t0\tproject=/t\n", "R", "no command boundary", false},
	} {
		saw, ok := checkProbeLog(c.log, "/t", "/t/probe.txt", sum, c.lang)
		if ok != c.ok || !strings.Contains(saw, c.want) {
			t.Errorf("%q (%s): %q %v, want %q %v", c.log, c.lang, saw, ok, c.want, c.ok)
		}
	}
}
