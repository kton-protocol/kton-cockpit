package recordermod

import (
	"context"
	"debug/elf"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/kton-protocol/kton-cockpit/cockpit/module"
	"github.com/kton-protocol/kton-cockpit/recorder/watch"
)

// `cockpit recorder doctor` tells a person how their work can be recorded where they are, layer by layer,
// best first: L1 process recording (the shim), L2 language hooks (R, Python, Positron), L3 file analysis
// (an analyser per language proposes steps), L4 declaring a step by hand. It changes none of the person's
// files and prints fixes as suggestions. What it does write is temporary: one file in .kton (is it
// writable?), and a temp folder per probe, removed again. L1 is proved by default: cat of a temp file runs
// under the shim, with a log of its own (milliseconds). With --probe, R and Python are proved the same way:
// Rscript with the recorder's R profile, which sources the person's ~/.Rprofile (so their code runs, and a
// heavy profile is slow), and python3 with the installed IPython startup file.
//
// Not yet: the Posit Workbench environment paths, the tool recipes, built-in analysers (L3 is what the
// registered story heuristics cover).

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
	cache    string // the user's cache folder: ktonwatch's store, with the registered heuristics
	// probe runs the L1 probe on a shim; nil: not probed (the row stays "ready").
	probe func(shim string) probeResult
	// probeR and probePython run the L2 probes (doctor --probe); nil: not probed.
	probeR      func(rscript, shim, rdir string) probeResult
	probePython func(python, shim, startup string) probeResult
	// hasModule: a module of that name is linked into this program (improve: the beta's backend).
	hasModule func(string) bool
}

