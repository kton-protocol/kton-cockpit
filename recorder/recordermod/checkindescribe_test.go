package recordermod

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
)

// describeRepo is git-and-kton's step 2: the plot script is copied over from an edited version outside the
// checkout, the plot runs with it, and the report reads the plot; none of the three is checked in.
func describeRepo(t *testing.T) *testrepo.Repo {
	t.Helper()
	r := testrepo.New(t)
	r.Use(t)
	t.Chdir(r.Root)
	raw := r.Config(t).Raw
	raw.Claims.AllowedTemplates = append(raw.Claims.AllowedTemplates, "describes", "rationale")
	r.WriteConfig(t, raw)
	for p, b := range map[string]string{"scripts/plot.sh": "plot, long bars\n", "scripts/report.sh": "report\n", "out/clean.csv": "site,n\nnorth,41\n"} {
		r.Write(t, p, b)
	}
	r.Git(t, "add", "-A")
	r.Git(t, "-c", "user.name=SheR", "-c", "user.email=sher@example.invalid", "commit", "-q", "-m", "the project")
	r.Write(t, "scripts/plot.sh", "plot, short bars\n")
	r.Write(t, "out/plot.txt", "north #### 41\n")
	r.Write(t, "out/report.md", "# report\nnorth #### 41\n")
	l := &traceLog{root: r.Root}
	l.add(100, 1, "exec", "q", r.Root, "sh -c 'cp ../edits/plot.sh scripts/plot.sh'")
	l.read(100, 1, filepath.Join(filepath.Dir(r.Root), "edits", "plot.sh"), "plot, short bars\n")
	l.write(100, 1, "scripts/plot.sh", "plot, short bars\n")
	l.add(200, 1, "exec", "q", r.Root, "sh -c 'sh scripts/plot.sh out/clean.csv out/plot.txt'")
	l.read(200, 1, "scripts/plot.sh", "plot, short bars\n")
	l.read(200, 1, "out/clean.csv", "site,n\nnorth,41\n")
	l.write(200, 1, "out/plot.txt", "north #### 41\n")
	l.add(300, 1, "exec", "q", r.Root, "sh -c 'sh scripts/report.sh out/plot.txt out/report.md'")
	l.read(300, 1, "scripts/report.sh", "report\n")
	l.read(300, 1, "out/plot.txt", "north #### 41\n")
	l.write(300, 1, "out/report.md", "# report\nnorth #### 41\n")
	l.save(t)
	return r
}

// The key check-in --json prints for a step selects that step, even when another new step wrote the file of that
// name (the cp onto the script); a file names the step that wrote it, not one that only read it (the report reads
// the plot); the cp step is selected by its own key. Checked in with those words, each step's commit carries its own.
func TestCheckInDescribeSelectsAStepByItsKeyAndAFileByItsWriter(t *testing.T) {
	r := describeRepo(t)
	a := checkInJSON(t, "out/report.md")
	if len(a.New) != 3 {
		t.Fatalf("new: %+v", a.New)
	}
	cp, plot, report := a.New[0], a.New[1], a.New[2]
	if cp.Command != "cp ../edits/plot.sh scripts/plot.sh" || plot.Key != "scripts/plot.sh" || report.Key != "scripts/report.sh" {
		t.Fatalf("steps: %+v / %+v / %+v", cp, plot, report)
	}
	pick := func(key string) string {
		t.Helper()
		got, rest, err := byStep(a.New, []string{key + "=words"}, "--describe")
		if err != nil || len(rest) != 0 || len(got) != 1 {
			t.Errorf("--describe %s: %v, rest %v, %v", key, got, rest, err)
			return ""
		}
		for id := range got {
			return id
		}
		return ""
	}
	for _, n := range a.New { // (a), (d): each printed key selects its own step
		if id := pick(n.Key); id != n.ID {
			t.Errorf("--describe %s selected %s, want %s (%s)", n.Key, id, n.ID, n.Command)
		}
	}
	if id := pick("out/plot.txt"); id != plot.ID { // (b): the only writer, though the report reads it
		t.Errorf("--describe out/plot.txt selected %s, want the plot step %s", id, plot.ID)
	}
	if id := pick("./out/report.md"); id != report.ID {
		t.Errorf("--describe ./out/report.md selected %s, want the report step %s", id, report.ID)
	}
	if _, rest, err := byStep(a.New, []string{"out/clean.csv=the clean data"}, "--describe"); err != nil || len(rest) != 1 {
		t.Errorf("a file the new steps only read is not theirs: rest %v, %v", rest, err)
	}

	head := r.HeadSHA(t)
	// a file a new step only reads (the delivered out/clean.csv, no step of this result wrote it) does not select
	// the reader: refused, naming the key that does
	err := cmdCheckIn(context.Background(), []string{"out/report.md", "--describe", "out/clean.csv=the clean data"})
	if err == nil || !strings.Contains(err.Error(), "a new step only reads it; to describe that step use its key scripts/plot.sh") {
		t.Errorf("--describe of a file a new step only reads: %v", err)
	}
	if r.HeadSHA(t) != head {
		t.Fatal("a refused check-in wrote a commit")
	}
	capture(t, func() error {
		return cmdCheckIn(context.Background(), []string{"out/report.md",
			"--describe", cp.Key + "=The plot script as edited before.",
			"--describe", "scripts/plot.sh=One bar per site and month.",
			"--rationale", "out/plot.txt=Shorter bars for the slides.",
			"--describe", "scripts/report.sh=The report around the plot."})
	})
	log := r.Git(t, "log", "--format=%B", head+"..HEAD")
	for _, w := range []string{"The plot script as edited before.", "One bar per site and month.", "Shorter bars for the slides.", "The report around the plot."} {
		if !strings.Contains(log, w) {
			t.Errorf("%q is in no commit:\n%s", w, log)
		}
	}
	if after := checkInJSON(t, "out/report.md"); len(after.New) != 0 {
		t.Errorf("left new: %+v", after.New)
	}
}

