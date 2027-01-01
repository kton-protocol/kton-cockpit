package recordermod

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
)

// builtShim is the shim built from its source, once for all tests.
var builtShim = sync.OnceValues(func() ([]byte, error) {
	dir, err := os.MkdirTemp("", "shim-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	lib := filepath.Join(dir, "libktontrace.so")
	if out, err := exec.Command("gcc", "-shared", "-fPIC", "-O2", "-o", lib, "../shim/ktontrace.c", "-ldl").CombinedOutput(); err != nil {
		return nil, fmt.Errorf("%w\n%s", err, out)
	}
	return os.ReadFile(lib)
})

// shimWorld is a project with recording on and a way to run commands in it under the real shim.
func shimWorld(t *testing.T, files map[string]string) (r *testrepo.Repo, rec func(cmd string)) {
	t.Helper()
	cache := ownCache(t)
	lib := filepath.Join(t.TempDir(), "libktontrace.so")
	if b, err := builtShim(); err != nil {
		t.Fatalf("building the shim: %v", err)
	} else if err := os.WriteFile(lib, b, 0o755); err != nil {
		t.Fatal(err)
	}
	r = testrepo.New(t)
	r.Use(t)
	t.Chdir(r.Root)
	for p, b := range files {
		r.Write(t, p, b)
	}
	r.Git(t, "add", "-A")
	r.Git(t, "-c", "user.name=user-a", "-c", "user.email=user-a@example.invalid", "commit", "-q", "-m", "the project")
	capture(t, func() error { return cmdRecord(context.Background(), []string{"on"}) })
	real, err := filepath.EvalSymlinks(r.Root)
	if err != nil {
		t.Fatal(err)
	}
	logs := filepath.Join(cache, "kton-cockpit", "trace")
	if err := os.MkdirAll(logs, 0o755); err != nil {
		t.Fatal(err)
	}
	n := 0
	return r, func(line string) {
		t.Helper()
		n++
		cmd := exec.Command("sh", "-c", line)
		cmd.Dir = real
		cmd.Env = append(os.Environ(), "LD_PRELOAD="+lib, "KTON_TRACE_LOG="+filepath.Join(logs, "run"+strconv.Itoa(n)+".tsv"),
			"KTON_TRACE_HASH=@"+filepath.Join(cache, "kton-cockpit", "watched"))
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s: %v\n%s", line, err, out)
		}
	}
}

// Clean, analyse, correct the cleaned file, fit on both: check-in refuses, since the cleaning's result is another one
// now. It names what changed it, and says that the rerun it used to advise would overwrite the correction.
func TestCheckInSaysWhatChangedAResultAndThatARerunOverwritesIt(t *testing.T) {
	for name, c := range map[string]struct {
		correct func(r *testrepo.Repo, rec func(string))
		want    string
	}{
		"sed -i": {func(r *testrepo.Repo, rec func(string)) { rec("sed -i s/2/7/ pk.txt") }, "pk.txt changed since this run, by sed -i s/2/7/ pk.txt"},
		"by hand": {func(r *testrepo.Repo, rec func(string)) { r.Write(t, "pk.txt", "1\n7\n") },
			"pk.txt changed since this run, by nothing recorded here (an edit by hand?)"},
	} {
		t.Run(name, func(t *testing.T) {
			r, rec := shimWorld(t, map[string]string{"raw.txt": "x\n1\n2\n", "clean.sh": "grep -v x raw.txt > pk.txt\n",
				"nca.sh": "wc -l < pk.txt > n.txt\n", "fit.sh": "cat pk.txt n.txt > fit.txt\n"})
			rec("sh clean.sh")
			rec("sh nca.sh")
			c.correct(r, rec)
			rec("sh fit.sh")
			head := r.HeadSHA(t)
			err := cmdCheckIn(context.Background(), []string{"fit.txt"})
			if err == nil {
				t.Fatal("checked in")
			}
			var clean, nca string
			for _, l := range strings.Split(err.Error(), "\n") {
				if strings.Contains(l, "(sh clean.sh)") {
					clean = l
				}
				if strings.Contains(l, "(sh nca.sh)") {
					nca = l
				}
			}
			if !strings.Contains(clean, c.want) || !strings.Contains(clean, "a rerun overwrites that change to pk.txt") || strings.Contains(clean, "; rerun it, then check in") {
				t.Errorf("clean.sh: %q\nwant %q and the warning", clean, c.want)
			}
			if !strings.Contains(nca, c.want+"; rerun it, then check in") {
				t.Errorf("nca.sh only read it, a rerun is right: %q", nca)
			}
			if r.HeadSHA(t) != head {
				t.Error("a refused check-in wrote a commit")
			}
		})
	}
}

