package recordermod

import (
	"context"
	"debug/elf"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/kton-protocol/kton-cockpit/recorder/watch"
)

// `cockpit recorder doctor` tells a person how their work can be recorded where they are, layer by layer,
// best first: L1 process recording (the shim), L2 language hooks (R, Python, Positron), L3 file analysis
// (an analyser per language proposes steps), L4 declaring a step by hand. It changes nothing: it writes
// only one temp file in .kton, removed again, and prints fixes as suggestions.
//
// Step 1 of the plan: the place, the recorder's install, L4, the L3 count, the answer line, the table and
// --json. The L1/L2 probes, the Posit Workbench environment paths and the tool recipes come next.

// doctorEnv is what the doctor reads of the machine; a test fakes it. Its one network read is ktonwatch's
// /api/sessions at $KTON_WATCH (default the loopback address), with a one-second timeout.
type doctorEnv struct {
	goos, goarch string
	getenv       func(string) string
	lookPath     func(string) (string, error)
	readFile     func(string) ([]byte, error)
	exists       func(string) bool
	dir          string // where it was asked: the project folder is found upward from here
	home         string
	watchUp      func(url string) bool
	// self is the program that runs (os.Executable, links resolved): the cockpit, whatever it is called
	// (cockpit, cockpit-improve, cockpit-recorder-linux-amd64 as downloaded); "" when it cannot be told.
	self     string
	sameFile func(a, b string) bool
}

func realDoctorEnv() doctorEnv {
	wd, _ := os.Getwd()
	home, _ := os.UserHomeDir()
	self, err := os.Executable()
	if err == nil {
		if r, err := filepath.EvalSymlinks(self); err == nil {
			self = r
		}
	} else {
		self = ""
	}
	return doctorEnv{
		goos: runtime.GOOS, goarch: runtime.GOARCH, getenv: os.Getenv, lookPath: exec.LookPath,
		readFile: os.ReadFile, dir: wd, home: home, self: self,
		sameFile: func(a, b string) bool {
			sa, err1 := os.Stat(a)
			sb, err2 := os.Stat(b)
			return err1 == nil && err2 == nil && os.SameFile(sa, sb)
		},
		exists: func(p string) bool { _, err := os.Stat(p); return err == nil },
		watchUp: func(url string) bool {
			cl := http.Client{Timeout: time.Second}
			r, err := cl.Get(strings.TrimSuffix(url, "/") + "/api/sessions")
			if err != nil {
				return false
			}
			r.Body.Close()
			return r.StatusCode == http.StatusOK
		},
	}
}

// doctorPlace is where the doctor runs.
type doctorPlace struct {
	OS        string `json:"os"`                  // linux, darwin, windows
	Arch      string `json:"arch"`                // amd64, arm64
	System    string `json:"system,omitempty"`    // the distribution's name, macOS, Windows
	Kernel    string `json:"kernel,omitempty"`    // Linux kernel release
	WSL       bool   `json:"wsl,omitempty"`       // Linux under Windows (WSL)
	Container string `json:"container,omitempty"` // docker, podman, kubernetes; empty when none is seen
	Workbench string `json:"workbench,omitempty"` // a Posit Workbench session: its IDE as far as the environment says
	Launcher  string `json:"launcher,omitempty"`  // kubernetes, slurm, local: where its session was started
	Project   string `json:"project,omitempty"`   // the folder with .kton, found upward; empty outside a checkout
}

// doctorCheck is one row of the table: what was looked at, its verdict, why, and what to change.
type doctorCheck struct {
	Area    string `json:"area"`    // place, install, L1, L2, L3, L4
	Item    string `json:"item"`    // what was looked at
	Verdict string `json:"verdict"` // works, ready (in place, not probed yet), falls back, missing, no
	Reason  string `json:"reason"`
	Fix     string `json:"fix,omitempty"`
}

// DoctorCheck is one row of doctor: an area, the item looked at, a verdict, why, and how to fix it.
type DoctorCheck = doctorCheck

// extraChecks are rows a backend adds to doctor (SetDoctorChecks); nil: none.
var extraChecks func(ctx context.Context, root string) []DoctorCheck

