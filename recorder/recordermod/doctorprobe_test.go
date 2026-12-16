package recordermod

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// shimMachine is a Linux machine with a shim for this architecture installed (an ELF of this machine stands
// in for it) and the given programs on the path.
func shimMachine(t *testing.T, progs ...string) (doctorEnv, string) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	e := fakeMachine(t, "linux", nil, map[string]string{}, progs...)
	e.goarch = runtimeArch()
	shim := filepath.Join(e.home, ".local", "lib", "kton", "libktontrace.so")
	put(t, shim, string(b))
	return e, shim
}

// The L1 row takes its verdict from the probe: works only when the probe saw the read; no with the reason
// and the fix when it did not; ready when it did not finish in time. The answer line says probed or not, and
// the row carries the probe in --json.
func TestDoctorL1IsWhatTheProbeSaw(t *testing.T) {
	e, shim := shimMachine(t)
	var asked string
	e.probe = func(s string) probeResult {
		asked = s
		return probeResult{Ran: true, MS: 4, Saw: "open r probe.txt sha256=8cdfbd49dc55…", ok: true}
	}
	r := doctor(e)
	c := check(t, r, "L1", "process recording")
	if asked != shim || c.Verdict != "works" || c.Fix != "" || !strings.Contains(c.Reason, "a program under the shim was recorded (open r probe.txt") {
		t.Fatalf("probed %q: %+v", asked, c)
	}
	if !strings.Contains(r.Answer, "L1 for every program started under it (probed)") {
		t.Fatalf("answer %q", r.Answer)
	}
	b, _ := json.Marshal(c)
	if !strings.Contains(string(b), `"probe":{"ran":true,"ms":4,"saw":"open r probe.txt sha256=8cdfbd49dc55…"}`) {
		t.Fatalf("json %s", b)
	}

	e.probe = func(string) probeResult {
		return probeResult{Ran: true, MS: 2, why: "the shim did not load: /bin/cat ran and wrote no log"}
	}
	r = doctor(e)
	if c := check(t, r, "L1", "process recording"); c.Verdict != "no" || !strings.Contains(c.Reason, "wrote no log") || !strings.HasPrefix(c.Fix, "cockpit recorder install") || c.Probe == nil {
		t.Fatalf("failed probe %+v", c)
	}
	if strings.Contains(r.Answer, "L1 for") {
		t.Fatalf("answer after a failed probe %q", r.Answer)
	}

	e.probe = func(string) probeResult {
		return probeResult{Ran: true, MS: 3000, timeout: true, why: "the probe timed out (/bin/cat did not finish in 3s)"}
	}
	r = doctor(e)
	if c := check(t, r, "L1", "process recording"); c.Verdict != "ready" || c.Fix != "" || !strings.Contains(c.Reason, "the probe timed out") {
		t.Fatalf("probe over its budget %+v", c)
	}
	if !strings.Contains(r.Answer, "L1 for every program started under it (installed; the probe timed out)") {
		t.Fatalf("answer after a timeout %q", r.Answer)
	}
}

