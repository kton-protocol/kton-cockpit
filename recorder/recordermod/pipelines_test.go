package recordermod

import (
	"os"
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

// A program that read from a pipe into which nothing recorded wrote: its step says so, and only then.
func TestAStepSaysThatWhatCameThroughAPipeWasNotRecorded(t *testing.T) {
	files := map[string]string{"a": "3\n1\n", "b": "2\n", "run.sh": "echo 1 | sort\n"}
	// a static program loads no library, so no shim
	silent := filepath.Join(t.TempDir(), "silent")
	src := silent + ".c"
	if err := os.WriteFile(src, []byte("#include <stdio.h>\nint main(void) { int c; while ((c = getchar()) != EOF) putchar(c); return 0; }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("gcc", "-static", "-o", silent, src).CombinedOutput(); err != nil {
		t.Fatalf("gcc -static: %v\n%s", err, out)
	}
	for name, c := range map[string]struct {
		line string
		want map[bool]string // by whether the shell is recorded: the commands that say it
	}{
		"both are recorded":                     {"cat a | sort > out", map[bool]string{}},
		"a group":                               {"(cat a; cat b) | sort > out", map[bool]string{}},
		"no pipe":                               {"sort a > out", map[bool]string{}},
		"a program that logs nothing":           {"cat a | " + silent + " | sort > out", map[bool]string{false: "sort"}},
		"the shell's echo":                      {"echo 1 | sort > out", map[bool]string{false: "sort", true: "sort"}},
		"in a loop":                             {"cat a | while read x; do echo $x | tr 1 9 > out$x; done", map[bool]string{false: "tr 1 9,tr 1 9", true: "tr 1 9,tr 1 9"}},
		"given as a file":                       {"sort b <(echo 1) > out", map[bool]string{false: "sort b /dev/fd/63", true: "sort b /dev/fd/63"}},
		"twice in one step":                     {"(cat a; echo 1 | sort; echo 2 | sort -r) | uniq > out", map[bool]string{false: "{ cat a; sort; sort -r; } | uniq", true: "{ cat a; sort; sort -r; } | uniq"}},
		"a shell's commands":                    {"bash -s <<EOF\nsort a > out\nsort b > out2\nEOF", map[bool]string{}},
		"commands from an echo":                 {"echo 'sort a > out' | bash -s x y", map[bool]string{}},
		"commands for a shell that is one step": {"echo 'sort a > out' | dash -s x y", map[bool]string{false: "dash -s x y", true: "dash -s x y"}},
		"a pipe within such commands":           {"echo 'echo 1 | sort > out' | bash", map[bool]string{false: "sort", true: "sort"}},
		"a shell with a command":                {"echo 1 | bash -c 'sort > out'", map[bool]string{false: "sort > out", true: "sort > out"}},
		"within a script":                       {"sh run.sh > out", map[bool]string{}},
		"the shell's own output":                {"exec > >(tee log); sort a; exec > /dev/null; sleep 0.3", map[bool]string{}},
	} {
		for _, recorded := range []bool{true, false} {
			t.Run(name+map[bool]string{true: ", recorded shell", false: ""}[recorded], func(t *testing.T) {
				var got []string
				for _, s := range typedIn(t, recorded, files, c.line) {
					if len(s.unseen) > 1 {
						t.Errorf("%s: names %q, want one", s.Command, s.unseen)
					}
					if len(s.unseen) > 0 {
						got = append(got, s.Command)
					}
				}
				if g := strings.Join(got, ","); g != c.want[recorded] {
					t.Errorf("said by %q, want %q", g, c.want[recorded])
				}
			})
		}
	}
}

// What a step does not know about its input is said where the person checks it in.
func TestCheckInSaysThatWhatCameThroughAPipeWasNotRecorded(t *testing.T) {
	typedIn(t, true, map[string]string{"a": "3\n1\n"}, "echo 1 | sort > out", "sort a > out2")
	for file, want := range map[string]string{
		"out":  "sort was started with a pipe as its input, and what wrote into the pipe was not recorded; if sort read from it, this record does not name that input",
		"out2": "",
	} {
		a := checkInJSON(t, file)
		if len(a.New) != 1 {
			t.Fatalf("%s: %d steps, want 1", file, len(a.New))
		}
		if got := strings.Join(a.New[0].Notes, "|"); got != want {
			t.Errorf("%s: notes %q, want %q", file, got, want)
		}
	}
}

// The same from written logs: how long a pipe's number means the same pipe, and what never says it.
func TestWhenAPipesWriterIsUnseen(t *testing.T) {
	const read, write = "r", "w"
	prog := func(ms, pid, until int, cmd, mode, extra string) []string {
		return []string{ev(ms, pid, 10, "exec", "q", "/p", cmd), ev(ms, pid, 10, "ends", mode, "pipe:[7]", extra),
			ev(until, pid, 10, "closew", "w", "/p/"+cmd, "sha256=aa")}
	}
	// a recorded shell that ran until then, with a program that logs nothing at the writing end
	shell := func(until int) []string {
		return []string{ev(0, 10, 1, "exec", "q", "/p", "bash"), ev(1, 13, 10, "pipe", write, "pipe:[7]", "fd=1"), ev(1, 13, 10, "spawn", "q", "/bin/x", "cwd=/p;argv=silent"),
			ev(until, 14, 10, "spawn", "q", "/bin/x", "cwd=/p;argv=true")}
	}
	for name, c := range map[string]struct {
		logs map[int][]string
		want string
	}{
		"nothing wrote":                       {map[int][]string{12: prog(2, 12, 3, "sort", read, "fd=0")}, "sort"},
		"what started it may have":            {map[int][]string{12: prog(2, 12, 3, "sort", read, "fd=0;fed=1")}, ""},
		"one wrote":                           {map[int][]string{11: prog(1, 11, 2, "cat", write, "fd=1"), 12: prog(2, 12, 3, "sort", read, "fd=0")}, ""},
		"one that wrote long before":          {map[int][]string{11: prog(1, 11, 2, "cat", write, "fd=1"), 12: prog(60_000, 12, 60_001, "sort", read, "fd=0")}, "sort"},
		"one that writes long after":          {map[int][]string{11: prog(60_000, 11, 60_001, "cat", write, "fd=1"), 12: prog(2, 12, 3, "sort", read, "fd=0")}, "sort"},
		"a loop's later round":                {map[int][]string{11: prog(1, 11, 2, "cat", write, "fd=1"), 12: prog(2, 12, 30_000, "fit", read, "fd=0"), 13: prog(30_001, 13, 60_000, "fit2", read, "fd=0")}, ""},
		"a later round after a short one":     {map[int][]string{11: prog(1, 11, 2, "cat", write, "fd=1"), 12: prog(2, 12, 30_000, "fit", read, "fd=0"), 14: prog(3, 14, 4, "ls", read, "fd=0"), 13: prog(30_001, 13, 60_000, "fit2", read, "fd=0")}, ""},
		"a silent one of a recorded shell":    {map[int][]string{10: shell(60_001), 12: prog(60_000, 12, 60_001, "sort", read, "fd=0")}, ""},
		"that of a shell that ended long ago": {map[int][]string{10: shell(2), 12: prog(60_000, 12, 60_001, "sort", read, "fd=0")}, "sort"},
		// with the R profile that recorder env sets, a script's lines are marked as a console's are
		"Rscript":   {map[int][]string{12: append(prog(2, 12, 3, `Rscript -e 'readLines(file("stdin"))'`, read, "fd=0"), ev(4, 12, 10, "closew", "w", "/p/b", "sha256=bb"), ev(6, 12, 0, "TASK", "ok", "1", "f()"))}, "Rscript"},
		"a console": {map[int][]string{12: append(prog(2, 12, 3, "R", read, "fd=0"), ev(5, 12, 10, "open", "w", "/p/b", "new=1"), ev(5, 12, 10, "closew", "w", "/p/b", "sha256=bb"), ev(6, 12, 0, "TASK", "ok", "1", "f()"))}, ""},
		"a later command of a shell that reads them": {map[int][]string{10: {ev(0, 10, 1, "exec", "q", "/p", "bash -s"), ev(0, 10, 1, "ends", read, "pipe:[7]", "fd=0"),
			ev(1, 11, 10, "spawn", "q", "/bin/x", "cwd=/p;argv=silent"), ev(60_000, 12, 10, "spawn", "q", "/bin/sort", "cwd=/p;argv=sort")}, 12: prog(60_000, 12, 60_001, "sort", read, "fd=0;of=10")}, "bash"},
		"beside a shell with a command": {map[int][]string{10: {ev(0, 10, 1, "exec", "q", "/p", "bash -c ls"), ev(0, 10, 1, "ends", read, "pipe:[7]", "fd=0")},
			12: prog(2, 12, 3, "sort", read, "fd=0")}, "sort"},
		"a shell given a file through a pipe": {map[int][]string{10: {ev(0, 10, 1, "exec", "q", "/p", "bash --rcfile /dev/fd/63"), ev(0, 10, 1, "ends", read, "pipe:[7]", "fd=63")},
			12: prog(2, 12, 3, "sort", read, "fd=0")}, "sort"},
		"a recorded shell's own work": {map[int][]string{10: {ev(0, 10, 1, "exec", "q", "/p", "bash"), ev(0, 10, 1, "ends", read, "pipe:[7]", "fd=0"),
			ev(1, 14, 10, "spawn", "q", "/bin/x", "cwd=/p;argv=touch b"), ev(2, 14, 10, "closew", "w", "/p/b", "sha256=aa")}}, "bash"},
	} {
		t.Run(name, func(t *testing.T) {
			var got []string
			steps := writtenSteps(t, c.logs)
			if len(steps) == 0 {
				t.Error("no step")
			}
			for _, s := range steps {
				got = append(got, s.unseen...)
			}
			if g := strings.Join(got, ","); g != c.want {
				t.Errorf("said of %q, want %q", g, c.want)
			}
		})
	}
}