// SetDoctorChecks lets a backend linked into the cockpit add its own rows to doctor, after the recorder's
// layers (cockpit-improve: the server, sign-in, CLI and tools rows, area "improve"). f is called with the
// project root (the folder doctor runs in when there is no project). Like doctor, f only reads: it changes no
// file. A later call replaces an earlier one.
func SetDoctorChecks(f func(ctx context.Context, root string) []DoctorCheck) { extraChecks = f }

type doctorReport struct {
	Answer string        `json:"answer"`
	Place  doctorPlace   `json:"place"`
	Checks []doctorCheck `json:"checks"`
	// Languages counts the script files per language in the project (names only, never their content).
	Languages map[string]int `json:"languages,omitempty"`
}

func cmdDoctor(ctx context.Context, args []string) error {
	o, pos, err := parse("doctor", args)
	if err != nil {
		return err
	}
	if len(pos) != 0 {
		return usage("doctor")
	}
	r := doctorWith(ctx, realDoctorEnv())
	if o.json {
		return printJSON(r)
	}
	fmt.Println(r.Answer)
	fmt.Println()
	w := map[string]int{"area": 4, "item": 4, "verdict": 7}
	for _, c := range r.Checks {
		w["area"] = max(w["area"], len(c.Area))
		w["item"] = max(w["item"], len(c.Item))
		w["verdict"] = max(w["verdict"], len(c.Verdict))
	}
	for _, c := range r.Checks {
		fmt.Printf("%-*s  %-*s  %-*s  %s\n", w["area"], c.Area, w["item"], c.Item, w["verdict"], c.Verdict, c.Reason)
		if c.Fix != "" {
			fmt.Printf("%-*s  %-*s  %-*s  fix: %s\n", w["area"], "", w["item"], "", w["verdict"], "", c.Fix)
		}
	}
	return nil
}

