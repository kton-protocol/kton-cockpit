package recordermod

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
)

// traceLog writes a shim log by hand: each line is ts pid ppid op mode path extra; a path starting with "/"
// is taken as is, any other one under root.
type traceLog struct {
	root  string
	lines []string
	ts    int64
}

func (l *traceLog) add(pid, ppid int, op, mode, path, extra string) {
	l.ts += 1000
	if path != "-" && op != "agent" && !strings.HasPrefix(path, "/") {
		path = filepath.Join(l.root, path)
	}
	if extra == "" {
		extra = "-"
	}
	l.lines = append(l.lines, fmt.Sprintf("%d\t%d\t%d\t%s\t%s\t%s\t0\t0\t0\t%s", l.ts, pid, ppid, op, mode, path, extra))
}

func (l *traceLog) read(pid, ppid int, path, content string) {
	l.add(pid, ppid, "open", "r", path, "sha256="+hexSum(content))
}

func (l *traceLog) write(pid, ppid int, path, content string) {
	l.add(pid, ppid, "open", "w", path, "trunc=1")
	l.add(pid, ppid, "closew", "w", path, "sha256="+hexSum(content))
}

func (l *traceLog) save(t *testing.T) {
	t.Helper()
	dir := traceDir(l.root)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	body := "#ktontrace v3\thash=" + l.root + "\n" + strings.Join(l.lines, "\n") + "\n"
	if err := os.WriteFile(filepath.Join(dir, "trace.tsv"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func hexSum(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

// A step is a command and every process under it; the shell's -c string is the command, a leading KTON_AGENT=
// names the agent, as does an agent line; files of .kton, .git and outside the checkout are no step's; a file
// the step wrote before it read it is no input; a pid used again by a new command is a new step.
func TestTraceCutsStepsAtTheCommandsThePersonStarted(t *testing.T) {
	root := t.TempDir()
	l := &traceLog{root: root}
	l.add(10, 1, "exec", "q", root, "sh -c 'sh R/04_gof.R'")
	l.add(11, 10, "exec", "q", root, "sh R/04_gof.R")
	l.read(11, 10, "R/04_gof.R", "gof")
	l.read(12, 11, "models/run1.lst", "lst")
	l.read(12, 11, "/usr/lib/libc.so", "libc")
	l.read(12, 11, ".kton/local/x", "x")
	l.write(11, 10, "figures/gof.txt", "3")
	l.read(11, 10, "figures/gof.txt", "3")
	l.add(20, 1, "exec", "q", root, "sh -c 'KTON_AGENT=assistant sh R/02_qc.R'")
	l.read(20, 1, "R/02_qc.R", "qc")
	l.write(20, 1, "figures/qc.csv", "rows,5")
	l.add(30, 1, "exec", "q", root, "sh -c 'sh R/05.R'")
	l.add(31, 30, "exec", "q", root, "sh R/05.R")
	l.add(31, 30, "agent", "-", "helper", "")
	l.read(31, 30, "figures/gof.txt", "3")
	l.write(31, 30, "report.html", "r")
	l.add(11, 1, "exec", "q", root, "sh -c 'cat a > b'") // pid 11 again: a new command
	l.read(11, 1, "a", "a")
	l.write(11, 1, "b", "a")
	l.save(t)
	steps, err := readTrace(root)
	if err != nil {
		t.Fatal(err)
	}
	type want struct {
		cmd, agent    string
		reads, writes []string
	}
	wants := []want{
		{"sh R/04_gof.R", "", []string{"R/04_gof.R", "models/run1.lst"}, []string{"figures/gof.txt"}},
		{"sh R/02_qc.R", "assistant", []string{"R/02_qc.R"}, []string{"figures/qc.csv"}},
		{"sh R/05.R", "helper", []string{"figures/gof.txt"}, []string{"report.html"}},
		{"cat a > b", "", []string{"a"}, []string{"b"}},
	}
	if len(steps) != len(wants) {
		t.Fatalf("%d steps, want %d: %+v", len(steps), len(wants), steps)
	}
	paths := func(fs []traceFile) []string {
		var out []string
		for _, f := range fs {
			out = append(out, f.Path)
		}
		return out
	}
	for i, w := range wants {
		s := steps[i]
		if s.Command != w.cmd || s.Agent != w.agent || strings.Join(paths(s.Reads), ",") != strings.Join(w.reads, ",") ||
			strings.Join(paths(s.Writes), ",") != strings.Join(w.writes, ",") {
			t.Errorf("step %d: %q agent %q reads %v writes %v, want %+v", i, s.Command, s.Agent, paths(s.Reads), paths(s.Writes), w)
		}
	}
	if steps[0].Reads[0].Hash != "sha256:"+hexSum("gof") {
		t.Errorf("a read's hash: %s", steps[0].Reads[0].Hash)
	}
	if stepKey(steps[0]) != "R/04_gof.R" || stepKey(steps[3]) != "a" {
		t.Errorf("keys %q %q", stepKey(steps[0]), stepKey(steps[3]))
	}
}

// checkInRepo: QC published (pk.csv, R/02_qc.R -> figures/qc.csv); then, traced and not published, gof
// (R/04_gof.R, figures/qc.csv -> figures/gof.txt) and report (R/05_report.R, figures/gof.txt -> report.html).
func checkInRepo(t *testing.T) (r *testrepo.Repo, qc string) {
	t.Helper()
	r = testrepo.New(t)
	r.Use(t)
	t.Chdir(r.Root)
	raw := r.Config(t).Raw
	raw.Claims.AllowedTemplates = append(raw.Claims.AllowedTemplates, "describes", "rationale")
	r.WriteConfig(t, raw)
	files := map[string]string{"data/raw/pk.csv": "id,dv\n1,5\n", "R/02_qc.R": "qc\n", "figures/qc.csv": "rows,1\n"}
	for p, b := range files {
		r.Write(t, p, b)
	}
	r.Git(t, "add", "-A")
	r.Git(t, "-c", "user.name=user-a", "-c", "user.email=user-a@example.invalid", "commit", "-q", "-m", "the project")
	res, err := cockpit.New(cockpit.Start{}).Publish(context.Background(), cockpit.PublishRequest{
		Inputs: []string{"data/raw/pk.csv", "R/02_qc.R"}, Outputs: []string{"figures/qc.csv"}, Cmd: "sh R/02_qc.R"})
	if err != nil {
		t.Fatal(err)
	}
	r.Write(t, "R/04_gof.R", "gof\n")
	r.Write(t, "figures/gof.txt", "gof of qc\n")
	r.Write(t, "R/05_report.R", "report\n")
	r.Write(t, "report.html", "<p>report</p>\n")
	l := &traceLog{root: r.Root}
	l.add(100, 1, "exec", "q", r.Root, "sh -c 'sh R/04_gof.R'")
	l.read(100, 1, "R/04_gof.R", "gof\n")
	l.read(100, 1, "figures/qc.csv", "rows,1\n")
	l.write(100, 1, "figures/gof.txt", "gof of qc\n")
	l.add(200, 1, "exec", "q", r.Root, "sh -c 'sh R/05_report.R'")
	l.read(200, 1, "R/05_report.R", "report\n")
	l.read(200, 1, "figures/gof.txt", "gof of qc\n")
	l.write(200, 1, "report.html", "<p>report</p>\n")
	l.save(t)
	return r, res.FotonID
}

func checkInJSON(t *testing.T, file string) checkInAnswer {
	t.Helper()
	var a checkInAnswer
	out := capture(t, func() error { return cmdCheckIn(context.Background(), []string{file, "--json"}) })
	if err := json.Unmarshal([]byte(out), &a); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	return a
}

// T20: check-in --json lists the two unpublished steps with their files, QC as checked in, and another changed
// file as not part of it, and writes nothing; with descriptions it publishes one step each, its description in
// its commits, and afterwards they show as checked in, with QC.
func TestCheckInListsThenPublishesTheNewSteps(t *testing.T) {
	r, qc := checkInRepo(t)
	r.Write(t, "other.txt", "x\n")
	head := r.HeadSHA(t)
	a := checkInJSON(t, "report.html")
	if len(a.New) != 2 || a.New[0].Command != "sh R/04_gof.R" || a.New[1].Command != "sh R/05_report.R" {
		t.Fatalf("new: %+v", a.New)
	}
	if len(a.New[1].Inputs) != 2 || a.New[1].Inputs[1].From != a.New[0].ID || a.New[0].Inputs[1].From != qc {
		t.Errorf("where the inputs came from: %+v / %+v", a.New[0].Inputs, a.New[1].Inputs)
	}
	if len(a.CheckedIn) != 1 || a.CheckedIn[0].ID != qc || a.CheckedIn[0].Path != "figures/qc.csv" {
		t.Errorf("checked in: %+v, want QC %s", a.CheckedIn, short(qc))
	}
	if strings.Join(a.NotPart, ",") != "other.txt" {
		t.Errorf("not part: %v", a.NotPart)
	}
	if r.HeadSHA(t) != head {
		t.Fatal("check-in --json wrote a commit")
	}
	os.Remove(filepath.Join(r.Root, "other.txt"))
	capture(t, func() error {
		return cmdCheckIn(context.Background(), []string{"report.html", "--describe", "R/04_gof.R=goodness of fit", "--describe", "report.html=the report"})
	})
	log := r.Git(t, "log", "--format=%B", head+"..HEAD")
	if n := strings.Count(log, "files: "); n != 2 {
		t.Errorf("%d step commits, want 2:\n%s", n, log)
	}
	if !strings.Contains(log, "goodness of fit · checked in by "+testrepo.SessionID) || !strings.Contains(log, "the report") {
		t.Errorf("the descriptions and who checked in are not in the commits:\n%s", log)
	}
	after := checkInJSON(t, "report.html")
	if len(after.New) != 0 || len(after.CheckedIn) != 3 {
		t.Errorf("after the check-in: new %+v, checked in %+v", after.New, after.CheckedIn)
	}
	if st := r.Git(t, "status", "--porcelain"); strings.TrimSpace(st) != "" {
		t.Errorf("the folder changed beyond the commits:\n%s", st)
	}
}

// A step whose files changed since it ran is not checked in; nothing is written.
func TestCheckInRefusesARunWhoseFilesChangedSince(t *testing.T) {
	r, _ := checkInRepo(t)
	r.Write(t, "R/04_gof.R", "gof, edited\n")
	head := r.HeadSHA(t)
	err := cmdCheckIn(context.Background(), []string{"report.html"})
	if err == nil || !strings.Contains(err.Error(), "R/04_gof.R changed since this run") {
		t.Fatalf("got %v", err)
	}
	if r.HeadSHA(t) != head {
		t.Error("a refused check-in wrote a commit")
	}
}

// T21: a draft (note --draft) is stored marked as drafted and signs nothing; check-in refuses it as unreviewed
// until --confirm-drafts, then signs it with the person's key and drops the draft.
func TestADraftIsUnreviewedUntilConfirmed(t *testing.T) {
	r, _ := checkInRepo(t)
	t.Setenv("KTON_AGENT", "assistant")
	head := r.HeadSHA(t)
	var d noteDraftAnswer
	out := capture(t, func() error {
		return cmdNote(context.Background(), []string{"R/04_gof.R", "--draft", "--description", "gof, drafted", "--json"})
	})
	if err := json.Unmarshal([]byte(out), &d); err != nil || !d.Drafted || d.By != "assistant" || d.Command != "sh R/04_gof.R" {
		t.Fatalf("draft answer %s (%v)", out, err)
	}
	if r.HeadSHA(t) != head || strings.TrimSpace(r.Git(t, "status", "--porcelain", "--", ".kton")) != "" {
		t.Fatal("a draft wrote something shared")
	}
	a := checkInJSON(t, "report.html")
	if a.New[0].Description != "gof, drafted" || !strings.HasPrefix(a.New[0].Drafted, "drafted by assistant") || a.New[0].Waiting != "waiting for "+testrepo.SessionID {
		t.Errorf("the plan shows the draft as %+v", a.New[0])
	}
	err := cmdCheckIn(context.Background(), []string{"report.html", "--describe", "R/05_report.R=the report"})
	if err == nil || !strings.Contains(err.Error(), "unreviewed") || !strings.Contains(err.Error(), "R/04_gof.R") {
		t.Fatalf("got %v", err)
	}
	if r.HeadSHA(t) != head {
		t.Fatal("a refused check-in wrote a commit")
	}
	capture(t, func() error {
		return cmdCheckIn(context.Background(), []string{"report.html", "--confirm-drafts", "--describe", "R/05_report.R=the report"})
	})
	if log := r.Git(t, "log", "--format=%B", head+"..HEAD"); !strings.Contains(log, "gof, drafted") {
		t.Errorf("the confirmed draft is not signed:\n%s", log)
	}
	if _, left := openDrafts(r.Root).Get(a.New[0].ID); left {
		t.Error("the draft is still there after it was signed")
	}
}

// T27: an input the repository ignores is known by its hash and never committed.
func TestCheckInNeverCommitsAnIgnoredInput(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	t.Chdir(r.Root)
	r.Write(t, ".gitignore", "data/raw/\n")
	r.Write(t, "count.sh", "wc -l data/raw/x.csv > n.txt\n")
	r.Git(t, "add", ".gitignore", "count.sh")
	r.Git(t, "-c", "user.name=user-a", "-c", "user.email=user-a@example.invalid", "commit", "-q", "-m", "count")
	r.Write(t, "data/raw/x.csv", "a,b\n")
	r.Write(t, "n.txt", "1 data/raw/x.csv\n")
	l := &traceLog{root: r.Root}
	l.add(7, 1, "exec", "q", r.Root, "sh -c 'sh count.sh'")
	l.read(7, 1, "count.sh", "wc -l data/raw/x.csv > n.txt\n")
	l.read(8, 7, "data/raw/x.csv", "a,b\n")
	l.write(7, 1, "n.txt", "1 data/raw/x.csv\n")
	l.save(t)
	a := checkInJSON(t, "n.txt")
	if len(a.New) != 1 || len(a.New[0].Inputs) != 2 || !a.New[0].Inputs[1].NotCommitted || a.New[0].Inputs[1].Hash != "sha256:"+hexSum("a,b\n") {
		t.Fatalf("plan: %+v", a.New)
	}
	capture(t, func() error { return cmdCheckIn(context.Background(), []string{"n.txt"}) })
	if files := strings.Join(r.TrackedFiles(t), "\n"); strings.Contains(files, "x.csv") || !strings.Contains(files, "n.txt") {
		t.Errorf("tracked after check-in:\n%s", files)
	}
}

// T27: record off stops the folder's recording with PAUSED beside its trace and changes no shared file; record on
// takes it back.
func TestRecordOffPausesTheFolderAndChangesNothingShared(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	t.Chdir(r.Root)
	out := capture(t, func() error { return cmdRecord(context.Background(), []string{"off"}) })
	if !strings.HasPrefix(out, "recording off in this folder") || !recordingOff(r.Root) {
		t.Fatalf("said %q, off %v", out, recordingOff(r.Root))
	}
	if st := strings.TrimSpace(r.Git(t, "status", "--porcelain")); st != "" {
		t.Errorf("record off changed the folder:\n%s", st)
	}
	stand := filepath.Join(t.TempDir(), "cockpit")
	if err := os.WriteFile(stand, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	was := cockpitBinary
	cockpitBinary = func() (string, error) { return stand, nil }
	t.Cleanup(func() { cockpitBinary = was })
	out = capture(t, func() error { return cmdRecord(context.Background(), []string{"on"}) })
	if recordingOff(r.Root) || !strings.Contains(out, "recording here again") {
		t.Errorf("record on: said %q, still off %v", out, recordingOff(r.Root))
	}
}

// T31: a step an assistant's session ran is agent of the person and waiting for them; its commits name the agent.
func TestAnAgentsStepIsMarkedAndItsCommitNamesTheAgent(t *testing.T) {
	r, _ := checkInRepo(t)
	l := &traceLog{root: r.Root, ts: 1_000_000}
	l.add(300, 1, "exec", "q", r.Root, "sh -c 'sh R/04_gof.R'")
	l.add(301, 300, "exec", "q", r.Root, "sh R/04_gof.R")
	l.add(301, 300, "agent", "-", "assistant", "")
	l.read(301, 300, "R/04_gof.R", "gof\n")
	l.read(301, 300, "figures/qc.csv", "rows,1\n")
	l.write(301, 300, "figures/gof.txt", "gof of qc\n")
	if err := os.WriteFile(filepath.Join(traceDir(r.Root), "trace-2.tsv"), []byte("#ktontrace v3\thash="+r.Root+"\n"+strings.Join(l.lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	a := checkInJSON(t, "figures/gof.txt")
	who := testrepo.SessionID
	if len(a.New) != 1 || a.New[0].Agent != "agent of "+who+" (assistant)" || a.New[0].Waiting != "waiting for "+who {
		t.Fatalf("plan: %+v", a.New)
	}
	n := a.New[0]
	if h := heading(n, "", who); h != "sh R/04_gof.R · run by assistant for "+who+", checked in by "+who {
		t.Errorf("heading %q", h)
	}
}

// The heading keeps who checked in whole and cuts the description.
func TestHeadingCutsTheWordsNotTheName(t *testing.T) {
	h := heading(newStep{Command: "sh x.R"}, strings.Repeat("long words ", 20), "user-a")
	if !strings.HasSuffix(h, " · checked in by user-a") || len([]rune(h)) > 72 || !strings.Contains(h, "…") {
		t.Errorf("heading %q (%d)", h, len([]rune(h)))
	}
}

// A recorded run whose output a published step of another command already holds as it is now (a `cockpit
// improve` call publishes itself) is no new step: check-in shows it as checked in and does not publish the run a
// second time. The same command's published bytes are a rerun: it stays new.
func TestCheckInTakesARunPublishedElsewhereAsCheckedIn(t *testing.T) {
	r, _ := checkInRepo(t)
	r.Git(t, "add", "-A")
	r.Git(t, "-c", "user.name=user-a", "-c", "user.email=user-a@example.invalid", "commit", "-q", "-m", "the run")
	pub := func(cmd string) string {
		res, err := cockpit.New(cockpit.Start{}).Publish(context.Background(), cockpit.PublishRequest{
			Inputs: []string{"R/04_gof.R", "figures/qc.csv"}, Outputs: []string{"figures/gof.txt"}, Cmd: cmd})
		if err != nil {
			t.Fatal(err)
		}
		return res.FotonID
	}
	pub("sh R/04_gof.R")
	if a := checkInJSON(t, "figures/gof.txt"); len(a.New) != 1 {
		t.Fatalf("the same command published: new %+v, want the rerun as new", a.New)
	}
	id := pub("cockpit improve run R/04_gof.R")
	a := checkInJSON(t, "figures/gof.txt")
	if len(a.New) != 0 || len(a.CheckedIn) == 0 || !strings.Contains(fmt.Sprint(a.CheckedIn), id) {
		t.Fatalf("new %+v, checked in %+v; want the published %s", a.New, a.CheckedIn, short(id))
	}
	a = checkInJSON(t, "report.html")
	if len(a.New) != 1 || a.New[0].Command != "sh R/05_report.R" {
		t.Fatalf("report: new %+v", a.New)
	}
}