// The old content put back by hand is not the work of the command that first wrote it.
func TestAnEarlierCommandIsNotNamedForWhatWasPutBack(t *testing.T) {
	r, rec := shimWorld(t, map[string]string{"one.sh": "echo 1 > pk.txt\n", "clean.sh": "echo 2 > pk.txt\n", "nca.sh": "wc -l < pk.txt > n.txt\n"})
	rec("sh one.sh")
	rec("sh clean.sh")
	rec("sh nca.sh")
	r.Write(t, "pk.txt", "1\n")
	err := cmdCheckIn(context.Background(), []string{"n.txt"})
	if err == nil || !strings.Contains(err.Error(), "pk.txt changed since this run, by nothing recorded here") {
		t.Errorf("got %v", err)
	}
}

// A result that rests on a hand-edited file is refused also when the step that wrote the file is not part of its story.
func TestAResultFromAnEditedFileIsRefused(t *testing.T) {
	r, rec := shimWorld(t, map[string]string{"raw.txt": "1\n2\n", "run1.ctl": "fit 1\n"})
	rec("cat raw.txt > pk.txt")
	r.Write(t, "pk.txt", "1\n7\n")
	rec("wc -l pk.txt > fit.txt")
	head := r.HeadSHA(t)
	err := cmdCheckIn(context.Background(), []string{"fit.txt"})
	if err == nil || !strings.Contains(err.Error(), "pk.txt was not as cat raw.txt > pk.txt wrote it, and nothing recorded here changed it") ||
		!strings.Contains(err.Error(), "writes a new file") || strings.Contains(err.Error(), "rerun") {
		t.Errorf("got %v", err)
	}
	if r.HeadSHA(t) != head {
		t.Error("a refused check-in wrote a commit")
	}
	rec("sed -i s/7/8/ pk.txt") // a change on record is a step
	rec("wc -l pk.txt > fit2.txt")
	for _, n := range checkInJSON(t, "fit2.txt").New {
		if n.Command == "wc -l pk.txt > fit2.txt" && len(n.Changed) > 0 {
			t.Errorf("%s: %q", n.Command, n.Changed)
		}
	}
	rec("cp run1.ctl m2.stan")
	r.Write(t, "m2.stan", "model 2\n")
	rec("cat m2.stan > m2.txt")
	for _, n := range checkInJSON(t, "m2.txt").New {
		if n.Command == "cat m2.stan > m2.txt" && (len(n.Changed) > 0 || len(n.Notes) != 1) {
			t.Errorf("a model: changed %q, notes %q", n.Changed, n.Notes)
		}
	}
	rec("wc -l raw.txt > n.txt; sleep 0.01")
	rec("echo 3 > raw.txt") // a later step's writing says nothing about what an earlier one read
	for _, n := range checkInJSON(t, "n.txt").New {
		if len(n.Changed) != 1 || !strings.Contains(n.Changed[0], "raw.txt changed since this run, by echo 3 > raw.txt") {
			t.Errorf("%s: %q", n.Command, n.Changed)
		}
	}
	rec("cp run1.ctl run2.ctl") // a control stream copied, then edited, as one does
	r.Write(t, "run2.ctl", "fit 2\n")
	rec("cat run2.ctl > run2.lst")
	out := capture(t, func() error { return cmdCheckIn(context.Background(), []string{"run2.lst"}) })
	if !strings.Contains(string(out), "note: cat run2.ctl > run2.lst: run2.ctl was edited after cp run1.ctl run2.ctl wrote it") {
		t.Errorf("said %s", out)
	}
	if a := checkInJSON(t, "run2.lst"); len(a.New) != 0 || len(a.CheckedIn) != 1 {
		t.Errorf("new %q, checked in %+v", commandsOf(a.New), a.CheckedIn)
	}
}

