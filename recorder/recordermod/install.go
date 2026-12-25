package recordermod

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"

	"github.com/kton-protocol/kton-cockpit/recorder"
)

// `cockpit recorder install` puts the recording layer in place from the cockpit binary alone, without a
// source checkout (from one, build the cockpit first: recorder/README.md, Install and use):
//
//	<prefix>/lib/kton/libktontrace.so    the shim (L1): --shim FILE, else libktontrace-linux-<arch>.so beside
//	                                     this program or in the current folder (the release assets) when it is
//	                                     this program's own, else built from the C source this program carries,
//	                                     with cc or gcc; an older one stays only without a compiler, and is said
//	<prefix>/bin/ktonwatch               a link to this program: started under that name it runs its
//	                                     ktonwatch verb (no script); never over a file that is not ours
//	<prefix>/share/kton/r/               ktonrec, kton-trace.R, Rprofile-kton.R (L2, R; `cockpit recorder r`
//	                                     starts R with them); an old kton-R an earlier install placed is removed
//	<prefix>/share/kton/python/          ktonrec.py, ktonpharmpy.py (L2, Python)
//	$IPYTHONDIR or ~/.ipython/profile_default/startup/50-kton.py   loads ktonrec.py in IPython kernels
//	                                     that run under the shim
//	the shell's rc file                  with --profile, one line that evaluates `<this program> recorder env`
//	                                     (the variables that record a shell, <prefix>/bin on the PATH), also in
//	                                     a ~/.bash_profile that reaches neither ~/.bashrc nor ~/.profile (a bash
//	                                     login shell reads only that); it replaces the line an earlier install
//	                                     wrote, and the share/kton/recorder.sh that line sourced goes once no
//	                                     rc file names it. Without --profile no rc file is touched.
//	<prefix>/share/kton/positron-settings.json   the same for Positron's R console and terminals, to paste
//	                                     into its settings (install does not edit them)
//
// Then it runs the doctor's L1 probe on the placed shim. Every file is written by rename and only when its
// bytes differ, so a second run changes nothing and a running R session keeps the shim it loaded. It
// says per file what it did. Linux only: the shim is an ELF LD_PRELOAD library.

// installer is what install reads of the machine; a test fakes it.
type installer struct {
	goos, goarch string
	prefix       string // default <home>/.local, or $KTON_PREFIX
	home         string
	cache        string // the user's cache folder (os.UserCacheDir): ktonwatch's store lies under it
	ipython      string // $IPYTHONDIR, "" for <home>/.ipython
	shell        string // $SHELL, for --profile
	self         string // this program, links resolved
	asRun        string // the path this program was started as (a link on the PATH, say), when it is self; "" for self
	cwd          string
	lookPath     func(string) (string, error)
	probe        func(ctx context.Context, shim string) probeResult
}

func realInstaller() installer {
	home, _ := os.UserHomeDir()
	cache, err := os.UserCacheDir()
	if err != nil {
		cache = filepath.Join(home, ".cache")
	}
	prefix := os.Getenv("KTON_PREFIX")
	if prefix == "" {
		prefix = filepath.Join(home, ".local")
	}
	self, err := os.Executable()
	if err == nil {
		if r, err := filepath.EvalSymlinks(self); err == nil {
			self = r
		}
	}
	cwd, _ := os.Getwd()
	return installer{
		goos: runtime.GOOS, goarch: runtime.GOARCH, prefix: prefix, home: home, cache: cache,
		ipython: os.Getenv("IPYTHONDIR"), shell: os.Getenv("SHELL"), self: self, asRun: startedAs(os.Args[0], self), cwd: cwd,
		lookPath: exec.LookPath, probe: probeShim,
	}
}

// startedAs is the path this program was started as (arg0 found as the shell finds it, made absolute) when that
// is the same file as self, else "". The rc line and the ktonwatch link name it: an upgrade that points a link
// such as ~/.local/bin/cockpit at a new release (and deletes the old one) keeps them working, where the
// resolved path would go stale and every new shell would stop recording without a word.
func startedAs(arg0, self string) string {
	p, err := exec.LookPath(arg0)
	if err != nil {
		return ""
	}
	if p, err = filepath.Abs(p); err != nil {
		return ""
	}
	a, err := os.Stat(p)
	if err != nil {
		return ""
	}
	b, err := os.Stat(self)
	if err != nil || !os.SameFile(a, b) {
		return ""
	}
	return p
}

