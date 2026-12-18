package recordermod

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// testInstaller installs into a temp home: prefix <home>/.local, cache <home>/.cache, /opt/beta/cockpit as
// the program the ktonwatch link points at.
func testInstaller(t *testing.T) installer {
	t.Helper()
	home := t.TempDir()
	return installer{
		goos: runtime.GOOS, goarch: runtime.GOARCH, prefix: filepath.Join(home, ".local"), home: home,
		cache: filepath.Join(home, ".cache"), shell: "/bin/bash", self: "/opt/beta/cockpit", cwd: t.TempDir(),
		lookPath: exec.LookPath,
		probe: func(context.Context, string) probeResult {
			return probeResult{Ran: true, MS: 3, Saw: "open r probe.txt sha256=…", ok: true}
		},
	}
}

func steps(r installReport) map[string]installStep {
	m := map[string]installStep{}
	for _, s := range r.Steps {
		m[s.Path] = s
	}
	return m
}

// install puts every part in place from the binary alone, probes the shim, and a second run changes nothing.
func TestInstallPlacesTheRecordingLayerOnceAndThenNothing(t *testing.T) {
	shim := realShim(t)
	in := testInstaller(t)
	var probed string
	in.probe = func(_ context.Context, s string) probeResult {
		probed = s
		return probeShim(context.Background(), s) // the real probe on the placed shim
	}
	r, err := in.install(context.Background(), shim, false)
	if err != nil {
		t.Fatalf("%v\n%+v", err, r)
	}
	placedShim := filepath.Join(in.prefix, "lib", "kton", "libktontrace.so")
	if probed != placedShim || !strings.HasPrefix(r.L1, "works: a program under the shim was recorded") || r.Shim != shim {
		t.Fatalf("probed %q, report %+v", probed, r)
	}
	st := steps(r)
	for _, p := range []string{
		placedShim,
		filepath.Join(in.prefix, "share", "kton", "r", "Rprofile-kton.R"),
		filepath.Join(in.prefix, "share", "kton", "r", "kton-R"),
		filepath.Join(in.prefix, "share", "kton", "r", "ktonrec", "R", "ktonrec.R"),
		filepath.Join(in.prefix, "share", "kton", "python", "ktonrec.py"),
		filepath.Join(in.prefix, "share", "kton", "python", "ktonpharmpy.py"),
		filepath.Join(in.home, ".ipython", "profile_default", "startup", "50-kton.py"),
		filepath.Join(in.prefix, "bin", "ktonwatch"),
		filepath.Join(in.prefix, "share", "kton", "recorder.sh"),
		filepath.Join(in.prefix, "share", "kton", "positron-settings.json"),
	} {
		if st[p].Did != "placed" {
			t.Errorf("%s: %+v", p, st[p])
		}
	}
	for p, mode := range map[string]os.FileMode{
		filepath.Join(in.prefix, "share", "kton", "r", "kton-R"):          0o755,
		filepath.Join(in.prefix, "share", "kton", "python", "ktonrec.py"): 0o644,
	} {
		if fi, err := os.Stat(p); err != nil || fi.Mode().Perm() != mode {
			t.Errorf("%s: mode %v, want %v (%v)", p, fi.Mode().Perm(), mode, err)
		}
	}
	startup, _ := os.ReadFile(filepath.Join(in.home, ".ipython", "profile_default", "startup", "50-kton.py"))
	if !strings.Contains(string(startup), `_KTON_PY = "`+filepath.Join(in.prefix, "share", "kton", "python")+`"`) {
		t.Errorf("the startup file names no python folder:\n%s", startup)
	}
	if kw, err := os.Readlink(filepath.Join(in.prefix, "bin", "ktonwatch")); err != nil || kw != "/opt/beta/cockpit" {
		t.Errorf("ktonwatch is no link to the cockpit: %q %v", kw, err)
	}
	var ps map[string]map[string]string
	b, _ := os.ReadFile(filepath.Join(in.prefix, "share", "kton", "positron-settings.json"))
	if err := json.Unmarshal(b, &ps); err != nil || ps["positron.r.kernel.env"]["LD_PRELOAD"] != placedShim ||
		ps["positron.r.kernel.env"]["KTON_TRACE_LOG"] != filepath.Join(in.cache, "kton-cockpit", "trace", "positron-%p.tsv") {
		t.Errorf("positron-settings.json %s (%v)", b, err)
	}
	if s := st[filepath.Join(in.home, ".bashrc")]; s.Did != "skipped" || !strings.Contains(s.Why, "--profile") {
		t.Errorf("rc file without --profile %+v", s)
	}
	if _, err := os.Stat(filepath.Join(in.home, ".bashrc")); err == nil {
		t.Errorf("the rc file was written without --profile")
	}

	// again, with --profile: only the rc line is new; once more: nothing at all
	r, err = in.install(context.Background(), "", true)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range r.Steps {
		if s.Path == filepath.Join(in.home, ".bashrc") {
			if s.Did != "placed" {
				t.Errorf("rc %+v", s)
			}
		} else if s.Did != "unchanged" {
			t.Errorf("second run: %+v", s)
		}
	}
	if r.Shim != "the shim installed before" {
		t.Errorf("second run's shim from %q", r.Shim)
	}
	r, _ = in.install(context.Background(), "", true)
	for _, s := range r.Steps {
		if s.Did != "unchanged" {
			t.Errorf("third run: %+v", s)
		}
	}
	rc, _ := os.ReadFile(filepath.Join(in.home, ".bashrc"))
	if strings.Count(string(rc), profileMark) != 1 {
		t.Errorf("rc file:\n%s", rc)
	}

	// the shell file records a shell's programs into ktonwatch's trace folder
	env := filepath.Join(in.prefix, "share", "kton", "recorder.sh")
	work := t.TempDir()
	os.WriteFile(filepath.Join(work, "in.txt"), []byte("x\n"), 0o644)
	cmd := exec.Command("/bin/sh", "-c", ". '"+env+"' && cat in.txt > /dev/null && echo \"$KTON_TRACE_LOG\"")
	cmd.Dir = work
	cmd.Env = append(probeEnviron(), "HOME="+in.home, "XDG_CACHE_HOME="+in.cache)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	logs, _ := filepath.Glob(filepath.Join(in.cache, "kton-cockpit", "trace", "shell-*.tsv"))
	if len(logs) == 0 || !strings.HasSuffix(strings.TrimSpace(string(out)), "/kton-cockpit/trace/shell-%p.tsv") {
		t.Fatalf("no shell log (%s): %v", out, logs)
	}
}