func doctor(e doctorEnv) doctorReport {
	r := doctorReport{Place: place(e)}
	add := func(c doctorCheck) { r.Checks = append(r.Checks, c) }
	p := r.Place

	// the place
	sys := p.System
	if sys == "" {
		sys = p.OS
	}
	if p.WSL {
		sys += " under WSL"
	}
	add(doctorCheck{Area: "place", Item: "system", Verdict: "works", Reason: sys + ", " + p.Arch})
	if p.Container != "" {
		add(doctorCheck{Area: "place", Item: "container", Verdict: "works", Reason: "in a " + p.Container + " container: a mount with noexec or a seccomp profile can block the shim (probed in a later version)"})
	}
	if p.Workbench != "" {
		add(doctorCheck{Area: "place", Item: "Posit Workbench", Verdict: "works", Reason: "a Workbench session (" + p.Workbench + ", launcher " + p.Launcher + "); how the environment reaches its sessions is checked in a later version"})
	}

	// the install, and L1 as far as the install says
	prefix := e.getenv("KTON_PREFIX")
	if prefix == "" {
		prefix = filepath.Join(e.home, ".local")
	}
	shim := filepath.Join(prefix, "lib", "kton", "libktontrace.so")
	l1 := doctorCheck{Area: "L1", Item: "process recording"}
	switch {
	case p.OS != "linux":
		l1.Verdict, l1.Reason = "no", "the shim needs Linux (WSL and Linux containers count); here the best is L2"
	case !e.exists(shim):
		l1.Verdict, l1.Reason, l1.Fix = "missing", "no shim at "+shim+"; the released builds do not carry it yet, and L2 to L4 record without it",
			"none needed for publish and check-out; from a source checkout, recorder/install.sh installs it (or set KTON_PREFIX to where it installed)"
	default:
		if why := shimArch(shim, p.Arch); why != "" {
			l1.Verdict, l1.Reason, l1.Fix = "no", why, "build it on this machine: recorder/install.sh"
		} else if mnt := noexecMount(e, shim); mnt != "" {
			l1.Verdict, l1.Reason, l1.Fix = "no", "the shim lies on "+mnt+", mounted noexec: it cannot be loaded", "install to a folder on another mount (KTON_PREFIX)"
		} else {
			l1.Verdict, l1.Reason = "ready", "the shim is installed for "+p.Arch+"; not probed yet (a later version runs a small program under it)"
		}
	}
	watch := e.getenv("KTON_WATCH")
	if watch == "" {
		watch = "http://127.0.0.1:8378"
	}
	switch {
	case e.watchUp(watch):
		add(doctorCheck{Area: "install", Item: "ktonwatch", Verdict: "works", Reason: "answers at " + watch})
	case inPath(e, "ktonwatch", prefix):
		add(doctorCheck{Area: "install", Item: "ktonwatch", Verdict: "falls back", Reason: "installed but not running: recordings are kept and shown once it runs", Fix: "ktonwatch serve"})
	default:
		// ktonwatch is not in the released builds until ADR-033 folds it into the recorder module (section 5);
		// a person with a released binary has nothing to install, so the fix says what works without it.
		add(doctorCheck{Area: "install", Item: "ktonwatch", Verdict: "missing",
			Reason: "not installed; the released builds do not carry it yet: the kton-recorder extension's live view of recordings needs it, publish, story, check-out and doctor do not",
			Fix:    "none needed for publish and check-out; from a source checkout, recorder/install.sh installs it"})
	}
	add(cockpitCheck(e, prefix))

	add(l1)

	// L2: what is there to hook into; the probes come in a later version
	for _, t := range []struct{ prog, what string }{{"R", "R (ktonrec)"}, {"python3", "Python (ktonrec.py)"}} {
		if _, err := e.lookPath(t.prog); err == nil {
			add(doctorCheck{Area: "L2", Item: t.what, Verdict: "ready", Reason: t.prog + " is on the path; not probed yet"})
		} else {
			add(doctorCheck{Area: "L2", Item: t.what, Verdict: "no", Reason: t.prog + " is not on the path"})
		}
	}

	// L3: which languages the project has, and which have an analyser today
	if p.Project != "" {
		r.Languages = countLanguages(p.Project)
		langs := make([]string, 0, len(r.Languages))
		for l := range r.Languages {
			langs = append(langs, l)
		}
		sort.Strings(langs)
		for _, l := range langs {
			c := doctorCheck{Area: "L3", Item: l, Reason: fmt.Sprintf("%d files", r.Languages[l])}
			if analysers[l] {
				c.Verdict, c.Reason = "works", c.Reason+"; an analyser proposes steps from them"
			} else {
				c.Verdict, c.Reason = "falls back", c.Reason+"; no analyser yet, so L4 (or L1/L2 while they run)"
			}
			add(c)
		}
	}

	// L4: always, given a project to write to
	if p.Project == "" {
		add(doctorCheck{Area: "L4", Item: "declare by hand", Verdict: "no", Reason: "not in a kton project (no .kton above " + e.dir + ")", Fix: "cockpit init in the project folder"})
	} else if err := writable(filepath.Join(p.Project, ".kton")); err != nil {
		add(doctorCheck{Area: "L4", Item: "declare by hand", Verdict: "no", Reason: ".kton cannot be written: " + err.Error()})
	} else {
		add(doctorCheck{Area: "L4", Item: "declare by hand", Verdict: "works", Reason: "the project's .kton can be written"})
	}

	// publish: the core asks the recorder what a result is based on only where the project admits it (K3,
	// ADR-032; admitting a module is the operator's choice, SPEC)
	if p.Project != "" {
		add(basedOnCheck(e, p.Project))
		if c, ok := branchScopeCheck(e, p.Project); ok {
			add(c)
		}
		if c, ok := versionLinkCheck(e, p.Project); ok {
			add(c)
		}
	}

	r.Answer = answer(r)
	return r
}

// doctorWith is doctor with the rows a backend added (SetDoctorChecks) after the recorder's own.
func doctorWith(ctx context.Context, e doctorEnv) doctorReport {
	r := doctor(e)
	if extraChecks == nil {
		return r
	}
	root := r.Place.Project
	if root == "" {
		root = e.dir
	}
	r.Checks = append(r.Checks, extraChecks(ctx, root)...)
	return r
}

// analysers are the languages L3 reads today, derived from the recorder's analyser registry; the others are planned.
var analysers = watch.AnalyserLanguages()

var extLanguage = map[string]string{
	".r": "R", ".rmd": "Quarto", ".qmd": "Quarto", ".py": "Python", ".ipynb": "Python", ".mod": "NONMEM",
	".ctl": "NONMEM", ".sas": "SAS", ".m": "MATLAB", ".do": "Stata", ".jl": "Julia", ".mlxtran": "Monolix",
}

