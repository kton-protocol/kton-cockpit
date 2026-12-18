package recordermod

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// A source checkout installs as the README says: the cockpit built from the tree, then its `recorder install
// --profile` with no shim given and none beside it, so the shim is built with cc from the source the cockpit
// carries. A new account (its /etc/skel files) then gets, in a new login shell and with nothing but what install
// wrote, the shim preloaded, the trace variables set, and <prefix>/bin on the PATH. Without --profile the rc file
// is left alone; a second run adds no second line. (Was recorder/installsh_test.go, for the removed install.sh.)
func TestInstallFromACheckoutBuildsTheShimAndANewLoginShellRecords(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the shim is Linux only")
	}
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("needs bash for the login shell")
	}
	if _, err := exec.LookPath("cc"); err != nil {
		if _, err := exec.LookPath("gcc"); err != nil {
			t.Skip("no C compiler (cc or gcc) to build the shim")
		}
	}
	in := testInstaller(t) // self lies in a folder with no release asset beside it; cwd is empty
	// a program there, so the bin/ktonwatch link to it is found on the PATH
	in.self = filepath.Join(t.TempDir(), "cockpit")
	put(t, in.self, "#!/bin/sh\n")
	if err := os.Chmod(in.self, 0o755); err != nil {
		t.Fatal(err)
	}
	home := in.home
	if _, err := os.Stat("/etc/skel/.profile"); err == nil {
		if out, err := exec.Command("cp", "-r", "/etc/skel/.", home+"/").CombinedOutput(); err != nil {
			t.Fatalf("cp /etc/skel: %v: %s", err, out)
		}
	} else { // the stock ~/.profile: sources ~/.bashrc
		put(t, filepath.Join(home, ".profile"), "if [ -n \"$BASH_VERSION\" ] && [ -f \"$HOME/.bashrc\" ]; then . \"$HOME/.bashrc\"; fi\n")
		put(t, filepath.Join(home, ".bashrc"), "# the person's own\n")
	}
	put(t, filepath.Join(home, ".hushlogin"), "")
	in.probe = probeShim // the real L1 probe on the placed shim

	rcLines := func() int {
		b, _ := os.ReadFile(filepath.Join(home, ".bashrc"))
		return strings.Count(string(b), profileMark)
	}
	r, err := in.install(context.Background(), "", false)
	if err != nil {
		t.Fatalf("%v\n%+v", err, r)
	}
	if !strings.HasPrefix(r.Shim, "built here with ") || !strings.HasPrefix(r.L1, "works") {
		t.Fatalf("the shim was not built here or L1 does not work: shim %q, L1 %q", r.Shim, r.L1)
	}
	if n := rcLines(); n != 0 {
		t.Fatalf("without --profile ~/.bashrc has %d recorder lines, want 0", n)
	}
	for i := 0; i < 2; i++ {
		if r, err := in.install(context.Background(), "", true); err != nil {
			t.Fatalf("%v\n%+v", err, r)
		}
	}
	if n := rcLines(); n != 1 {
		t.Fatalf("~/.bashrc has %d recorder lines after two runs with --profile, want 1", n)
	}

	sh := exec.Command("bash", "-l", "-i", "-c", `printf '%s\n' "${LD_PRELOAD:-}" "${KTON_TRACE_LOG:-}" "${KTON_TRACE_HASH:-}" "$(command -v ktonwatch)"`)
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
	cache := filepath.Join(home, ".cache", "kton-cockpit")
	for i, want := range []string{
		filepath.Join(in.prefix, "lib", "kton", "libktontrace.so"),
		filepath.Join(cache, "trace", "shell-%p.tsv"),
		"@" + filepath.Join(cache, "watched"),
		filepath.Join(in.prefix, "bin", "ktonwatch"),
	} {
		if got[i] != want {
			t.Errorf("login shell line %d (LD_PRELOAD, KTON_TRACE_LOG, KTON_TRACE_HASH, ktonwatch) = %q, want %q\nstderr: %s\nhome: %s",
				i+1, got[i], want, stderr.String(), startupFiles(home))
		}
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