// (c) A file two new steps wrote is refused, naming both; one script run twice gives each run its command as key,
// and that key selects it.
func TestCheckInDescribeRefusesAFileTwoNewStepsWroteAndKeysAreOwn(t *testing.T) {
	out := func(p string) []stepFile { return []stepFile{{Path: p}} }
	steps := []newStep{
		{ID: "s1", Key: "scripts/plot.sh", Command: "sh scripts/plot.sh out/clean.csv out/plot.txt", Outputs: out("out/plot.txt")},
		{ID: "s2", Key: "scripts/redo.sh", Command: "sh scripts/redo.sh out/plot.txt", Outputs: out("out/plot.txt")},
	}
	_, _, err := byStep(steps, []string{"out/plot.txt=the plot"}, "--rationale")
	if err == nil || !strings.Contains(err.Error(), "several new steps wrote it") ||
		!strings.Contains(err.Error(), steps[0].Command) || !strings.Contains(err.Error(), steps[1].Command) {
		t.Fatalf("a file two new steps wrote: %v", err)
	}

	twice := []newStep{
		{ID: "s1", Key: "scripts/plot.sh", Command: "sh scripts/plot.sh out/clean.csv out/plot.txt", Outputs: out("out/plot.txt")},
		{ID: "s2", Key: "scripts/plot.sh", Command: "sh scripts/plot.sh out/clean.csv out/plot2.txt", Outputs: out("out/plot2.txt")},
		{ID: "s3", Key: "scripts/plot.sh", Command: "sh scripts/plot.sh out/clean.csv out/plot2.txt", Outputs: out("out/plot2.txt")},
		{ID: "s4", Key: "scripts/report.sh", Command: "sh scripts/report.sh out/plot.txt out/report.md", Outputs: out("out/report.md")},
	}
	ownKeys(twice)
	want := []string{twice[0].Command, "s2", "s3", "scripts/report.sh"}
	for i, n := range twice {
		if n.Key != want[i] {
			t.Errorf("step %s: key %q, want %q", n.ID, n.Key, want[i])
		}
		got, rest, err := byStep(twice, []string{n.Key + "=words"}, "--describe")
		if err != nil || len(rest) != 0 || got[n.ID] != "words" || len(got) != 1 {
			t.Errorf("--describe %s: %v, rest %v, %v", n.Key, got, rest, err)
		}
	}
	if _, _, err := byStep(twice, []string{"out/plot2.txt=the plot"}, "--describe"); err == nil || !strings.Contains(err.Error(), "[key s2]") || !strings.Contains(err.Error(), "[key s3]") {
		t.Errorf("a file two runs wrote: %v", err)
	}
}

// A file a checked-in step wrote and a new step reads (QC's figures/qc.csv, read by gof) takes the words for the
// checked-in step: it is not refused as only read.
func TestCheckInDescribeOfAFileACheckedInStepWroteGoesToIt(t *testing.T) {
	r, qc := checkInRepo(t)
	head := r.HeadSHA(t)
	var plan checkInAnswer
	out := capture(t, func() error {
		return cmdCheckIn(context.Background(), []string{"report.html", "--json", "--describe", "figures/qc.csv=the QC"})
	})
	if err := json.Unmarshal([]byte(out), &plan); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if len(plan.WordsOnCheckedIn) != 1 || plan.WordsOnCheckedIn[0].Step != qc || plan.WordsOnCheckedIn[0].Text != "the QC" ||
		plan.WordsOnCheckedIn[0].Status != wordToSay {
		t.Fatalf("the words on figures/qc.csv: %+v, want them on QC %s", plan.WordsOnCheckedIn, short(qc))
	}
	for _, n := range plan.New {
		if n.Description != "" {
			t.Errorf("a new step took the words: %+v", n)
		}
	}
	if r.HeadSHA(t) != head {
		t.Fatal("check-in --json wrote a commit")
	}
}
