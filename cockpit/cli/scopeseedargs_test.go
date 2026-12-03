package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
)

// `scope seed --help` prints usage and signs nothing; a name that reads as a flag is refused, so no
// genesis claim is ever signed for a scope named "--help" (userinterface da39fdd8, SPEC §8.5).
func TestScopeSeed_HelpAndFlagLikeNamesSignNothing(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	objects := func() int {
		n := 0
		filepath.Walk(filepath.Join(r.Root, ".kton"), func(p string, _ os.FileInfo, _ error) error {
			if strings.HasSuffix(p, ".nekton.jsonl") {
				n++
			}
			return nil
		})
		return n
	}
	before := objects()
	for _, args := range [][]string{{"scope", "seed", "--help"}, {"scope", "seed", "-h"}, {"scope", "seed", "x", "--help"}} {
		if h, ok := helpFor(args); !ok || !strings.Contains(h, "cockpit scope") {
			t.Errorf("%v: want the scope usage, got ok=%v:\n%s", args, ok, h)
		}
	}
	for _, args := range [][]string{{"scope", "seed", "--nope"}, {"scope", "seed", "-x"}} {
		if out, code := r.Cockpit(t, args...); code == 0 {
			t.Errorf("%v: a flag was taken as a scope name:\n%s", args, out)
		}
	}
	if after := objects(); after != before {
		t.Errorf("a scope file was written: %d before, %d after", before, after)
	}
	// After `--`, --help belongs to the command run, not to the cockpit.
	if _, ok := helpFor([]string{"run", "--dir", "d", "--", "tool", "--help"}); ok {
		t.Error("run ... -- tool --help: taken as the cockpit's help")
	}
}

// The seed names the key that signed it, by name and keyid (userinterface d7df2da7).
func TestScopeSeed_NamesTheSigningKey(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	out, code := r.Cockpit(t, "scope", "seed", "named")
	if code != 0 {
		t.Fatalf("scope seed (exit %d):\n%s", code, out)
	}
	if !strings.Contains(out, "signed by ") || !strings.Contains(out, "keyid ") {
		t.Errorf("the seed does not name its key:\n%s", out)
	}
}