func realDoctorEnv() doctorEnv {
	wd, _ := os.Getwd()
	home, _ := os.UserHomeDir()
	cache, err := os.UserCacheDir()
	if err != nil {
		cache = filepath.Join(home, ".cache")
	}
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
		readFile: os.ReadFile, dir: wd, home: home, self: self, cache: cache,
		probe:     func(shim string) probeResult { return probeShim(context.Background(), shim) },
		hasModule: func(name string) bool { _, ok := module.Lookup(name); return ok },
		sameFile: func(a, b string) bool {
			sa, err1 := os.Stat(a)
			sb, err2 := os.Stat(b)
			return err1 == nil && err2 == nil && os.SameFile(sa, sb)
		},
		exists: func(p string) bool { _, err := os.Stat(p); return err == nil },
		watchUp: func(url string) bool {
			// ktonwatch, not whatever answers there: its /api/config is a JSON object with "web"
			cl := http.Client{Timeout: time.Second}
			r, err := cl.Get(strings.TrimSuffix(url, "/") + "/api/config")
			if err != nil {
				return false
			}
			defer r.Body.Close()
			var cfg map[string]any
			if r.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&cfg) != nil {
				return false
			}
			_, ok := cfg["web"]
			return ok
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
	Verdict string `json:"verdict"` // works (probed, or nothing to probe), ready (in place, not probed), falls back, missing, no
	Reason  string `json:"reason"`
	Fix     string `json:"fix,omitempty"`
	// Probe is what a probe ran and saw, on the rows a probe decided (L1; L2 with --probe).
	Probe *probeResult `json:"probe,omitempty"`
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
	e := realDoctorEnv()
	if o.probe {
		e.probeR = func(rscript, shim, rdir string) probeResult { return probeR(ctx, rscript, shim, rdir) }
		e.probePython = func(python, shim, startup string) probeResult { return probePython(ctx, python, shim, startup) }
	}
	r := doctorWith(ctx, e)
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
		add(doctorCheck{Area: "place", Item: "container", Verdict: "works", Reason: "in a " + p.Container + " container: a mount with noexec or a seccomp profile can block the shim; the L1 row's probe shows whether it loads here"})
	}
	if p.Workbench != "" {
		add(doctorCheck{Area: "place", Item: "Posit Workbench", Verdict: "works", Reason: "a Workbench session (" + p.Workbench + ", launcher " + p.Launcher + "); not checked: whether the sessions Workbench starts get the recorder's variables (LD_PRELOAD and the KTON_TRACE ones come from the launcher's environment, not from this shell)"})
	}

	// the install, and L1: the shim in place, then a small program run under it
	prefix := e.getenv("KTON_PREFIX")
	if prefix == "" {
		prefix = filepath.Join(e.home, ".local")
	}
	shim := filepath.Join(prefix, "lib", "kton", "libktontrace.so")
	const install = "cockpit recorder install"
	l1 := doctorCheck{Area: "L1", Item: "process recording"}
	switch {
	case p.OS == "darwin":
		l1.Verdict, l1.Reason = "no", "the shim needs Linux: on macOS, System Integrity Protection strips DYLD_INSERT_LIBRARIES from system programs, and the shim is a Linux library; L3 and L4 work here"
	case p.OS != "linux":
		l1.Verdict, l1.Reason = "no", "the shim needs Linux (WSL and Linux containers count); "+p.OS+" is not supported; L3 and L4 work here"
	case !e.exists(shim):
		l1.Verdict, l1.Reason, l1.Fix = "missing", "no shim at "+shim+": nothing is recorded without it (the R and Python hooks write into its log), so only L4, declaring a step by hand, works (and L3 where a story heuristic is registered)",
			install+" (places the release asset libktontrace-linux-"+p.Arch+".so given with --shim or lying beside this program, else builds the shim with cc), or set KTON_PREFIX to where it is installed"
	default:
		if why := shimArch(shim, p.Arch); why != "" {
			l1.Verdict, l1.Reason, l1.Fix = "no", why, install+" (with the release asset for "+p.Arch+", or a C compiler here)"
		} else if mnt := noexecMount(e, shim); mnt != "" {
			l1.Verdict, l1.Reason, l1.Fix = "no", "the shim lies on "+mnt+", mounted noexec: it cannot be loaded", install+" --prefix <a folder on another mount> (and KTON_PREFIX set to it)"
		} else if e.probe == nil {
			l1.Verdict, l1.Reason = "ready", "the shim is installed for "+p.Arch+"; not probed"
		} else {
			pr := e.probe(shim)
			l1.Probe = &pr
			switch {
			case pr.ok:
				l1.Verdict, l1.Reason = "works", fmt.Sprintf("a program under the shim was recorded (%s, %d ms)", pr.Saw, pr.MS)
			case pr.timeout:
				l1.Verdict, l1.Reason = "ready", "the shim is installed for "+p.Arch+", but "+pr.why
			default:
				l1.Verdict, l1.Reason, l1.Fix = "no", pr.why, install+" (puts a shim for this machine in place and probes it)"
			}
		}
	}
	watch, from := watchURL(e)
	switch {
	case e.watchUp(watch):
		add(doctorCheck{Area: "install", Item: "ktonwatch", Verdict: "works", Reason: "ktonwatch answers at " + watch + " (" + from + ")"})
	case inPath(e, "ktonwatch", prefix):
		add(doctorCheck{Area: "install", Item: "ktonwatch", Verdict: "falls back", Reason: "installed, but no ktonwatch answers at " + watch + " (" + from + "): recordings are kept and shown once it runs", Fix: "ktonwatch serve"})
	default:
		add(doctorCheck{Area: "install", Item: "ktonwatch", Verdict: "missing",
			Reason: "no ktonwatch answers at " + watch + " (" + from + ") and none is installed: the extension's live view, the story of a recording and check-in of recorded steps need it (and a recording needs the shim, L1); publish of a declared step, check-out and doctor do not",
			Fix:    install + " (puts ktonwatch in front of this program's ktonwatch verb; or run: cockpit ktonwatch serve)"})
	}
	add(cockpitCheck(e, prefix))

	add(l1)

	// L2: the hooks write their command boundaries into the shim's log, so they need L1
	share := filepath.Join(prefix, "share", "kton")
	add(l2R(e, l1, shim, filepath.Join(share, "r")))
	add(l2Python(e, l1, shim))

	// L3: which languages the folder has (the project, or here before setup), and which a registered story
	// heuristic reads
	root := p.Project
	if root == "" {
		root = e.dir
	}
	if root != "" {
		r.Languages = countLanguages(root)
		langs := make([]string, 0, len(r.Languages))
		for l := range r.Languages {
			langs = append(langs, l)
		}
		sort.Strings(langs)
		have := analysers(e)
		for _, l := range langs {
			c := doctorCheck{Area: "L3", Item: l, Reason: plural(r.Languages[l], "file")}
			if h, ok := have[l]; ok {
				them := "them"
				if r.Languages[l] == 1 {
					them = "it"
				}
				c.Verdict, c.Reason = "works", c.Reason+"; the story heuristic "+h+" proposes steps from "+them+" (in the story: Reconstruct with…)"
			} else if builtinAnalysers[l] {
				c.Verdict, c.Reason = "works", c.Reason+"; an analyser proposes steps from them"
			} else if l == "NONMEM" {
				c.Verdict, c.Reason, c.Fix = "falls back", c.Reason+"; no NONMEM heuristic is registered, so L4 (or L1/L2 while they run)", install+" (registers the nonmem-runs heuristic)"
			} else {
				c.Verdict, c.Reason = "falls back", c.Reason+"; no analyser yet, so L4 (or L1/L2 while they run)"
			}
			add(c)
		}
	}

	// L4: always, given a project to write to
	if p.Project == "" {
		fix := "cockpit init in the project folder"
		if e.hasModule != nil && e.hasModule("improve") {
			fix = "cockpit improve setup --server <URL> --root <FOLDER>/<your subfolder> --dir <project folder> (it writes .kton; then run doctor there)"
		}
		add(doctorCheck{Area: "L4", Item: "declare by hand", Verdict: "no", Reason: "not in a kton project (no .kton above " + e.dir + ")", Fix: fix})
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

// builtinAnalysers are the languages the recorder's analyser registry reads; the others are planned.
var builtinAnalysers = watch.AnalyserLanguages()

// heuristicLanguage are the languages of the story heuristics the recorder ships, by their registered name.
var heuristicLanguage = map[string]string{"nonmem-runs": "NONMEM"}

// analysers are the languages L3 reads here: a story heuristic the recorder knows, registered with ktonwatch
// (its store, heuristics.json) and executable. Language → the heuristic's name.
func analysers(e doctorEnv) map[string]string {
	out := map[string]string{}
	if e.cache == "" {
		return out
	}
	b, err := e.readFile(heuristicsFile(e.cache))
	if err != nil {
		return out
	}
	var m map[string]string
	if json.Unmarshal(b, &m) != nil {
		return out
	}
	for name, script := range m {
		if l, ok := heuristicLanguage[name]; ok && e.exists(script) {
			out[l] = name
		}
	}
	return out
}

func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return fmt.Sprintf("%d %ss", n, word)
}

