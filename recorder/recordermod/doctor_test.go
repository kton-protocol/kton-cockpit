package recordermod

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeMachine is a doctorEnv over a temp folder: files[path] is what readFile gives, env the variables,
// progs the programs on the path, and every path under the temp folder exists when it does on disk.
func fakeMachine(t *testing.T, goos string, env map[string]string, files map[string]string, progs ...string) doctorEnv {
	home := t.TempDir()
	return doctorEnv{
		goos: goos, goarch: "amd64", home: home, dir: home,
		getenv: func(k string) string { return env[k] },
		lookPath: func(p string) (string, error) {
			for _, q := range progs {
				if q == p {
					return "/usr/bin/" + p, nil
				}
			}
			return "", errors.New("not found")
		},
		readFile: func(p string) ([]byte, error) {
			if v, ok := files[p]; ok {
				return []byte(v), nil
			}
			return nil, os.ErrNotExist
		},
		exists: func(p string) bool {
			if _, ok := files[p]; ok {
				return true
			}
			_, err := os.Stat(p)
			return err == nil
		},
		watchUp: func(string) bool { return false },
		cache:   filepath.Join(home, ".cache"),
	}
}

// registerNonmem registers the recorder's NONMEM heuristic in the fake machine's ktonwatch store, as
// cockpit recorder install does.
func registerNonmem(t *testing.T, e *doctorEnv) {
	t.Helper()
	script := filepath.Join(e.home, ".local", "share", "kton", "heuristics", "nonmem-runs")
	put(t, script, "#!/bin/sh\n")
	reg := heuristicsFile(e.cache)
	put(t, reg, `{"nonmem-runs": "`+script+`"}`)
	read := e.readFile
	e.readFile = func(p string) ([]byte, error) {
		if p == reg {
			return os.ReadFile(p)
		}
		return read(p)
	}
}

func check(t *testing.T, r doctorReport, area, item string) doctorCheck {
	t.Helper()
	for _, c := range r.Checks {
		if c.Area == area && c.Item == item {
			return c
		}
	}
	t.Fatalf("no %s %s check in %+v", area, item, r.Checks)
	return doctorCheck{}
}