// L2: R needs Rscript and the installed R profile, Python the IPython startup file; both say "not probed"
// unless --probe ran them, and a probe decides as for L1. A Python whose probe passed but that has no
// ipykernel falls back: a console there is no IPython kernel.
func TestDoctorL2RowsAndTheirProbes(t *testing.T) {
	e, _ := shimMachine(t, "Rscript", "python3")
	e.probe = func(string) probeResult { return probeResult{Ran: true, ok: true, Saw: "x"} }
	r := doctor(e)
	if c := check(t, r, "L2", "R (ktonrec)"); c.Verdict != "missing" || c.Fix != "cockpit recorder install" {
		t.Fatalf("R without the profile %+v", c)
	}
	if c := check(t, r, "L2", "Python (ktonrec.py)"); c.Verdict != "missing" || !strings.Contains(c.Reason, "without command boundaries") {
		t.Fatalf("Python without the startup file %+v", c)
	}
	rdir := filepath.Join(e.home, ".local", "share", "kton", "r")
	put(t, filepath.Join(rdir, "Rprofile-kton.R"), "# profile\n")
	startup := filepath.Join(e.home, ".ipython", "profile_default", "startup", "50-kton.py")
	put(t, startup, "# hook\n")
	r = doctor(e)
	if c := check(t, r, "L2", "R (ktonrec)"); c.Verdict != "ready" || !strings.Contains(c.Reason, "not probed (doctor --probe") || c.Probe != nil {
		t.Fatalf("R not probed %+v", c)
	}
	if c := check(t, r, "L2", "Python (ktonrec.py)"); c.Verdict != "ready" || !strings.Contains(c.Reason, "a plain python3 script only L1") {
		t.Fatalf("Python not probed %+v", c)
	}

	var gotR, gotPy []string
	e.probeR = func(rscript, shim, dir string) probeResult {
		gotR = []string{rscript, dir}
		return probeResult{Ran: true, MS: 500, Saw: "ENV, TASK and open r probe.txt sha256=…", ok: true}
	}
	e.probePython = func(python, shim, st string) probeResult {
		gotPy = []string{python, st}
		return probeResult{Ran: true, MS: 90, Saw: "ENV, TASK and open r probe.txt sha256=…", ok: true, note: "ipykernel cannot be imported by this python3"}
	}
	r = doctor(e)
	if c := check(t, r, "L2", "R (ktonrec)"); c.Verdict != "works" || c.Probe == nil || gotR[0] != "/usr/bin/Rscript" || gotR[1] != rdir {
		t.Fatalf("R probed %v: %+v", gotR, c)
	}
	if c := check(t, r, "L2", "Python (ktonrec.py)"); c.Verdict != "falls back" || !strings.Contains(c.Fix, "ipykernel") || gotPy[1] != startup {
		t.Fatalf("Python probed, no ipykernel %v: %+v", gotPy, c)
	}
	e.probePython = func(string, string, string) probeResult { return probeResult{Ran: true, ok: true, Saw: "ENV…"} }
	e.probeR = func(string, string, string) probeResult {
		return probeResult{Ran: true, MS: 10000, timeout: true, why: "the probe timed out (Rscript did not finish in 10s)"}
	}
	r = doctor(e)
	if c := check(t, r, "L2", "Python (ktonrec.py)"); c.Verdict != "works" {
		t.Fatalf("Python probed %+v", c)
	}
	if c := check(t, r, "L2", "R (ktonrec)"); c.Verdict != "ready" || !strings.Contains(c.Reason, "the probe timed out") {
		t.Fatalf("R over its budget %+v", c)
	}
	// a failed L1 probe: the L2 probes do not run, and the rows say why
	e.probe = func(string) probeResult { return probeResult{Ran: true, why: "the shim did not load"} }
	e.probeR = func(string, string, string) probeResult { t.Fatal("R probed without L1"); return probeResult{} }
	if c := check(t, doctor(e), "L2", "R (ktonrec)"); c.Verdict != "no" || !strings.Contains(c.Reason, "needs L1 (L1 no)") {
		t.Fatalf("R without L1 %+v", c)
	}
}

// Before setup (no .kton) the doctor still counts the folder's files for L3; with the improve backend linked,
// the L4 fix is the backend's setup, not cockpit init.
func TestDoctorBeforeSetup(t *testing.T) {
	e := fakeMachine(t, "linux", nil, map[string]string{})
	for _, f := range []string{"models/run1.mod", "models/run1.ctl", "R/a.R"} {
		put(t, filepath.Join(e.home, "work", f), "x\n")
	}
	e.dir = filepath.Join(e.home, "work")
	r := doctor(e)
	if c := check(t, r, "L3", "NONMEM"); !strings.HasPrefix(c.Reason, "2 files") {
		t.Fatalf("L3 before setup %+v", c)
	}
	if c := check(t, r, "L4", "declare by hand"); c.Fix != "cockpit init in the project folder" {
		t.Fatalf("L4 without improve %+v", c)
	}
	e.hasModule = func(name string) bool { return name == "improve" }
	if c := check(t, doctor(e), "L4", "declare by hand"); !strings.HasPrefix(c.Fix, "cockpit improve setup --server <URL> --root <FOLDER>/<your subfolder>") {
		t.Fatalf("L4 with improve %+v", c)
	}
}

// The ktonwatch row asks the address that is configured, says which, and from where: KTON_WATCH, else the
// extension's kton.recorder.viewerUrl in a settings file, else the default.
func TestDoctorAsksTheConfiguredKtonwatch(t *testing.T) {
	files := map[string]string{}
	e := fakeMachine(t, "linux", nil, files)
	var asked []string
	e.watchUp = func(u string) bool { asked = append(asked, u); return u == "http://127.0.0.1:9999/" }
	if c := check(t, doctor(e), "install", "ktonwatch"); c.Verdict != "missing" || !strings.Contains(c.Reason, "http://127.0.0.1:8378 (the default address)") {
		t.Fatalf("default %+v", c)
	}
	settings := filepath.Join(e.home, ".positron-server", "data", "Machine", "settings.json")
	files[settings] = "{\n  // mine\n  \"kton.recorder.viewerUrl\" : \"http://127.0.0.1:9999/\",\n}\n"
	if c := check(t, doctor(e), "install", "ktonwatch"); c.Verdict != "works" || !strings.Contains(c.Reason, "http://127.0.0.1:9999/ (kton.recorder.viewerUrl in "+settings+")") {
		t.Fatalf("from the settings %+v (asked %v)", c, asked)
	}
	e.getenv = func(k string) string {
		if k == "KTON_WATCH" {
			return "http://127.0.0.1:7777"
		}
		return ""
	}
	if c := check(t, doctor(e), "install", "ktonwatch"); c.Verdict != "missing" || !strings.Contains(c.Reason, "http://127.0.0.1:7777 (KTON_WATCH)") {
		t.Fatalf("from KTON_WATCH %+v", c)
	}
}
