package recordermod

import (
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// typedSteps types lines into a recorded bash and says what steps they make, by their start.
func typedSteps(t *testing.T, files map[string]string, lines ...string) []*traceStep {
	t.Helper()
	return typedIn(t, true, files, lines...)
}

// typedIn is typedSteps; recorded false: in a bash that switches recording on for what it starts, as
// eval "$(cockpit recorder env)" does, and is not recorded itself.
func typedIn(t *testing.T, recorded bool, files map[string]string, lines ...string) []*traceStep {
	t.Helper()
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Fatal(err)
	}
	r, rec := shimWorld(t, files)
	d, err := traceCache()
	if err != nil {
		t.Fatal(err)
	}
	r.Write(t, "../typed-lines", strings.Join(lines, "\n")+"\nexit 0\n")
	// never the home of who runs the tests: an interactive bash rewrites its history file
	log := filepath.Join(d, "kton-cockpit", "trace", "terminal-%p.tsv")
	env := "HOME=" + t.TempDir() + " HISTFILE=/dev/null "
	if recorded {
		rec(env + "KTON_TRACE_LOG=" + log + " " + bash + " --norc --noprofile -i < ../typed-lines 2>/dev/null")
	} else {
		r.Write(t, "../typed-lines", "export LD_PRELOAD=$SHIM KTON_TRACE_LOG="+log+"\n"+strings.Join(lines, "\n")+"\nexit 0\n")
		rec(env + "SHIM=$LD_PRELOAD; export SHIM; unset LD_PRELOAD KTON_TRACE_LOG; env " + env + bash + " --norc --noprofile -i < ../typed-lines 2>/dev/null")
	}
	steps, err := readTrace(r.Root)
	if err != nil {
		t.Fatal(err)
	}
	steps = slices.DeleteFunc(steps, func(s *traceStep) bool { return strings.HasPrefix(s.Command, "HOME=") }) // what starts the shell
	for _, s := range steps {
		for _, w := range s.Writes {
			if h, err := fileHash(filepath.Join(r.Root, w.Path)); err != nil || h != w.Hash {
				t.Errorf("%s: %s: recorded as %s, is %s (%v)", s.Command, w.Path, w.Hash, h, err)
			}
		}
	}
	return steps
}

func stepLine(s *traceStep) string {
	line := s.Command + ": " + pathsOf(s.Reads) + " > " + pathsOf(s.Writes)
	if s.Cwd != "" {
		line = s.Cwd + "$ " + line
	}
	return line
}