// A result written as a settings file is a result: an edit of it is no edit of a script.
func TestAnEditedResultInYAMLIsRefused(t *testing.T) {
	r, rec := shimWorld(t, map[string]string{"raw.txt": "ke: 0.08\n"})
	rec("cat raw.txt > est.yml")
	r.Write(t, "est.yml", "ke: 0.09\n")
	rec("cat est.yml > sim.txt")
	if err := cmdCheckIn(context.Background(), []string{"sim.txt"}); err == nil || !strings.Contains(err.Error(), "est.yml was not as") {
		t.Errorf("got %v", err)
	}
}

// A file rewritten in place on record: the version before, and the step that made it, are not in the record yet, and
// check-in says so.
func TestCheckInSaysThatAVersionRewrittenInPlaceIsNotInTheRecord(t *testing.T) {
	r, rec := shimWorld(t, map[string]string{"raw.txt": "1\n2\n"})
	rec("cat raw.txt > pk.txt")
	rec("sed -i s/2/7/ pk.txt")
	rec("wc -l pk.txt > fit.txt")
	out := capture(t, func() error { return cmdCheckIn(context.Background(), []string{"fit.txt"}) })
	if n := strings.Count(string(out), "note: "); n != 1 || !strings.Contains(string(out),
		"note: sed -i s/2/7/ pk.txt: it read pk.txt before it wrote it; that version, made by cat raw.txt > pk.txt, is not in this record") {
		t.Errorf("said %s", out)
	}
	notes := func(file, cmd string) []string {
		for _, n := range checkInJSON(t, file).New {
			if n.Command == cmd {
				return n.Notes
			}
		}
		t.Fatalf("%s: no step %s", file, cmd)
		return nil
	}
	rec("echo 3 > a.txt")
	rec("echo 4 > a.txt")
	r.Write(t, "a.txt", "3\n") // put back: the first command's version, not the latest one's
	rec("sed -i s/3/5/ a.txt")
	if got := notes("a.txt", "sed -i s/3/5/ a.txt"); len(got) != 1 || !strings.Contains(got[0], "made by echo 3 > a.txt") {
		t.Errorf("notes %q", got)
	}
	rec("sed -i s/none/5/ a.txt") // nothing changed: nothing is missing
	if got := notes("a.txt", "sed -i s/none/5/ a.txt"); len(got) != 0 {
		t.Errorf("notes %q", got)
	}
}

// startLater moves the start of a recorded command, and nothing else, an hour ahead: the clock stepped back while it ran.
func startLater(t *testing.T, n int) {
	t.Helper()
	cache, err := traceCache()
	if err != nil {
		t.Fatal(err)
	}
	log := filepath.Join(cache, "kton-cockpit", "trace", "run"+strconv.Itoa(n)+".tsv")
	b, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(string(b), "\n")
	for i, l := range lines {
		if ts, rest, _ := strings.Cut(l, "\t"); !strings.HasPrefix(l, "#") {
			ns, err := strconv.ParseInt(ts, 10, 64)
			if err != nil {
				t.Fatal(err)
			}
			lines[i] = strconv.FormatInt(ns+3_600_000_000_000, 10) + "\t" + rest
			break
		}
	}
	if err := os.WriteFile(log, []byte(strings.Join(lines, "\n")), 0o644); err != nil {
		t.Fatal(err)
	}
}