// cockpitPath is the path the rc line and the ktonwatch link name: the path this program was started as when
// known, else its resolved path.
func (in installer) cockpitPath() string {
	if in.asRun != "" {
		return in.asRun
	}
	return in.self
}

// installStep is one line of what install did.
type installStep struct {
	Path string `json:"path"`
	Did  string `json:"did"` // placed, replaced, unchanged, kept, removed, skipped
	Why  string `json:"why,omitempty"`
}

type installReport struct {
	Prefix string        `json:"prefix"`
	Shim   string        `json:"shim,omitempty"` // where the shim came from
	Steps  []installStep `json:"steps"`
	Probe  *probeResult  `json:"probe,omitempty"`
	L1     string        `json:"l1"` // works, or why not
}

func cmdInstall(ctx context.Context, args []string) error {
	fl := flag.NewFlagSet("install", flag.ContinueOnError)
	shim := fl.String("shim", "", "the prebuilt shim to place (libktontrace-linux-<arch>.so from the release)")
	prefix := fl.String("prefix", "", "install under this folder (default $KTON_PREFIX, else ~/.local)")
	profile := fl.Bool("profile", false, "add one line to the shell's rc file that evaluates `cockpit recorder env`")
	asJSON := fl.Bool("json", false, "the report as JSON")
	if err := fl.Parse(args); err != nil || fl.NArg() != 0 {
		return usage("install")
	}
	in := realInstaller()
	if *prefix != "" {
		p, err := filepath.Abs(*prefix)
		if err != nil {
			return err
		}
		in.prefix = p
	}
	r, err := in.install(ctx, *shim, *profile)
	if *asJSON {
		if perr := printJSON(r); perr != nil {
			return perr
		}
		return err
	}
	for _, s := range r.Steps {
		line := fmt.Sprintf("%-9s %s", s.Did, s.Path)
		if s.Why != "" {
			line += ": " + s.Why
		}
		fmt.Println(line)
	}
	if r.Shim != "" {
		fmt.Println("shim from " + r.Shim)
	}
	if r.L1 != "" {
		fmt.Println("L1 " + r.L1)
	}
	return err
}

