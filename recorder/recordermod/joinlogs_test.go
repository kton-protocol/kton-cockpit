package recordermod

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// A log name with %p, as the documented settings have it: bash's children log into files of their own, and the command
// the person started is still one step.
func TestAShellCommandWithALogPerProcessIsOneStep(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct{ line, reads, writes, replaced string }{
		"a file rewritten through another": {"sed s/1/2/ s.txt > t.txt; mv t.txt s.txt; cat s.txt | sort > out.txt", "", "out.txt s.txt", "s.txt"},
		"two programs":                     {"cat s.txt > a.txt && sort a.txt > out.txt", "s.txt", "a.txt out.txt", ""},
		"a script":                         {bash + " run.sh; :", "in.txt run.sh", "out.txt", ""},
		"a subshell":                       {"(cat s.txt; (cat in.txt; :); :) > out.txt; :", "in.txt s.txt", "out.txt", ""},
		"a job in the background":          {"(sleep 0.2; cat s.txt; :) > a.txt & cat in.txt > out.txt; wait; cat a.txt >> out.txt", "in.txt s.txt", "a.txt out.txt", ""},
		"a log watched while it is written": {"(echo 1; sleep 0.3; cat s.txt; echo done) > run.log & until grep -q done run.log; do cat run.log > b.txt; sleep 0.05; done; wait; cat run.log > out.txt",
			"s.txt", "b.txt out.txt run.log", ""},
	} {
		t.Run(name, func(t *testing.T) {
			r, rec := shimWorld(t, map[string]string{"s.txt": "1\n", "in.txt": "3\n", "run.sh": "cat in.txt > t.txt\nsort t.txt > out.txt\nrm t.txt\n"})
			d, err := traceCache()
			if err != nil {
				t.Fatal(err)
			}
			rec("KTON_TRACE_LOG=" + filepath.Join(d, "kton-cockpit", "trace", "terminal-%p.tsv") + " " + bash + " -c '" + c.line + "'")
			steps, err := readTrace(r.Root)
			if err != nil {
				t.Fatal(err)
			}
			steps = slices.DeleteFunc(steps, func(s *traceStep) bool { return len(s.Reads)+len(s.Writes) == 0 })
			if len(steps) != 1 {
				for _, s := range steps {
					t.Errorf("a step %q: reads %s, writes %s", s.Command, pathsOf(s.Reads), pathsOf(s.Writes))
				}
				t.Fatalf("%d steps, want one", len(steps))
			}
			s := steps[0]
			if !strings.HasSuffix(s.Command, bash+" -c '"+c.line+"'") || pathsOf(s.Reads) != c.reads || pathsOf(s.Writes) != c.writes || pathsOf(s.Replaced) != c.replaced || len(s.Mixed) > 0 {
				t.Errorf("%q: reads %q, writes %q, replaced %q, mixed %q", s.Command, pathsOf(s.Reads), pathsOf(s.Writes), pathsOf(s.Replaced), s.Mixed)
			}
			for _, w := range s.Writes {
				if h, err := fileHash(filepath.Join(r.Root, w.Path)); err != nil || h != w.Hash {
					t.Errorf("%s: recorded as %s, is %s (%v)", w.Path, w.Hash, h, err)
				}
			}
		})
	}
}

func pathsOf(fs []traceFile) string {
	var out []string
	for _, f := range fs {
		out = append(out, f.Path)
	}
	slices.Sort(out)
	return strings.Join(out, " ")
}

// ev is a log's line: ms, pid, ppid, op, mode, path, extra.
func ev(ms, pid, ppid int, op, mode, path, extra string) string {
	return fmt.Sprintf("%d\t%d\t%d\t%s\t%s\t%s\t1\t1\t1\t%s", 1_000_000_000_000+int64(ms)*1_000_000, pid, ppid, op, mode, path, extra)
}

