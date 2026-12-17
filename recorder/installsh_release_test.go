package recorder_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// A release as fetch-release.sh reads it, in a folder served by a file:// KTON_RELEASE_URL: <dir>/<tag>/<asset> and
// <dir>/<tag>/SHA256SUMS with the lines given (nil: none written).
func fakeRelease(t *testing.T, tag string, assets map[string][]byte, sums []string) string {
	t.Helper()
	dir := t.TempDir()
	rel := filepath.Join(dir, tag)
	if err := os.MkdirAll(rel, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, b := range assets {
		if err := os.WriteFile(filepath.Join(rel, name), b, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if sums != nil {
		if err := os.WriteFile(filepath.Join(rel, "SHA256SUMS"), []byte(strings.Join(sums, "\n")+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return "file://" + dir
}

func sum256(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

func needTools(t *testing.T, tools ...string) {
	t.Helper()
	for _, p := range tools {
		if _, err := exec.LookPath(p); err != nil {
			t.Skipf("needs %s", p)
		}
	}
}

// fetch-release.sh writes the asset only when its sha256 is the one the release's SHA256SUMS lists for exactly
// that name; a wrong sum, a missing line or a missing SHA256SUMS is refused and leaves <out> as it was, with no
// temporary file beside it.
func TestFetchReleaseChecksSHA256SUMS(t *testing.T) {
	needTools(t, "sh", "curl", "awk")
	if _, err := exec.LookPath("sha256sum"); err != nil {
		needTools(t, "shasum")
	}
	root, err := filepath.Abs(".")
	if err != nil {
		t.Fatal(err)
	}
	const tag, asset = "v9.9.9", "cockpit-recorder-linux-amd64"
	good := []byte("the released bytes\n")
	other := strings.Repeat("0", 64)
	fetch := func(url string) (string, string, error) {
		t.Helper()
		dir := t.TempDir()
		out := filepath.Join(dir, "cockpit")
		if err := os.WriteFile(out, []byte("what was there"), 0o644); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command("sh", filepath.Join(root, "fetch-release.sh"), tag, asset, out)
		cmd.Env = append(os.Environ(), "KTON_RELEASE_URL="+url)
		msg, err := cmd.CombinedOutput()
		if ents, _ := os.ReadDir(dir); len(ents) != 1 {
			var names []string
			for _, e := range ents {
				names = append(names, e.Name())
			}
			t.Errorf("fetch-release.sh left %v beside the output", names)
		}
		b, rerr := os.ReadFile(out)
		if rerr != nil {
			t.Fatal(rerr)
		}
		return string(b), string(msg), err
	}

	// a line for a longer name with another sum comes first: only the exact name counts
	got, msg, err := fetch(fakeRelease(t, tag, map[string][]byte{asset: good},
		[]string{other + "  " + asset + ".old", sum256(good) + "  " + asset}))
	if err != nil || got != string(good) {
		t.Fatalf("a good asset: err %v, wrote %q\n%s", err, got, msg)
	}
	// binary-mode lines ("<sum> *<name>") count too
	if got, msg, err := fetch(fakeRelease(t, tag, map[string][]byte{asset: good}, []string{sum256(good) + " *" + asset})); err != nil || got != string(good) {
		t.Fatalf("a binary-mode line: err %v, wrote %q\n%s", err, got, msg)
	}

	for _, c := range []struct {
		name string
		sums []string
		say  string
	}{
		{"a wrong sha256", []string{sum256([]byte("other bytes")) + "  " + asset}, "refused"},
		{"no line for the asset", []string{sum256(good) + "  cockpit-full-linux-amd64"}, "no line for " + asset},
		{"no SHA256SUMS", nil, "no SHA256SUMS"},
	} {
		got, msg, err := fetch(fakeRelease(t, tag, map[string][]byte{asset: good}, c.sums))
		if err == nil {
			t.Errorf("%s: fetch-release.sh succeeded\n%s", c.name, msg)
		}
		if got != "what was there" {
			t.Errorf("%s: the output was replaced by %q", c.name, got)
		}
		if !strings.Contains(msg, c.say) {
			t.Errorf("%s: says %q, want %q in it", c.name, msg, c.say)
		}
	}
}

// the release asset install.sh takes on this machine, or a skip where install.sh has none
func releasedCockpitAsset(t *testing.T, preset string) string {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Skip("install.sh installs the LD_PRELOAD shim: Linux only")
	}
	if runtime.GOARCH != "amd64" && runtime.GOARCH != "arm64" {
		t.Skipf("no released cockpit for %s", runtime.GOARCH)
	}
	return "cockpit-" + preset + "-linux-" + runtime.GOARCH
}

// A release whose SHA256SUMS does not match the cockpit is refused before install.sh builds or installs anything.
func TestInstallShRefusesABadChecksum(t *testing.T) {
	asset := releasedCockpitAsset(t, "recorder")
	needTools(t, "sh", "curl", "awk", "python3")
	root, err := filepath.Abs(".")
	if err != nil {
		t.Fatal(err)
	}
	fake := []byte("#!/bin/sh\necho tampered\n")
	url := fakeRelease(t, "v9.9.9", map[string][]byte{asset: fake}, []string{sum256([]byte("what was released")) + "  " + asset})
	home := t.TempDir()
	cmd := exec.Command("sh", filepath.Join(root, "install.sh"))
	cmd.Dir = root
	cmd.Env = []string{"HOME=" + home, "PATH=" + os.Getenv("PATH"), "LANG=C.UTF-8", "KTON_VERSION=v9.9.9",
		"KTON_RELEASE_URL=" + url, "KTON_PROFILE=no", "KTON_WEB=" + filepath.Join(home, "no-kton-web")}
	out, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatalf("install.sh installed a cockpit whose sha256 is not the release's\n%s", out)
	}
	if !strings.Contains(string(out), "refused") {
		t.Errorf("install.sh does not say it refused:\n%s", out)
	}
	if _, err := os.Stat(filepath.Join(home, ".local")); !os.IsNotExist(err) {
		t.Errorf("a refused download left %s/.local (%v)\n%s", home, err, out)
	}
}

// Without KTON_BUILD install.sh installs the release's cockpit, byte for byte, and runs it (recorder install);
// with KTON_BUILD=1 it builds the preset from this tree instead, whatever the release holds.
func TestInstallShInstallsTheReleasedCockpit(t *testing.T) {
	asset := releasedCockpitAsset(t, "recorder")
	needTools(t, "sh", "curl", "awk", "python3", "go")
	if _, err := exec.LookPath("cc"); err != nil {
		needTools(t, "gcc")
	}
	root, err := filepath.Abs(".")
	if err != nil {
		t.Fatal(err)
	}
	// a stand-in release binary: says its version and preset, and notes each recorder verb it is given
	fake := []byte("#!/bin/sh\ncase \"$1\" in\n" +
		"  version) echo '{\"cockpit\":\"v9.9.9\",\"preset\":\"recorder\"}' ;;\n" +
		"  recorder) echo \"$*\" >> \"$HOME/released-cockpit.log\" ;;\n" +
		"esac\n")
	url := fakeRelease(t, "v9.9.9", map[string][]byte{asset: fake}, []string{sum256(fake) + "  " + asset})
	home := t.TempDir()
	goenv, err := exec.Command("go", "env", "GOCACHE", "GOMODCACHE", "GOPATH", "GOFLAGS", "GOTOOLCHAIN", "GOPRIVATE").Output()
	if err != nil {
		t.Fatal(err)
	}
	g := strings.Split(strings.TrimSuffix(string(goenv), "\n"), "\n")
	if len(g) != 6 {
		t.Fatalf("go env: %q", goenv)
	}
	env := []string{"HOME=" + home, "PATH=" + os.Getenv("PATH"), "LANG=C.UTF-8",
		"GOCACHE=" + g[0], "GOMODCACHE=" + g[1], "GOPATH=" + g[2], "GOFLAGS=" + g[3], "GOTOOLCHAIN=" + g[4], "GOPRIVATE=" + g[5],
		"KTON_VERSION=v9.9.9", "KTON_RELEASE_URL=" + url, "KTON_PROFILE=no", "KTON_WEB=" + filepath.Join(home, "no-kton-web")}
	install := func(extra ...string) {
		t.Helper()
		cmd := exec.Command("sh", filepath.Join(root, "install.sh"))
		cmd.Dir = root
		cmd.Env = append(append([]string{}, env...), extra...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("install.sh %v: %v\n%s", extra, err, out)
		}
	}
	cockpit := filepath.Join(home, ".local", "bin", "cockpit")

	install()
	if b, err := os.ReadFile(cockpit); err != nil || !bytes.Equal(b, fake) {
		t.Fatalf("installed cockpit is not the release's (err %v; %d bytes, sha256 %s)", err, len(b), sum256(b))
	}
	if log, err := os.ReadFile(filepath.Join(home, "released-cockpit.log")); err != nil || !strings.Contains(string(log), "recorder install --shim") {
		t.Errorf("install.sh did not run the released cockpit's recorder install (err %v): %q", err, log)
	}

	install("KTON_BUILD=1")
	b, err := os.ReadFile(cockpit)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(b, fake) {
		t.Fatal("KTON_BUILD=1 installed the release's cockpit, not one built from this tree")
	}
	if out, err := exec.Command(cockpit, "version", "--json").Output(); err != nil || !strings.Contains(string(out), `"preset": "recorder"`) && !strings.Contains(string(out), `"preset":"recorder"`) {
		t.Errorf("the built cockpit's version --json: %v\n%s", err, out)
	}
}