// install does it all; the error is the first thing that kept L1 from working (the other files are placed).
func (in installer) install(ctx context.Context, shimFile string, profile bool) (installReport, error) {
	r := installReport{Prefix: in.prefix}
	if in.goos != "linux" {
		why := "process recording (L1) needs Linux: the shim is an LD_PRELOAD library."
		switch in.goos {
		case "darwin":
			why += " On macOS, System Integrity Protection strips DYLD_INSERT_LIBRARIES from every system program (sh, env, Rscript's launcher), so a shim could not follow a run there either; use L3 (the built-in analysers) and L4 (declare by hand), or a Linux container or VM."
		case "windows":
			why += " Windows is not supported; inside WSL (Linux), run the Linux build of this program."
		}
		r.L1 = why
		return r, errors.New(why)
	}
	var firstErr error
	fail := func(err error) {
		if firstErr == nil {
			firstErr = err
		}
	}
	step := func(p, did, why string) { r.Steps = append(r.Steps, installStep{Path: p, Did: did, Why: why}) }
	place := func(p string, b []byte, mode fs.FileMode) {
		did, err := writeIfChanged(p, b, mode)
		if err != nil {
			step(p, "skipped", err.Error())
			fail(err)
			return
		}
		step(p, did, "")
	}

	// the shim
	shimPath := filepath.Join(in.prefix, "lib", "kton", "libktontrace.so")
	b, from, err := in.shimBytes(ctx, shimFile, shimPath)
	if err != nil {
		step(shimPath, "skipped", err.Error())
		fail(err)
	} else {
		r.Shim = from
		place(shimPath, b, 0o755)
		if recorder.ShimID(b) != recorder.OwnShimID() {
			s := &r.Steps[len(r.Steps)-1]
			if from == shimBefore {
				s.Did = "kept"
			}
			s.Why = strings.TrimPrefix(s.Why+"; "+shimNotOwn, "; ")
			if shimFile == "" { // nobody asked for this one: the shim of this program is not in place
				fail(errors.New(shimNotOwn + "; " + shimGet(in.goarch)))
			}
		}
	}

	// the hooks, from the sources this program carries
	share := filepath.Join(in.prefix, "share", "kton")
	if err := fs.WalkDir(recorder.Sources, "r", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := recorder.Sources.ReadFile(p)
		if err != nil {
			return err
		}
		place(filepath.Join(share, filepath.FromSlash(p)), b, 0o644)
		return nil
	}); err != nil {
		fail(err)
	}
	// kton-R is gone (cockpit recorder r starts R): an earlier install's is removed, only ours
	if did, why := removeIfOurs(filepath.Join(share, "r", "kton-R"), oldKtonRMark); did != "" {
		step(filepath.Join(share, "r", "kton-R"), did, why)
	}
	pyDir := filepath.Join(share, "python")
	for _, f := range []string{"ktonrec.py", "ktonpharmpy.py"} {
		b, _ := recorder.Sources.ReadFile("python/" + f)
		place(filepath.Join(pyDir, f), b, 0o644)
	}
	startup := in.ipython
	if startup == "" {
		startup = filepath.Join(in.home, ".ipython")
	}
	startup = filepath.Join(startup, "profile_default", "startup", "50-kton.py")
	src, _ := recorder.Sources.ReadFile("python/50-kton.py")
	place(startup, bytes.Replace(src, []byte(`"@KTON_PY@"`), []byte(pyString(pyDir)), 1), 0o644)

	// the watcher: this program's verb, behind the name the extension starts (a link: started as ktonwatch, the
	// cockpit runs its ktonwatch verb)
	kw := filepath.Join(in.prefix, "bin", "ktonwatch")
	switch {
	case in.self == "":
		step(kw, "skipped", "this program's path cannot be told")
	default:
		target := in.cockpitPath()
		if target == kw { // started as the ktonwatch link itself: a link to itself would be no program
			target = in.self
		}
		did, err := linkIfOurs(kw, target)
		if err != nil {
			step(kw, "skipped", err.Error())
			fail(err)
		} else {
			step(kw, did, "")
		}
	}

	// recording a shell: the rc line evaluates this program's recorder env
	rc, login := in.rcFile(), in.bashLoginFile()
	oldEnv := filepath.Join(share, "recorder.sh")
	switch {
	case in.self == "":
		step(rc, "skipped", "this program's path cannot be told, so no rc line can name it")
	case profile:
		line := in.rcLine()
		did, err := putMarkedLine(rc, line, profileMark)
		if err != nil {
			step(rc, "skipped", err.Error())
			fail(err)
		} else {
			step(rc, did, "a new shell records the programs it starts")
		}
		if login != "" {
			did, err := putMarkedLine(login, line, profileMark)
			if err != nil {
				step(login, "skipped", err.Error())
				fail(err)
			} else {
				step(login, did, "a login shell reads this file, not "+filepath.Base(rc)+" (it sources neither ~/.bashrc nor ~/.profile)")
			}
		}
		if did, why := in.removeOldEnv(oldEnv); did != "" {
			step(oldEnv, did, why)
		}
	default:
		old := false
		for _, f := range in.shellFiles() {
			if namesOldEnv(f, oldEnv) {
				old = true
				step(f, "kept", "an old recorder.sh line in "+f+": run with --profile")
			}
		}
		if !old {
			step(rc, "skipped", "to record every new shell, run again with --profile, or add: "+in.rcLine())
		}
	}

	// Positron and VS Code: their settings are the person's; install writes what to paste, not into them
	ps := filepath.Join(share, "positron-settings.json")
	place(ps, positronSettings(shimPath, share, filepath.Join(in.cache, "kton-cockpit")), 0o644)
	r.Steps[len(r.Steps)-1].Why = "paste it into Positron's settings (with R in WSL or over SSH: the remote's Machine settings) to record its R console and terminals; then Developer: Reload Window"

	// L1, proved
	switch {
	case r.Shim == "":
		r.L1 = "not in place: " + firstErr.Error()
	default:
		p := in.probe(ctx, shimPath)
		r.Probe = &p
		if p.ok {
			r.L1 = fmt.Sprintf("works: a program under the shim was recorded (%s, %d ms)", p.Saw, p.MS)
		} else {
			r.L1 = "fails: " + p.why
			fail(errors.New("the shim is placed but did not record a probe: " + p.why))
		}
	}
	return r, firstErr
}

const (
	watchScriptMark = "#!/bin/sh\n# ktonwatch is a verb of the cockpit: written by cockpit recorder install" // the old script's start
	profileMark     = "# kton recorder (cockpit recorder install)"
	oldEnvMark      = "# kton recorder (cockpit recorder install): source this"       // recorder.sh's first line, as install wrote it
	oldKtonRMark    = "#!/bin/sh\n# Starts R (or radian) with the recording layer.\n" // kton-R's start, as install placed it
)