// writtenSteps writes logs into a folder and gives the steps they make.
func writtenSteps(t *testing.T, logs map[int][]string) (out []*traceStep) {
	t.Helper()
	dir := t.TempDir()
	var paths []string
	for pid, lines := range logs {
		p := filepath.Join(dir, fmt.Sprintf("terminal-%d.tsv", pid))
		if err := os.WriteFile(p, []byte("#ktontrace v3\thash=/p\n"+strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		// as old as its last line, which the log of a real run is
		ts, _, _ := strings.Cut(lines[len(lines)-1], "\t")
		if ns, err := strconv.ParseInt(ts, 10, 64); err != nil {
			t.Fatal(err)
		} else if err := os.Chtimes(p, time.Unix(0, ns), time.Unix(0, ns)); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, p)
	}
	slices.Sort(paths)
	for _, l := range joinLogs(paths, nil) {
		out = append(out, l.steps("/p")...)
	}
	return out
}

// stepsOfLogs is writtenSteps in words: "command: reads > writes".
func stepsOfLogs(t *testing.T, logs map[int][]string) []string {
	t.Helper()
	var out []string
	for _, s := range writtenSteps(t, logs) {
		line := s.Command + ": " + pathsOf(s.Reads) + " > " + pathsOf(s.Writes)
		if len(s.Mixed) > 0 {
			line += " mixed " + strings.Join(s.Mixed, " ")
		}
		if len(s.quiet) > 0 {
			line += " quiet"
		}
		out = append(out, line)
	}
	slices.Sort(out)
	return out
}

func TestWhichLogsAreReadAsOne(t *testing.T) {
	const a, b = "sha256=aa", "sha256=bb"
	sortLog := []string{ev(3, 11, 10, "exec", "q", "/p", "sort"), ev(4, 11, 10, "inherit", "w", "/p/b", "-"), ev(5, 11, 10, "closew", "w", "/p/b", b)}
	redirects := []string{ev(1, 11, 10, "open", "r", "/p/a", a), ev(1, 11, 10, "open", "w", "/p/b", "new=1"), ev(1, 11, 10, "closew", "w", "/p/b", "sha256=e3"),
		ev(2, 11, 10, "spawn", "q", "/bin/sort", "argv=sort")}
	shell := func(cmd string, more ...string) []string {
		return append([]string{ev(0, 10, 1, "exec", "q", "/p", cmd)}, more...)
	}
	console := []string{ev(3, 11, 10, "exec", "q", "/p", "R"), ev(4, 11, 10, "open", "r", "/p/a", a), ev(4, 11, 10, "open", "w", "/p/b", "new=1"), ev(4, 11, 10, "closew", "w", "/p/b", b),
		ev(5, 11, 0, "TASK", "ok", "1", "f()"), ev(6, 11, 10, "open", "w", "/p/c", "new=1"), ev(6, 11, 10, "closew", "w", "/p/c", a), ev(7, 11, 0, "TASK", "ok", "2", "g()")}
	for name, c := range map[string]struct {
		logs map[int][]string
		want []string
	}{
		"sh -c": {map[int][]string{10: shell("bash -c 'sort < a > b'", redirects...), 11: sortLog}, []string{"sort < a > b: a > b"}},
		"typed: the redirect is the command's": {map[int][]string{10: shell("bash --init-file /x/init.sh", redirects...), 11: sortLog},
			[]string{"sort: a > b"}},
		"typed: what the shell does itself stays its own": {map[int][]string{10: shell("-bash", append(slices.Clone(redirects), ev(9, 10, 1, "closew", "w", "/p/c", a))...), 11: sortLog},
			[]string{"-bash:  > c", "sort: a > b"}},
		"a shell that became one to type into": {map[int][]string{10: shell("bash -c 'cd /p; exec bash'", append([]string{ev(1, 10, 1, "exec", "q", "/p", "bash")}, redirects...)...), 11: sortLog},
			[]string{"sort: a > b"}},
		"typed twice under one number": {map[int][]string{10: shell("bash", append(slices.Clone(redirects), ev(20_000, 11, 10, "open", "r", "/p/z", a), ev(20_000, 11, 10, "spawn", "q", "/bin/wc", "argv=wc"))...), 11: sortLog},
			[]string{"bash: z >  quiet", "sort: a > b"}},
		"another process of that number": {map[int][]string{10: shell("bash -c 'sort < a > b'", redirects...), 11: {ev(3, 11, 12, "exec", "q", "/p", "sort"), ev(5, 11, 12, "closew", "w", "/p/b", b)}},
			[]string{"sort < a > b: a > b quiet", "sort:  > b"}},
		"the same, long after": {map[int][]string{10: shell("bash -c 'sort < a > b'", redirects...), 11: {ev(60_000, 11, 10, "exec", "q", "/p", "sort"), ev(60_001, 11, 10, "closew", "w", "/p/b", b)}},
			[]string{"sort < a > b: a > b quiet", "sort:  > b"}},
		"a script that starts a console": {map[int][]string{10: shell("bash start.sh", ev(1, 10, 1, "open", "r", "/p/start.sh", a), ev(2, 11, 10, "spawn", "q", "/bin/R", "argv=R")), 11: console},
			[]string{"bash start.sh: start.sh > ", "f(): a > b", "g():  > c"}},
		"a script that starts a shell to type into": {map[int][]string{10: shell("bash start.sh", ev(1, 11, 10, "spawn", "q", "/bin/bash", "argv=bash")),
			11: {ev(2, 11, 10, "exec", "q", "/p", "bash"), ev(3, 12, 11, "spawn", "q", "/bin/x", "argv=x"), ev(6, 13, 11, "spawn", "q", "/bin/y", "argv=y")},
			12: {ev(4, 12, 11, "exec", "q", "/p", "x"), ev(5, 12, 11, "closew", "w", "/p/b", b)}, 13: {ev(7, 13, 11, "exec", "q", "/p", "y"), ev(8, 13, 11, "closew", "w", "/p/c", a)}},
			[]string{"x:  > b", "y:  > c"}},
		"R -e under a script marks its lines": {map[int][]string{10: shell("bash run.sh", ev(2, 11, 10, "spawn", "q", "/bin/R", "argv=R -e x")),
			11: append([]string{ev(3, 11, 10, "exec", "q", "/p", "R -e 'f();g()'")}, console[1:]...)}, []string{"bash run.sh: a > b c"}},
		"R -e as the last command of sh -c": {map[int][]string{10: append(shell("bash -c 'cd /p; R -e x'"), ev(1, 10, 1, "exec", "q", "/p", "R -e x"), ev(4, 10, 1, "closew", "w", "/p/b", b), ev(5, 10, 0, "TASK", "ok", "1", "f()"))},
			[]string{"cd /p; R -e x:  > b"}},
		"another program's children": {map[int][]string{10: shell("node server.js", redirects...), 11: sortLog}, []string{"node server.js: a > b", "sort:  > b"}},
		"posix_spawn": {map[int][]string{10: shell("bash -c 'x; y'", ev(4, 10, 1, "spawn", "q", "/bin/sort", "child=11;argv=sort"), ev(6, 10, 1, "open", "r", "/p/b", b)), 11: sortLog},
			[]string{"x; y:  > b"}},
		"the clock steps back while a child runs": {map[int][]string{10: shell("bash -c 'sort > b; read x < b'", ev(10_000, 11, 10, "open", "w", "/p/b", "new=1"), ev(10_000, 11, 10, "closew", "w", "/p/b", "sha256=e3"),
			ev(10_001, 11, 10, "spawn", "q", "/bin/sort", "argv=sort"), ev(4_300, 10, 1, "open", "r", "/p/b", b), ev(4_400, 10, 1, "closew", "w", "/p/c", a)),
			11: {ev(10_002, 11, 10, "exec", "q", "/p", "sort"), ev(10_003, 11, 10, "inherit", "w", "/p/b", "-"), ev(10_500, 11, 10, "open", "r", "/p/a", a), ev(4_200, 11, 10, "closew", "w", "/p/b", b)}},
			[]string{"sort > b; read x < b: a > b c"}},
		// 11 writes b in the background; the shell reads b before that
		"a child in the background": {map[int][]string{10: shell("bash -c 'x & read y < b'", ev(1, 11, 10, "spawn", "q", "/bin/x", "argv=x"), ev(3, 10, 1, "open", "r", "/p/b", a)),
			11: {ev(2, 11, 10, "exec", "q", "/p", "x"), ev(9, 11, 10, "closew", "w", "/p/b", b), ev(10, 11, 10, "open", "r", "/p/b", b)}}, []string{"x & read y < b:  > b"}},
		"a child of a child": {map[int][]string{10: shell("bash -c 'bash run.sh; :'", ev(1, 11, 10, "spawn", "q", "/bin/bash", "argv=bash run.sh"), ev(9, 10, 1, "open", "r", "/p/c", a)),
			11: {ev(2, 11, 10, "exec", "q", "/p", "bash run.sh"), ev(3, 12, 11, "spawn", "q", "/bin/x", "argv=x")},
			12: {ev(4, 12, 11, "exec", "q", "/p", "x"), ev(5, 12, 11, "closew", "w", "/p/c", a)}}, []string{"bash run.sh; ::  > c"}},
	} {
		t.Run(name, func(t *testing.T) {
			if got := stepsOfLogs(t, c.logs); !slices.Equal(got, c.want) {
				t.Errorf("got  %q\nwant %q", got, c.want)
			}
		})
	}
}

// The logs are read in the order things happened, also when the clock stepped back by 6 s meanwhile.
func TestTheOrderOfLogsReadAsOne(t *testing.T) {
	at := func(ms, pid int, what string) string { return ev(ms, pid, 10, "open", "r", what, "-") }
	start := ev(10_000, 11, 10, "spawn", "q", "/bin/x", "argv=x")
	exec11 := func(ms int) string { return ev(ms, 11, 10, "exec", "q", "/p", "x") }
	for name, c := range map[string]struct {
		shell, child []string
		want         string
	}{
		"one after the other":   {[]string{start, at(10_300, 10, "c")}, []string{exec11(10_001), at(10_100, 11, "a"), at(10_200, 11, "b")}, "x a b c"},
		"at the same time":      {[]string{start, at(10_150, 10, "c")}, []string{exec11(10_001), at(10_100, 11, "a"), at(10_200, 11, "b")}, "x a c b"},
		"back while it runs":    {[]string{start, at(4_300, 10, "c")}, []string{exec11(10_001), at(10_100, 11, "a"), at(4_200, 11, "b")}, "x a b c"},
		"back after it ended":   {[]string{start, at(4_300, 10, "c")}, []string{exec11(10_001), at(10_100, 11, "a"), at(10_200, 11, "b")}, "x a b c"},
		"back before it begins": {[]string{start, at(4_300, 10, "c")}, []string{exec11(4_001), at(4_100, 11, "a"), at(4_200, 11, "b")}, "x a b c"},
		"back before it started, then at the same time": {[]string{at(10_000, 10, "0"), ev(4_000, 11, 10, "spawn", "q", "/bin/x", "argv=x"), at(4_150, 10, "c"), at(4_250, 10, "d")},
			[]string{exec11(4_001), at(4_100, 11, "a"), at(4_200, 11, "b")}, "0 x a c b d"},
		"back before it started, the shell goes on first": {[]string{at(10_000, 10, "0"), ev(4_000, 11, 10, "spawn", "q", "/bin/x", "argv=x"), at(4_001, 10, "c"), at(4_250, 10, "d")},
			[]string{exec11(4_003), at(4_100, 11, "a"), at(4_300, 11, "b")}, "0 c x a d b"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			sh, ch := filepath.Join(dir, "terminal-10.tsv"), filepath.Join(dir, "terminal-11.tsv")
			os.WriteFile(sh, []byte("#ktontrace v3\n"+ev(9_000, 10, 1, "exec", "q", "/p", "bash run.sh")+"\n"+strings.Join(c.shell, "\n")+"\n"), 0o644)
			os.WriteFile(ch, []byte("#ktontrace v3\n"+strings.Join(c.child, "\n")+"\n"), 0o644)
			logs := joinLogs([]string{sh, ch}, nil)
			if len(logs) != 1 {
				t.Fatalf("%d logs", len(logs))
			}
			var got []string
			for next := logs[0].events(); ; {
				e, _, ok := next()
				if !ok {
					break
				}
				switch {
				case e.Op == "open":
					got = append(got, e.Path)
				case e.Op == "exec" && e.PID == 11:
					got = append(got, e.Extra)
				}
			}
			if s := strings.Join(got, " "); s != c.want {
				t.Errorf("got %q, want %q", s, c.want)
			}
		})
	}
}

