package recordermod

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// testInstaller installs into a temp home: prefix <home>/.local, cache <home>/.cache, this test binary as
// the program the ktonwatch script runs.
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
		filepath.Join(in.prefix, "bin", "ktonwatch"):                      0o755,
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
	kw, _ := os.ReadFile(filepath.Join(in.prefix, "bin", "ktonwatch"))
	if !strings.Contains(string(kw), `exec '/opt/beta/cockpit' ktonwatch "$@"`) {
		t.Errorf("ktonwatch script:\n%s", kw)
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

// A ktonwatch program already there (built from a checkout) is kept; a shim for another machine is refused; a
// shim that does not record makes install fail with the probe's reason, after placing the rest.
func TestInstallKeepsAProgramAndRefusesAWrongShim(t *testing.T) {
	in := testInstaller(t)
	kw := filepath.Join(in.prefix, "bin", "ktonwatch")
	put(t, kw, "\x7fELF a real ktonwatch")
	exe, _ := os.Executable() // an ELF of this machine: right architecture, but no shim
	in.probe = func(context.Context, string) probeResult {
		return probeResult{Ran: true, why: "the shim did not load: /bin/cat ran and wrote no log"}
	}
	r, err := in.install(context.Background(), exe, false)
	if err == nil || !strings.Contains(err.Error(), "did not record a probe") || !strings.HasPrefix(r.L1, "fails: the shim did not load") {
		t.Fatalf("%v %+v", err, r)
	}
	if s := steps(r)[kw]; s.Did != "kept" {
		t.Fatalf("ktonwatch %+v", s)
	}
	if b, _ := os.ReadFile(kw); string(b) != "\x7fELF a real ktonwatch" {
		t.Fatalf("ktonwatch overwritten")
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