// rcLine is the line --profile puts in an rc file: when this program is there, the shell evaluates what its
// recorder env prints (only export lines). A prefix other than the default goes with it.
func (in installer) rcLine() string {
	c := shQuote(in.cockpitPath())
	env := c + " recorder env"
	if in.prefix != filepath.Join(in.home, ".local") {
		env += " --prefix " + shQuote(in.prefix)
	}
	return "[ -x " + c + " ] && eval \"$(" + env + ")\" " + profileMark
}

// shellFiles are the files a shell reads at its start that an rc line may stand in: the rc files and the login
// files of bash and zsh, and ~/.profile.
func (in installer) shellFiles() []string {
	var out []string
	for _, f := range []string{".bashrc", ".zshrc", ".bash_profile", ".bash_login", ".profile", ".zprofile", ".zshenv", ".zlogin"} {
		out = append(out, filepath.Join(in.home, f))
	}
	return out
}

// namesOldEnv: the file names recorder.sh (the old rc line sourced it), by its path or as kton/recorder.sh.
func namesOldEnv(f, oldEnv string) bool {
	b, err := os.ReadFile(f)
	return err == nil && (bytes.Contains(b, []byte(oldEnv)) || bytes.Contains(b, []byte("kton/recorder.sh")))
}

// removeOldEnv removes the recorder.sh an earlier install wrote once no shell file names it; while one does, it
// is kept and that file is said. A recorder.sh install did not write is never removed. "" when there is none.
func (in installer) removeOldEnv(oldEnv string) (string, string) {
	for _, f := range in.shellFiles() {
		if namesOldEnv(f, oldEnv) {
			if _, err := os.Stat(oldEnv); err != nil {
				return "", ""
			}
			return "kept", f + " still names it: take that line out, then run install --profile again"
		}
	}
	return removeIfOurs(oldEnv, oldEnvMark)
}

// removeIfOurs removes p when it is a regular file that starts with mark (what an earlier install wrote): removed,
// or kept with why when it is someone else's; "" when there is nothing at p.
func removeIfOurs(p, mark string) (string, string) {
	st, err := os.Lstat(p)
	if err != nil {
		return "", ""
	}
	b, err := os.ReadFile(p)
	if err != nil || !st.Mode().IsRegular() || !bytes.HasPrefix(b, []byte(mark)) {
		return "kept", "not written by cockpit recorder install; left as it is"
	}
	if err := os.Remove(p); err != nil {
		return "kept", err.Error()
	}
	return "removed", "no longer used"
}

// oldWatchScript is the two-line script install placed as ktonwatch before the link, for any cockpit path.
var oldWatchScript = regexp.MustCompile(`\A` + regexp.QuoteMeta(watchScriptMark) + `\nexec '(?:[^']|'\\'')*' ktonwatch "\$@"\n\z`)

// linkIfOurs makes p a link to target, by rename: placed, or unchanged when it is that link already. It replaces
// only what is ours, a link (an earlier install's, to another cockpit) or the script an earlier install wrote;
// anything else at p is refused, named, and left as it is.
func linkIfOurs(p, target string) (string, error) {
	st, err := os.Lstat(p)
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return "", err
	case st.Mode()&fs.ModeSymlink != 0:
		t, err := os.Readlink(p)
		if err == nil && t == target {
			return "unchanged", nil
		}
		// ours: an earlier install's link, to a cockpit; a link to a ktonwatch program is the person's (built from a
		// checkout, say) and is left
		if err != nil || filepath.Base(t) == "ktonwatch" {
			return "", fmt.Errorf("%s links to %s, which is not a cockpit; it is left as it is: move it away and run install again", p, t)
		}
	default:
		old, err := os.ReadFile(p)
		if err != nil || !st.Mode().IsRegular() || !oldWatchScript.Match(old) {
			return "", fmt.Errorf("%s is there and is not ours (neither a link nor the script cockpit recorder install wrote); it is left as it is: move it away and run install again", p)
		}
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return "", err
	}
	tmp := fmt.Sprintf("%s.new.%d", p, os.Getpid())
	os.Remove(tmp)
	if err := os.Symlink(target, tmp); err != nil {
		return "", err
	}
	if err := os.Rename(tmp, p); err != nil {
		os.Remove(tmp)
		return "", err
	}
	return "placed", nil
}