// Only the logs that name the checkout are read, with every log of the commands they belong to.
func TestALogIsReadWithTheCommandItBelongsTo(t *testing.T) {
	dir := t.TempDir()
	write := func(name string, lines ...string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte("#ktontrace v3\thash=/p\n"+strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	sh := write("terminal-10.tsv", ev(0, 10, 1, "exec", "q", "/home", "bash -c 'cd /p; x; y'"), ev(1, 11, 10, "spawn", "q", "/bin/x", "argv=x"), ev(5, 12, 10, "spawn", "q", "/bin/y", "argv=y"))
	x := write("terminal-11.tsv", ev(2, 11, 10, "exec", "q", "/p", "x"), ev(3, 11, 10, "closew", "w", "/p/a", "sha256=aa"))
	y := write("terminal-12.tsv", ev(6, 12, 10, "exec", "q", "/p", "y"), ev(7, 12, 10, "open", "r", "/p/a", "sha256=aa"), ev(8, 12, 10, "closew", "w", "/p/b", "sha256=bb"))
	other := write("terminal-13.tsv", ev(9, 13, 1, "exec", "q", "/q", "z"))
	got := joinLogs([]string{sh, x, y, other}, map[string]bool{x: true, y: true})
	if len(got) != 1 || got[0].path != sh {
		t.Fatalf("got %d logs, want the shell's", len(got))
	}
	if s := got[0].steps("/p"); len(s) != 1 || s[0].Command != "cd /p; x; y" || pathsOf(s[0].Writes) != "a b" {
		t.Errorf("got %+v", s)
	}

	// typed in another folder: only the shell's log names the file
	typed := write("terminal-20.tsv", ev(100, 20, 1, "exec", "q", "/home", "bash"), ev(101, 21, 20, "open", "r", "/p/a", "sha256=aa"), ev(102, 21, 20, "spawn", "q", "/bin/wc", "argv=wc"))
	wc := write("terminal-21.tsv", ev(103, 21, 20, "exec", "q", "/home", "wc"))
	var steps []string
	for _, l := range joinLogs([]string{typed, wc}, map[string]bool{typed: true}) {
		for _, s := range l.steps("/p") {
			steps = append(steps, s.Command+": "+pathsOf(s.Reads))
		}
	}
	if !slices.Equal(steps, []string{"wc: a"}) {
		t.Errorf("typed: %q", steps)
	}
}

// A part of a command that was checked in under its own id, before the logs were read together, does not stand for the
// whole: the files the other logs name are in no record yet.
func TestAPartCheckedInDoesNotStandForTheCommand(t *testing.T) {
	for name, c := range map[string]struct {
		child  []string
		joined bool
	}{
		"the other program wrote a file":    {[]string{ev(3, 11, 10, "closew", "w", "/p/a", "sha256=aa")}, true},
		"it read one":                       {[]string{ev(3, 11, 10, "open", "r", "/p/a", "sha256=aa")}, true},
		"it touched none of the checkout's": {[]string{ev(3, 11, 10, "open", "r", "/etc/a", "-")}, false}, // what was checked in stays so
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			sh, ch := filepath.Join(dir, "terminal-10.tsv"), filepath.Join(dir, "terminal-11.tsv")
			text := "#ktontrace v3\n" + ev(0, 10, 1, "exec", "q", "/p", "bash run.sh") + "\n" + ev(1, 11, 10, "spawn", "q", "/bin/x", "argv=x") + "\n" +
				ev(5, 10, 1, "closew", "w", "/p/b", "sha256=bb") + "\n"
			os.WriteFile(sh, []byte(text), 0o644)
			os.WriteFile(ch, []byte("#ktontrace v3\n"+ev(2, 11, 10, "exec", "q", "/p", "x")+"\n"+strings.Join(c.child, "\n")+"\n"), 0o644)
			alone := parseTrace(strings.NewReader(text), "/p", logInfoOf(sh))
			logs := joinLogs([]string{sh, ch}, nil)
			if len(alone) != 1 || len(logs) != 1 {
				t.Fatalf("%d steps alone, %d logs", len(alone), len(logs))
			}
			steps := logs[0].steps("/p")
			if len(steps) != 1 || (steps[0].ID != alone[0].ID) != c.joined {
				t.Errorf("alone %s, joined %+v", alone[0].ID, steps)
			}
		})
	}
}

