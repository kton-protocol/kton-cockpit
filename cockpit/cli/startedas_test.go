package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Started under the name ktonwatch (argv[0]'s base name exactly that), the cockpit reads `cockpit ktonwatch …`;
// under every other name, its arguments are as they came.
func TestStartedAs_KtonwatchIsTheKtonwatchVerb(t *testing.T) {
	for _, c := range []struct{ in, want []string }{
		{[]string{"/home/u/.local/bin/ktonwatch", "serve", "-listen", "127.0.0.1:0"}, []string{"/home/u/.local/bin/ktonwatch", "ktonwatch", "serve", "-listen", "127.0.0.1:0"}},
		{[]string{"ktonwatch"}, []string{"ktonwatch", "ktonwatch"}},
		{[]string{"ktonwatch", "--help"}, []string{"ktonwatch", "ktonwatch", "--help"}},
		// every other name: unchanged
		{[]string{"/usr/bin/cockpit", "ktonwatch", "serve"}, []string{"/usr/bin/cockpit", "ktonwatch", "serve"}},
		{[]string{"cockpit", "publish"}, []string{"cockpit", "publish"}},
		{[]string{"ktonwatch2", "serve"}, []string{"ktonwatch2", "serve"}},
		{[]string{"ktonwatch.exe", "serve"}, []string{"ktonwatch.exe", "serve"}},
		{[]string{"cockpit-ktonwatch", "serve"}, []string{"cockpit-ktonwatch", "serve"}},
		{[]string{"/opt/ktonwatch/cockpit", "serve"}, []string{"/opt/ktonwatch/cockpit", "serve"}},
		{nil, nil},
	} {
		if got := asStarted(slices.Clone(c.in)); !slices.Equal(got, c.want) {
			t.Errorf("asStarted(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

// A build without the ktonwatch module (the minimal preset, cmd/cockpit) started as ktonwatch refuses
// module.absent, naming the module and the builds that hold it, as `cockpit ktonwatch` does; started as cockpit
// it is the cockpit as before.
func TestStartedAs_KtonwatchWithoutTheModuleIsModuleAbsent(t *testing.T) {
	if testing.Short() {
		t.Skip("builds the minimal cockpit")
	}
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	bin := filepath.Join(dir, "cockpit")
	build := exec.Command("go", "build", "-o", bin, "./cmd/cockpit")
	build.Dir = root
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("building the minimal cockpit: %v\n%s", err, out)
	}
	kw := filepath.Join(dir, "ktonwatch")
	if err := os.Symlink(bin, kw); err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	run := func(prog string, args ...string) (string, int) {
		cmd := exec.Command(prog, args...)
		cmd.Dir = t.TempDir()
		cmd.Env = append(os.Environ(), "HOME="+home, "XDG_CONFIG_HOME="+filepath.Join(home, ".config"), "XDG_CACHE_HOME="+filepath.Join(home, ".cache"))
		out, _ := cmd.CombinedOutput()
		return string(out), cmd.ProcessState.ExitCode()
	}
	out, code := run(kw, "serve")
	if code != 2 || !strings.Contains(out, "module ktonwatch is not in this build") {
		t.Errorf("ktonwatch serve in the minimal build: want exit 2, module.absent naming ktonwatch, got %d: %s", code, out)
	}
	same, sameCode := run(bin, "ktonwatch", "serve")
	if same != out || sameCode != code {
		t.Errorf("started as ktonwatch (%d: %s) answers otherwise than `cockpit ktonwatch serve` (%d: %s)", code, out, sameCode, same)
	}
	if out, code := run(bin, "--help"); code != 0 || strings.Contains(out, "module.absent") || !strings.Contains(out, "publish") {
		t.Errorf("cockpit --help: %d: %s", code, out)
	}
}
