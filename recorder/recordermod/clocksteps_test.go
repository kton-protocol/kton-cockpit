package recordermod

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/kton-protocol/kton-cockpit/recorder/watch"
)

// clockAhead moves every wall-clock time of a log on by d, as if the clock had stepped back by d after that run.
func clockAhead(t *testing.T, log string, d time.Duration) {
	t.Helper()
	b, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(string(b), "\n")
	on := func(f []string, i int) {
		if n, err := strconv.ParseInt(f[i], 10, 64); err == nil && n > 0 {
			f[i] = strconv.FormatInt(n+int64(d), 10)
		}
	}
	for i, l := range lines {
		f := strings.Split(l, "\t")
		if len(f) < 10 {
			continue
		}
		on(f, 0)
		if f[3] == "closew" {
			on(f, 7)
		}
		lines[i] = strings.Join(f, "\t")
	}
	if err := os.WriteFile(log, []byte(strings.Join(lines, "\n")), 0o644); err != nil {
		t.Fatal(err)
	}
}

// The clock steps back between a run and the next: the edit in between is still found.
func TestAnEditedResultIsRefusedWhenTheClockSteppedBack(t *testing.T) {
	r, rec := shimWorld(t, map[string]string{"raw.txt": "1\n2\n"})
	rec("cat raw.txt > pk.txt")
	cache, err := traceCache()
	if err != nil {
		t.Fatal(err)
	}
	clockAhead(t, filepath.Join(cache, "kton-cockpit", "trace", "run1.tsv"), 3*time.Second)
	r.Write(t, "pk.txt", "1\n7\n")
	rec("wc -l pk.txt > fit.txt")
	err = cmdCheckIn(context.Background(), []string{"fit.txt"})
	if err == nil || !strings.Contains(err.Error(), "pk.txt was not as cat raw.txt > pk.txt wrote it") {
		t.Errorf("got %v", err)
	}
}

func TestStraighten(t *testing.T) {
	sec := int64(time.Second)
	day := 24 * 3600 * sec
	for name, c := range map[string]struct{ steps, want []traceStep }{
		"stepped back, then on": {
			[]traceStep{{Start: day + 13*sec, up: 10 * sec, boot: 1}, {Start: day + 11*sec, up: 11 * sec, boot: 1}, {Start: day + 20*sec, up: 20 * sec, boot: 1}},
			[]traceStep{{Start: day + 13*sec}, {Start: day + 13*sec + 1}, {Start: day + 20*sec}}},
		"another boot":                    {[]traceStep{{Start: day + 13*sec, up: 10 * sec, boot: 1}, {Start: day + 11*sec, up: 11 * sec, boot: 2}}, nil},
		"no time since the boot":          {[]traceStep{{Start: day + 13*sec}, {Start: day + 11*sec}}, nil},
		"the clock was set":               {[]traceStep{{Start: 2 * day, up: 10 * sec, boot: 1}, {Start: day, up: 11 * sec, boot: 1}}, nil},
		"read in another order, in order": {[]traceStep{{Start: day + 11*sec, up: 11 * sec, boot: 1}, {Start: day + 10*sec, up: 10 * sec, boot: 1}}, nil},
	} {
		var got []*traceStep
		for i := range c.steps {
			s := c.steps[i]
			got = append(got, &s)
		}
		straighten(got)
		want := c.want
		if want == nil {
			want = c.steps
		}
		for i := range got {
			if got[i].Start != want[i].Start {
				t.Errorf("%s: step %d starts at %d, want %d", name, i, got[i].Start, want[i].Start)
			}
		}
	}
}

// A console's command that starts when Positron says so has that start, not the time since the boot its program had.
func TestACommandWithPositronsStartHasNoTimeSinceTheBoot(t *testing.T) {
	for at, want := range map[int64]int64{200: 0, 50: 7} { // later than the program's start: taken; earlier: not
		c := newStepState(watch.Event{Op: "exec", TS: 100, Mtime: 7, Ino: 1})
		s := c.consoleStep(&watch.Task{ID: "t", Origins: []watch.Origin{{TS: at}}},
			watch.Draft{Cmd: "x", Outputs: []watch.DraftFile{{Path: "a.csv", Use: true}}},
			func(p string) (string, bool) { return p, true }, "")
		if s == nil || s.Start != max(at, 100) || s.up != want {
			t.Errorf("Positron's start %d: %+v, want the time since the boot %d", at, s, want)
		}
	}
}