// A silent program in a script, started in the place of one that logs (nice pandoc …), may have written the file: the
// change is no edit by hand. The shim is taken away from it, as it cannot get into a static program.
func TestASilentProgramUnderAScriptMayHaveChangedAFile(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Fatal(err)
	}
	const silent = `env -u LD_PRELOAD sh -c "echo html > rep.html"`
	for name, script := range map[string]string{
		"in the place of a program":     silent + "\n:\n",
		"in the place of an inner bash": bash + " -c 'cat raw.txt; " + silent + "'\n:\n",
		"under nice":                    "nice " + silent + "\n:\n",
	} {
		t.Run(name, func(t *testing.T) {
			_, rec := shimWorld(t, map[string]string{"raw.txt": "1\n", "run.sh": script})
			d, err := traceCache()
			if err != nil {
				t.Fatal(err)
			}
			rec("cat raw.txt > rep.html")
			rec("KTON_TRACE_LOG=" + filepath.Join(d, "kton-cockpit", "trace", "terminal-%p.tsv") + " " + bash + " run.sh")
			rec("wc -l rep.html > out.txt")
			found := false
			for _, n := range checkInJSON(t, "out.txt").New {
				if n.Command == "wc -l rep.html > out.txt" {
					found = true
					if len(n.Changed) != 0 || len(n.Notes) != 1 {
						t.Errorf("changed %q, notes %q", n.Changed, n.Notes)
					}
				}
			}
			if !found {
				t.Error("the step is missing")
			}
		})
	}
}