// countLanguages counts script files by their name only, never reading them; it stops after 50,000 entries.
func countLanguages(root string) map[string]int {
	n := map[string]int{}
	seen := 0
	filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if seen++; seen > 50000 {
			return filepath.SkipAll
		}
		if d.IsDir() {
			switch d.Name() {
			case ".git", ".kton", "node_modules", "renv", ".venv", "__pycache__":
				return filepath.SkipDir
			}
			return nil
		}
		if l := extLanguage[strings.ToLower(filepath.Ext(d.Name()))]; l != "" {
			n[l]++
		}
		return nil
	})
	if len(n) == 0 {
		return nil
	}
	return n
}

// answer is the one line first: the place, and the best layer for each kind of work.
func answer(r doctorReport) string {
	p := r.Place
	where := p.System
	if where == "" {
		where = p.OS
	}
	if p.WSL {
		where += " (WSL)"
	}
	if p.Container != "" {
		where += ", " + p.Container + " container"
	}
	if p.Workbench != "" {
		where += ", Posit Workbench (" + p.Launcher + ", " + p.Workbench + ")"
	}
	var l1, l4 string
	var l2, l3 []string
	for _, c := range r.Checks {
		switch {
		case c.Area == "L1":
			l1 = c.Verdict
		case c.Area == "L4":
			l4 = c.Verdict
		case c.Area == "L2" && c.Verdict == "ready":
			l2 = append(l2, strings.Fields(c.Item)[0])
		case c.Area == "L3" && c.Verdict == "works":
			l3 = append(l3, c.Item)
		}
	}
	var best []string
	switch {
	case l1 == "ready":
		best = append(best, "L1 for every program started under it (installed, not probed yet)")
	case len(l2) > 0:
		best = append(best, "L2 for "+strings.Join(l2, " and ")+" (L1 "+l1+")")
	}
	if len(l3) > 0 {
		best = append(best, "L3 for "+strings.Join(l3, ", "))
	}
	if l4 == "works" {
		best = append(best, "L4 by hand for the rest")
	} else {
		best = append(best, "L4 needs a kton project")
	}
	return "This place: " + where + ". Best layer: " + strings.Join(best, "; ") + "."
}

func place(e doctorEnv) doctorPlace {
	p := doctorPlace{OS: e.goos, Arch: e.goarch}
	switch e.goos {
	case "linux":
		if b, err := e.readFile("/etc/os-release"); err == nil {
			for _, l := range strings.Split(string(b), "\n") {
				if v, ok := strings.CutPrefix(l, "PRETTY_NAME="); ok {
					p.System = strings.Trim(v, `"`)
				}
			}
		}
		if b, err := e.readFile("/proc/sys/kernel/osrelease"); err == nil {
			p.Kernel = strings.TrimSpace(string(b))
			p.WSL = strings.Contains(strings.ToLower(p.Kernel), "microsoft")
		}
		switch {
		case e.getenv("KUBERNETES_SERVICE_HOST") != "":
			p.Container = "kubernetes"
		case e.exists("/run/.containerenv"):
			p.Container = "podman"
		case e.exists("/.dockerenv"):
			p.Container = "docker"
		}
	case "darwin":
		p.System = "macOS"
	case "windows":
		p.System = "Windows"
	}
	// a Posit Workbench session says so in its environment; which IDE, as far as the environment tells
	if e.getenv("RS_SERVER_URL") != "" || e.getenv("RSTUDIO_PROGRAM_MODE") == "server" || e.getenv("POSIT_PRODUCT") != "" {
		switch {
		case e.getenv("POSITRON") != "":
			p.Workbench = "Positron"
		case e.getenv("RSTUDIO") != "":
			p.Workbench = "RStudio Pro"
		case e.getenv("VSCODE_PID") != "" || e.getenv("TERM_PROGRAM") == "vscode":
			p.Workbench = "VS Code"
		case e.getenv("JPY_PARENT_PID") != "" || e.getenv("JUPYTERHUB_USER") != "":
			p.Workbench = "Jupyter"
		default:
			p.Workbench = "IDE not told"
		}
		switch {
		case e.getenv("SLURM_JOB_ID") != "":
			p.Launcher = "slurm"
		case e.getenv("KUBERNETES_SERVICE_HOST") != "":
			p.Launcher = "kubernetes"
		default:
			p.Launcher = "local"
		}
	}
	for d := e.dir; d != ""; {
		if e.exists(filepath.Join(d, ".kton")) {
			p.Project = d
			break
		}
		up := filepath.Dir(d)
		if up == d {
			break
		}
		d = up
	}
	return p
}