// typedLines are lines typed into a terminal, and the steps they make.
var typedLines = map[string]struct {
	lines []string
	want  []string
}{
	"two programs":         {[]string{"sort a | uniq > out"}, []string{"sort a | uniq: a > out"}},
	"three":                {[]string{"cat a | sort | uniq > out"}, []string{"cat a | sort | uniq: a > out"}},
	"one after the other":  {[]string{"sort a | uniq > out", "sort b | uniq > out2"}, []string{"sort a | uniq: a > out", "sort b | uniq: b > out2"}},
	"no pipe between them": {[]string{"sort a > out; sort b > out2"}, []string{"sort a: a > out", "sort b: b > out2"}},
	"tee":                  {[]string{"sort a | tee mid | uniq > out"}, []string{"sort a | tee mid | uniq: a > mid out"}},
	"tee into a program":   {[]string{"sort a | tee >(wc -l > n) > out; until [ -s n ]; do sleep 0.1; done; sleep 0.2"}, []string{"sort a | tee >(wc -l): a > n out"}},
	"the errors too":       {[]string{"sort a 2>&1 | uniq > out"}, []string{"sort a 2>&1 | uniq: a > out"}},
	"the errors alone":     {[]string{"sort a 2> >(cat > e) > out; sleep 0.3"}, []string{"sort a 2> >(cat): a > e out"}},
	"the shell's own output": {[]string{"exec > >(tee log)", "sort a > out", "sort b > out2", "sort a | uniq", "exec > /dev/null; sleep 0.3"},
		[]string{"tee log:  > log", "sort a: a > out", "sort b: b > out2", "sort a | uniq: a > "}},
	"the shell's own errors": {[]string{"exec 2> >(tee log)", "sort a > out", "sort b > out2", "exec 2> /dev/null; sleep 0.3"},
		[]string{"tee log:  > log", "sort a: a > out", "sort b: b > out2"}},
	"the shell's own, in a group": {[]string{"exec > >(tee log) 2>&1", "(sort a > out; sort b > out2)", "exec > /dev/null 2>&1; sleep 0.3"},
		[]string{"tee log:  > log", "sort a: a > out", "sort b: b > out2"}},
	"a group within a group": {[]string{"( (cat a; cat b); cat a ) | sort > out"}, []string{"{ cat a; cat b; } | sort: a b > out"}},
	"a handle of the shell's": {[]string{"exec 3> >(tee log)", "sort a >&3", "sort b >&3", "exec 3>&-; sleep 0.3"},
		[]string{"tee log:  > log", "sort a: a > ", "sort b: b > "}},
	"lent for one line": {[]string{"{ sort a; sort b; sort a > out; } > >(cat > log); sleep 0.3"},
		[]string{"cat:  > log", "sort a: a > ", "sort a: a > out", "sort b: b > "}},
	"programs as files":       {[]string{"diff <(sort a) <(sort b) > out"}, []string{"diff <(sort a) <(sort b): a b > out"}},
	"output into a program":   {[]string{"sort < a > >(uniq > out); until [ -s out ]; do sleep 0.1; done; sleep 0.2"}, []string{"sort | uniq: a > out"}},
	"braces":                  {[]string{"{ cat a; cat b; } | sort > out"}, []string{"{ cat a; cat b; } | sort: a b > out"}},
	"braces that read":        {[]string{"cat a | { cat; cat b; } > out"}, []string{"cat a | { cat; cat b; }: a b > out"}},
	"a pipe within":           {[]string{"{ cat a | sort; cat b; } | uniq > out"}, []string{"{ cat a | sort; cat b; } | uniq: a b > out"}},
	"a script and its own":    {[]string{"sh run.sh | sort > out"}, []string{"sh run.sh | sort: a b run.sh > out"}},
	"bash -c keeps its shell": {[]string{"bash -c 'cat a; cat b' | sort > out"}, []string{"bash -c 'cat a; cat b' | sort: a b > out"}},
	"the shell's own work":    {[]string{"cat a | while read x; do echo $x >> out; done"}, []string{"cat a | (shell commands): a > out"}},
	"in a folder":             {[]string{"cd sub; cat c | sort > d"}, []string{"sub$ cat c | sort: sub/c > sub/d"}},
	"from another folder":     {[]string{"(cd sub; cat c; :) | sort > out"}, []string{"(cd sub && cat c) | sort: sub/c > out"}},
	"in the background":       {[]string{"(sleep 0.2; cat a) | sort > out & cat b | uniq > out2; wait"}, []string{"cat b | uniq: b > out2", "{ sleep 0.2; cat a; } | sort: a > out"}},
	"read by the shell":       {[]string{"x=$(cat a); cat b > out"}, []string{"cat a: a > ", "cat b: b > out"}},
	"the result used at once": {[]string{"sort a | uniq > out; sort out | head -1 > out2"}, []string{"sort a | uniq: a > out", "sort out | head -1: out > out2"}},
}

func checkTypedLines(t *testing.T, recorded bool, want func(name string, steps []string) []string) {
	files := map[string]string{"a": "3\n1\n1\n", "b": "2\n", "sub/c": "7\n", "run.sh": "cat a\nsort b\n"}
	for name, c := range typedLines {
		t.Run(name, func(t *testing.T) {
			var got []string
			for _, s := range typedIn(t, recorded, files, c.lines...) {
				got = append(got, stepLine(s))
				if len(s.Mixed) > 0 {
					t.Errorf("%s: mixed %v", s.Command, s.Mixed)
				}
			}
			want := slices.Sorted(slices.Values(want(name, c.want)))
			slices.Sort(got)
			if !slices.Equal(got, want) {
				t.Errorf("got  %q\nwant %q", got, want)
			}
		})
	}
}