// One process can log under two names, when a program it became was given another log: its command is still one step.
func TestAProcessWithTwoLogsIsOneStep(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Fatal(err)
	}
	r, rec := shimWorld(t, map[string]string{"raw.txt": "1\n"})
	d, err := traceCache()
	if err != nil {
		t.Fatal(err)
	}
	rec("exec env KTON_TRACE_LOG=" + filepath.Join(d, "kton-cockpit", "trace", "terminal-%p.tsv") + " " + bash + " -c 'cat raw.txt > z.txt; sort -o out.txt z.txt'")
	steps, err := readTrace(r.Root)
	if err != nil {
		t.Fatal(err)
	}
	if len(steps) != 1 || pathsOf(steps[0].Reads) != "raw.txt" || pathsOf(steps[0].Writes) != "out.txt z.txt" {
		for _, s := range steps {
			t.Errorf("%q: %q > %q", s.Command, pathsOf(s.Reads), pathsOf(s.Writes))
		}
		t.Errorf("%d steps, want one", len(steps))
	}
}

// A terminal opened elsewhere that went into the project: a silent program typed there counts.
func TestATerminalThatWentIntoTheProjectCounts(t *testing.T) {
	dir := t.TempDir()
	for cwd, want := range map[string]int{"/p": 1, "/q": 0} {
		sh, wc := filepath.Join(dir, "terminal-10.tsv"), filepath.Join(dir, "terminal-11.tsv")
		os.WriteFile(sh, []byte("#ktontrace v3\n"+ev(0, 10, 1, "exec", "q", "/home", "bash")+"\n"+ev(1, 11, 10, "spawn", "q", "/bin/wc", "argv=wc")+"\n"+
			ev(9, 12, 10, "spawn", "q", "/bin/pandoc", "argv=pandoc a.md")+"\n"), 0o644)
		os.WriteFile(wc, []byte("#ktontrace v3\n"+ev(2, 11, 10, "exec", "q", cwd, "wc")+"\n"), 0o644)
		got := 0
		for _, l := range joinLogs([]string{sh, wc}, map[string]bool{wc: true}) { // only wc's log names the project
			for _, s := range l.steps("/p") {
				got += len(s.quiet)
			}
		}
		if got != want {
			t.Errorf("with a program typed in %s: %d silent programs, want %d", cwd, got, want)
		}
	}
}

