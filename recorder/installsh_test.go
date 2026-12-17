package recorder_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// install.sh gives a person the same shell setup as `cockpit recorder install --profile` (it calls the cockpit it
// built): share/kton/recorder.sh, positron-settings.json and one line in ~/.bashrc, so that a new login shell has
// the shim preloaded and records into the folder ktonwatch follows. KTON_PROFILE=no leaves the rc file alone; a
// second run adds no second line. Runs install.sh into a fresh HOME (it builds into .build/ of this tree; KTON_BUILD=1
// builds the cockpit too, so nothing is downloaded).
func TestInstallShShellSetup(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("install.sh installs the LD_PRELOAD shim: Linux only")
	}
	for _, p := range []string{"sh", "bash", "python3"} {
		if _, err := exec.LookPath(p); err != nil {
			t.Skipf("install.sh needs %s", p)
		}
	}
	if _, err := exec.LookPath("cc"); err != nil {
		if _, err := exec.LookPath("gcc"); err != nil {
			t.Skip("install.sh builds the shim with cc or gcc")
		}
	}
	root, err := filepath.Abs(".")
	if err != nil {
		t.Fatal(err)
	}
	// a new account: /etc/skel as the system gives it, else the stock ~/.profile (sources ~/.bashrc, puts
	// ~/.local/bin on the PATH when it is there)
	home := t.TempDir()
	if _, err := os.Stat("/etc/skel/.profile"); err == nil {
		if out, err := exec.Command("cp", "-r", "/etc/skel/.", home+"/").CombinedOutput(); err != nil {
			t.Fatalf("cp /etc/skel: %v: %s", err, out)
		}
	} else {
		profile := "if [ -n \"$BASH_VERSION\" ] && [ -f \"$HOME/.bashrc\" ]; then . \"$HOME/.bashrc\"; fi\n" +
			"if [ -d \"$HOME/.local/bin\" ]; then PATH=\"$HOME/.local/bin:$PATH\"; fi\n"
		if err := os.WriteFile(filepath.Join(home, ".profile"), []byte(profile), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(home, ".bashrc"), []byte("# the person's own\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(home, ".hushlogin"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	// the Go caches and toolchain of this test, so the build in the fresh HOME downloads nothing
	goenv, err := exec.Command("go", "env", "GOCACHE", "GOMODCACHE", "GOPATH", "GOFLAGS", "GOTOOLCHAIN", "GOPRIVATE").Output()
	if err != nil {
		t.Fatal(err)
	}
	g := strings.Split(strings.TrimSuffix(string(goenv), "\n"), "\n") // one line each, empty ones too
	if len(g) != 6 {
		t.Fatalf("go env: %q", goenv)
	}
	env := []string{"HOME=" + home, "PATH=" + os.Getenv("PATH"), "SHELL=/bin/bash", "LANG=C.UTF-8",
		"GOCACHE=" + g[0], "GOMODCACHE=" + g[1], "GOPATH=" + g[2], "GOFLAGS=" + g[3], "GOTOOLCHAIN=" + g[4], "GOPRIVATE=" + g[5],
		"KTON_WEB=" + filepath.Join(home, "no-kton-web"), "KTON_BUILD=1"}
	install := func(extra ...string) {
		t.Helper()
		cmd := exec.Command("sh", filepath.Join(root, "install.sh"))
		cmd.Dir = root
		cmd.Env = append(append([]string{}, env...), extra...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("install.sh %v: %v\n%s", extra, err, out)
		}
	}
	rcLines := func() int {
		b, err := os.ReadFile(filepath.Join(home, ".bashrc"))
		if err != nil {
			t.Fatal(err)
		}
		return strings.Count(string(b), "share/kton/recorder.sh")
	}
	share := filepath.Join(home, ".local", "share", "kton")

	install("KTON_PROFILE=no")
	for _, f := range []string{"recorder.sh", "positron-settings.json"} {
		if _, err := os.Stat(filepath.Join(share, f)); err != nil {
			t.Fatalf("install.sh wrote no %s: %v", f, err)
		}
	}
	if n := rcLines(); n != 0 {
		t.Fatalf("KTON_PROFILE=no: ~/.bashrc sources recorder.sh %d times, want 0", n)
	}
	install()
	install()
	if n := rcLines(); n != 1 {
		t.Fatalf("~/.bashrc sources recorder.sh %d times after two runs, want 1", n)
	}

	// a new login shell of the person, with nothing but what install wrote
	sh := exec.Command("bash", "-l", "-i", "-c", `printf '%s\n' "${LD_PRELOAD:-}" "${KTON_TRACE_LOG:-}" "${KTON_TRACE_HASH:-}" "$(command -v cockpit)"`)
	sh.Dir = home
	sh.Env = []string{"HOME=" + home, "USER=person", "LOGNAME=person", "PATH=/usr/bin:/bin", "SHELL=/bin/bash", "TERM=dumb", "LANG=C.UTF-8"}
	var stderr strings.Builder
	sh.Stderr = &stderr
	out, err := sh.Output()
	if err != nil {
		t.Fatalf("login shell: %v\nstdout: %s\nstderr: %s\nhome: %s", err, out, stderr.String(), startupFiles(home))
	}
	got := strings.Split(strings.TrimRight(string(out), "\n"), "\n")
	if len(got) < 4 {
		t.Fatalf("login shell said %q\nstderr: %s\nhome: %s", out, stderr.String(), startupFiles(home))
	}
	got = got[len(got)-4:] // after what the system's login files print
	if want := filepath.Join(home, ".local", "bin", "cockpit"); got[3] != want {
		t.Errorf("a new login shell finds cockpit at %q, want %q\nstderr: %s\nhome: %s", got[3], want, stderr.String(), startupFiles(home))
	}
	cache := filepath.Join(home, ".cache", "kton-cockpit")
	if want := filepath.Join(home, ".local", "lib", "kton", "libktontrace.so"); got[0] != want {
		t.Errorf("LD_PRELOAD = %q, want %q", got[0], want)
	}
	if want := filepath.Join(cache, "trace", "shell-%p.tsv"); got[1] != want {
		t.Errorf("KTON_TRACE_LOG = %q, want %q", got[1], want)
	}
	if want := "@" + filepath.Join(cache, "watched"); got[2] != want {
		t.Errorf("KTON_TRACE_HASH = %q, want %q", got[2], want)
	}
}

// startupFiles names the shell's startup files in home with their lines, for a failure message.
func startupFiles(home string) string {
	var b strings.Builder
	for _, f := range []string{".bash_profile", ".bash_login", ".profile", ".bashrc", ".zshrc"} {
		c, err := os.ReadFile(filepath.Join(home, f))
		if err != nil {
			continue
		}
		b.WriteString("\n--- ~/" + f + "\n" + string(c))
	}
	return b.String()
}