// What pipes connect in a line typed into a terminal is one step, with what each program read and wrote.
func TestATypedPipelineIsOneStep(t *testing.T) {
	checkTypedLines(t, true, func(_ string, steps []string) []string { return steps })
}

// The same in a shell that switched recording on for what it starts and is not recorded itself. Only what such a shell
// does itself is not seen.
func TestAPipelineOfAShellThatIsNotRecordedIsOneStep(t *testing.T) {
	checkTypedLines(t, false, func(name string, steps []string) []string {
		if name == "the shell's own work" {
			return []string{"cat a: a > "}
		}
		return steps
	})
}

// What the logs of a shell and its programs say, without running them.
func TestWhichProcessesAPipelineJoins(t *testing.T) {
	const a, b = "sha256=aa", "sha256=bb"
	pipe := func(ms, pid, fd int, id string) string {
		mode := "w"
		if fd == 0 {
			mode = "r"
		}
		return ev(ms, pid, 10, "pipe", mode, "pipe:["+id+"]", "fd="+string(rune('0'+fd)))
	}
	spawn := func(ms, pid int, argv string) string {
		return ev(ms, pid, 10, "spawn", "q", "/bin/x", "cwd=/p;argv="+argv)
	}
	bash := ev(0, 10, 1, "exec", "q", "/p", "bash")
	first := []string{ev(3, 11, 10, "exec", "q", "/p", "cat a"), ev(4, 11, 10, "open", "r", "/p/a", a)}
	second := []string{ev(4, 12, 10, "exec", "q", "/p", "sort"), ev(5, 12, 10, "closew", "w", "/p/b", b)}
	joined := []string{bash, pipe(1, 11, 1, "7"), spawn(2, 11, "cat a"), pipe(2, 12, 0, "7"), spawn(3, 12, "sort")}
	for name, c := range map[string]struct {
		logs map[int][]string
		want []string
	}{
		"one pipe": {map[int][]string{10: joined, 11: first, 12: second}, []string{"cat a | sort: a > b"}},
		"a shell with a shim that does not name pipes": {map[int][]string{10: {bash, spawn(2, 11, "cat a"), spawn(3, 12, "sort")}, 11: first, 12: second},
			[]string{"cat a: a > ", "sort:  > b"}},
		"two pipes": {map[int][]string{10: {bash, pipe(1, 11, 1, "7"), spawn(2, 11, "cat a"), pipe(2, 12, 0, "8"), spawn(3, 12, "sort")}, 11: first, 12: second},
			[]string{"cat a: a > ", "sort:  > b"}},
		"both write into the shell's own output": {map[int][]string{10: {bash, pipe(1, 11, 1, "7"), spawn(2, 11, "cat a"), pipe(2, 12, 1, "7"), spawn(3, 12, "sort")}, 11: first, 12: second},
			[]string{"cat a: a > ", "sort:  > b"}},
		"the second program began first": {map[int][]string{10: joined, 11: {ev(9, 11, 10, "exec", "q", "/p", "cat a"), ev(10, 11, 10, "open", "r", "/p/a", a)}, 12: second},
			[]string{"cat a | sort: a > b"}},
		"the first ended before the second began": {map[int][]string{10: joined, 11: first,
			12: {ev(4, 12, 1, "exec", "q", "/p", "sort"), ev(5, 12, 1, "closew", "w", "/p/b", b)}}, []string{"cat a | sort: a > b"}},
		"another process of that number, meanwhile": {map[int][]string{10: joined, 11: first,
			12: {ev(4, 12, 1, "exec", "q", "/p", "uniq"), ev(5, 12, 1, "closew", "w", "/p/b", b)}}, []string{"cat a | sort: a >  quiet", "uniq:  > b"}},
		"both read what the shell reads": {map[int][]string{10: {bash, pipe(1, 13, 1, "7"), spawn(1, 13, "gen"), pipe(1, 11, 0, "7"), spawn(2, 11, "cat a"), pipe(2, 12, 0, "7"), spawn(3, 12, "sort")}, 11: first, 12: second},
			[]string{"bash:  >  quiet", "cat a: a > ", "sort:  > b"}},
		"a program that logs nothing": {map[int][]string{10: append(slices.Clone(joined), ev(2, 13, 10, "pipe", "r", "pipe:[9]", "fd=0"), spawn(3, 13, "docker run x"), pipe(3, 12, 1, "9")), 11: first,
			12: {ev(4, 12, 10, "exec", "q", "/p", "sort")}}, []string{"cat a | sort | docker run x: a >  quiet"}},
		"a console in it stays a console": {map[int][]string{10: joined, 11: first,
			12: {ev(4, 12, 10, "exec", "q", "/p", "R"), ev(5, 12, 10, "open", "w", "/p/b", "new=1"), ev(5, 12, 10, "closew", "w", "/p/b", b), ev(6, 12, 0, "TASK", "ok", "1", "f()")}}, []string{"cat a: a > ", "f():  > b"}},
		"the numbers used again long after": {map[int][]string{10: append(slices.Clone(joined), ev(60_000, 11, 10, "open", "r", "/p/z", a), spawn(60_001, 11, "wc")), 11: first, 12: second},
			[]string{"bash: z >  quiet", "cat a | sort: a > b"}},
		"and for another pipeline": {map[int][]string{10: append(slices.Clone(joined), pipe(60_000, 11, 1, "8"), ev(60_000, 11, 10, "open", "r", "/p/z", a), spawn(60_001, 11, "docker run x"),
			pipe(60_000, 12, 0, "8"), spawn(60_001, 12, "docker run y")), 11: first, 12: second},
			[]string{"cat a | sort: a > b", "docker run x | docker run y: z >  quiet"}},
	} {
		t.Run(name, func(t *testing.T) {
			if got := stepsOfLogs(t, c.logs); !slices.Equal(got, c.want) {
				t.Errorf("got  %q\nwant %q", got, c.want)
			}
		})
	}
}