// A shim for another machine is refused; a shim that does not record makes install fail with the probe's
// reason, after placing the rest.
func TestInstallRefusesAWrongShim(t *testing.T) {
	in := testInstaller(t)
	exe, _ := os.Executable() // an ELF of this machine: right architecture, but no shim
	in.probe = func(context.Context, string) probeResult {
		return probeResult{Ran: true, why: "the shim did not load: /bin/cat ran and wrote no log"}
	}
	r, err := in.install(context.Background(), exe, false)
	if err == nil || !strings.Contains(err.Error(), "did not record a probe") || !strings.HasPrefix(r.L1, "fails: the shim did not load") {
		t.Fatalf("%v %+v", err, r)
	}
	if steps(r)[filepath.Join(in.prefix, "share", "kton", "r", "Rprofile-kton.R")].Did != "placed" {
		t.Fatalf("the hooks are placed even when the shim fails: %+v", r.Steps)
	}

	in = testInstaller(t)
	in.goarch = map[string]string{"amd64": "arm64", "arm64": "amd64"}[runtime.GOARCH]
	if in.goarch == "" {
		t.Skip("no other architecture to pretend")
	}
	r, err = in.install(context.Background(), exe, false)
	if err == nil || !strings.Contains(err.Error(), "the shim is built for") || r.Shim != "" {
		t.Fatalf("wrong arch: %v %+v", err, r)
	}
	if _, err := os.Stat(filepath.Join(in.prefix, "lib", "kton", "libktontrace.so")); err == nil {
		t.Fatal("a shim for another machine was placed")
	}
}

// With no --shim, the release asset beside the program is taken; not Linux: refused with what works there.
func TestInstallFindsTheAssetBesideTheProgram(t *testing.T) {
	in := testInstaller(t)
	exe, _ := os.Executable()
	b, _ := os.ReadFile(exe)
	dl := t.TempDir()
	in.self = filepath.Join(dl, "cockpit-improve-linux-"+in.goarch)
	put(t, filepath.Join(dl, "libktontrace-linux-"+in.goarch+".so"), string(b))
	r, err := in.install(context.Background(), "", false)
	if err != nil {
		t.Fatal(err)
	}
	if r.Shim != filepath.Join(dl, "libktontrace-linux-"+in.goarch+".so") {
		t.Fatalf("shim from %q", r.Shim)
	}

	for goos, want := range map[string]string{"darwin": "System Integrity Protection", "windows": "not supported"} {
		in := testInstaller(t)
		in.goos = goos
		r, err := in.install(context.Background(), "", false)
		if err == nil || !strings.Contains(err.Error(), want) || len(r.Steps) != 0 {
			t.Fatalf("%s: %v %+v", goos, err, r)
		}
	}
}

