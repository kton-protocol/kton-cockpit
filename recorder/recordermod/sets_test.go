package recordermod

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// T34: a set whose steps clash is refused at set checkout, naming the file, before anything is written.
func TestSetCheckoutSaysAClashBetweenItsStepsFirst(t *testing.T) {
	r, a, b := twoSteps(t)
	ctx := context.Background()
	capture(t, func() error { return cmdSet(ctx, []string{"add", "mine", a, b, "--with-story"}) })
	s, err := readSets(r.Root)
	if err != nil || s.find("mine") == nil || len(s.find("mine").Items) != 2 || !s.find("mine").Items[0].WithStory {
		t.Fatalf("set add: %+v, %v", s, err)
	}
	n := commits(t, r)
	err = cmdSet(ctx, []string{"checkout", "mine"})
	if err == nil || !strings.Contains(err.Error(), "fig/out.txt") {
		t.Fatalf("set checkout of clashing steps: %v; want a refusal naming fig/out.txt", err)
	}
	if _, err := os.Stat(filepath.Join(r.Root, "fig/a.txt")); err == nil || commits(t, r) != n {
		t.Errorf("a refused set checkout wrote something")
	}
	if s, _ := readSets(r.Root); s.Current != "" {
		t.Errorf("a refused set checkout is the current set: %q", s.Current)
	}
	if err := cmdSet(ctx, []string{"add", "mine", "sha256:" + strings.Repeat("0", 64)}); err == nil {
		t.Errorf("set add of an unknown step: no error")
	}
	if err := cmdSet(ctx, []string{"checkout", "nosuch"}); err == nil {
		t.Errorf("set checkout of an unknown set: no error")
	}
}

// T35: switching to another set puts the first set's files back, and back again brings them; a file made here
// meanwhile is never touched, and a checked-out file changed here stays where it is.
func TestSetSwitchKeepsWhatWasMadeHere(t *testing.T) {
	r, a, b := twoSteps(t)
	ctx := context.Background()
	capture(t, func() error { return cmdSet(ctx, []string{"add", "one", a}) })
	capture(t, func() error { return cmdSet(ctx, []string{"add", "two", b}) })
	capture(t, func() error { return cmdSet(ctx, []string{"checkout", "one"}) })
	read := func(p string) string {
		b, err := os.ReadFile(filepath.Join(r.Root, p))
		if err != nil {
			return "(missing)"
		}
		return string(b)
	}
	if read("fig/a.txt") != "only a\n" || read("fig/out.txt") != "a\n" {
		t.Fatalf("set one is not here")
	}
	r.Write(t, "mine.txt", "r\n")
	capture(t, func() error { return cmdSet(ctx, []string{"checkout", "two"}) })
	if read("fig/a.txt") != "(missing)" || read("fig/b.txt") != "only b\n" || read("fig/out.txt") != "b\n" || read("mine.txt") != "r\n" {
		t.Fatalf("after switching to two: a.txt %q b.txt %q out.txt %q mine.txt %q", read("fig/a.txt"), read("fig/b.txt"), read("fig/out.txt"), read("mine.txt"))
	}
	if s, _ := readSets(r.Root); s.Current != "two" {
		t.Errorf("current set %q, want two", s.Current)
	}
	// a file of set two changed here is somebody's work: switching away leaves it
	r.Write(t, "fig/b.txt", "changed here\n")
	r.Git(t, "add", "fig/b.txt")
	r.Git(t, "-c", "user.name=user-b", "-c", "user.email=user-b@example.invalid", "commit", "-q", "-m", "my change")
	capture(t, func() error { return cmdSet(ctx, []string{"checkout", "one"}) })
	if read("fig/a.txt") != "only a\n" || read("fig/out.txt") != "a\n" || read("mine.txt") != "r\n" || read("fig/b.txt") != "changed here\n" {
		t.Errorf("back on one: a.txt %q out.txt %q mine.txt %q b.txt %q", read("fig/a.txt"), read("fig/out.txt"), read("mine.txt"), read("fig/b.txt"))
	}
	out := capture(t, func() error { return cmdSet(ctx, []string{"list"}) })
	if !strings.Contains(out, "* one") {
		t.Errorf("set list does not mark one as checked out:\n%s", out)
	}
}