// What came first is told by the file's own versions where the clock stepped back while a step ran.
func TestWhatChangedAFileWhenTheClockSteppedBack(t *testing.T) {
	r, rec := shimWorld(t, map[string]string{"raw.txt": "1\n2\n"})
	rec("cat raw.txt > pk.txt")       // 1
	time.Sleep(20 * time.Millisecond) // a file's time moves in ticks of some ms; nobody edits as fast
	r.Write(t, "pk.txt", "1\n7\n")
	rec("wc -l pk.txt > fit.txt") // 2
	rec("cat raw.txt > a.txt")    // 3
	rec("sed -i s/2/5/ a.txt")    // 4
	rec("cat raw.txt > b.txt")    // 5
	rec("wc -l raw.txt > b.txt")  // 6
	startLater(t, 1)
	startLater(t, 3)
	startLater(t, 5)
	step := func(file, cmd string) newStep {
		t.Helper()
		for _, n := range checkInJSON(t, file).New {
			if n.Command == cmd {
				return n
			}
		}
		t.Fatalf("%s: no step %s", file, cmd)
		return newStep{}
	}
	if c := step("fit.txt", "wc -l pk.txt > fit.txt").Changed; len(c) != 1 || !strings.Contains(c[0], "pk.txt was not as cat raw.txt > pk.txt wrote it") {
		t.Errorf("the hand edit: %q", c)
	}
	if n := step("a.txt", "sed -i s/2/5/ a.txt").Notes; len(n) != 1 || !strings.Contains(n[0], "made by cat raw.txt > a.txt") {
		t.Errorf("rewritten in place: %q", n)
	}
	rec("cat b.txt > c.txt") // 7
	if c := step("c.txt", "cat b.txt > c.txt").Changed; len(c) != 0 {
		t.Errorf("read as the last step left it: %q", c)
	}
	if got := changedBy([]*traceStep{{ID: "later", Command: "later", Start: 1, Writes: []traceFile{{Path: "a", Hash: "sha256:2", left: fileStat{mtime: 6}}}}},
		&traceStep{ID: "s", Start: 2, Writes: []traceFile{{Path: "a", Hash: "sha256:1", left: fileStat{mtime: 5}}}}, r.Root, "a", "sha256:2"); got != ", by later" {
		t.Errorf("changed by a step that seems to start before: %q", got)
	}
}

// A program that logs nothing (pandoc is static) may have written what a later step read: that is no edit by hand, and
// check-in says what it does not know. An edit long after it is one.
func TestAProgramThatLogsNothingIsNoEditByHand(t *testing.T) {
	const silent = `env -u LD_PRELOAD sh -c "echo html > rep.html"`
	for name, c := range map[string]struct {
		cmds    []string
		edited  bool
		refused bool
	}{
		"in the step that wrote the file":         {cmds: []string{"cat raw.txt > rep.html; " + silent}},
		"and the step goes on":                    {cmds: []string{"cat raw.txt > rep.html; " + silent + "; cat raw.txt > z.txt"}},
		"as a step of its own":                    {cmds: []string{"cat raw.txt > rep.html", silent}},
		"as a console's command":                  {cmds: []string{asConsole("cat raw.txt > rep.html", silent, "cat raw.txt > z.txt")}},
		"the file edited long after":              {cmds: []string{"cat raw.txt > rep.html; " + silent + "; cat raw.txt > z.txt"}, edited: true, refused: true},
		"edited long after the console's command": {cmds: []string{asConsole("cat raw.txt > rep.html", silent, "cat raw.txt > z.txt")}, edited: true, refused: true},
	} {
		t.Run(name, func(t *testing.T) {
			r, rec := shimWorld(t, map[string]string{"raw.txt": "1\n"})
			for _, l := range c.cmds {
				rec(l)
			}
			// a write counts as the first command's when the clock says it came before that command's end
			d, err := traceCache()
			if err != nil {
				t.Fatal(err)
			}
			firstCommandEarlier(t, filepath.Join(d, "kton-cockpit", "trace", "run1.tsv"), 10*time.Second)
			if c.edited {
				r.Write(t, "rep.html", "by hand\n")
				late := time.Now().Add(time.Minute)
				if err := os.Chtimes(filepath.Join(r.Root, "rep.html"), late, late); err != nil {
					t.Fatal(err)
				}
			}
			rec("wc -l rep.html > out.txt")
			for _, n := range checkInJSON(t, "out.txt").New {
				if n.Command != "wc -l rep.html > out.txt" {
					continue
				}
				if (len(n.Changed) > 0) != c.refused {
					t.Errorf("changed %q", n.Changed)
				}
				if said := len(n.Notes) == 1 && strings.Contains(n.Notes[0], "a program the recorder cannot see into"); said == c.refused {
					t.Errorf("notes %q", n.Notes)
				}
			}
		})
	}
}