// watchURL is the address ktonwatch is asked at, and where it came from: $KTON_WATCH, else the kton-recorder
// extension's setting kton.recorder.viewerUrl in a settings file of Positron or VS Code (remote first), else
// the default.
func watchURL(e doctorEnv) (string, string) {
	if w := e.getenv("KTON_WATCH"); w != "" {
		return w, "KTON_WATCH"
	}
	for _, f := range []string{
		".positron-server/data/Machine/settings.json", ".vscode-server/data/Machine/settings.json",
		".config/Positron/User/settings.json", ".config/Code/User/settings.json",
		"Library/Application Support/Positron/User/settings.json", "Library/Application Support/Code/User/settings.json",
	} {
		path := filepath.Join(e.home, filepath.FromSlash(f))
		b, err := e.readFile(path)
		if err != nil {
			continue
		}
		if m := viewerSetting.FindSubmatch(b); m != nil {
			return string(m[1]), "kton.recorder.viewerUrl in " + path
		}
	}
	return "http://127.0.0.1:8378", "the default address"
}

// viewerSetting finds the setting in a settings file (JSON with comments: not parsed, matched).
var viewerSetting = regexp.MustCompile(`"kton\.recorder\.viewerUrl"\s*:\s*"([^"]+)"`)

// l2R is the R row: R on the path, the R profile installed, and with --probe Rscript run under the shim.
func l2R(e doctorEnv, l1 doctorCheck, shim, rdir string) doctorCheck {
	c := doctorCheck{Area: "L2", Item: "R (ktonrec)"}
	profile := filepath.Join(rdir, "Rprofile-kton.R")
	rscript, err := e.lookPath("Rscript")
	switch {
	case err != nil:
		c.Verdict, c.Reason = "no", "Rscript is not on the path"
	case l1.Verdict == "missing":
		c.Verdict, c.Reason, c.Fix = "missing", "the R hook is not installed, and it writes its command boundaries into the shim's log, so it needs L1 (L1 missing)", "cockpit recorder install"
	case l1.Verdict != "works" && l1.Verdict != "ready":
		c.Verdict, c.Reason = "no", "the R hook writes its command boundaries into the shim's log, so it needs L1 (L1 "+l1.Verdict+")"
	case !e.exists(profile):
		c.Verdict, c.Reason, c.Fix = "missing", "R is here, the recorder's R profile is not ("+profile+")", "cockpit recorder install"
	case e.probeR == nil || l1.Verdict != "works":
		c.Verdict, c.Reason = "ready", "R and the recorder's R profile are here; not probed (doctor --probe runs Rscript under the shim; it runs your ~/.Rprofile)"
	default:
		pr := e.probeR(rscript, shim, rdir)
		c.Probe = &pr
		switch {
		case pr.ok:
			c.Verdict, c.Reason = "works", fmt.Sprintf("Rscript under the shim wrote its command boundaries around the read (%s, %d ms)", pr.Saw, pr.MS)
		case pr.timeout:
			c.Verdict, c.Reason = "ready", pr.why
		default:
			c.Verdict, c.Reason, c.Fix = "no", pr.why, "cockpit recorder install (puts the R profile in place), then look at your ~/.Rprofile"
		}
	}
	return c
}

