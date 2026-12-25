package recordermod

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/recorder/watch"
)

// asConsole is a shell line that runs like a console: each command is followed by the marker ktonrec writes.
func asConsole(cmds ...string) string {
	line := `n=0; mark() { n=$((n+1)); printf '%s\t%s\t0\tTASK\tok\t%s\t0\t0\t0\t%s\n' "$(date +%s%N)" $$ $n "$1" >> "$KTON_TRACE_LOG"; }`
	for _, c := range cmds {
		line += "; " + c + "; mark '" + c + "'"
	}
	return line + "; :"
}

func commandsOf(steps []newStep) (out []string) {
	for _, s := range steps {
		out = append(out, s.Command)
	}
	return out
}

// A console's command is a step of its own, as the editor shows it: the dead end is no part of the result, and a script
// edited between two runs is two runs.
func TestAConsoleIsCheckedInCommandByCommand(t *testing.T) {
	r, rec := shimWorld(t, map[string]string{"raw.txt": "1\n2\n", "clean.sh": "cat raw.txt > pk.txt\n",
		"look.sh": "cat pk.txt > look.txt\n", "fit.sh": "cat pk.txt > fit.txt\n", "better.sh": "wc -l pk.txt > fit.txt\n"})
	rec(asConsole("sh clean.sh", "sh look.sh", "sh fit.sh", "cp better.sh fit.sh", "sh fit.sh"))
	a := checkInJSON(t, "fit.txt")
	if got := commandsOf(a.New); !slices.Equal(got, []string{"sh clean.sh", "cp better.sh fit.sh", "sh fit.sh"}) {
		t.Fatalf("steps %q", got)
	}
	for _, s := range a.New {
		if len(s.Changed) > 0 {
			t.Errorf("%s: %q", s.Command, s.Changed)
		}
	}
	capture(t, func() error { return cmdCheckIn(context.Background(), []string{"fit.txt"}) })
	if a := checkInJSON(t, "fit.txt"); len(a.New) != 0 || len(a.CheckedIn) != 3 {
		t.Errorf("new %q, checked in %+v", commandsOf(a.New), a.CheckedIn)
	}
	if b, err := exec.Command("git", "-C", r.Root, "show", "HEAD:look.txt").CombinedOutput(); err == nil {
		t.Errorf("the dead end was committed: %s", b)
	}
}

// consoleLog parses a log written by hand: an R console, process 10, in /p.
func consoleLog(t *testing.T, start string, origins []watch.Origin, lines ...string) []*traceStep {
	t.Helper()
	log := "#ktontrace v3\thash=/p\n" + "1\t10\t1\texec\tq\t/p\t0\t0\t0\t" + start + "\n"
	for i, l := range lines {
		log += fmt.Sprintf("%d\t%s\n", (i+2)*1_000_000_000, l)
	}
	return parseTrace(strings.NewReader(log), "/p", logInfo{origins: origins})
}

func opened(path, h string) string { return "10\t1\topen\tr\t" + path + "\t0\t0\t0\tsha256=" + h }
func wrote(path, h string) string  { return "10\t1\tclosew\tw\t" + path + "\t0\t7\t0\tsha256=" + h }
func toWrite(path string) string   { return "10\t1\topen\tw\t" + path + "\t0\t0\t0\ttrunc=1" }
func marker(op, mode, path, extra string) string {
	return "10\t0\t" + op + "\t" + mode + "\t" + path + "\t0\t0\t0\t" + extra
}

func pathsAndHashes(fs []traceFile) (out []string) {
	for _, f := range fs {
		out = append(out, f.Path+"="+strings.TrimPrefix(f.Hash, "sha256:"))
	}
	return out
}

func show(steps []*traceStep) string {
	var b strings.Builder
	for _, s := range steps {
		fmt.Fprintf(&b, "%s | %v -> %v mixed %v", s.Command, pathsAndHashes(s.Reads), pathsAndHashes(s.Writes), s.Mixed)
		if len(s.Replaced) > 0 {
			fmt.Fprintf(&b, " replaced %v", pathsAndHashes(s.Replaced))
		}
		b.WriteString("\n")
	}
	return b.String()
}