// firstCommandEarlier puts what a console's log holds of its first command d earlier. Waiting between the commands
// instead leaves the distance to the machine's clock, which can step by seconds.
func firstCommandEarlier(t *testing.T, log string, d time.Duration) {
	t.Helper()
	b, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.SplitAfter(string(b), "\n")
	end := slices.IndexFunc(lines, func(l string) bool { return strings.Contains(l, "\tTASK\t") })
	for i := range lines[:end+1] { // none when it is no console's
		ts, rest, _ := strings.Cut(lines[i], "\t")
		if ns, err := strconv.ParseInt(ts, 10, 64); err == nil {
			lines[i] = strconv.FormatInt(ns-int64(d), 10) + "\t" + rest
		}
	}
	if err := os.WriteFile(log, []byte(strings.Join(lines, "")), 0o644); err != nil {
		t.Fatal(err)
	}
}

// A child that logs into a file of its own (bash hands the log's name on unexpanded) is no program that logs nothing.
func TestAChildWithItsOwnLogIsSeen(t *testing.T) {
	dir := t.TempDir()
	log := filepath.Join(dir, "terminal-10.tsv")
	const text = "#ktontrace v3\thash=/p\n1000000000\t10\t1\texec\tq\t/p\t0\t0\t0\tR\n" +
		"2000000000\t10\t1\topen\tr\t/p/a.csv\t0\t0\t0\tsha256=aa\n3000000000\t10\t1\tspawn\tq\t/bin/uname\t0\t0\t0\tchild=11;argv=uname\n"
	quiet := func() []span {
		return parseTrace(strings.NewReader(text), "/p", logInfoOf(log))[0].quiet
	}
	if q := quiet(); len(q) != 1 || q[0].program != "uname" {
		t.Errorf("no log of its own: %+v", q)
	}
	// the shell's last command takes its place: the shell's log is not the program's
	last := "#ktontrace v3\n1000000000\t10\t1\texec\tq\t/p\t0\t0\t0\tbash -c 'cat a.csv; pandoc a.md'\n2000000000\t10\t1\tspawn\tq\t/bin/pandoc\t0\t0\t0\targv=pandoc a.md\n"
	if err := os.WriteFile(log, []byte(last), 0o644); err != nil {
		t.Fatal(err)
	}
	if s := parseTrace(strings.NewReader(last), "/p", logInfoOf(log)); len(s) != 1 || len(s[0].quiet) != 1 {
		t.Errorf("a silent program in the shell's place: %+v", s)
	}
	for _, c := range []struct {
		name, first string
		quiet       int
	}{
		{"terminal-11.tsv", "3000000001\t11\t10", 0},
		{"positron-11.tsv", "3000000001\t11\t10", 0}, // the console of a Positron started from a terminal
		{"terminal-11-2.tsv", "2999999999\t11\t10", 0},
		{"terminal-11.tsv", "93000000001\t11\t10", 1}, // another process of that number, later
		{"terminal-11.tsv", "3000000001\t11\t12", 1},  // or under another parent
		{"terminal-110.tsv", "3000000001\t110\t10", 1},
	} {
		other := filepath.Join(dir, c.name)
		if err := os.WriteFile(other, []byte("#ktontrace v3\n"+c.first+"\texec\tq\t/p\t0\t0\t0\tuname\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if q := quiet(); len(q) != c.quiet {
			t.Errorf("%s, %q: %+v", c.name, c.first, q)
		}
		os.Remove(other)
	}
}

// How long a program that logs nothing may have changed files: while its step goes on, and 10 s after its start when
// nobody can tell when it ended.
func TestHowLongASilentProgramCounts(t *testing.T) {
	const s = 1000 // ev counts in ms
	at := func(sec int) int64 { return 1_000_000_000_000 + int64(sec)*1e9 }
	version := func(sec, pid, ppid int) string {
		return ev(sec*s, pid, ppid, "spawn", "q", "/bin/pandoc", "argv=pandoc")
	}
	read := func(sec, pid int) string { return ev(sec*s, pid, 1, "open", "r", "/p/a", "sha256=aa") }
	for name, c := range map[string]struct {
		log      []string
		yes, no  []int
		question string // what a later refusal asks
	}{
		"the last line of its log": {[]string{ev(0, 10, 1, "exec", "q", "/p", "nice pandoc"), version(5, 10, 1)}, []int{5, 14}, []int{16, 3600}, ", or pandoc"},
		"its script goes on":       {[]string{ev(0, 10, 1, "exec", "q", "/p", "bash run.sh"), version(5, 11, 10), read(100, 10)}, []int{5, 60, 109}, []int{111}, ""},
		"typed, and the shell goes on": {[]string{ev(0, 10, 1, "exec", "q", "/p", "bash -i"), read(1, 10), version(5, 11, 10), read(100, 10), version(200, 12, 10), read(300, 10)},
			[]int{5, 14, 205}, []int{60, 100, 189, 250, 300}, ", or pandoc"},
		"typed, with its exec in the same log": {[]string{ev(0, 10, 1, "exec", "q", "/p", "zsh"), read(1, 10), version(5, 11, 10), ev(5*s+1, 11, 10, "exec", "q", "/p", "sort"), read(100, 10)},
			nil, []int{5, 14, 60}, ""},
		"in another folder":                  {[]string{ev(0, 10, 1, "exec", "q", "/q", "nice pandoc"), version(5, 10, 1)}, nil, []int{5}, ""},
		"in another folder, naming this one": {[]string{ev(0, 10, 1, "exec", "q", "/q", "nice pandoc /p/a"), version(5, 10, 1)}, []int{5}, []int{60}, ", or pandoc"},
		"typed in a shell opened elsewhere, after a cd": {[]string{ev(0, 10, 1, "exec", "q", "/home", "bash"), ev(5*s, 11, 10, "spawn", "q", "/bin/pandoc", "cwd=/p;argv=pandoc a.md")},
			[]int{5}, []int{60}, ", or pandoc"},
		"typed elsewhere, with a file of this one": {[]string{ev(0, 10, 1, "exec", "q", "/home", "bash"), ev(5*s, 11, 10, "spawn", "q", "/bin/pandoc", "cwd=/q;argv=pandoc /p/a.md")},
			[]int{5}, []int{60}, ", or pandoc"},
		"typed elsewhere, with a file of a folder whose name begins the same": {[]string{ev(0, 10, 1, "exec", "q", "/home", "bash"), ev(5*s, 11, 10, "spawn", "q", "/bin/pandoc", "cwd=/q;argv=pandoc /p-2/a.md")},
			nil, []int{5}, ""},
		"with a file of each": {[]string{ev(0, 10, 1, "exec", "q", "/home", "bash"), ev(5*s, 11, 10, "spawn", "q", "/bin/pandoc", "cwd=/q;argv=pandoc /p-2/a.md '/p/b 1.md'")},
			[]int{5}, []int{60}, ", or pandoc"},
		"in another folder, naming one whose name begins the same": {[]string{ev(0, 10, 1, "exec", "q", "/q", "nice pandoc /p-2/a"), ev(5*s, 10, 1, "spawn", "q", "/bin/pandoc", "cwd=/q;argv=pandoc /p-2/a")},
			nil, []int{5}, ""},
		"typed in the folder above, with a path from there": {[]string{ev(0, 10, 1, "exec", "q", "/home", "bash"), ev(5*s, 11, 10, "spawn", "q", "/bin/pandoc", "cwd=/;argv=pandoc p/a.md")},
			[]int{5}, []int{60}, ", or pandoc"},
		"typed above it, as an option's value": {[]string{ev(0, 10, 1, "exec", "q", "/home", "bash"), ev(5*s, 11, 10, "spawn", "q", "/bin/pandoc", "cwd=/;argv=pandoc a.md '--output=p/a b.html'")},
			[]int{5}, []int{60}, ", or pandoc"},
		"started by the terminal's own start, before cd": {[]string{ev(0, 10, 1, "exec", "q", "/home", "bash"), ev(5*s, 11, 10, "spawn", "q", "/bin/stty", "cwd=/home;argv=stty -g"), ev(5*s+100, 10, 1, "open", "r", "/p/a", "sha256=aa"),
			ev(30*s, 12, 10, "spawn", "q", "/bin/pandoc", "cwd=/p;argv=pandoc a.md")}, []int{30}, []int{5, 6, 14}, ", or pandoc"},
		"a script that works elsewhere for a while": {[]string{ev(0, 10, 1, "exec", "q", "/p", "bash run.sh"), ev(5*s, 11, 10, "spawn", "q", "/bin/tool", "child=12;cwd=/tmp;argv=tool x"), read(100, 10)},
			nil, []int{5, 14, 60}, ""},
		"typed in a folder whose name begins the same": {[]string{ev(0, 10, 1, "exec", "q", "/home", "bash"), ev(5*s, 11, 10, "spawn", "q", "/bin/pandoc", "cwd=/p2;argv=pandoc a.md")},
			nil, []int{5}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			steps := parseTrace(strings.NewReader("#ktontrace v3\thash=/p\n"+strings.Join(c.log, "\n")+"\n"), "/p", logInfo{})
			for _, sec := range c.yes {
				if quietWriter(steps, at(sec)) == "" {
					t.Errorf("a change at %d s does not count as its", sec)
				}
			}
			for _, sec := range c.no {
				if q := quietWriter(steps, at(sec)); q != "" {
					t.Errorf("a change at %d s counts as made by %s", sec, q)
				}
			}
			if q := orQuiet(steps, at(4000)); !strings.HasPrefix(q, c.question) || (q == "") != (c.question == "") {
				t.Errorf("the refusal asks %q", q)
			}
		})
	}
}