// l2Python is the Python row: the hook loads only in an IPython kernel (Positron's Python console) that runs
// under the shim, from the startup file install puts in place; plain python3 scripts get L1 alone.
func l2Python(e doctorEnv, l1 doctorCheck, shim string) doctorCheck {
	c := doctorCheck{Area: "L2", Item: "Python (ktonrec.py)"}
	dir := e.getenv("IPYTHONDIR")
	if dir == "" {
		dir = filepath.Join(e.home, ".ipython")
	}
	startup := filepath.Join(dir, "profile_default", "startup", "50-kton.py")
	python, err := e.lookPath("python3")
	switch {
	case err != nil:
		c.Verdict, c.Reason = "no", "python3 is not on the path"
	case l1.Verdict == "missing":
		c.Verdict, c.Reason, c.Fix = "missing", "the Python hook is not installed, and it writes its command boundaries into the shim's log, so it needs L1 (L1 missing)", "cockpit recorder install"
	case l1.Verdict != "works" && l1.Verdict != "ready":
		c.Verdict, c.Reason = "no", "the Python hook writes its command boundaries into the shim's log, so it needs L1 (L1 "+l1.Verdict+")"
	case !e.exists(startup):
		c.Verdict, c.Reason, c.Fix = "missing", "python3 is here, the IPython startup file that loads the hook is not ("+startup+"); python scripts are recorded by L1 without command boundaries", "cockpit recorder install"
	case e.probePython == nil || l1.Verdict != "works":
		c.Verdict, c.Reason = "ready", "the IPython startup file is here: an IPython kernel (Positron's Python console) under the shim gets command boundaries, a plain python3 script only L1; not probed (doctor --probe)"
	default:
		pr := e.probePython(python, shim, startup)
		c.Probe = &pr
		switch {
		case pr.ok && pr.note != "":
			c.Verdict, c.Reason = "falls back", "the hook works under the shim ("+pr.Saw+"), but "+pr.note
			c.Fix = "python3 -m pip install ipykernel (or use the Python Positron starts)"
		case pr.ok:
			c.Verdict, c.Reason = "works", fmt.Sprintf("an IPython kernel under the shim gets command boundaries (%s, %d ms)", pr.Saw, pr.MS)
		case pr.timeout:
			c.Verdict, c.Reason = "ready", pr.why
		default:
			c.Verdict, c.Reason, c.Fix = "no", pr.why, "cockpit recorder install (puts the startup file in place)"
		}
	}
	return c
}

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
	var l1Probed bool
	var l2, l3 []string
	for _, c := range r.Checks {
		switch {
		case c.Area == "L1":
			l1, l1Probed = c.Verdict, c.Probe != nil && c.Probe.Ran
		case c.Area == "L4":
			l4 = c.Verdict
		case c.Area == "L2" && (c.Verdict == "ready" || c.Verdict == "works"):
			l2 = append(l2, strings.Fields(c.Item)[0])
		case c.Area == "L3" && c.Verdict == "works":
			l3 = append(l3, c.Item)
		}
	}
	var best []string
	switch {
	case l1 == "works":
		best = append(best, "L1 for every program started under it (probed)")
	case l1 == "ready" && l1Probed:
		best = append(best, "L1 for every program started under it (installed; the probe timed out)")
	case l1 == "ready":
		best = append(best, "L1 for every program started under it (installed, not probed)")
	case len(l2) > 0:
		best = append(best, "L2 for "+strings.Join(l2, " and ")+" (L1 "+l1+")")
	}
	if len(l3) > 0 {
		best = append(best, "L3 for "+strings.Join(l3, ", "))
	}
	switch {
	case l4 == "works" && len(best) == 0:
		best = append(best, "L4 by hand")
	case l4 == "works":
		best = append(best, "L4 by hand for the rest")
	default:
		best = append(best, "L4 needs a kton project")
	}
	line := "This place: " + where + ". Best layer: " + strings.Join(best, "; ") + "."
	if l1 == "missing" {
		line += " Recording is not installed: cockpit recorder install."
	}
	return line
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
