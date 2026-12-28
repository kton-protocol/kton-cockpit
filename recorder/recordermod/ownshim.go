package recordermod

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/kton-protocol/kton-cockpit/recorder"
)

// The shim and the R and Python hooks are installed files: replacing the cockpit alone leaves the old ones in place,
// and with them the recorder's old faults. doctor and record on say so, install puts it right.

const shimNotOwn = "this shim does not belong to this cockpit (it is from another version, so it may lack fixes this one has)"

// shimGet is how a person gets the shim of the cockpit they run.
func shimGet(arch string) string {
	return "download libktontrace-linux-" + arch + ".so of the same release and run: cockpit recorder install --shim ./libktontrace-linux-" + arch + ".so (or install a C compiler and run: cockpit recorder install)"
}

// notOwn names the installed parts under prefix that are not the ones this program carries: the shim by the id it
// names, the hooks by their bytes. A part that is not installed is not named (doctor has a line for that).
func notOwn(readFile func(string) ([]byte, error), prefix string) (shim bool, hooks []string) {
	if b, err := readFile(filepath.Join(prefix, "lib", "kton", "libktontrace.so")); err == nil {
		shim = recorder.ShimID(b) != recorder.OwnShimID()
	}
	share := filepath.Join(prefix, "share", "kton")
	differs := func(p string) {
		own, err := recorder.Sources.ReadFile(p)
		if err != nil {
			return
		}
		if b, err := readFile(filepath.Join(share, filepath.FromSlash(p))); err == nil && !bytes.Equal(b, own) {
			hooks = append(hooks, filepath.Base(p))
		}
	}
	_ = fs.WalkDir(recorder.Sources, "r", func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			differs(p)
		}
		return err
	})
	differs("python/ktonrec.py")
	differs("python/ktonpharmpy.py")
	return shim, hooks
}

// notOwnSays is one sentence about them and the command that puts it right; "" when all belong to this program.
func notOwnSays(readFile func(string) ([]byte, error), prefix, arch string) (says, fix string) {
	shim, hooks := notOwn(readFile, prefix)
	switch {
	case shim && len(hooks) > 0:
		return "the installed shim and " + andList(hooks) + " do not belong to this cockpit: they are from another version, so what is recorded may lack fixes this one has", shimGet(arch)
	case shim:
		return "the installed shim does not belong to this cockpit: it is from another version, so what is recorded may lack fixes this one has", shimGet(arch)
	case len(hooks) > 0:
		return "the installed " + andList(hooks) + " do not belong to this cockpit: from another version, or changed here", "cockpit recorder install"
	}
	return "", ""
}

// installPrefix is where install puts the recording layer: $KTON_PREFIX, else ~/.local.
func installPrefix() string {
	if p := os.Getenv("KTON_PREFIX"); p != "" {
		return p
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".local")
}