// Check-in of a pipeline's result signs what went in at its other end.
func TestCheckInOfATypedPipelineHasItsInput(t *testing.T) {
	typedSteps(t, map[string]string{"a": "3\n1\n1\n"}, "sort a | uniq > out")
	n := checkInJSON(t, "out").New
	if len(n) != 1 || n[0].Command != "sort a | uniq" || len(n[0].Inputs) != 1 || n[0].Inputs[0].Path != "a" || len(n[0].Outputs) != 1 || n[0].Outputs[0].Path != "out" {
		t.Errorf("got %+v", n)
	}
}

// The logs of programs whose shell has none: each says which pipes it got.
func TestWhichProgramsOfAShellWithoutALogAPipelineJoins(t *testing.T) {
	// prog is a program's log: begun at ms by process ppid, with the pipe as fd, reading or writing a file
	prog := func(ms, pid, ppid int, cmd, file string, ends ...string) []string {
		out := []string{ev(ms, pid, ppid, "exec", "q", "/p", cmd)}
		for _, e := range ends {
			mode, rest, _ := strings.Cut(e, " ")
			id, kv, _ := strings.Cut(rest, " ")
			out = append(out, ev(ms, pid, ppid, "ends", mode, "pipe:["+id+"]", kv))
		}
		op, mode := "open", "r"
		if name, ok := strings.CutPrefix(file, ">"); ok {
			op, mode, file = "closew", "w", name
		}
		return append(out, ev(ms+1, pid, ppid, op, mode, "/p/"+file, "sha256=aa"))
	}
	const first, second = "w 7 fd=1", "r 7 fd=0"
	for name, c := range map[string]struct {
		logs map[int][]string
		want []string
	}{
		"one pipe":      {map[int][]string{11: prog(1, 11, 10, "cat a", "a", first), 12: prog(2, 12, 10, "sort", ">b", second)}, []string{"cat a | sort: a > b"}},
		"two pipes":     {map[int][]string{11: prog(1, 11, 10, "cat a", "a", first), 12: prog(2, 12, 10, "sort", ">b", "r 8 fd=0")}, []string{"cat a: a > ", "sort:  > b"}},
		"both write":    {map[int][]string{11: prog(1, 11, 10, "cat a", "a", first), 12: prog(2, 12, 10, "sort", ">b", first)}, []string{"cat a: a > ", "sort:  > b"}},
		"a long wait":   {map[int][]string{11: prog(60_000, 11, 20, "cat a", "a", first), 12: append(prog(2, 12, 10, "sort", "c", second), ev(60_005, 12, 10, "closew", "w", "/p/b", "sha256=bb"))}, []string{"cat a | sort: a c > b"}},
		"a used number": {map[int][]string{11: prog(1, 11, 10, "cat a", "a", first), 12: prog(60_000, 12, 10, "sort", ">b", second)}, []string{"cat a: a > ", "sort:  > b"}},
		"and for another pipeline": {map[int][]string{11: prog(1, 11, 10, "cat a", "a", first), 12: prog(2, 12, 10, "sort", ">b", second),
			13: prog(60_000, 13, 10, "cat c", "c", first), 14: prog(60_001, 14, 10, "uniq", ">d", second)}, []string{"cat a | sort: a > b", "cat c | uniq: c > d"}},
		"the shell's own output": {map[int][]string{11: prog(1, 11, 10, "cat a", "a", first+";of=10"), 12: prog(2, 12, 10, "tee b", ">b", second)}, []string{"cat a: a > ", "tee b:  > b"}},
		"that of a part of it":   {map[int][]string{11: prog(1, 11, 20, "cat a", "a", first+";of=20"), 12: prog(2, 12, 10, "sort", ">b", second)}, []string{"cat a | sort: a > b"}},
		"and a part of it writes there": {map[int][]string{11: prog(1, 11, 20, "cat a", "a", first+";of=10"), 13: prog(2, 13, 20, "cat c", "c", first+";of=10"), 12: prog(1, 12, 10, "tee b", ">b", second)},
			[]string{"cat a: a > ", "cat c: c > ", "tee b:  > b"}},
		"a handle of the shell's": {map[int][]string{11: prog(1, 11, 10, "cat a", "a", first), 13: prog(2, 13, 10, "cat c", "c", first), 12: prog(1, 12, 10, "tee b", ">b", second)},
			[]string{"cat a: a > ", "cat c: c > ", "tee b:  > b"}},
		"a console stays one": {map[int][]string{11: prog(1, 11, 10, "cat a", "a", first), 12: append(prog(2, 12, 10, "R", "r.R", second), ev(5, 12, 10, "open", "w", "/p/b", "new=1"), ev(5, 12, 10, "closew", "w", "/p/b", "sha256=bb"), ev(6, 12, 0, "TASK", "ok", "1", "f()"))},
			[]string{"cat a: a > ", "f(): r.R > b"}},
		"a script's own programs": {map[int][]string{10: {ev(0, 10, 1, "exec", "q", "/p", "sh run.sh"), ev(1, 11, 10, "spawn", "q", "/bin/cat", "argv=cat a"), ev(1, 12, 10, "spawn", "q", "/bin/sort", "argv=sort")},
			11: prog(1, 11, 10, "cat a", "a", first), 12: prog(2, 12, 10, "sort", ">b", second)}, []string{"sh run.sh: a > b"}},
		"a shell with a log that names no pipes": {map[int][]string{10: {ev(0, 10, 1, "exec", "q", "/p", "bash"), ev(1, 11, 10, "spawn", "q", "/bin/cat", "argv=cat a"), ev(1, 12, 10, "spawn", "q", "/bin/sort", "argv=sort")},
			11: prog(1, 11, 10, "cat a", "a", first), 12: prog(2, 12, 10, "sort", ">b", second)}, []string{"cat a: a > ", "sort:  > b"}},
	} {
		t.Run(name, func(t *testing.T) {
			if got := stepsOfLogs(t, c.logs); !slices.Equal(got, c.want) {
				t.Errorf("got  %q\nwant %q", got, c.want)
			}
		})
	}
}