func put(t *testing.T, path, s string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

// Linux under WSL with nothing installed, in a project with NONMEM, R and SAS scripts: L1 is missing with
// the fix, NONMEM falls back until its heuristic is registered and then works (L3), R and SAS fall back, L4
// works; the answer line says so.
func TestDoctorOnANewMachineInAProject(t *testing.T) {
	e := fakeMachine(t, "linux", nil, map[string]string{
		"/etc/os-release":            "NAME=\"Ubuntu\"\nPRETTY_NAME=\"Ubuntu 24.04 LTS\"\n",
		"/proc/sys/kernel/osrelease": "6.6.0-microsoft-standard-WSL2\n",
	})
	proj := filepath.Join(e.home, "proj")
	for _, f := range []string{"models/run1.mod", "models/run2.mod", "R/eda.R", "sas/t.sas", ".git/x.R", ".kton/cockpit.config.json"} {
		put(t, filepath.Join(proj, f), "content the doctor never reads\n")
	}
	e.dir = filepath.Join(proj, "models")
	r := doctor(e)
	if !r.Place.WSL || r.Place.System != "Ubuntu 24.04 LTS" || r.Place.Project != proj || r.Place.Container != "" {
		t.Fatalf("place %+v", r.Place)
	}
	if c := check(t, r, "L1", "process recording"); c.Verdict != "missing" || !strings.HasPrefix(c.Fix, "cockpit recorder install") || !strings.Contains(c.Fix, "libktontrace-linux-amd64.so") {
		t.Fatalf("L1 %+v", c)
	}
	if c := check(t, r, "install", "ktonwatch"); c.Verdict != "missing" {
		t.Fatalf("ktonwatch %+v", c)
	}
	if r.Languages["NONMEM"] != 2 || r.Languages["R"] != 1 || r.Languages["SAS"] != 1 {
		t.Fatalf("languages %v (.git is not counted)", r.Languages)
	}
	if c := check(t, r, "L3", "NONMEM"); c.Verdict != "falls back" || !strings.Contains(c.Fix, "nonmem-runs") || strings.Contains(r.Answer, "L3 for") {
		t.Fatalf("L3 NONMEM, no heuristic registered %+v, answer %q", c, r.Answer)
	}
	if c := check(t, r, "L3", "R"); c.Reason != "1 file; no analyser yet, so L4 (or L1/L2 while they run)" {
		t.Fatalf("L3 R, one file %+v", c)
	}
	registerNonmem(t, &e)
	r = doctor(e)
	if c := check(t, r, "L3", "NONMEM"); c.Verdict != "works" || !strings.Contains(c.Reason, "2 files; the story heuristic nonmem-runs") {
		t.Fatalf("L3 NONMEM %+v", c)
	}
	if c := check(t, r, "L3", "SAS"); c.Verdict != "falls back" {
		t.Fatalf("L3 SAS %+v", c)
	}
	if c := check(t, r, "L4", "declare by hand"); c.Verdict != "works" {
		t.Fatalf("L4 %+v", c)
	}
	for _, w := range []string{"Ubuntu 24.04 LTS (WSL)", "L3 for NONMEM", "L4 by hand for the rest"} {
		if !strings.Contains(r.Answer, w) {
			t.Fatalf("answer %q lacks %q", r.Answer, w)
		}
	}
	// it wrote nothing in the project: only its temp file, removed again
	left, _ := os.ReadDir(filepath.Join(proj, ".kton"))
	if len(left) != 1 {
		t.Fatalf(".kton holds %v after the doctor", left)
	}
}

// An installed shim for this machine is ready; on a noexec mount it can't load, and the doctor says which.
func TestDoctorShimReadyOrOnANoexecMount(t *testing.T) {
	exe, err := os.Executable() // an ELF for this machine stands in for the shim
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{}
	e := fakeMachine(t, "linux", nil, files, "ktonwatch", "cockpit")
	e.goarch = runtimeArch()
	put(t, filepath.Join(e.home, ".local", "lib", "kton", "libktontrace.so"), string(b))
	r := doctor(e)
	if c := check(t, r, "L1", "process recording"); c.Verdict != "ready" || c.Probe != nil {
		t.Fatalf("L1 %+v", c)
	}
	if c := check(t, r, "install", "ktonwatch"); c.Verdict != "falls back" || c.Fix != "ktonwatch serve" {
		t.Fatalf("ktonwatch %+v", c)
	}
	if !strings.Contains(r.Answer, "L1 for every program started under it (installed, not probed)") || !strings.Contains(r.Answer, "L4 needs a kton project") {
		t.Fatalf("answer %q", r.Answer)
	}
	files["/proc/self/mountinfo"] = "22 1 0:21 / / rw,relatime - ext4 /dev/sda rw\n" +
		"40 22 0:35 / " + e.home + " rw,nosuid,noexec - tmpfs tmpfs rw\n"
	if c := check(t, doctor(e), "L1", "process recording"); c.Verdict != "no" || !strings.Contains(c.Reason, "noexec") {
		t.Fatalf("L1 on noexec %+v", c)
	}
}

// macOS: no L1 (SIP, and the shim is a Linux library), and so no L2 either: the hooks write into the shim's
// log. Windows likewise. The best there is L3 and L4.
func TestDoctorOnMacOSAndWindows(t *testing.T) {
	r := doctor(fakeMachine(t, "darwin", nil, nil, "Rscript", "python3"))
	if c := check(t, r, "L1", "process recording"); c.Verdict != "no" || !strings.Contains(c.Reason, "System Integrity Protection") {
		t.Fatalf("L1 %+v", c)
	}
	for _, item := range []string{"R (ktonrec)", "Python (ktonrec.py)"} {
		if c := check(t, r, "L2", item); c.Verdict != "no" || !strings.Contains(c.Reason, "needs L1 (L1 no)") {
			t.Fatalf("L2 %s %+v", item, c)
		}
	}
	if r.Place.System != "macOS" || strings.Contains(r.Answer, "L1 for") || strings.Contains(r.Answer, "L2 for") {
		t.Fatalf("place %+v, answer %q", r.Place, r.Answer)
	}
	r = doctor(fakeMachine(t, "windows", nil, nil, "Rscript"))
	if c := check(t, r, "L1", "process recording"); c.Verdict != "no" || !strings.Contains(c.Reason, "not supported") {
		t.Fatalf("L1 on Windows %+v", c)
	}
}

// A Posit Workbench session is told by its environment: the IDE and the launcher.
func TestDoctorSeesAPositWorkbenchSession(t *testing.T) {
	cases := []struct {
		env           map[string]string
		ide, launcher string
	}{
		{map[string]string{"RS_SERVER_URL": "https://wb.example.invalid/", "RSTUDIO": "1", "SLURM_JOB_ID": "7"}, "RStudio Pro", "slurm"},
		{map[string]string{"POSIT_PRODUCT": "WORKBENCH", "POSITRON": "1", "KUBERNETES_SERVICE_HOST": "10.0.0.1"}, "Positron", "kubernetes"},
		{map[string]string{"RSTUDIO_PROGRAM_MODE": "server", "TERM_PROGRAM": "vscode"}, "VS Code", "local"},
	}
	for _, c := range cases {
		r := doctor(fakeMachine(t, "linux", c.env, nil))
		if r.Place.Workbench != c.ide || r.Place.Launcher != c.launcher {
			t.Fatalf("%v: place %+v", c.env, r.Place)
		}
		if !strings.Contains(r.Answer, "Posit Workbench ("+c.launcher+", "+c.ide+")") {
			t.Fatalf("answer %q", r.Answer)
		}
		if w := check(t, r, "place", "Posit Workbench"); !strings.Contains(w.Reason, "not checked: whether the sessions Workbench starts get the recorder's variables") || strings.Contains(w.Reason, "later version") {
			t.Fatalf("Workbench row %+v", w)
		}
	}
	if c := check(t, doctor(fakeMachine(t, "linux", nil, map[string]string{"/.dockerenv": ""})), "place", "container"); !strings.Contains(c.Reason, "the L1 row's probe shows whether it loads here") || strings.Contains(c.Reason, "later version") {
		t.Fatalf("container row %+v", c)
	}
	if r := doctor(fakeMachine(t, "linux", map[string]string{"RSTUDIO": "1"}, nil)); r.Place.Workbench != "" {
		t.Fatalf("desktop RStudio taken for Workbench: %+v", r.Place)
	}
}

func runtimeArch() string { return realDoctorEnv().goarch }

// kton-review on #614: mountinfo escapes a space in a mount point as \040; the longest match wins, an inner
// mount without noexec included, and /home/user is not a prefix of /home/username.
func TestDoctorNoexecMatchReadsEscapedMountPoints(t *testing.T) {
	mi := "22 1 0:21 / / rw,relatime - ext4 /dev/sda rw\n" +
		"40 22 0:35 / /mnt/my\\040tools rw,noexec - tmpfs tmpfs rw\n" +
		"41 22 0:36 / /home/user rw,noexec - tmpfs tmpfs rw\n" +
		"42 41 0:37 / /home/user/ok rw - tmpfs tmpfs rw\n"
	e := doctorEnv{readFile: func(string) ([]byte, error) { return []byte(mi), nil }}
	for _, c := range []struct{ path, want string }{
		{"/mnt/my tools/bin/shim", "/mnt/my tools"},
		{"/home/user/bin/shim", "/home/user"},
		{"/home/user/ok/shim", ""},
		{"/home/username/shim", ""},
	} {
		if got := noexecMount(e, c.path); got != c.want {
			t.Errorf("noexecMount(%q) = %q, want %q", c.path, got, c.want)
		}
	}
}

// K3: the doctor says whether publish signs what a result is based on, from claims.allowedModules.
func TestDoctorSaysWhetherPublishSignsTheBasedOn(t *testing.T) {
	files := map[string]string{}
	e := fakeMachine(t, "linux", nil, files)
	proj := filepath.Join(e.home, "proj")
	put(t, filepath.Join(proj, ".kton", "cockpit.config.json"), "{}\n")
	e.dir = proj
	cfg := filepath.Join(proj, ".kton", "cockpit.config.json")
	files[cfg] = `{"claims": {"allowedTemplates": ["describes"]}}`
	if c := check(t, doctor(e), "publish", "publish signs what a result is based on"); c.Verdict != "no" || !strings.Contains(c.Fix, "claims.allowedModules") {
		t.Errorf("not admitted: %+v", c)
	}
	files[cfg] = `{"claims": {"allowedModules": ["push", "recorder"]}}`
	if c := check(t, doctor(e), "publish", "publish signs what a result is based on"); c.Verdict != "works" || c.Fix != "" {
		t.Errorf("admitted: %+v", c)
	}
}

// ADR-031: the doctor says whether a claim said here goes to the branch's scope; no row without branches.
func TestDoctorSaysWhetherClaimsGoToTheBranchScope(t *testing.T) {
	files := map[string]string{}
	e := fakeMachine(t, "linux", nil, files)
	proj := filepath.Join(e.home, "proj")
	put(t, filepath.Join(proj, ".kton", "cockpit.config.json"), "{}\n")
	e.dir = proj
	cfg := filepath.Join(proj, ".kton", "cockpit.config.json")
	const item = "claims go to your branch's scope"
	files[cfg] = `{"claims": {}}`
	if c := check(t, doctor(e), "publish", item); c.Verdict != "no" || !strings.Contains(c.Fix, `"defaultScope": "branch"`) || !strings.Contains(c.Fix, "cockpit init") {
		t.Errorf("off: %+v", c)
	}
	files[cfg] = `{"claims": {"defaultScope": "branch"}}`
	if c := check(t, doctor(e), "publish", item); c.Verdict != "works" || c.Fix != "" {
		t.Errorf("on: %+v", c)
	}
	files[cfg] = `{"repo": {"mode": "improve"}, "claims": {}}`
	for _, c := range doctor(e).Checks {
		if c.Item == item {
			t.Errorf("improve has no branches, no row: %+v", c)
		}
	}
}

// storytelling 15.12.: the doctor says whether a new version will be linked (the based-on template, which
// cockpit init does not write); no row in improve.
func TestDoctorSaysWhetherANewVersionIsLinked(t *testing.T) {
	files := map[string]string{}
	e := fakeMachine(t, "linux", nil, files)
	proj := filepath.Join(e.home, "proj")
	put(t, filepath.Join(proj, ".kton", "cockpit.config.json"), "{}\n")
	e.dir = proj
	cfg := filepath.Join(proj, ".kton", "cockpit.config.json")
	tpl := filepath.Join(proj, ".kton", "templates", "based-on.json")
	const item = "a new version is linked to the one before (based-on)"
	files[cfg] = `{"claims": {"allowedTemplates": ["describes", "rationale"]}}`
	if c := check(t, doctor(e), "publish", item); c.Verdict != "no" || !strings.Contains(c.Fix, "based-on.json") {
		t.Errorf("not allowed: %+v", c)
	}
	files[cfg] = `{"claims": {"allowedTemplates": ["based-on"]}}`
	if c := check(t, doctor(e), "publish", item); c.Verdict != "no" {
		t.Errorf("allowed, no template file: %+v", c)
	}
	files[tpl] = `{"name": "based-on"}`
	if c := check(t, doctor(e), "publish", item); c.Verdict != "works" || c.Fix != "" {
		t.Errorf("allowed and there: %+v", c)
	}
	files[cfg] = `{"repo": {"mode": "improve"}, "claims": {}}`
	for _, c := range doctor(e).Checks {
		if c.Item == item {
			t.Errorf("improve, no row: %+v", c)
		}
	}
}

// A released binary, downloaded and run under its own name, with nothing else installed: the ktonwatch and
// shim rows say what works without them instead of a step only a source checkout can follow, and the cockpit
// row names the program that runs rather than asking for one called cockpit. With a cockpit on the path the
// row says whether it is this program, since the kton-recorder extension calls that one.
func TestDoctorFromAReleasedBinary(t *testing.T) {
	// R and Python are here, nothing of the recorder is: recording is missing, only L4 works, the fix is install
	e := fakeMachine(t, "linux", nil, map[string]string{}, "Rscript", "python3")
	e.self = "/opt/beta/cockpit-improve"
	r := doctor(e)
	if c := check(t, r, "install", "ktonwatch"); c.Verdict != "missing" || !strings.HasPrefix(c.Fix, "cockpit recorder install") || !strings.Contains(c.Fix, "cockpit ktonwatch serve") ||
		!strings.Contains(c.Reason, "the story of a recording") || !strings.Contains(c.Reason, "a recording needs the shim") {
		t.Fatalf("ktonwatch %+v", c)
	}
	if c := check(t, r, "L1", "process recording"); c.Verdict != "missing" || !strings.HasPrefix(c.Fix, "cockpit recorder install") || !strings.Contains(c.Reason, "nothing is recorded without it") || !strings.Contains(c.Reason, "only L4") {
		t.Fatalf("L1 %+v", c)
	}
	for _, item := range []string{"R (ktonrec)", "Python (ktonrec.py)"} {
		if c := check(t, r, "L2", item); c.Verdict != "missing" || c.Fix != "cockpit recorder install" {
			t.Fatalf("L2 %s with nothing installed %+v", item, c)
		}
	}
	if strings.Contains(r.Answer, "L1 for") || strings.Contains(r.Answer, "L2 for") || !strings.HasSuffix(r.Answer, "Recording is not installed: cockpit recorder install.") {
		t.Fatalf("answer %q", r.Answer)
	}
	c := check(t, r, "install", "cockpit")
	if c.Verdict != "works" || !strings.Contains(c.Reason, "/opt/beta/cockpit-improve runs") ||
		!strings.Contains(c.Fix, "kton.recorder.cockpitPath to /opt/beta/cockpit-improve") || !strings.Contains(c.Fix, filepath.Join(e.home, ".local", "bin", "cockpit")) {
		t.Fatalf("cockpit, none on the path %+v", c)
	}

	// the extension runs <home>/.local/bin/cockpit (or kton.recorder.cockpitPath), never the cockpit first on PATH
	e = fakeMachine(t, "linux", nil, map[string]string{}, "cockpit")
	ext := filepath.Join(e.home, ".local", "bin", "cockpit")
	e.exists = func(p string) bool { return p == ext }
	e.self = "/opt/beta/cockpit-improve"
	e.sameFile = func(a, b string) bool { return false }
	if c := check(t, doctor(e), "install", "cockpit"); c.Verdict != "falls back" || !strings.Contains(c.Reason, ext) || !strings.Contains(c.Fix, "cockpitPath") {
		t.Fatalf("cockpit, another at the extension's path %+v", c)
	}
	e.sameFile = func(a, b string) bool { return a == ext && b == "/opt/beta/cockpit-improve" }
	if c := check(t, doctor(e), "install", "cockpit"); c.Verdict != "works" || c.Fix != "" || !strings.Contains(c.Reason, "unless kton.recorder.cockpitPath is set") {
		t.Fatalf("cockpit, this one at the extension's path %+v", c)
	}
	// another cockpit on PATH (/usr/bin/cockpit) does not matter to the extension: this one at its path works
	e.self, e.sameFile = ext, func(a, b string) bool { return a == b }
	if c := check(t, doctor(e), "install", "cockpit"); c.Verdict != "works" || strings.Contains(c.Reason, "/usr/bin/cockpit") {
		t.Fatalf("cockpit, this one at the extension's path with another on PATH %+v", c)
	}
	// this program first on PATH does not hide a stale cockpit at the extension's path
	e.self = "/usr/bin/cockpit"
	if c := check(t, doctor(e), "install", "cockpit"); c.Verdict != "falls back" || !strings.Contains(c.Reason, ext) {
		t.Fatalf("cockpit, this one on PATH and another at the extension's path %+v", c)
	}
}