// shimBefore is where shimBytes found the shim when it is the one in place already.
const shimBefore = "the shim installed before"

// shimBytes finds the shim: the file given; else this program's own (its id says so) as a release asset beside this
// program or in the current folder, or installed already; else built here from the carried source. Without a compiler
// it is the first of those three for this machine, though it belongs to another version: install says so.
func (in installer) shimBytes(ctx context.Context, given, installed string) ([]byte, string, error) {
	asset := "libktontrace-linux-" + in.goarch + ".so"
	if given != "" {
		b, err := os.ReadFile(given)
		if err != nil {
			return nil, "", err
		}
		if why := shimArch(given, in.goarch); why != "" {
			return nil, "", fmt.Errorf("%s: %s", given, why)
		}
		return b, given, nil
	}
	var cands []string
	if in.self != "" {
		cands = append(cands, filepath.Join(filepath.Dir(in.self), asset))
	}
	if in.cwd != "" {
		cands = append(cands, filepath.Join(in.cwd, asset))
	}
	var other []byte
	otherFrom := ""
	for _, c := range append(cands, installed) {
		b, err := os.ReadFile(c)
		if err != nil {
			continue
		}
		from := c
		if c == installed {
			from = shimBefore
		}
		if why := shimArch(c, in.goarch); why != "" {
			if c == installed {
				continue
			}
			return nil, "", fmt.Errorf("%s: %s", c, why)
		}
		if recorder.ShimID(b) == recorder.OwnShimID() {
			return b, from, nil
		}
		if other == nil {
			other, otherFrom = b, from
		}
	}
	b, cc, err := in.buildShim(ctx)
	switch {
	case err == nil:
		return b, "built here with " + cc + " from the source this program carries", nil
	case other != nil:
		return other, otherFrom, nil
	}
	return nil, "", fmt.Errorf("no shim: give --shim %s (a release asset), put it beside this program, or install a C compiler to build it here (%v)", asset, err)
}

// buildShim compiles the carried ktontrace.c (the one compiler line; the demos under recorder/demo use it too).
func (in installer) buildShim(ctx context.Context) ([]byte, string, error) {
	cc := ""
	for _, c := range []string{"cc", "gcc"} {
		if p, err := in.lookPath(c); err == nil {
			cc = p
			break
		}
	}
	if cc == "" {
		return nil, "", errNoCompiler
	}
	tmp, err := os.MkdirTemp("", "kton-shim-build-")
	if err != nil {
		return nil, "", err
	}
	defer os.RemoveAll(tmp)
	src, _ := recorder.Sources.ReadFile("shim/ktontrace.c")
	if err := os.WriteFile(filepath.Join(tmp, "ktontrace.c"), src, 0o644); err != nil {
		return nil, "", err
	}
	out := filepath.Join(tmp, "libktontrace.so")
	cmd := exec.CommandContext(ctx, cc, "-shared", "-fPIC", "-O2", "-Wall", "-Wno-format-truncation", "-o", out, filepath.Join(tmp, "ktontrace.c"), "-ldl")
	if b, err := cmd.CombinedOutput(); err != nil {
		return nil, "", fmt.Errorf("%s failed: %v: %s", cc, err, oneLine(string(b)))
	}
	b, err := os.ReadFile(out)
	return b, cc, err
}

// positronSettings is share/kton/positron-settings.json: the variables that put Positron's R console and its
// terminals under the recorder, with this machine's paths (a settings file expands no $HOME).
func positronSettings(shim, share, cache string) []byte {
	rprofile := filepath.Join(share, "r", "Rprofile-kton.R")
	hash := "@" + filepath.Join(cache, "watched")
	env := func(log string) map[string]string {
		return map[string]string{
			"LD_PRELOAD": shim, "KTON_TRACE_LOG": filepath.Join(cache, "trace", log), "KTON_TRACE_HASH": hash,
			"R_PROFILE_USER": rprofile, "KTON_R_HOME": filepath.Join(share, "r"),
		}
	}
	b, _ := json.MarshalIndent(map[string]any{
		"positron.r.kernel.env":         env("positron-%p.tsv"),
		"terminal.integrated.env.linux": env("terminal-%p.tsv"),
	}, "", "  ")
	return append(b, '\n')
}