func TestShellKindOf(t *testing.T) {
	for line, want := range map[string]shellKind{
		"bash": shellTyped, "-bash": shellTyped, "/bin/bash -l -i": shellTyped, "bash --rcfile /x/rc": shellTyped, "bash --init-file /x/i.sh -i": shellTyped,
		"zsh": shellTyped, "bash -O extglob": shellTyped, "sh -s": shellTyped, "bash -s -e a b": shellTyped, "bash -s -c ls": shellRuns, "bash -c ls": shellRuns, "bash -lc ls": shellRuns, "bash -eo pipefail -c ls": shellRuns,
		"sh run.sh": shellRuns, "bash -e run.sh": shellRuns, "bash -o pipefail run.sh a": shellRuns, "/usr/bin/env bash run.sh": shellRuns, "/usr/bin/env -S A=1 bash": shellTyped,
		"R": noShell, "env": noShell, "": noShell, "node bash": noShell,
	} {
		if got := shellKindOf(line); got != want {
			t.Errorf("%q: %d, want %d", line, got, want)
		}
	}
}

// `sort < a > b` typed in a shell that is not recorded: the step has its input, and check-in follows it.
func TestARedirectInAShellThatIsNotRecordedNamesItsInput(t *testing.T) {
	_, rec := shimWorld(t, map[string]string{"raw.txt": "3\n1\n2\n"})
	d, _ := traceCache()
	outside := func(line string) {
		rec("SHIM=$LD_PRELOAD exec env -u LD_PRELOAD sh -c 'export LD_PRELOAD=$SHIM KTON_TRACE_LOG=" + filepath.Join(d, "kton-cockpit", "trace", "terminal-%p.tsv") + "; " + line + "'")
	}
	outside("sort < raw.txt > sorted.txt")
	outside("wc -l < sorted.txt > n.txt")
	var got []string
	for _, n := range checkInJSON(t, "n.txt").New {
		names := func(fs []stepFile) string {
			var out []string
			for _, f := range fs {
				out = append(out, f.Path)
			}
			return strings.Join(out, " ")
		}
		got = append(got, n.Command+": "+names(n.Inputs)+" > "+names(n.Outputs))
	}
	if want := []string{"sort: raw.txt > sorted.txt", "wc -l: sorted.txt > n.txt"}; !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

// Every program in a loop that reads a file receives it; a large one is named without its hash then, which must not
// make the step forget the version it read.
func TestALoopsProgramsDoNotHideAChangedInput(t *testing.T) {
	again := func(ms int) string { return ev(ms, 11, 10, "open", "r", "/p/a", "inherited=1;unhashed=later") }
	got := stepsOfLogs(t, map[int][]string{10: {ev(0, 10, 1, "exec", "q", "/p", "bash run.sh"), ev(1, 10, 1, "open", "r", "/p/a", "sha256=aa"), again(2),
		ev(3, 10, 1, "open", "r", "/p/a", "sha256=bb"), again(4), ev(5, 10, 1, "closew", "w", "/p/b", "sha256=cc")}})
	if want := []string{"bash run.sh: a > b mixed a"}; !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
	got = stepsOfLogs(t, map[int][]string{10: {ev(0, 10, 1, "exec", "q", "/p", "bash run.sh"), ev(1, 10, 1, "open", "w", "/p/a", "new=1"), ev(1, 10, 1, "closew", "w", "/p/a", "sha256=aa"),
		again(2), ev(3, 10, 1, "open", "r", "/p/a", "sha256=bb")}})
	if want := []string{"bash run.sh:  > a mixed a"}; !slices.Equal(got, want) {
		t.Errorf("a file it wrote itself: got %q, want %q", got, want)
	}
}

// A large file redirected into a program is hashed when the log is read, as long as it is the file it was then.
func TestALargeRedirectedFileIsHashedByTheReader(t *testing.T) {
	big := strings.Repeat("0123456789abcde\n", 1<<17)
	r, rec := shimWorld(t, map[string]string{"big.txt": big})
	d, _ := traceCache()
	rec("SHIM=$LD_PRELOAD exec env -u LD_PRELOAD sh -c 'export LD_PRELOAD=$SHIM KTON_TRACE_LOG=" + filepath.Join(d, "kton-cockpit", "trace", "terminal-%p.tsv") + "; wc -l < big.txt > n.txt'")
	n := checkInJSON(t, "n.txt").New
	if len(n) != 1 || len(n[0].Inputs) != 1 || len(n[0].Changed) != 0 || n[0].Inputs[0].Path != "big.txt" {
		t.Fatalf("got %+v", n)
	}
	steps, err := readTrace(r.Root)
	want, _ := fileHash(filepath.Join(r.Root, "big.txt"))
	if err != nil || len(steps) == 0 || len(steps[len(steps)-1].Reads) != 1 || steps[len(steps)-1].Reads[0].Hash != want {
		t.Errorf("read as %+v (%v), want %s", steps, err, want)
	}
	r.Write(t, "big.txt", strings.Replace(big, "0", "1", 1)) // as long as before
	if n := checkInJSON(t, "n.txt").New; len(n) != 1 || len(n[0].Changed) != 1 {
		t.Errorf("edited since: %+v", n)
	}
}

// A log that names the checkout only as the folder a program was started from is read.
func TestALogThatNamesTheCheckoutInASpawnLineIsRead(t *testing.T) {
	r, _ := shimWorld(t, map[string]string{"a.md": "a\n"})
	real, err := filepath.EvalSymlinks(r.Root)
	if err != nil {
		t.Fatal(err)
	}
	d, _ := traceCache()
	text := "#ktontrace v3\thash=/q\n" + ev(0, 10, 1, "exec", "q", "/home", "bash") + "\n" + ev(1, 11, 10, "spawn", "q", "/bin/pandoc", "cwd="+real+";argv=pandoc a.md") + "\n"
	if err := os.WriteFile(filepath.Join(d, "kton-cockpit", "trace", "terminal-10.tsv"), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	if s := readSharedTrace(r.Root); len(s) != 1 || len(s[0].quiet) != 1 {
		t.Errorf("got %+v", s)
	}
}

// A large file redirected into a program and written anew since: its hash is the one another step met that version with,
// and check-in does not take the new version for an edit by hand.
func TestALargeRedirectedFileWrittenAnewSince(t *testing.T) {
	big := strings.Repeat("0123456789abcde\n", 1<<17)
	r, rec := shimWorld(t, map[string]string{"one.txt": big, "two.txt": strings.Replace(big, "0", "1", 1)})
	d, _ := traceCache()
	rec("cat one.txt > big.txt")
	one, _ := fileHash(filepath.Join(r.Root, "one.txt"))
	rec("SHIM=$LD_PRELOAD exec env -u LD_PRELOAD sh -c 'export LD_PRELOAD=$SHIM KTON_TRACE_LOG=" + filepath.Join(d, "kton-cockpit", "trace", "terminal-%p.tsv") + "; wc -l < big.txt > n.txt'")
	rec("cat two.txt > big.txt")
	steps, err := readTrace(r.Root)
	if err != nil {
		t.Fatal(err)
	}
	var got string
	for _, s := range steps {
		if strings.HasPrefix(s.Command, "wc") {
			got = s.Reads[0].Hash
		}
	}
	if got != one {
		t.Errorf("wc read %q, want %q", got, one)
	}
	for _, n := range checkInJSON(t, "n.txt").New {
		if c := strings.Join(n.Changed, "; "); strings.HasPrefix(n.Command, "wc") && (strings.Contains(c, "by hand") || !strings.Contains(c, "changed since this run")) {
			t.Errorf("check-in says %q", c)
		}
	}
}

func TestAReadWithoutAHashTakesTheOneOfItsVersion(t *testing.T) {
	const a, b = "sha256:aa", "sha256:bb"
	read := func(mtime int64, h string) *traceStep {
		return &traceStep{Reads: []traceFile{{Path: "a", Hash: h, seen: mtime}}}
	}
	wrote := &traceStep{Writes: []traceFile{{Path: "a", Hash: a, left: fileStat{1, 7}}}}
	for name, c := range map[string]struct {
		others []*traceStep
		want   string
	}{
		"as a step wrote it":           {[]*traceStep{wrote}, a},
		"as another read it":           {[]*traceStep{read(7, b)}, b},
		"another version":              {[]*traceStep{read(8, b)}, ""},
		"two hashes for one time":      {[]*traceStep{wrote, read(7, b)}, ""},
		"nobody else knows it, either": {[]*traceStep{read(7, "")}, ""},
	} {
		s := read(7, "")
		nameUnhashedReads(append(c.others, s))
		if s.Reads[0].Hash != c.want {
			t.Errorf("%s: %q, want %q", name, s.Reads[0].Hash, c.want)
		}
	}
}
