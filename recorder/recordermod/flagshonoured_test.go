package recordermod

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A flag a command does not act on is refused before anything is written, never ignored: --dry-run on a command
// without one wrote (found 23.12. on select, base-on, restore and checkout --remove), --json answered text.
func TestAFlagACommandDoesNotActOnIsRefusedAndNothingIsWritten(t *testing.T) {
	r, eda1, eda2, run := selectRepo(t)
	capture(t, func() error { return cmdCheckout(context.Background(), []string{run}) })
	if err := os.Remove(filepath.Join(r.Root, "data/obs.csv")); err != nil {
		t.Fatal(err)
	}
	state := func() string {
		man, _ := os.ReadFile(manifestPath(r.Root))
		return r.Git(t, "rev-parse", "HEAD") + "\n" + r.Git(t, "status", "--porcelain", "-uall") + "\n" + string(man)
	}
	before := state()
	for _, c := range []struct {
		run  func(context.Context, []string) error
		args []string
		says string
	}{
		{cmdSelect, []string{eda2, "--dry-run"}, "--dry-run"},
		{cmdSelect, []string{eda2, "--keep-as-is", "--json"}, "--json"},
		{cmdBaseOn, []string{eda1, "--dry-run"}, "--dry-run"},
		{cmdBaseOn, []string{eda1, "--json"}, "--json"},
		{cmdRestore, []string{"data/obs.csv", "--dry-run"}, "--dry-run"},
		{cmdCheckout, []string{"--remove", run, "--dry-run"}, "--dry-run"},
		{cmdCheckout, []string{"--remove", run, "--json"}, "--json"},
		{cmdCheckout, []string{"--remove", run, "--keep", "models/run.mod"}, "--keep"},
		{cmdCheckout, []string{"--list", "--remove", run}, "--remove"},
		{cmdCheckout, []string{eda1, "--json"}, "--json"},
		{cmdCheckout, []string{eda1, "--keep-as-is"}, "--keep-as-is"},
		{cmdOpen, []string{"R/eda.R@" + eda1, "--json"}, "--json"},
		{cmdSet, []string{"add", "s", eda1, "--dry-run"}, "--dry-run"},
	} {
		err := c.run(context.Background(), c.args)
		if err == nil || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%v: %v, want a refusal naming %s", c.args, err, c.says)
		}
		if now := state(); now != before {
			t.Fatalf("%v wrote:\n%s\nbefore:\n%s", c.args, now, before)
		}
	}
	if s, err := readSets(r.Root); err != nil || len(s.Sets) != 0 {
		t.Errorf("set add --dry-run kept a set: %+v %v", s, err)
	}
}

// The other direction: every flag a usage line names is one its command acts on.
func TestEveryFlagInAUsageLineIsHonoured(t *testing.T) {
	for _, c := range commandList() {
		var flags []string
		for as, fs := range honoured {
			if as == c.Name || strings.HasPrefix(as, c.Name+" ") {
				flags = append(flags, fs...)
			}
		}
		if _, ok := honoured[c.Name]; !ok {
			continue // parses its own flags
		}
		synopsis, _, _ := strings.Cut(c.Usage, ": ")
		for _, w := range strings.FieldsFunc(synopsis, func(r rune) bool { return strings.ContainsRune(" []|…", r) }) {
			if f, ok := strings.CutPrefix(w, "--"); ok && !contains(flags, f) && f != "unpublished" {
				t.Errorf("%s: its usage names --%s, which it would refuse", c.Name, f)
			}
		}
	}
}