func TestTheStepsOfAConsole(t *testing.T) {
	read := []string{opened("/p/pk.csv", "aa"), marker("VARS", "-", "-", "pk=data.frame:3x2"), marker("TASK", "ok", "1", `pk <- read.csv("pk.csv")`)}
	save := []string{toWrite("/p/out.csv"), wrote("/p/out.csv", "bb"), marker("TASK", "ok", "2", `write.csv(pk, "out.csv")`)}
	for name, c := range map[string]struct {
		start   string
		log     []string
		origins []watch.Origin
		want    string
	}{
		"a file read by one command and used by the next through its object": {start: "R --no-save", log: slices.Concat(read, save),
			want: "pk <- read.csv(\"pk.csv\") | [pk.csv=aa] -> [] mixed []\nwrite.csv(pk, \"out.csv\") | [pk.csv=aa] -> [out.csv=bb] mixed []\n"},
		"R on a script is one command, its markers its lines": {start: "Rscript a.R", log: slices.Concat(read, save),
			want: "Rscript a.R | [pk.csv=aa] -> [out.csv=bb] mixed []\n"},
		"R on an expression too": {start: `R -q -e "source('a.R')"`, log: slices.Concat(read, save),
			want: "R -q -e \"source('a.R')\" | [pk.csv=aa] -> [out.csv=bb] mixed []\n"},
		"recording was off for a command": {start: "R", log: slices.Concat(read,
			[]string{opened("/p/secret.csv", "cc"), marker("TASK", "paused", "2", "-")}, save),
			want: "pk <- read.csv(\"pk.csv\") | [pk.csv=aa] -> [] mixed []\nwrite.csv(pk, \"out.csv\") | [pk.csv=aa] -> [out.csv=bb] mixed []\n"},
		"the marker of an R that the command started": {start: "R", log: []string{"11\t10\texec\tq\t/p\t0\t0\t0\tR",
			opened("/p/pk.csv", "aa"), "11\t0\tTASK\tok\t1\t0\t0\t0\t1+1", toWrite("/p/out.csv"), wrote("/p/out.csv", "bb"), marker("TASK", "ok", "1", "run()")},
			want: "run() | [pk.csv=aa] -> [out.csv=bb] mixed []\n"},
		"a file edited while one command ran": {start: "R", log: []string{opened("/p/pk.csv", "aa"), opened("/p/pk.csv", "a2"),
			toWrite("/p/out.csv"), wrote("/p/out.csv", "bb"), marker("TASK", "ok", "1", "run()")},
			want: "run() | [pk.csv=aa] -> [out.csv=bb] mixed [pk.csv]\n"},
		"edited between two commands": {start: "R", log: []string{opened("/p/pk.csv", "aa"), marker("TASK", "ok", "1", "one()"),
			opened("/p/pk.csv", "a2"), marker("TASK", "ok", "2", "two()")},
			want: "one() | [pk.csv=aa] -> [] mixed []\ntwo() | [pk.csv=a2] -> [] mixed []\n"},
		"Positron reads the script while the console waits, then it is edited and run": {start: "/opt/ark --connection_file /x/y.json",
			log: []string{opened("/p/a.R", "a1"), marker("SOURCE", "-", "/p/a.R", "-"), opened("/p/a.R", "a2"),
				toWrite("/p/out.csv"), wrote("/p/out.csv", "bb"), marker("TASK", "ok", "1", "base::.ark_last_value"), toWrite("/p/late.txt"), wrote("/p/late.txt", "dd")},
			origins: []watch.Origin{{Kind: "script", Language: "r", File: "/p/a.R", Code: `source("a.R")`, TS: 3_500_000_000}},
			want:    "Rscript a.R | [a.R=a2] -> [out.csv=bb] mixed []\nark | [] -> [late.txt=dd] mixed []\n"},
		"a line typed in Positron": {start: "/opt/ark --connection_file /x/y.json",
			log:     []string{opened("/p/pk.csv", "aa"), toWrite("/p/out.csv"), wrote("/p/out.csv", "bb"), marker("TASK", "ok", "1", "base::.ark_last_value")},
			origins: []watch.Origin{{Kind: "interactive", Language: "r", Code: "system(\"python3 nca.py\")\n", TS: 1_500_000_000}},
			want:    "system(\"python3 nca.py\") | [pk.csv=aa] -> [out.csv=bb] mixed []\n"},
		"the console works in a folder below the checkout": {start: "R", log: []string{marker("ENV", "-", "/usr/lib/R", "project=/p/sub"),
			opened("/p/pk.csv", "aa"), toWrite("/p/sub/out.csv"), wrote("/p/sub/out.csv", "bb"), marker("TASK", "ok", "1", "run()")},
			want: "run() | [pk.csv=aa] -> [sub/out.csv=bb] mixed []\n"},
		"NONMEM's own compiler": {start: "R", log: []string{"11\t10\texec\tq\t/p\t0\t0\t0\tnmfe75 a.ctl", "12\t11\texec\tq\t/p\t0\t0\t0\tgfortran x.f90",
			"12\t11\topen\tw\t/p/x.o\t0\t0\t0\ttrunc=1", "12\t11\tclosew\tw\t/p/x.o\t0\t7\t0\tsha256=cc",
			toWrite("/p/out.csv"), wrote("/p/out.csv", "bb"), marker("TASK", "ok", "1", "run()")},
			want: "run() | [] -> [out.csv=bb] mixed []\n"},
		"a command that rewrites its input": {start: "R", log: []string{opened("/p/pk.csv", "aa"), toWrite("/p/pk.csv"), wrote("/p/pk.csv", "bb"),
			marker("TASK", "ok", "1", "fix()")}, want: "fix() | [] -> [pk.csv=bb] mixed [] replaced [pk.csv=aa]\n"},
		"R's startup files": {start: "R", log: []string{opened("/p/.Renviron", "ee"), opened("/p/pk.csv", "aa"), marker("TASK", "ok", "1", "one()")},
			want: "one() | [pk.csv=aa] -> [] mixed []\n"},
	} {
		t.Run(name, func(t *testing.T) {
			steps := consoleLog(t, c.start, c.origins, c.log...)
			if got := show(steps); got != c.want {
				t.Errorf("got\n%swant\n%s", got, c.want)
			}
			seen := map[string]bool{}
			for _, s := range steps {
				if seen[s.ID] {
					t.Errorf("two steps %s", s.ID)
				}
				seen[s.ID] = true
			}
		})
	}
}

