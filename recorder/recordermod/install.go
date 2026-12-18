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
	"path"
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
//	                                     this program or in the current folder (the release assets), else
//	                                     built from the C source this program carries, with cc or gcc
//	<prefix>/bin/ktonwatch               a link to this program: started under that name it runs its
//	                                     ktonwatch verb (no script); never over a file that is not ours
//	<prefix>/share/kton/r/               ktonrec, kton-trace.R, Rprofile-kton.R, kton-R (L2, R)
//	<prefix>/share/kton/python/          ktonrec.py, ktonpharmpy.py (L2, Python)
//	$IPYTHONDIR or ~/.ipython/profile_default/startup/50-kton.py   loads ktonrec.py in IPython kernels
//	                                     that run under the shim
//	<prefix>/share/kton/recorder.sh      the variables that record a shell (source it), <prefix>/bin on the
//	                                     PATH; --profile adds one line that sources it to the shell's rc
//	                                     file, and to a ~/.bash_profile that reaches neither ~/.bashrc
//	                                     nor ~/.profile (a bash login shell reads only that)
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
		ipython: os.Getenv("IPYTHONDIR"), shell: os.Getenv("SHELL"), self: self, cwd: cwd,
		lookPath: exec.LookPath, probe: probeShim,
	}
}

// installStep is one line of what install did.
type installStep struct {
	Path string `json:"path"`
	Did  string `json:"did"` // placed, unchanged, kept, skipped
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
	profile := fl.Bool("profile", false, "add one line to the shell's rc file that sources share/kton/recorder.sh")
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
		mode := fs.FileMode(0o644)
		if path.Base(p) == "kton-R" {
			mode = 0o755
		}
		place(filepath.Join(share, filepath.FromSlash(p)), b, mode)
		return nil
	}); err != nil {
		fail(err)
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
		did, err := linkIfOurs(kw, in.self)
		if err != nil {
			step(kw, "skipped", err.Error())
			fail(err)
		} else {
			step(kw, did, "")
		}
	}

	// recording a shell
	env := filepath.Join(share, "recorder.sh")
	place(env, []byte(recorderEnv(shimPath, share, filepath.Join(in.prefix, "bin"))), 0o644)
	line := ". " + shQuote(env) + " " + profileMark
	if profile {
		rc := in.rcFile()
		did, err := appendLineOnce(rc, line, profileMark)
		if err != nil {
			step(rc, "skipped", err.Error())
			fail(err)
		} else {
			step(rc, did, "a new shell records the programs it starts")
		}
		if login := in.bashLoginFile(); login != "" {
			did, err := appendLineOnce(login, line, profileMark)
			if err != nil {
				step(login, "skipped", err.Error())
				fail(err)
			} else {
				step(login, did, "a login shell reads this file, not "+filepath.Base(rc)+" (it sources neither ~/.bashrc nor ~/.profile)")
			}
		}
	} else {
		step(in.rcFile(), "skipped", "to record every new shell, run again with --profile, or add: "+line)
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
)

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

// shimBytes finds the shim: the file given, a release asset beside this program or in the current folder, the
// shim already installed when it is for this machine, else one built from the carried source.
func (in installer) shimBytes(ctx context.Context, given, installed string) ([]byte, string, error) {
	asset := "libktontrace-linux-" + in.goarch + ".so"
	var cands []string
	if given != "" {
		cands = []string{given}
	} else {
		if in.self != "" {
			cands = append(cands, filepath.Join(filepath.Dir(in.self), asset))
		}
		if in.cwd != "" {
			cands = append(cands, filepath.Join(in.cwd, asset))
		}
	}
	for _, c := range cands {
		b, err := os.ReadFile(c)
		if err != nil {
			if given != "" {
				return nil, "", err
			}
			continue
		}
		if why := shimArch(c, in.goarch); why != "" {
			return nil, "", fmt.Errorf("%s: %s", c, why)
		}
		return b, c, nil
	}
	if b, err := os.ReadFile(installed); err == nil && shimArch(installed, in.goarch) == "" {
		return b, "the shim installed before", nil
	}
	b, cc, err := in.buildShim(ctx)
	if err != nil {
		return nil, "", fmt.Errorf("no shim: give --shim %s (a release asset), put it beside this program, or install a C compiler to build it here (%v)", asset, err)
	}
	return b, "built here with " + cc + " from the source this program carries", nil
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

// recorderEnv is share/kton/recorder.sh: sourced by a shell, the programs it starts are recorded into the
// folder ktonwatch follows, hashed under the folders it records (the file ktonwatch writes), and bin (where
// ktonwatch, and the cockpit built as the README says, lie) is on the PATH. Sourced twice, it changes nothing more.
func recorderEnv(shim, share, bin string) string {
	return `# kton recorder (cockpit recorder install): source this in a shell to record the programs it starts.
# ktonwatch (cockpit ktonwatch serve, or the kton-recorder extension) shows what was recorded.
_kton_cache="${XDG_CACHE_HOME:-$HOME/.cache}/kton-cockpit"
mkdir -p "$_kton_cache/trace"
export KTON_TRACE_LOG="$_kton_cache/trace/shell-%p.tsv"
export KTON_TRACE_HASH="@$_kton_cache/watched"
export R_PROFILE_USER=` + shQuote(filepath.Join(share, "r", "Rprofile-kton.R")) + `
export KTON_R_HOME=` + shQuote(filepath.Join(share, "r")) + `
case ":${LD_PRELOAD:-}:" in
  *libktontrace*) ;;
  *) export LD_PRELOAD=` + shQuote(shim) + `"${LD_PRELOAD:+:$LD_PRELOAD}" ;;
esac
case ":$PATH:" in
  *:` + shQuote(bin) + `:*) ;;
  *) export PATH=` + shQuote(bin) + `"${PATH:+:$PATH}" ;;
esac
unset _kton_cache
`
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

// appendLineOnce adds line to the file unless a line there carries mark already.
func appendLineOnce(p, line, mark string) (string, error) {
	old, err := os.ReadFile(p)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	for _, l := range strings.Split(string(old), "\n") {
		if strings.Contains(l, mark) {
			return "unchanged", nil
		}
	}
	f, err := os.OpenFile(p, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o644)
	if err != nil {
		return "", err
	}
	defer f.Close()
	pre := ""
	if len(old) > 0 && old[len(old)-1] != '\n' {
		pre = "\n"
	}
	if _, err := f.WriteString(pre + line + "\n"); err != nil {
		return "", err
	}
	return "placed", nil
}

// shQuote quotes s for sh: in single quotes, a single quote as '\”.
func shQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// pyString is s as a Python string literal (JSON's escapes are Python's for valid UTF-8).
func pyString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}
