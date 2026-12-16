package indexmod

import (
	"context"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/kton-protocol/kton-cockpit/internal/index/oxigraph"
)

func stdoutOf(t *testing.T, f func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	was := os.Stdout
	os.Stdout = w
	defer func() { os.Stdout = was }()
	f()
	w.Close()
	b, _ := io.ReadAll(r)
	return string(b)
}

// `index ls`'s table: one line per container that fits 80 columns with the longest verdict, its directory below it,
// this cockpit's own marked, a test daemon said so, and the count of leftovers with what removes them.
func TestIndexLs_TheTable(t *testing.T) {
	now := time.Now()
	list := []oxigraph.Container{
		{Name: "kton-cockpit-index-a700e9a501d9", State: "running", Since: now.Add(-50 * time.Hour), LastUse: now.Add(-3 * time.Hour),
			Dir: "/home/u/.cache/kton-cockpit/index", DirExists: true, Own: true, Verdict: "idle 3h"},
		{Name: "kton-cockpit-index-00961d14de39", State: "exited", Since: now.Add(-time.Hour), LastUse: now.Add(-10 * time.Minute),
			Dir: "/tmp/TestX/001", Test: true, Verdict: oxigraph.VerdictNamesAnother, Leftover: true},
	}
	out := stdoutOf(t, func() { printContainers(list, now) })
	lines := strings.Split(strings.TrimSpace(out), "\n")
	for i, l := range lines {
		if !strings.HasPrefix(l, "    ") && len(l) > 80 {
			t.Errorf("line %d is %d columns: %q", i, len(l), l)
		}
	}
	for _, want := range []string{
		"* a700e9a501d9  running  2d      3h      idle 3h",
		"    /home/u/.cache/kton-cockpit/index",
		"  00961d14de39  exited   -       10m     leftover: daemon.json names another",
		"    test daemon · /tmp/TestX/001",
		"* this cockpit's index directory",
		"2 container(s), 1 leftover(s): cockpit index prune removes them",
	} {
		if !strings.Contains(out, want+"\n") {
			t.Errorf("the table lacks %q:\n%s", want, out)
		}
	}
	if out := stdoutOf(t, func() { printContainers(nil, now) }); !strings.Contains(out, "no index container") {
		t.Errorf("an empty list says %q", out)
	}
}

// What ls and prune take: nothing but their flags, and an --idle above 0; a wrong one runs nothing.
func TestIndexPrune_RefusesWrongArguments(t *testing.T) {
	for _, args := range [][]string{{"ls", "--all"}, {"prune", "--idle"}, {"prune", "--idle", "0s"}, {"prune", "--idle", "soon"}, {"prune", "now"}} {
		if err := runIndex(context.Background(), args); err == nil {
			t.Errorf("index %v was taken", args)
		}
	}
}