// What only check-in's reader knows of a command stays with that command: also after one that was not recorded, and after
// one that started an R of its own.
func TestAConsolesCommandKeepsItsOwnMarks(t *testing.T) {
	steps := consoleLog(t, "/opt/ark --connection_file /x/y.json", []watch.Origin{{Kind: "interactive", Language: "r", Code: "three()", TS: 14_500_000_000}},
		"10\t1\tagent\t-\tmodeller\t0\t0\t0\t-", opened("/p/a.csv", "a1"), opened("/p/a.csv", "a2"), marker("TASK", "paused", "1", "-"), // 2 to 5 s
		"11\t10\texec\tq\t/p\t0\t0\t0\tR", "11\t0\tTASK\tok\t1\t0\t0\t0\t1+1", // 6, 7 s
		toWrite("/p/b.csv"), wrote("/p/b.csv", "bb"), marker("TASK", "ok", "2", "base::x"), // 8 to 10 s
		"10\t1\topen\tr\t/p/c.csv\t0\t42\t0\tsha256=c1", opened("/p/c.csv", "c2"), toWrite("/p/d.csv"), wrote("/p/d.csv", "dd"), marker("TASK", "ok", "3", "base::x")) // 11 to 15 s
	if len(steps) != 2 {
		t.Fatalf("got %s", show(steps))
	}
	two, three := steps[0], steps[1]
	if len(two.Mixed) != 0 || !slices.Equal(three.Mixed, []string{"c.csv"}) {
		t.Errorf("mixed\n%s", show(steps))
	}
	if two.Agent != "modeller" || three.Agent != "modeller" {
		t.Errorf("agents %q, %q", two.Agent, three.Agent)
	}
	if two.Start != 6_000_000_000 || three.Start != 14_500_000_000 {
		t.Errorf("started %d and %d, want the first thing it did and the time it was sent", two.Start, three.Start)
	}
	// not the id the whole console had when it was one step: what was checked in under that is another step
	if two.ID != "trace/6000000000-11/2" || three.ID != "trace/11000000000-10/3" {
		t.Errorf("ids %s, %s", two.ID, three.ID)
	}
	if three.Reads[0].seen != 42 {
		t.Errorf("the time of the version it read is lost: %+v", three.Reads)
	}
	for _, s := range steps {
		for _, w := range s.Writes {
			if w.left.mtime != 7 {
				t.Errorf("%s: how the command left it is lost", w.Path)
			}
		}
	}
}