// rcFile is the interactive shell's rc file: ~/.zshrc for zsh, else ~/.bashrc. Not ~/.profile: a login profile
// would put every program of a desktop session under the shim.
func (in installer) rcFile() string {
	if filepath.Base(in.shell) == "zsh" {
		return filepath.Join(in.home, ".zshrc")
	}
	return filepath.Join(in.home, ".bashrc")
}

// bashLoginFile is the file a bash login shell reads instead of ~/.profile when it is one that reaches neither
// ~/.bashrc nor ~/.profile: the first of ~/.bash_profile and ~/.bash_login that is there (bash reads only that
// one), when it sources neither. A login shell (a terminal over ssh, bash -l) would otherwise never source the rc
// line. "" for zsh, and when there is no such file or it sources the others.
func (in installer) bashLoginFile() string {
	if filepath.Base(in.shell) == "zsh" {
		return ""
	}
	for _, f := range []string{".bash_profile", ".bash_login"} {
		p := filepath.Join(in.home, f)
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		if sourcesRC.Match(b) {
			return ""
		}
		return p
	}
	return ""
}

// sourcesRC matches a line that sources ~/.bashrc or ~/.profile: ". f" or "source f" at the line's start or
// after a separator, before any "#", where f's last part is .bashrc or .profile. A line that only names them (a
// comment, an alias that edits them, .bash_profile's own name) does not match.
var sourcesRC = regexp.MustCompile(`(?m)^[^#\n]*(?:^|[\s;&|({])(?:\.|source)\s+["']?(?:[^\s"';]*/)?\.(?:bashrc|profile)(?:["'\s;&|)]|$)`)

// writeIfChanged writes b to p by rename when p does not hold exactly b with mode; it says placed or unchanged.
func writeIfChanged(p string, b []byte, mode fs.FileMode) (string, error) {
	if old, err := os.ReadFile(p); err == nil && bytes.Equal(old, b) {
		if st, err := os.Stat(p); err == nil && st.Mode().Perm() == mode {
			return "unchanged", nil
		}
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return "", err
	}
	tmp := fmt.Sprintf("%s.new.%d", p, os.Getpid())
	if err := os.WriteFile(tmp, b, mode); err != nil {
		return "", err
	}
	if err := os.Chmod(tmp, mode); err != nil { // the umask may have taken bits
		os.Remove(tmp)
		return "", err
	}
	if err := os.Rename(tmp, p); err != nil {
		os.Remove(tmp)
		return "", err
	}
	return "placed", nil
}

// putMarkedLine puts line in the file p in place of the line that carries mark, or at its end when none does;
// a second line with mark is taken out. Only those lines change: the file is written by rename and keeps its
// mode (a link is followed: the file it names is written). placed (new), replaced, or unchanged.
func putMarkedLine(p, line, mark string) (string, error) {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		p = r
	}
	mode := fs.FileMode(0o644)
	old, err := os.ReadFile(p)
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return "", err
	default:
		st, err := os.Stat(p)
		if err != nil {
			return "", err
		}
		mode = st.Mode().Perm()
	}
	text := string(old)
	var lines []string
	if text != "" {
		lines = strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	}
	did := "placed"
	var out []string
	for _, l := range lines {
		if !strings.Contains(l, mark) {
			out = append(out, l)
			continue
		}
		if did == "placed" {
			did = "replaced"
			out = append(out, line)
		}
	}
	if did == "placed" {
		out = append(out, line)
	}
	b := []byte(strings.Join(out, "\n") + "\n")
	if len(old) > 0 && old[len(old)-1] != '\n' { // a last line without a newline stays so, or gets one before ours
		if did == "placed" {
			b = append(append(append([]byte{}, old...), '\n'), line+"\n"...)
		} else {
			b = b[:len(b)-1]
		}
	}
	if bytes.Equal(b, old) {
		return "unchanged", nil
	}
	tmp := fmt.Sprintf("%s.new.%d", p, os.Getpid())
	if err := os.WriteFile(tmp, b, mode); err != nil {
		return "", err
	}
	if err := os.Chmod(tmp, mode); err != nil {
		os.Remove(tmp)
		return "", err
	}
	if err := os.Rename(tmp, p); err != nil {
		os.Remove(tmp)
		return "", err
	}
	return did, nil
}

// shQuote quotes s for sh: in single quotes, a single quote as '\”.
func shQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// pyString is s as a Python string literal (JSON's escapes are Python's for valid UTF-8).
func pyString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}
