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
		filepath.Join(in.prefix, "share", "kton", "r", "ktonrec", "R", "ktonrec.R"),
		filepath.Join(in.prefix, "share", "kton", "python", "ktonrec.py"),
		filepath.Join(in.prefix, "share", "kton", "python", "ktonpharmpy.py"),
		filepath.Join(in.home, ".ipython", "profile_default", "startup", "50-kton.py"),
		filepath.Join(in.prefix, "bin", "ktonwatch"),
		filepath.Join(in.prefix, "share", "kton", "positron-settings.json"),
	} {
		if st[p].Did != "placed" {
			t.Errorf("%s: %+v", p, st[p])
		}
	}
	for p, mode := range map[string]os.FileMode{
		filepath.Join(in.prefix, "share", "kton", "r", "Rprofile-kton.R"): 0o644,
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
	// the rc line evaluates this cockpit's recorder env (what it prints: recenv_test.go); no recorder.sh is written
	rc, _ := os.ReadFile(filepath.Join(in.home, ".bashrc"))
	if want := "[ -x '/opt/beta/cockpit' ] && eval \"$('/opt/beta/cockpit' recorder env)\" " + profileMark + "\n"; string(rc) != want {
		t.Errorf("rc file:\n%s\nwant\n%s", rc, want)
	}
	if _, err := os.Stat(filepath.Join(in.prefix, "share", "kton", "recorder.sh")); err == nil {
		t.Errorf("install wrote recorder.sh")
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
// CI runner's, an nvm install's) gets the same line, once; one that sources ~/.bashrc is left alone.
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
			if steps(r)[filepath.Join(in.prefix, "share", "kton", "positron-settings.json")].Did != "placed" {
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

// oldRecorderSh is share/kton/recorder.sh as install wrote it up to v0.5.39 (its first lines), and the rc line
// that sourced it.
const oldRecorderSh = "# kton recorder (cockpit recorder install): source this in a shell to record the programs it starts.\n# ktonwatch (cockpit ktonwatch serve, or the kton-recorder extension) shows what was recorded.\nexport KTON_TRACE_LOG=x\n"

func oldRcLine(in installer) string {
	return ". " + shQuote(filepath.Join(in.prefix, "share", "kton", "recorder.sh")) + " " + profileMark
}

// install --profile replaces the line an earlier install wrote (in ~/.bashrc and a ~/.bash_profile it wrote to),
// by rename: the other lines and the file's mode stay; recorder.sh, named nowhere then, is removed.
func TestInstallReplacesOldRcLine(t *testing.T) {
	in := testInstaller(t)
	in.probe = func(context.Context, string) probeResult { return probeResult{Ran: true, ok: true} }
	rc, login := filepath.Join(in.home, ".bashrc"), filepath.Join(in.home, ".bash_profile")
	before := "alias ll='ls -l'\n" + oldRcLine(in) + "\nexport X=1"
	put(t, rc, before+"\n")
	os.Chmod(rc, 0o600)
	put(t, login, "export NVM_DIR=x\n"+oldRcLine(in)+"\n")
	env := filepath.Join(in.prefix, "share", "kton", "recorder.sh")
	put(t, env, oldRecorderSh)
	r, err := in.install(context.Background(), anELF(t), true)
	if err != nil {
		t.Fatal(err)
	}
	st := steps(r)
	if st[rc].Did != "replaced" || st[login].Did != "replaced" || st[env].Did != "removed" {
		t.Fatalf("%+v", r.Steps)
	}
	if b, _ := os.ReadFile(rc); string(b) != "alias ll='ls -l'\n"+in.rcLine()+"\nexport X=1\n" {
		t.Errorf(".bashrc:\n%s", b)
	}
	if b, _ := os.ReadFile(login); string(b) != "export NVM_DIR=x\n"+in.rcLine()+"\n" {
		t.Errorf(".bash_profile:\n%s", b)
	}
	if fi, err := os.Stat(rc); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf(".bashrc mode %v (%v)", fi.Mode().Perm(), err)
	}
	if _, err := os.Stat(env); err == nil {
		t.Error("recorder.sh is still there")
	}
	if r, _ := in.install(context.Background(), "", true); steps(r)[rc].Did != "unchanged" || steps(r)[login].Did != "unchanged" {
		t.Errorf("second run %+v", r.Steps)
	}

	// our line twice (edited by hand): one line is left, in the first one's place
	put(t, rc, oldRcLine(in)+"\nexport B=2\n"+oldRcLine(in)+"\n")
	if _, err := in.install(context.Background(), "", true); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(rc); string(b) != in.rcLine()+"\nexport B=2\n" {
		t.Errorf(".bashrc:\n%s", b)
	}

	// a last line without a newline stays so; a file without our line gets it at its end
	in = testInstaller(t)
	in.probe = func(context.Context, string) probeResult { return probeResult{Ran: true, ok: true} }
	rc = filepath.Join(in.home, ".bashrc")
	put(t, rc, "export A=1\n"+oldRcLine(in))
	if _, err := in.install(context.Background(), anELF(t), true); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(rc); string(b) != "export A=1\n"+in.rcLine() {
		t.Errorf(".bashrc:\n%q", b)
	}
	put(t, rc, "export A=1")
	if _, err := in.install(context.Background(), "", true); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(rc); string(b) != "export A=1\n"+in.rcLine()+"\n" {
		t.Errorf(".bashrc:\n%q", b)
	}
}

// recorder.sh goes only when it is ours and no shell file names it: kept, and the file said, while one does; one
// install did not write is never removed. Without --profile no rc file is touched, and an old line is said.
func TestInstallRemovesOnlyOurRecorderSh(t *testing.T) {
	for name, c := range map[string]struct {
		files   map[string]string // in home
		env     string
		did     string
		why     string
		profile bool
	}{
		"ours, named nowhere":           {env: oldRecorderSh, did: "removed", profile: true},
		"ours, named in .profile":       {files: map[string]string{".profile": ". \"$HOME/.local/share/kton/recorder.sh\"\n"}, env: oldRecorderSh, did: "kept", why: ".profile still names it", profile: true},
		"someone else's, named nowhere": {env: "# my own\nexport A=1\n", did: "kept", why: "not written by cockpit recorder install", profile: true},
		"without --profile":             {env: oldRecorderSh, profile: false},
	} {
		t.Run(name, func(t *testing.T) {
			in := testInstaller(t)
			in.probe = func(context.Context, string) probeResult { return probeResult{Ran: true, ok: true} }
			for f, s := range c.files {
				put(t, filepath.Join(in.home, f), s)
			}
			env := filepath.Join(in.prefix, "share", "kton", "recorder.sh")
			put(t, env, c.env)
			r, err := in.install(context.Background(), anELF(t), c.profile)
			if err != nil {
				t.Fatal(err)
			}
			s := steps(r)[env]
			if s.Did != c.did || !strings.Contains(s.Why, c.why) {
				t.Fatalf("%+v", s)
			}
			_, err = os.Stat(env)
			if gone := err != nil; gone != (c.did == "removed") {
				t.Fatalf("recorder.sh there: %v", !gone)
			}
		})
	}

	// without --profile: the rc file with the old line is not touched, and install says to run with --profile
	in := testInstaller(t)
	in.probe = func(context.Context, string) probeResult { return probeResult{Ran: true, ok: true} }
	rc := filepath.Join(in.home, ".bashrc")
	put(t, rc, "export A=1\n"+oldRcLine(in)+"\n")
	put(t, filepath.Join(in.prefix, "share", "kton", "recorder.sh"), oldRecorderSh)
	r, err := in.install(context.Background(), anELF(t), false)
	if err != nil {
		t.Fatal(err)
	}
	if s := steps(r)[rc]; s.Did != "kept" || s.Why != "an old recorder.sh line in "+rc+": run with --profile" {
		t.Errorf("%+v", s)
	}
	if b, _ := os.ReadFile(rc); string(b) != "export A=1\n"+oldRcLine(in)+"\n" {
		t.Errorf("the rc file changed:\n%s", b)
	}
}

// kton-R is gone (cockpit recorder r): an earlier install's is removed, a file of the person's by that name is not.
func TestInstallRemovesOldKtonR(t *testing.T) {
	for name, c := range map[string]struct{ body, did string }{
		"ours":         {"#!/bin/sh\n# Starts R (or radian) with the recording layer.\nexec R \"$@\"\n", "removed"},
		"the person's": {"#!/bin/sh\nexec R \"$@\"\n", "kept"},
	} {
		t.Run(name, func(t *testing.T) {
			in := testInstaller(t)
			in.probe = func(context.Context, string) probeResult { return probeResult{Ran: true, ok: true} }
			p := filepath.Join(in.prefix, "share", "kton", "r", "kton-R")
			put(t, p, c.body)
			r, err := in.install(context.Background(), anELF(t), false)
			if err != nil || steps(r)[p].Did != c.did {
				t.Fatalf("%v %+v", err, steps(r)[p])
			}
			if _, err := os.Stat(p); (err != nil) != (c.did == "removed") {
				t.Fatalf("kton-R there: %v", err == nil)
			}
		})
	}
}

// A dotfiles-managed ~/.bashrc is a link: install --profile writes the file it names, and the link stays a link
// (kton-review on #905, F2).
func TestInstallFollowsALinkedRcFile(t *testing.T) {
	in := testInstaller(t)
	in.probe = func(context.Context, string) probeResult { return probeResult{Ran: true, ok: true} }
	dots := filepath.Join(in.home, "dots", "bashrc")
	put(t, dots, "export A=1\n"+oldRcLine(in)+"\n")
	rc := filepath.Join(in.home, ".bashrc")
	if err := os.Symlink(filepath.Join("dots", "bashrc"), rc); err != nil {
		t.Fatal(err)
	}
	r, err := in.install(context.Background(), anELF(t), true)
	if err != nil || steps(r)[rc].Did != "replaced" {
		t.Fatalf("%v %+v", err, steps(r)[rc])
	}
	if l, err := os.Readlink(rc); err != nil || l != filepath.Join("dots", "bashrc") {
		t.Fatalf(".bashrc is no longer the link: %q %v", l, err)
	}
	if b, _ := os.ReadFile(dots); string(b) != "export A=1\n"+in.rcLine()+"\n" {
		t.Errorf("dots/bashrc:\n%s", b)
	}
}

// The rc line and the ktonwatch link name the cockpit as it was started: run through a link on the PATH (how an
// upgrade repoints ~/.local/bin/cockpit), they name the link, so they still work once the release it pointed to is
// gone; run by its own path, they name that (kton-review on #905, F1).
func TestInstallNamesTheCockpitAsItWasStarted(t *testing.T) {
	shim := realShim(t)
	cockpitBin, err := filepath.EvalSymlinks(theCockpit(t))
	if err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(t.TempDir(), "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(bin, "cockpit")
	if err := os.Symlink(cockpitBin, link); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct{ prog, want string }{
		"through the link on the PATH": {"cockpit", link},
		"by its own path":              {cockpitBin, cockpitBin},
	} {
		t.Run(name, func(t *testing.T) {
			home := t.TempDir()
			args := []string{"recorder", "install", "--profile", "--shim", shim}
			cmd := exec.Command(c.prog, args...)
			if c.prog == "cockpit" {
				// argv[0] "cockpit", the program the link on bin: exec.Command would look "cockpit" up on the test's own
				// PATH and keep that lookup's error where there is none (CI), so the command is built by hand
				cmd = &exec.Cmd{Path: link, Args: append([]string{"cockpit"}, args...)}
			}
			cmd.Dir = home
			cmd.Env = append(probeEnviron(), "HOME="+home, "XDG_CACHE_HOME="+filepath.Join(home, ".cache"),
				"IPYTHONDIR="+filepath.Join(home, ".ipython"), "KTON_PREFIX=", "SHELL=/bin/bash", "PATH="+bin+":/usr/bin:/bin")
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("install: %v\n%s", err, out)
			}
			rc, _ := os.ReadFile(filepath.Join(home, ".bashrc"))
			if want := "[ -x " + shQuote(c.want) + " ] && eval \"$(" + shQuote(c.want) + " recorder env)\" " + profileMark + "\n"; string(rc) != want {
				t.Errorf("rc line:\n%s\nwant\n%s", rc, want)
			}
			if l, err := os.Readlink(filepath.Join(home, ".local", "bin", "ktonwatch")); err != nil || l != c.want {
				t.Errorf("ktonwatch -> %q (%v), want %s", l, err, c.want)
			}
		})
	}
}

// startedAs names the path started as only when it is this program: another program at that path (a link
// repointed while install ran) gives "", and the resolved path is used.
func TestStartedAsIsOnlyThisProgram(t *testing.T) {
	dir := t.TempDir()
	self, other := filepath.Join(dir, "self"), filepath.Join(dir, "other")
	put(t, self, "a")
	put(t, other, "b")
	os.Chmod(self, 0o755)
	os.Chmod(other, 0o755)
	link := filepath.Join(dir, "cockpit")
	if err := os.Symlink(self, link); err != nil {
		t.Fatal(err)
	}
	if got := startedAs(link, self); got != link {
		t.Errorf("through the link: %q", got)
	}
	if got := startedAs(other, self); got != "" {
		t.Errorf("another program: %q", got)
	}
	if got := (installer{self: self}).cockpitPath(); got != self {
		t.Errorf("not known: %q", got)
	}
}