// A producer is checked in before the step that read its file when the clock stepped back between them.
func TestCheckInOrdersByFilesWhenTheClockSteppedBack(t *testing.T) {
	_, rec := shimWorld(t, map[string]string{"raw.txt": "1\n"})
	rec("cat raw.txt > pk.txt")
	rec("cat pk.txt > fit.txt")
	cache, err := traceCache()
	if err != nil {
		t.Fatal(err)
	}
	first := filepath.Join(cache, "kton-cockpit", "trace", "run1.tsv")
	b, err := os.ReadFile(first)
	if err != nil {
		t.Fatal(err)
	}
	later := regexp.MustCompile(`(?m)^(\d{10})`).ReplaceAllStringFunc(string(b), func(sec string) string {
		n, _ := strconv.Atoi(sec)
		return strconv.Itoa(n + 3600)
	})
	if err := os.WriteFile(first, []byte(later), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := commandsOf(checkInJSON(t, "fit.txt").New); !slices.Equal(got, []string{"cat raw.txt > pk.txt", "cat pk.txt > fit.txt"}) {
		t.Errorf("order %q", got)
	}
}

// A typed line holds in the folder the console was started in; a script is named from the checkout.
func TestWhereAConsolesCommandRan(t *testing.T) {
	log := "#ktontrace v3\thash=/p\n1\t10\t1\texec\tq\t/p/sub\t0\t0\t0\tR\n2\t" + opened("/p/sub/run1.ctl", "aa") + "\n3\t" +
		marker("TASK", "ok", "1", `system("nmfe75 run1.ctl run1.lst")`) + "\n4\t" + marker("SOURCE", "-", "/p/sub/a.R", "-") + "\n5\t" +
		opened("/p/sub/a.R", "bb") + "\n6\t" + marker("TASK", "ok", "2", `source("a.R")`) + "\n"
	steps := parseTrace(strings.NewReader(log), "/p", logInfo{})
	if len(steps) != 2 || steps[0].Cwd != "sub" || steps[1].Command != "Rscript sub/a.R" || steps[1].Cwd != "" {
		for _, s := range steps {
			t.Errorf("%q in %q", s.Command, s.Cwd)
		}
	}
}

// A command that reads what another one made comes after it, whatever the clocks say.
func TestProducersComeFirst(t *testing.T) {
	made, read := &traceStep{ID: "made", Start: 9}, &traceStep{ID: "read", Start: 1, Reads: []traceFile{{Path: "a", Hash: "sha256:1"}}}
	other := &traceStep{ID: "other", Start: 2}
	var got []string
	for _, s := range producersFirst([]*traceStep{read, other, made}, map[string]string{"a\x001": "made"}) {
		got = append(got, s.ID)
	}
	if !slices.Equal(got, []string{"made", "read", "other"}) {
		t.Errorf("order %q", got)
	}
}

// A file the shim did not hash counts as it is now only when nobody changed it since.
func TestAFileChangedAfterTheConsoleIsNotTakenForItsOwn(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(root+"/a.csv", []byte("now\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	log := "#ktontrace v3\thash=" + root + "\n1\t10\t1\texec\tq\t" + root + "\t0\t0\t0\tR\n" +
		"2\t10\t1\topen\tr\t" + root + "/a.csv\t0\t0\t0\t-\n3\t10\t0\tTASK\tok\t1\t0\t0\t0\tone()\n"
	steps := parseTrace(strings.NewReader(log), root, logInfo{})
	if len(steps) != 1 || len(steps[0].Reads) != 1 || steps[0].Reads[0].Hash != "" {
		t.Errorf("got %s", show(steps))
	}
}