// shimArch says why the shim can't load on this architecture, or "".
func shimArch(path, arch string) string {
	f, err := elf.Open(path)
	if err != nil {
		return "the shim is not a Linux library: " + err.Error()
	}
	defer f.Close()
	want := map[string]elf.Machine{"amd64": elf.EM_X86_64, "arm64": elf.EM_AARCH64}[arch]
	if want != 0 && f.Machine != want {
		return fmt.Sprintf("the shim is built for %v, this machine is %s", f.Machine, arch)
	}
	return ""
}

// noexecMount is the mount point a file lies on when that mount is noexec, else "".
func noexecMount(e doctorEnv, path string) string {
	b, err := e.readFile("/proc/self/mountinfo")
	if err != nil {
		return ""
	}
	best, opts := "", ""
	for _, l := range strings.Split(string(b), "\n") {
		f := strings.Fields(l)
		if len(f) < 6 {
			continue
		}
		mp := unescapeMount(f[4]) // mountinfo writes space, tab, newline and backslash as \040 \011 \012 \134
		if (path == mp || strings.HasPrefix(path, strings.TrimSuffix(mp, "/")+"/")) && len(mp) > len(best) {
			best, opts = mp, f[5]
		}
	}
	for _, o := range strings.Split(opts, ",") {
		if o == "noexec" {
			return best
		}
	}
	return ""
}

