package recordermod

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// A step that writes a file and reads it back changed, or reads a file twice in two versions, is refused: a record
// names one version. The change is made beside the step, as in an editor during a console session.
func TestAStepThatMetTwoVersionsOfAFileIsRefused(t *testing.T) {
	for name, c := range map[string]struct{ before, file, after string }{
		"written, changed, read":           {"echo 1 > pk.txt", "pk.txt", "cat pk.txt > out.txt"},
		"written, changed, read, written":  {"echo 1 > pk.txt", "pk.txt", "cat pk.txt > out.txt; echo 3 > pk.txt"},
		"written, changed, read, added to": {"echo 1 > pk.txt", "pk.txt", "cat pk.txt > out.txt; echo 3 >> pk.txt"},
		"read, changed, read":              {"cat s.txt > a.txt", "s.txt", "cat s.txt a.txt > out.txt"},
	} {
		t.Run(name, func(t *testing.T) {
			r, rec := shimWorld(t, map[string]string{"s.txt": "1\n"})
			sig := t.TempDir()
			edited := make(chan error, 1)
			go func() {
				for i := 0; i < 600; i++ {
					if _, err := os.Stat(filepath.Join(sig, "ready")); err == nil {
						err := os.WriteFile(filepath.Join(r.Root, c.file), []byte("2\n"), 0o644)
						os.WriteFile(filepath.Join(sig, "go"), nil, 0o644)
						edited <- err
						return
					}
					time.Sleep(20 * time.Millisecond)
				}
				edited <- errors.New("the step never got to the change")
			}()
			rec(c.before + "; : > " + sig + "/ready; i=0; while [ ! -e " + sig + "/go ] && [ $i -lt 300 ]; do sleep 0.05; i=$((i+1)); done; " + c.after)
			if err := <-edited; err != nil {
				t.Fatal(err)
			}
			head := r.HeadSHA(t)
			err := cmdCheckIn(context.Background(), []string{"out.txt"})
			if err == nil || !strings.Contains(err.Error(), c.file+" changed while it ran") || !strings.Contains(err.Error(), "as a command of its own") {
				t.Errorf("got %v", err)
			}
			if r.HeadSHA(t) != head {
				t.Error("a refused check-in wrote a commit")
			}
		})
	}
}

// What a step does to its own files is no change from outside.
func TestAStepsOwnRewritesAreNoChangeFromOutside(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Fatal(err)
	}
	job := `awk 'BEGIN { print 1; system("sleep 0.3"); print "done" }'`
	for name, line := range map[string]string{
		"written twice, read after each":                "echo 1 > a.txt; cat a.txt > b.txt; echo 2 > a.txt; cat a.txt b.txt > out.txt",
		"read while it is written":                      "{ echo 1; cat out.txt > b.txt; echo 2; } > out.txt",
		"a child closed it, read":                       "{ sh -c 'echo 1'; echo 2; cat out.txt > b.txt; } > out.txt",
		"read, appended to, read":                       "{ echo 1; cat out.txt > b.txt; echo 2 >> out.txt; echo 3; } > out.txt",
		"read twice while written, added":               "{ echo 1; cat out.txt > b.txt; echo 2; cat out.txt > b.txt; echo 3 >> out.txt; } > out.txt",
		"a background job's log, watched":               job + " > run.log & until grep -q done run.log; do cat run.log > b.txt; sleep 0.05; done; wait; cat run.log > out.txt",
		"the same, added to":                            job + " > run.log & until grep -q done run.log; do sleep 0.05; done; wait; echo 2 >> run.log; cat run.log > out.txt",
		"a job that adds to its log":                    "echo 0 > run.log; " + job + " >> run.log & sleep 0.1; until grep -q done run.log; do sleep 0.05; done; wait; cat run.log > out.txt",
		"a job of shell commands only":                  bash + " -c '(echo 1; sleep 0.2; echo done) > run.log & until grep -q done run.log; do sleep 0.05; done; wait; cat run.log > out.txt'",
		"a job that starts no program":                  bash + " -c '(i=0; while [ $i -lt 20000 ]; do i=$((i+1)); echo $i; done; echo done) > run.log & until grep -q done run.log; do sleep 0.02; done; wait; cat run.log > out.txt'",
		"a log handed to a child, closed by the parent": "{ echo 1; " + job + " & } > run.log; until grep -q done run.log; do sleep 0.05; done; wait; cat run.log > out.txt",
		"appended to, read":                             "echo 1 > a.txt; cat a.txt > b.txt; echo 2 >> a.txt; cat a.txt > out.txt",
		"sed -i, read":                                  "echo 1 > a.txt; cat a.txt > b.txt; sed -i s/1/2/ a.txt; cat a.txt > out.txt",
		"renamed over, read":                            "echo 1 > a.txt; cat a.txt > b.txt; echo 2 > t.txt; mv t.txt a.txt; cat a.txt > out.txt",
		"deleted, written anew, read":                   "echo 1 > a.txt; cat a.txt > b.txt; rm a.txt; echo 2 > a.txt; cat a.txt > out.txt",
		"an input rewritten, read":                      "cat s.txt > b.txt; sed s/1/2/ s.txt > t.txt; mv t.txt s.txt; cat s.txt > out.txt",
		"a program that logs nothing":                   "echo 1 > a.txt; cat a.txt > b.txt; env -u LD_PRELOAD sh -c 'echo 2 > a.txt'; cat a.txt > out.txt", // pandoc is static
		"bash, a child's redirected file":               bash + " -c 'sed s/1/2/ s.txt > t.txt; read x < t.txt; echo $x > out.txt'",
	} {
		t.Run(name, func(t *testing.T) {
			_, rec := shimWorld(t, map[string]string{"s.txt": "1\n"})
			rec(line)
			for _, n := range checkInJSON(t, "out.txt").New {
				for _, c := range n.Changed {
					if strings.Contains(c, "changed while it ran") {
						t.Errorf("%s: %s", n.Command, c)
					}
				}
			}
		})
	}
}