// --profile reaches a bash login shell too: a ~/.bash_profile that sources neither ~/.bashrc nor ~/.profile (a
// CI runner's, an nvm install's) gets the same line, once; one that sources ~/.bashrc is left alone. recorder.sh
// puts <prefix>/bin on the PATH, once however often it is sourced.
func TestInstallProfileReachesABashLoginFile(t *testing.T) {
	exe, _ := os.Executable() // an ELF of this machine; the probe is faked
	in := testInstaller(t)
	nvm := "export NVM_DIR=\"$HOME/.nvm\"\n[ -s \"$NVM_DIR/nvm.sh\" ] && . \"$NVM_DIR/nvm.sh\"\n"
	put(t, filepath.Join(in.home, ".bash_profile"), nvm)
	for i := 0; i < 2; i++ {
		if _, err := in.install(context.Background(), exe, true); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{".bashrc", ".bash_profile"} {
		b, _ := os.ReadFile(filepath.Join(in.home, f))
		if strings.Count(string(b), profileMark) != 1 {
			t.Errorf("%s after two runs:\n%s", f, b)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(in.home, ".bash_profile")); !strings.HasPrefix(string(b), nvm) {
		t.Errorf(".bash_profile lost its own lines:\n%s", b)
	}

	env := filepath.Join(in.prefix, "share", "kton", "recorder.sh")
	bin := filepath.Join(in.prefix, "bin")
	cmd := exec.Command("/bin/sh", "-c", ". '"+env+"' && . '"+env+"' && echo \"$PATH\"")
	cmd.Env = []string{"HOME=" + in.home, "XDG_CACHE_HOME=" + in.cache, "PATH=/usr/bin:/bin"}
	out, err := cmd.Output() // stdout: the fake shim makes ld.so complain on stderr
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if got := strings.TrimSpace(string(out)); got != bin+":/usr/bin:/bin" {
		t.Errorf("PATH after sourcing recorder.sh twice: %q", got)
	}

	for name, profile := range map[string]string{
		"sources .bashrc": "if [ -f ~/.bashrc ]; then . ~/.bashrc; fi\n",
		"zsh":             nvm,
	} {
		in := testInstaller(t)
		if name == "zsh" {
			in.shell = "/usr/bin/zsh"
		}
		put(t, filepath.Join(in.home, ".bash_profile"), profile)
		if _, err := in.install(context.Background(), exe, true); err != nil {
			t.Fatal(err)
		}
		if b, _ := os.ReadFile(filepath.Join(in.home, ".bash_profile")); string(b) != profile {
			t.Errorf("%s: .bash_profile changed:\n%s", name, b)
		}
	}
}

// A ~/.bash_profile that only mentions ~/.bashrc or ~/.profile (its own name in a header, an alias that edits
// .bashrc, a comment about it) sources neither and still gets the line; one that sources them, however
// written, is left alone.
func TestInstallBashProfileMentionIsNotSourcing(t *testing.T) {
	exe, _ := os.Executable()
	nvm := "export NVM_DIR=\"$HOME/.nvm\"\n[ -s \"$NVM_DIR/nvm.sh\" ] && . \"$NVM_DIR/nvm.sh\"\n"
	for name, c := range map[string]struct {
		profile string
		want    int
	}{
		"own name in header":     {"# ~/.bash_profile: executed by bash(1) for login shells.\n" + nvm, 1},
		"alias edits .bashrc":    {"alias rc='vi ~/.bashrc'\n" + nvm, 1},
		"comment about .bashrc":  {"# nvm; note: this does not read ~/.bashrc\n" + nvm, 1},
		"commented-out source":   {"# . ~/.bashrc\n" + nvm, 1},
		"sources .bashrc_local":  {". ~/.bashrc_local\n", 1},
		"sources .profile":       {". \"$HOME/.profile\"\n" + nvm, 0},
		"bare . .bashrc":         {". .bashrc\n", 0},
		"bare . .profile":        {". .profile\n", 0},
		"sources ~/.bashrc":      {"[ -f ~/.bashrc ] && source ~/.bashrc\n", 0},
		"test -r ~/.profile src": {"if [ -r ~/.profile ]; then . ~/.profile; fi\n", 0},
		"indented, braced HOME":  {"if true; then\n    source \"${HOME}/.bashrc\"\nfi\n", 0},
		"source with trailing #": {"source ~/.bashrc # aliases\n", 0},
	} {
		in := testInstaller(t)
		put(t, filepath.Join(in.home, ".bash_profile"), c.profile)
		if _, err := in.install(context.Background(), exe, true); err != nil {
			t.Fatal(err)
		}
		b, _ := os.ReadFile(filepath.Join(in.home, ".bash_profile"))
		if got := strings.Count(string(b), profileMark); got != c.want {
			t.Errorf("%s: %d marked lines, want %d:\n%s", name, got, c.want, b)
		}
	}
}

// ktonwatch is a link to the cockpit. Install replaces what is ours there, the script an earlier install wrote
// (for any cockpit path) and a link to another cockpit, and a second run leaves the link; anything else, a
// ktonwatch program or a script of the person's, is refused, named, and left as it is, and the rest is placed.
func TestInstallLinksKtonwatchReplacingOnlyOurs(t *testing.T) {
	ok := func(in installer) {
		t.Helper()
		in.probe = func(context.Context, string) probeResult { return probeResult{Ran: true, ok: true} }
		r, err := in.install(context.Background(), anELF(t), false)
		kw := filepath.Join(in.prefix, "bin", "ktonwatch")
		if err != nil || steps(r)[kw].Did != "placed" {
			t.Fatalf("%v %+v", err, steps(r)[kw])
		}
		if l, err := os.Readlink(kw); err != nil || l != in.self {
			t.Fatalf("ktonwatch -> %q (%v), want %s", l, err, in.self)
		}
		if r, _ := in.install(context.Background(), "", false); steps(r)[kw].Did != "unchanged" {
			t.Fatalf("second run %+v", steps(r)[kw])
		}
	}
	for name, before := range map[string]func(kw string){
		"nothing": func(string) {},
		"the old script": func(kw string) {
			put(t, kw, watchScriptMark+"\nexec '/srv/u/old place/it'\\''s/cockpit' ktonwatch \"$@\"\n")
		},
		"a link to another cockpit": func(kw string) {
			os.MkdirAll(filepath.Dir(kw), 0o755)
			if err := os.Symlink("/usr/local/bin/cockpit-0.9", kw); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			in := testInstaller(t)
			before(filepath.Join(in.prefix, "bin", "ktonwatch"))
			ok(in)
		})
	}

	for name, foreign := range map[string]string{
		"a ktonwatch program":        "\x7fELF a real ktonwatch",
		"the old script, edited":     watchScriptMark + "\nexec '/opt/cockpit' ktonwatch \"$@\"\necho more\n",
		"a script of the person's":   "#!/bin/sh\nexec /opt/cockpit ktonwatch \"$@\"\n",
		"the old script, no newline": watchScriptMark + "\nexec '/opt/cockpit' ktonwatch \"$@\"",
	} {
		t.Run(name, func(t *testing.T) {
			in := testInstaller(t)
			in.probe = func(context.Context, string) probeResult { return probeResult{Ran: true, ok: true} }
			kw := filepath.Join(in.prefix, "bin", "ktonwatch")
			put(t, kw, foreign)
			r, err := in.install(context.Background(), anELF(t), false)
			if s := steps(r)[kw]; err == nil || s.Did != "skipped" || !strings.Contains(s.Why, kw+" is there and is not ours") || !strings.Contains(err.Error(), kw) {
				t.Fatalf("%v %+v", err, s)
			}
			if b, _ := os.ReadFile(kw); string(b) != foreign {
				t.Fatalf("%s overwritten: %q", kw, b)
			}
			if fi, _ := os.Lstat(kw); fi.Mode()&os.ModeSymlink != 0 {
				t.Fatal("a link was placed over it")
			}
			if steps(r)[filepath.Join(in.prefix, "share", "kton", "recorder.sh")].Did != "placed" {
				t.Fatalf("the rest is placed: %+v", r.Steps)
			}
		})
	}

	// a person's own link to a ktonwatch program (built from a checkout, say) is theirs: left, install fails, the
	// link still points where it did (kton-review on #889)
	t.Run("a link to a ktonwatch program", func(t *testing.T) {
		in := testInstaller(t)
		in.probe = func(context.Context, string) probeResult { return probeResult{Ran: true, ok: true} }
		kw := filepath.Join(in.prefix, "bin", "ktonwatch")
		own := filepath.Join(t.TempDir(), "src", "ktonwatch")
		put(t, own, "\x7fELF a ktonwatch built from a checkout")
		if err := os.MkdirAll(filepath.Dir(kw), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(own, kw); err != nil {
			t.Fatal(err)
		}
		r, err := in.install(context.Background(), anELF(t), false)
		if s := steps(r)[kw]; err == nil || s.Did != "skipped" || !strings.Contains(s.Why, "which is not a cockpit") {
			t.Fatalf("%v %+v", err, s)
		}
		if l, err := os.Readlink(kw); err != nil || l != own {
			t.Fatalf("ktonwatch -> %q (%v), want the person's %s", l, err, own)
		}
	})
}

// anELF is a file install takes as the shim: an ELF of this machine (the test binary); the probe is faked.
func anELF(t *testing.T) string {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Skip("install places files on Linux only")
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return exe
}

// The recorder preset's cockpit, installed: bin/ktonwatch is a link to it, and started through the link it runs
// its ktonwatch verb (its help is the ktonwatch module's), while started as cockpit it is the cockpit. Under the
// shim, the link starts no shell: the script install placed before showed up as an sh exec in every recording.
func TestInstallKtonwatchLinkRunsTheVerbWithoutAShell(t *testing.T) {
	shim := realShim(t)
	cockpitBin := theCockpit(t)
	home := t.TempDir()
	prefix := filepath.Join(home, ".local")
	env := append(probeEnviron(), "HOME="+home, "XDG_CACHE_HOME="+filepath.Join(home, ".cache"),
		"XDG_CONFIG_HOME="+filepath.Join(home, ".config"), "IPYTHONDIR="+filepath.Join(home, ".ipython"), "KTON_PREFIX=")
	run := func(extra []string, prog string, args ...string) (string, error) {
		cmd := exec.Command(prog, args...)
		cmd.Dir = home
		cmd.Env = append(slices.Clone(env), extra...)
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	if out, err := run(nil, cockpitBin, "recorder", "install", "--prefix", prefix, "--shim", shim); err != nil {
		t.Fatalf("install: %v\n%s", err, out)
	}
	kw := filepath.Join(prefix, "bin", "ktonwatch")
	self, _ := filepath.EvalSymlinks(cockpitBin)
	if l, err := os.Readlink(kw); err != nil || l != self {
		t.Fatalf("bin/ktonwatch -> %q (%v), want a link to %s", l, err, self)
	}
	const verbHelp = "cockpit ktonwatch — operator commands of the ktonwatch module"
	if out, err := run(nil, kw, "--help"); err != nil || !strings.Contains(out, verbHelp) || !strings.Contains(out, "serve") {
		t.Fatalf("ktonwatch --help: %v\n%s", err, out)
	}
	if out, err := run(nil, cockpitBin, "--help"); err != nil || strings.Contains(out, verbHelp) || !strings.Contains(out, "publish") {
		t.Fatalf("cockpit --help: %v\n%s", err, out)
	}

	// what the shim records of starting ktonwatch: the link, and the script it replaced
	shellExecs := func(prog string) int {
		t.Helper()
		logs := t.TempDir()
		if out, err := run([]string{"LD_PRELOAD=" + shim, "KTON_TRACE_LOG=" + filepath.Join(logs, "t-%p.tsv")}, prog, "--help"); err != nil {
			t.Fatalf("%s --help under the shim: %v\n%s", prog, err, out)
		}
		files, _ := filepath.Glob(filepath.Join(logs, "*.tsv"))
		n := 0
		for _, f := range files {
			b, _ := os.ReadFile(f)
			for _, line := range strings.Split(string(b), "\n") {
				c := strings.Split(line, "\t")
				if len(c) >= 10 && c[3] == "exec" {
					if p := strings.Fields(strings.Trim(c[9], "'")); len(p) > 0 && slices.Contains([]string{"sh", "dash", "bash"}, filepath.Base(strings.Trim(p[0], "'"))) {
						n++
					}
				}
			}
		}
		return n
	}
	if n := shellExecs(kw); n != 0 {
		t.Errorf("starting the ktonwatch link, the shim saw %d shell execs", n)
	}
	script := filepath.Join(t.TempDir(), "ktonwatch")
	if err := os.WriteFile(script, []byte(watchScriptMark+"\nexec "+shQuote(self)+" ktonwatch \"$@\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if n := shellExecs(script); n == 0 {
		t.Errorf("the old script under the shim recorded no shell exec: this check sees nothing")
	}
}