func unescapeMount(s string) string {
	return strings.NewReplacer(`\040`, " ", `\011`, "\t", `\012`, "\n", `\134`, `\`).Replace(s)
}

// cockpitCheck is the row for the cockpit itself. The program that runs is a cockpit whatever its name (a
// download keeps cockpit-<preset>-<os>-<arch>, a backend's build may be cockpit-improve), so the row names that
// program. What it checks is whether it is the cockpit the kton-recorder extension runs: <prefix>/bin/cockpit,
// unless the extension's setting kton.recorder.cockpitPath names another (extension.js bin()). The extension
// never looks at PATH, so neither does this row.
func cockpitCheck(e doctorEnv, prefix string) doctorCheck {
	c := doctorCheck{Area: "install", Item: "cockpit", Verdict: "works"}
	ext := filepath.Join(prefix, "bin", "cockpit")
	const unless = ", unless kton.recorder.cockpitPath is set"
	there := e.exists(ext)
	switch {
	case e.self == "" && there:
		c.Reason = "the cockpit the kton-recorder extension runs: " + ext + unless + "; publish and check-out have their verbs"
	case e.self == "":
		c.Verdict, c.Reason, c.Fix = "missing", "no cockpit at "+ext+", which the kton-recorder extension runs"+unless,
			"put the cockpit at "+ext+", or set kton.recorder.cockpitPath"
	case there && e.sameFile != nil && e.sameFile(ext, e.self):
		c.Reason = e.self + " runs, and is the cockpit the kton-recorder extension runs: " + ext + unless + "; publish and check-out have their verbs"
	case there:
		c.Verdict = "falls back"
		c.Reason = e.self + " runs; the cockpit the kton-recorder extension runs is another program: " + ext + unless
		c.Fix = "set kton.recorder.cockpitPath to " + e.self + ", or put this program at " + ext
	default:
		c.Reason = e.self + " runs: publish and check-out have their verbs; the cockpit the kton-recorder extension runs is " + ext + unless + ", and there is none there"
		c.Fix = "put this program at " + ext + ", or set kton.recorder.cockpitPath to " + e.self
	}
	return c
}

func inPath(e doctorEnv, prog, prefix string) bool {
	if _, err := e.lookPath(prog); err == nil {
		return true
	}
	return e.exists(filepath.Join(prefix, "bin", prog))
}

// writable writes and removes one temp file in dir; it creates nothing else.
func writable(dir string) error {
	f, err := os.CreateTemp(dir, "doctor-*")
	if err != nil {
		return err
	}
	f.Close()
	return os.Remove(f.Name())
}

// basedOnCheck says whether publish signs what a result is based on here: claims.allowedModules names recorder.
func basedOnCheck(e doctorEnv, project string) doctorCheck {
	c := doctorCheck{Area: "publish", Item: "publish signs what a result is based on"}
	cfg := filepath.Join(project, ".kton", "cockpit.config.json")
	b, err := e.readFile(cfg)
	var raw struct {
		Claims struct {
			AllowedModules []string `json:"allowedModules"`
		} `json:"claims"`
	}
	if err == nil {
		err = json.Unmarshal(b, &raw)
	}
	switch {
	case err != nil:
		c.Verdict, c.Reason = "no", ".kton/cockpit.config.json cannot be read: "+err.Error()
	case slices.Contains(raw.Claims.AllowedModules, "recorder"):
		c.Verdict, c.Reason = "works", "the project admits the recorder (claims.allowedModules)"
	default:
		c.Verdict, c.Reason = "no", "the project does not admit the recorder, so publish signs no based-on it finds"
		c.Fix = `cockpit recorder record on (or add "recorder" to claims.allowedModules in .kton/cockpit.config.json)`
	}
	return c
}

// branchScopeCheck: whether a claim said here goes to the branch's own scope (ADR-031: claims.defaultScope
// "branch", which cockpit init writes for a git repository). Not a row where the backend has no branches.
func branchScopeCheck(e doctorEnv, project string) (doctorCheck, bool) {
	c := doctorCheck{Area: "publish", Item: "claims go to your branch's scope"}
	b, err := e.readFile(filepath.Join(project, ".kton", "cockpit.config.json"))
	var raw struct {
		Repo struct {
			Mode string `json:"mode"`
		} `json:"repo"`
		Claims struct {
			DefaultScope string `json:"defaultScope"`
		} `json:"claims"`
	}
	if err == nil {
		err = json.Unmarshal(b, &raw)
	}
	switch {
	case err != nil:
		c.Verdict, c.Reason = "no", ".kton/cockpit.config.json cannot be read: "+err.Error()
	case raw.Repo.Mode != "" && raw.Repo.Mode != "git":
		return c, false
	case raw.Claims.DefaultScope == "branch":
		c.Verdict, c.Reason = "works", "claims.defaultScope is branch: a claim said here goes to branch/<branch>"
	default:
		c.Verdict, c.Reason = "no", "claims said here go to the repository's shared scope, not the branch's"
		c.Fix = `add "claims": {"defaultScope": "branch"} to .kton/cockpit.config.json (cockpit init writes it for a new git repository)`
	}
	return c, true
}

// versionLinkCheck (storytelling 15.12.): the story editor links a new version of a published step to the one
// before by a based-on claim, which needs the based-on template here; cockpit init does not write it. Git
// repositories only: improve keeps versions as child steps itself.
func versionLinkCheck(e doctorEnv, project string) (doctorCheck, bool) {
	c := doctorCheck{Area: "publish", Item: "a new version is linked to the one before (based-on)"}
	b, err := e.readFile(filepath.Join(project, ".kton", "cockpit.config.json"))
	var raw struct {
		Repo struct {
			Mode string `json:"mode"`
		} `json:"repo"`
		Claims struct {
			AllowedTemplates []string `json:"allowedTemplates"`
		} `json:"claims"`
	}
	if err == nil {
		err = json.Unmarshal(b, &raw)
	}
	tpl := filepath.Join(project, ".kton", "templates", "based-on.json")
	switch {
	case err != nil:
		c.Verdict, c.Reason = "no", ".kton/cockpit.config.json cannot be read: "+err.Error()
	case raw.Repo.Mode != "" && raw.Repo.Mode != "git":
		return c, false
	case contains(raw.Claims.AllowedTemplates, "based-on") && e.exists(tpl):
		c.Verdict, c.Reason = "works", "the based-on template is here and allowed: publishing a new version from the story editor links it"
	default:
		c.Verdict, c.Reason = "no", "a new version is published, but not linked to the one before: the based-on template is not here or not allowed"
		c.Fix = `put the based-on template in .kton/templates/based-on.json (as recorder/demo/program/templates/based-on.json) and add "based-on" to claims.allowedTemplates`
	}
	return c, true
}
