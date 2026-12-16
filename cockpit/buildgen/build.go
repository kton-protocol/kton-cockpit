package buildgen

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
)

// release is a version the go command can require: vX.Y.Z, with a pre-release or build suffix.
var release = regexp.MustCompile(`^v[0-9]+\.[0-9]+\.[0-9]+([-+][0-9A-Za-z.+-]*)?$`)

// Options is one build: what it holds (Spec) and how it is made.
type Options struct {
	Spec
	Output  string // the binary; default ./cockpit (cockpit.exe for windows)
	Version string // the cockpit version required and stamped; default the caller's own
	From    string // a checkout of the cockpit: its modules replace the required ones, its commit is the revision
	GOOS    string
	GOARCH  string
	Keep    bool      // keep the temporary directory
	Log     io.Writer // what the build says it does; default os.Stderr
	// Catalog is the catalog to resolve against; default the embedded one.
	Catalog *Catalog
}

// Result is what a build made.
type Result struct {
	Resolved *Resolved
	Output   string
	Dir      string // the temporary directory, when kept
}

// Build resolves the build, generates its main and go.mod in a temporary directory, builds it and checks that
// the binary says it holds exactly what was asked (ADR-033 section 3). A binary that does not is refused
// build.check and never reaches Output; what was there stays.
func Build(ctx context.Context, o Options) (*Result, error) {
	log := o.Log
	if log == nil {
		log = os.Stderr
	}
	c := o.Catalog
	if c == nil {
		var err error
		if c, err = Load(); err != nil {
			return nil, err
		}
	}
	r, err := c.Resolve(o.Spec)
	if err != nil {
		return nil, err
	}
	for _, a := range r.Added {
		fmt.Fprintln(log, a)
	}
	fmt.Fprintf(log, "preset %s: %s\n", r.Preset, strings.Join(r.Names(), " "))

	gobin, err := exec.LookPath("go")
	if err != nil {
		return nil, refuse("build.nogo", "cockpit build needs a Go toolchain (go %s or newer) on PATH; without one, take a released preset binary (cockpit-<preset>-<os>-<arch>: minimal, recorder, lanes, full)", c.Go)
	}
	version, required := o.Version, o.Version
	if o.From != "" {
		required = placeholder // replaced by the checkout; the binary says the version given
	} else if !release.MatchString(version) {
		return nil, refuse("build.unknown", "no released version to build: this cockpit says %q; give --version vX.Y.Z, or --from a checkout", version)
	}
	if version == "" {
		version = "(devel)"
	}
	from := ""
	if o.From != "" {
		if from, err = filepath.Abs(o.From); err != nil {
			return nil, err
		}
		if _, err := os.Stat(filepath.Join(from, "go.mod")); err != nil {
			return nil, refuse("build.unknown", "--from %s: no go.mod there; --from names a checkout of kton-cockpit", o.From)
		}
	}
	goos, goarch := o.GOOS, o.GOARCH
	if goos == "" {
		goos = runtime.GOOS
	}
	if goarch == "" {
		goarch = runtime.GOARCH
	}
	out := o.Output
	if out == "" {
		out = "cockpit"
		if goos == "windows" {
			out += ".exe"
		}
	}
	if out, err = filepath.Abs(out); err != nil {
		return nil, err
	}

	rev := ""
	if from != "" {
		rev = revision(ctx, from) // before the build directory below exists in the checkout
	}
	// From a checkout, the build module sits in a directory inside it and replaces its modules by paths relative
	// to it ("..", "../recorder"): the binary's build information then names no machine path (-trimpath does not
	// cover replace targets). It is removed after the build unless kept.
	dir, modFrom := "", ""
	if from != "" {
		dir, err = os.MkdirTemp(from, ".cockpit-build-")
		modFrom = ".."
	} else {
		dir, err = os.MkdirTemp("", "cockpit-build-")
	}
	if err != nil {
		return nil, err
	}
	res := &Result{Resolved: r, Output: out}
	if o.Keep {
		res.Dir = dir
		fmt.Fprintf(log, "kept: %s\n", dir)
	} else {
		defer os.RemoveAll(dir)
	}
	if err := os.WriteFile(filepath.Join(dir, "main.go"), MainSource(r), 0o644); err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(c.GoMod(r, required, modFrom)), 0o644); err != nil {
		return nil, err
	}
	env := append(os.Environ(), "GOWORK=off", "GOFLAGS=-mod=mod", "CGO_ENABLED=0")
	run := func(extra []string, args ...string) error {
		cmd := exec.CommandContext(ctx, gobin, args...)
		cmd.Dir, cmd.Env = dir, append(slices.Clone(env), extra...)
		var e bytes.Buffer
		cmd.Stdout, cmd.Stderr = &e, &e
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("go %s: %v\n%s", strings.Join(args, " "), err, e.String())
		}
		return nil
	}
	for _, u := range r.Units {
		if u.Extra && u.Version != "" {
			if err := run(nil, "get", u.Path+"@"+u.Version); err != nil {
				return nil, err
			}
		}
	}
	if err := run(nil, "mod", "tidy"); err != nil {
		return nil, err
	}
	ldflags := fmt.Sprintf("-X %s=%s", varVersion, version)
	if rev != "" {
		ldflags += fmt.Sprintf(" -X %s=%s", varRevision, rev)
	}
	build := func(goos, goarch, file string) error {
		return run([]string{"GOOS=" + goos, "GOARCH=" + goarch}, "build", "-trimpath", "-ldflags", ldflags, "-o", file, ".")
	}
	// The binary is built in the temporary directory and put at out only once the check passed, so a failing
	// build leaves whatever is at out (a working cockpit) as it was.
	built := filepath.Join(dir, "built")
	if err := build(goos, goarch, built); err != nil {
		return nil, err
	}
	// The check runs the binary: one for another platform is checked through the same main built for this one.
	probe := built
	if goos != runtime.GOOS || goarch != runtime.GOARCH {
		probe = filepath.Join(dir, "probe")
		if err := build(runtime.GOOS, runtime.GOARCH, probe); err != nil {
			return nil, err
		}
	}
	if err := checkBinary(ctx, probe, r); err != nil {
		return nil, err
	}
	if err := place(built, out); err != nil {
		return nil, err
	}
	fmt.Fprintf(log, "built %s (%s %s/%s)\n", out, version, goos, goarch)
	return res, nil
}