// The refusal names the last such program before the change.
func TestTheRefusalNamesTheLastSilentProgram(t *testing.T) {
	steps := []*traceStep{{quiet: []span{{from: 10, program: "pandoc"}, {from: 30, program: "docker"}, {from: 40, program: "cockpit"}, {from: 50, program: "ktonwatch"}}}, {quiet: []span{{from: 20, program: "quarto"}, {from: 25, until: 26, program: "ended"}}}}
	for mtime, want := range map[int64]string{5: "", 15: "pandoc", 28: "quarto", 99: "docker"} {
		got := orQuiet(steps, mtime)
		if want == "" && got != "" || !strings.Contains(got, want) {
			t.Errorf("at %d: %q, want %q", mtime, got, want)
		}
	}
}

// Where a log has no time of a version, the start of the steps decides.
func TestWhichVersionCameFirstWithoutItsTime(t *testing.T) {
	early := &traceStep{ID: "early", Start: 1, Writes: []traceFile{{Path: "a", Hash: "sha256:1"}}}
	late := &traceStep{ID: "late", Start: 3, Writes: []traceFile{{Path: "a", Hash: "sha256:1"}}}
	s := &traceStep{ID: "s", Start: 2}
	steps := []*traceStep{early, s, late}
	read := func(h string, seen int64) traceFile { return traceFile{Path: "a", Hash: "sha256:" + h, seen: seen} }
	if got := madeBefore(steps, s, read("1", 7)); got != early {
		t.Errorf("made by %+v", got)
	}
	if got := wroteOtherwise(steps, s, read("2", 7)); got != early {
		t.Errorf("written otherwise by %+v", got)
	}
	if got := wroteOtherwise([]*traceStep{s, late}, s, read("2", 7)); got != nil {
		t.Errorf("a later step counts: %+v", got)
	}
	late.Writes[0].left.mtime = 9 // its version is the later one: also when the old bytes were put back since
	if got := wroteOtherwise([]*traceStep{s, late}, s, read("2", 7)); got != nil {
		t.Errorf("a later version counts: %+v", got)
	}
}

// The advised way works: the correction in a script of its own, which writes a new file.
func TestTheAdvisedWayToKeepACorrectionChecksIn(t *testing.T) {
	_, rec := shimWorld(t, map[string]string{"raw.txt": "x\n1\n2\n", "clean.sh": "grep -v x raw.txt > pk.txt\n",
		"correct.sh": "sed s/2/7/ pk.txt > pk2.txt\n", "fit.sh": "cat pk2.txt > fit.txt\n"})
	rec("sh clean.sh")
	rec("sed -i s/2/7/ pk.txt")
	rec("sh clean.sh")
	rec("sh correct.sh")
	rec("sh fit.sh")
	capture(t, func() error { return cmdCheckIn(context.Background(), []string{"fit.txt"}) })
	if a := checkInJSON(t, "fit.txt"); len(a.New) != 0 || len(a.CheckedIn) != 3 {
		t.Errorf("new %+v, checked in %+v, want the three steps", a.New, a.CheckedIn)
	}
}