// A step that deletes a file and writes it again has one result, not two: it checks in.
func TestAFileDeletedAndWrittenAgainChecksIn(t *testing.T) {
	_, rec := shimWorld(t, map[string]string{"s.txt": "1\n"})
	rec("echo 1 > a.txt; rm a.txt; echo 3 > a.txt; echo 1 > t.txt; mv t.txt b.txt; rm b.txt; echo 2 > t.txt; mv t.txt b.txt; cat a.txt b.txt > out.txt")
	capture(t, func() error { return cmdCheckIn(context.Background(), []string{"out.txt"}) })
	if a := checkInJSON(t, "out.txt"); len(a.New) != 0 || len(a.CheckedIn) != 1 {
		t.Errorf("new %+v, checked in %+v, want the one step", a.New, a.CheckedIn)
	}
}

// What explains a change, on logs written by hand: line n of each is an event of the step's process 10 or its child 11.
func TestWhatExplainsAChangedFile(t *testing.T) {
	ev := func(pid, op, mode, path, extra string) string {
		return strings.Join([]string{pid, map[string]string{"10": "1", "11": "10", "13": "10"}[pid], op, mode, path, "0", "0", "0", extra}, "\t")
	}
	start := ev("10", "exec", "q", "/p", "Rscript run.R") // one step, with a marker per line; a console has a step per command
	first, second := ev("10", "open", "r", "/p/a.txt", "sha256=1111"), ev("10", "open", "r", "/p/a.txt", "sha256=2222")
	spawn, exec := ev("10", "spawn", "q", "tool", "child=11;argv=tool"), ev("11", "exec", "q", "/p", "tool")
	task := strings.Replace(ev("10", "TASK", "ok", "1", "quarto::quarto_render()"), "10\t1", "10\t0", 1) // ktonrec writes parent 0
	nested := strings.Replace(ev("13", "TASK", "ok", "1", "1+1"), "13\t10", "13\t0", 1)
	own1, own2 := ev("10", "open", "w", "/p/a.txt", "trunc=1"), ev("10", "closew", "w", "/p/a.txt", "sha256=3333")
	for name, c := range map[string]struct {
		log  []string
		want int
	}{
		"nothing": {[]string{start, first, second}, 1},
		"a child that logged no exec may have written it":                   {[]string{start, first, spawn, second}, 0},
		"such a child from before the first read did not":                   {[]string{start, spawn, first, second}, 1},
		"a report rendered, its console command done, then the data edited": {[]string{start, first, spawn, task, second}, 1},
		"a program the shell under R started": {[]string{start, first, ev("11", "exec", "q", "/p", "sh"),
			ev("11", "spawn", "q", "tool", "child=12;argv=tool"), task, second}, 1},
		"an R under this one ends a command, this one's still runs": {[]string{start, first, spawn, ev("13", "exec", "q", "/p", "R"), nested, second}, 0},
		"two renders, pandoc rewrites what R reads and writes": {[]string{start, first, spawn, second, own1, own2, task,
			spawn, ev("10", "open", "r", "/p/a.txt", "sha256=4444"), own1, own2, task}, 0},
		"a child that logged its exec, before the spawn as posix_spawn does": {[]string{start, first, exec, spawn, second}, 1},
		"the step had it open for writing, a copy closed before": {[]string{start, ev("10", "open", "w", "/p/a.txt", "trunc=1"),
			ev("11", "closew", "w", "/p/a.txt", "sha256=1111"), second, ev("10", "closew", "w", "/p/a.txt", "sha256=3333")}, 0},
		"the step wrote it anew after reading the change": {[]string{start, first, second, ev("10", "open", "w", "/p/a.txt", "trunc=1"),
			ev("10", "closew", "w", "/p/a.txt", "sha256=3333")}, 1},
		"a work file of the tool": {[]string{start, strings.Replace(first, "a.txt", "FSUBS", 1), strings.Replace(second, "a.txt", "FSUBS", 1),
			ev("10", "open", "r", "/p/b.txt", "sha256=1111")}, 0},
		"what a compiler under nmfe wrote": {[]string{ev("10", "exec", "q", "/p", "nmfe75 a.ctl"), ev("11", "exec", "q", "/p", "gfortran x.f90"),
			ev("11", "open", "w", "/p/a.txt", "trunc=1"), ev("11", "closew", "w", "/p/a.txt", "sha256=1111"), second,
			ev("10", "open", "r", "/p/b.txt", "sha256=1111")}, 0},
	} {
		log := "#ktontrace v3\thash=/p\n"
		for i, l := range c.log {
			log += strconv.Itoa(i+1) + "\t" + l + "\n"
		}
		steps := parseTrace(strings.NewReader(log), "/p", logInfo{})
		if len(steps) != 1 || len(steps[0].Mixed) != c.want {
			t.Errorf("%s: %+v, want %d changed files", name, steps, c.want)
		}
	}
}
