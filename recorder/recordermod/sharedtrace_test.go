package recordermod

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// useSharedTrace gives the test a home of its own whose cache holds the shared trace folder, and returns it.
func useSharedTrace(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CACHE_HOME", "")
	was := traceCache
	traceCache = os.UserCacheDir
	t.Cleanup(func() { traceCache = was })
	dir := filepath.Join(home, ".cache", "kton-cockpit", "trace")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

func writeLog(t *testing.T, path string, lines []string, mod time.Time) {
	t.Helper()
	if err := os.WriteFile(path, []byte("#ktontrace v3\thash=@watched\n"+strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, mod, mod); err != nil {
		t.Fatal(err)
	}
}

// A person's runs are logged to the shared trace folder in the user's cache (no KTON_TRACE_LOG points into the
// project): check-in finds the steps there that touched this checkout, ignores the ones of another project, reads
// no more than maxSharedLogs logs, the newest first, and leaves out a step started after record off.
func TestCheckInReadsTheSharedTraceFolder(t *testing.T) {
	r, _ := checkInRepo(t)
	dir := useSharedTrace(t)
	own := filepath.Join(traceDir(r.Root), "trace.tsv")
	body, err := os.ReadFile(own)
	if err != nil {
		t.Fatal(err)
	}
	os.Remove(own)
	if steps, _ := readTrace(r.Root); len(steps) != 0 {
		t.Fatalf("without any trace: %+v", steps)
	}
	now := time.Now()
	if err := os.WriteFile(filepath.Join(dir, "terminal-4242.tsv"), body, 0o644); err != nil {
		t.Fatal(err)
	}
	// the same commands in another project, and many logs of other folders, all older
	other := filepath.Join(t.TempDir(), "other")
	o := &traceLog{root: other, ts: 5_000_000}
	o.add(500, 1, "exec", "q", other, "sh -c 'sh R/05_report.R'")
	o.read(500, 1, "R/05_report.R", "report\n")
	o.write(500, 1, "report.html", "<p>report</p>\n")
	writeLog(t, filepath.Join(dir, "terminal-5000.tsv"), o.lines, now.Add(-time.Minute))
	for i := range maxSharedLogs + 200 {
		n := &traceLog{root: filepath.Join(other, fmt.Sprint(i)), ts: int64(i) * 1_000_000}
		for j := range 10 {
			n.read(1000+i, 1, fmt.Sprintf("f%d.csv", j), "x")
		}
		writeLog(t, filepath.Join(dir, fmt.Sprintf("positron-%d.tsv", 1000+i)), n.lines, now.Add(-time.Hour-time.Duration(i)*time.Second))
	}
	// a log older than every other one that names this checkout is beyond the cap
	late := &traceLog{root: r.Root, ts: 9_000_000}
	late.add(900, 1, "exec", "q", r.Root, "sh -c 'sh R/09.R'")
	late.read(900, 1, "R/09.R", "nine\n")
	writeLog(t, filepath.Join(dir, "terminal-900.tsv"), late.lines, now.Add(-48*time.Hour))
	start := time.Now()
	a := checkInJSON(t, "report.html")
	took := time.Since(start)
	if len(a.New) != 2 || a.New[0].Command != "sh R/04_gof.R" || a.New[1].Command != "sh R/05_report.R" {
		t.Fatalf("new: %+v", a.New)
	}
	start = time.Now()
	steps, err := readTrace(r.Root)
	t.Logf("reading the trace: %v", time.Since(start))
	if err != nil {
		t.Fatal(err)
	}
	if len(steps) != 2 {
		t.Errorf("%d steps, want the two of this checkout: %+v", len(steps), steps)
	}
	t.Logf("check-in over %d shared logs: %v", maxSharedLogs+203, took)
	// record off: a step started after it is no step of this folder
	if err := os.WriteFile(filepath.Join(traceDir(r.Root), "PAUSED"), []byte("off\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	after := &traceLog{root: r.Root, ts: time.Now().Add(time.Hour).UnixNano()}
	after.add(950, 1, "exec", "q", r.Root, "sh -c 'sh R/04_gof.R'")
	after.read(950, 1, "R/04_gof.R", "gof\n")
	after.write(950, 1, "figures/gof.txt", "gof of qc\n")
	writeLog(t, filepath.Join(dir, "terminal-950.tsv"), after.lines, time.Now())
	if steps, _ := readTrace(r.Root); len(steps) != 2 {
		t.Errorf("after record off: %d steps, want 2", len(steps))
	}
}

// KTON_TRACE_LOG's folder is read too, and the folder's own .kton/local is not read twice.
func TestTheTraceLogsFolderIsShared(t *testing.T) {
	root := t.TempDir()
	useSharedTrace(t)
	elsewhere := t.TempDir()
	t.Setenv("KTON_TRACE_LOG", filepath.Join(elsewhere, "terminal-%p.tsv"))
	l := &traceLog{root: root}
	l.add(10, 1, "exec", "q", root, "sh -c 'sh a.sh'")
	l.write(10, 1, "out.txt", "1")
	writeLog(t, filepath.Join(elsewhere, "terminal-10.tsv"), l.lines, time.Now())
	l.save(t)
	steps, err := readTrace(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(steps) != 1 || steps[0].Command != "sh a.sh" {
		t.Fatalf("steps: %+v", steps)
	}
	t.Setenv("KTON_TRACE_LOG", filepath.Join(traceDir(root), "trace-%p.tsv"))
	if d := sharedTraceDirs(root); len(d) != 1 {
		t.Errorf("shared folders %v, want only the cache's", d)
	}
}
