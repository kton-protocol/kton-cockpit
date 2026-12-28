package recordermod

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
	"github.com/kton-protocol/kton-cockpit/recorder"
)

// anotherShim is a real shim that names another source than this program's, and one that names none (as every
// shim did before shims named their source).
func anotherShim(t *testing.T) (otherID, noID []byte) {
	t.Helper()
	b, err := os.ReadFile(realShim(t))
	if err != nil {
		t.Fatal(err)
	}
	id := []byte(recorder.OwnShimID())
	if recorder.ShimID(b) != string(id) {
		t.Fatalf("a shim built from the carried source names %q, want %q", recorder.ShimID(b), id)
	}
	return bytes.ReplaceAll(b, id, bytes.Repeat([]byte("a"), len(id))), bytes.ReplaceAll(b, []byte("kton-shim-source:"), []byte("kton-shim-nothing"))
}

// An update of the cockpit alone and then `recorder install`: the shim of another version is replaced by one built
// here, whether it is the installed one or an old download beside the program. Without a compiler the installed one
// stays, and install says so and fails.
func TestInstallReplacesTheShimOfAnotherVersion(t *testing.T) {
	otherID, noID := anotherShim(t)
	asset := "libktontrace-linux-" + runtime.GOARCH + ".so"
	for name, old := range map[string][]byte{"another id": otherID, "no id": noID} {
		t.Run(name, func(t *testing.T) {
			in := testInstaller(t)
			placed := filepath.Join(in.prefix, "lib", "kton", "libktontrace.so")
			put(t, placed, string(old))
			put(t, filepath.Join(in.cwd, asset), string(old))

			noCC := in
			noCC.cwd = t.TempDir()
			noCC.lookPath = func(string) (string, error) { return "", errors.New("not found") }
			r, err := noCC.install(context.Background(), "", false)
			if err == nil || !strings.Contains(err.Error(), "--shim ./"+asset) {
				t.Fatalf("without a compiler: %v", err)
			}
			if s := steps(r)[placed]; s.Did != "kept" || !strings.Contains(s.Why, "does not belong to this cockpit") {
				t.Fatalf("without a compiler: %+v", s)
			}
			if b, _ := os.ReadFile(placed); !bytes.Equal(b, old) {
				t.Fatal("without a compiler the installed shim was changed")
			}

			r, err = in.install(context.Background(), "", false)
			if err != nil {
				t.Fatal(err)
			}
			if s := steps(r)[placed]; s.Did != "placed" || s.Why != "" || !strings.HasPrefix(r.Shim, "built here with ") {
				t.Fatalf("with a compiler: %+v, shim from %s", s, r.Shim)
			}
			if b, _ := os.ReadFile(placed); recorder.ShimID(b) != recorder.OwnShimID() {
				t.Fatal("the placed shim is not this program's")
			}
		})
	}
}

// The file a person names is placed, also when it is of another version, and install says that it is.
func TestInstallSaysTheGivenShimIsOfAnotherVersion(t *testing.T) {
	old, _ := anotherShim(t)
	in := testInstaller(t)
	given := filepath.Join(t.TempDir(), "given.so")
	put(t, given, string(old))
	r, err := in.install(context.Background(), given, false)
	if err != nil {
		t.Fatal(err)
	}
	s := steps(r)[filepath.Join(in.prefix, "lib", "kton", "libktontrace.so")]
	if r.Shim != given || s.Did != "placed" || !strings.Contains(s.Why, "does not belong to this cockpit") {
		t.Fatalf("%+v, shim from %s", s, r.Shim)
	}
}

// doctor names an installed shim or hook that is not this cockpit's, with the command that puts it right, and has
// no such line when all of them are its own or none is installed.
func TestDoctorNamesTheShimAndHooksOfAnotherVersion(t *testing.T) {
	line := func(e doctorEnv) (doctorCheck, bool) {
		for _, c := range doctor(e).Checks {
			if c.Item == "shim and hooks" {
				return c, true
			}
		}
		return doctorCheck{}, false
	}
	own, _ := recorder.Sources.ReadFile("shim/ktontrace.c") // names its id as the built one does
	hook, _ := recorder.Sources.ReadFile("python/ktonrec.py")
	for name, c := range map[string]struct {
		shim, hook string
		reason     []string // nil: no line
		fix        string
	}{
		"none installed": {},
		"its own":        {shim: string(own), hook: string(hook)},
		"old shim":       {shim: "an old shim", hook: string(hook), reason: []string{"the installed shim does not"}, fix: "--shim ./libktontrace-linux-amd64.so"},
		"old hook":       {shim: string(own), hook: "old", reason: []string{"the installed ktonrec.py"}, fix: "cockpit recorder install; then"},
		"both old":       {shim: "an old shim", hook: "old", reason: []string{"the installed shim and ktonrec.py do not"}, fix: "--shim ./libktontrace-linux-amd64.so"},
	} {
		t.Run(name, func(t *testing.T) {
			files := map[string]string{}
			e := fakeMachine(t, "linux", nil, files)
			if c.shim != "" {
				files[filepath.Join(e.home, ".local", "lib", "kton", "libktontrace.so")] = c.shim
				files[filepath.Join(e.home, ".local", "share", "kton", "python", "ktonrec.py")] = c.hook
			}
			got, there := line(e)
			if there != (c.reason != nil) {
				t.Fatalf("line there %v: %+v", there, got)
			}
			for _, w := range c.reason {
				if !strings.Contains(got.Reason, w) || !strings.Contains(got.Fix, c.fix) || got.Verdict != "falls back" {
					t.Fatalf("%+v", got)
				}
			}
		})
	}
}

// record on says it too: a person who updated only the cockpit reads there that this folder is recorded.
func TestRecordOnNamesTheShimOfAnotherVersion(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the shim is Linux only")
	}
	ownCache(t)
	prefix := t.TempDir()
	t.Setenv("KTON_PREFIX", prefix)
	r := testrepo.New(t)
	r.Use(t)
	t.Chdir(r.Root)
	on := func() string {
		return capture(t, func() error { return cmdRecord(context.Background(), []string{"on"}) })
	}
	if out := on(); strings.Contains(out, "note:") {
		t.Fatalf("nothing installed: %s", out)
	}
	placed := filepath.Join(prefix, "lib", "kton", "libktontrace.so")
	put(t, placed, "an old shim")
	if out := on(); !strings.Contains(out, "note: the installed shim does not belong to this cockpit") || !strings.Contains(out, "cockpit recorder install --shim") {
		t.Fatalf("an old shim: %s", out)
	}
	own, _ := recorder.Sources.ReadFile("shim/ktontrace.c")
	put(t, placed, string(own))
	if out := on(); strings.Contains(out, "note:") {
		t.Fatalf("its own shim: %s", out)
	}
}