// place puts the built binary at out: copied beside it, then renamed over it, so out is the old file or the new
// one, never half of one (a rename within one folder replaces at once).
func place(built, out string) error {
	src, err := os.Open(built)
	if err != nil {
		return err
	}
	defer src.Close()
	tmp, err := os.CreateTemp(filepath.Dir(out), "."+filepath.Base(out)+".new-")
	if err != nil {
		return err
	}
	_, err = io.Copy(tmp, src)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Chmod(tmp.Name(), 0o755)
	}
	if err == nil {
		err = os.Rename(tmp.Name(), out)
	}
	if err != nil {
		os.Remove(tmp.Name())
	}
	return err
}

// revision is the checkout's commit, with +dirty when it is modified: a build outside the checkout gets no vcs
// stamp of it otherwise.
func revision(ctx context.Context, dir string) string {
	head, err := exec.CommandContext(ctx, "git", "-C", dir, "rev-parse", "HEAD").Output()
	if err != nil {
		return ""
	}
	rev := strings.TrimSpace(string(head))
	// A checkout whose state git cannot say is not claimed clean.
	if st, err := exec.CommandContext(ctx, "git", "-C", dir, "status", "--porcelain").Output(); err != nil || len(bytes.TrimSpace(st)) > 0 {
		rev += "+dirty"
	}
	return rev
}

func checkBinary(ctx context.Context, bin string, r *Resolved) error {
	v, err := exec.CommandContext(ctx, bin, "version", "--json").Output()
	if err != nil {
		return refuse("build.check", "the built binary does not answer version --json: %v", err)
	}
	// The usage, on stderr, lists every registered module with its line.
	var usage bytes.Buffer
	cmd := exec.CommandContext(ctx, bin, "help")
	cmd.Stderr = &usage
	if err := cmd.Run(); err != nil {
		return refuse("build.check", "the built binary does not answer help: %v", err)
	}
	return Check(r, v, usage.String())
}

// registeredLine is the usage's line of a registered module (cockpit/cli's moduleUsage).
var registeredLine = regexp.MustCompile(`— module \(cockpit ([a-z0-9-]+) help\)`)

// Check compares what a built binary says (its version --json and its usage) with the build r: the preset and
// the modules version --json lists are exactly r's, every unit that registers a module.Module is registered
// under its name, and no module is registered that r does not hold (a unit that imports another the catalog
// does not list under needs). A difference is build.check, naming it.
func Check(r *Resolved, versionJSON []byte, usage string) error {
	var v struct {
		Preset  string   `json:"preset"`
		Modules []string `json:"modules"`
	}
	if err := json.Unmarshal(versionJSON, &v); err != nil {
		return refuse("build.check", "version --json is no JSON: %v", err)
	}
	var diffs []string
	if v.Preset != r.Preset {
		diffs = append(diffs, fmt.Sprintf("it says preset %q, the build is %q", v.Preset, r.Preset))
	}
	if want := r.Names(); !slices.Equal(v.Modules, want) {
		diffs = append(diffs, fmt.Sprintf("it lists modules [%s], the build holds [%s]", strings.Join(v.Modules, " "), strings.Join(want, " ")))
	}
	registered := map[string]bool{}
	for _, m := range registeredLine.FindAllStringSubmatch(usage, -1) {
		registered[m[1]] = true
	}
	held := map[string]bool{}
	for _, u := range r.Units {
		held[u.Name] = true
		if u.Port == PortModule && !registered[u.Name] {
			diffs = append(diffs, fmt.Sprintf("no module registers as %s (%s)", u.Name, u.Path))
		}
	}
	for _, name := range sortedKeys(registered) {
		if !held[name] {
			diffs = append(diffs, fmt.Sprintf("module %s is registered but not in the build (a unit imports it: list it under needs)", name))
		}
	}
	if len(diffs) > 0 {
		return refuse("build.check", "the built binary does not hold what was asked, so it was not put at the output: %s", strings.Join(diffs, "; "))
	}
	return nil
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}
