package watch

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
)

// The whole point of a draft: what the viewer proposes is accepted by `cockpit publish` typed
// by hand, in a real participant repo. Documenting an observation is the manual verb, nothing
// else.
func TestDraft_IsAcceptedByCockpitPublishAtTheCommandLine(t *testing.T) {
	r := testrepo.New(t)
	r.Write(t, "data/in.csv", "id,x\n1,2\n")
	r.Write(t, "data/out.csv", "id,x,y\n1,2,3\n")
	root, _ := filepath.EvalSymlinks(r.Root)

	l := (&logb{}).
		ev(100, "ENV", "-", "/usr/lib/R", "project="+root).
		ev(100, "SOURCE", "-", root+"/step.R", "").
		ev(100, "open", "r", root+"/data/in.csv", "sha256=in").
		ev(100, "open", "r", "/elsewhere/cov.csv", "sha256=cov").
		ev(100, "open", "w", root+"/data/out.csv", "new=1").
		ev(100, "closew", "w", root+"/data/out.csv", "sha256=out").
		task(1, "ok", `source("step.R")`)
	s := sess(t, l, nil)
	d := MakeDraft(s, task(t, s, "1"))

	if d.Repo != root || d.Cmd != "Rscript step.R" {
		t.Fatalf("draft %+v", d)
	}
	req := map[string]any{"cmd": d.Cmd}
	var ins, outs []string
	for _, f := range d.Inputs {
		if f.Use {
			ins = append(ins, f.Path)
		} else if !strings.Contains(f.Note, "not in the repo") {
			t.Fatalf("only outside files may be left out: %+v", f)
		}
	}
	for _, f := range d.Outputs {
		if f.Use {
			outs = append(outs, f.Path)
		}
	}
	if strings.Join(ins, ",") != "data/in.csv" || strings.Join(outs, ",") != "data/out.csv" {
		t.Fatalf("inputs %v outputs %v", ins, outs)
	}
	req["inputs"], req["outputs"] = ins, outs
	b, _ := json.Marshal(req)
	out, code := r.Cockpit(t, "publish", string(b))
	if code != 0 || !strings.Contains(out, "sha256:") {
		t.Fatalf("cockpit publish %s exited %d:\n%s", b, code, out)
	}
}

func TestChecker_SameChangedGoneAndDraftDeselects(t *testing.T) {
	dir := t.TempDir()
	same, changed := filepath.Join(dir, "a.csv"), filepath.Join(dir, "b.csv")
	writeFile(t, same, "a")
	writeFile(t, changed, "b-new")
	c := NewChecker()
	ta := c.Annotate([]*Task{{
		Inputs:  []*Input{{Path: same, SHA256: sha("a"), Class: ClassProject}, {Path: changed, SHA256: sha("b-old"), Class: ClassProject}},
		Outputs: []*Output{{Path: filepath.Join(dir, "gone.csv"), SHA256: sha("x"), Class: ClassProject}},
	}})[0]
	if ta.Inputs[0].Now != NowSame || ta.Inputs[1].Now != NowChanged || ta.Outputs[0].Now != NowGone {
		t.Fatalf("now: %s %s %s", ta.Inputs[0].Now, ta.Inputs[1].Now, ta.Outputs[0].Now)
	}
	s := NewSession("x", "", &Classifier{Project: dir})
	d := MakeDraft(s, ta)
	if !d.Inputs[0].Use || d.Inputs[1].Use || d.Outputs[0].Use {
		t.Fatalf("only the unchanged file may be preselected: %+v %+v", d.Inputs, d.Outputs)
	}
}

func writeFile(t *testing.T, p, s string) {
	t.Helper()
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

func sha(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

// A shell script, no R and so no markers: the session is one "tail" task. Its redirect
// (`awk … > out.csv`) is opened by the shell and inherited by awk; that file is the output, not
// the session's console. The draft names the script as the command, and cockpit publish takes it.
func TestDraft_AShellScriptWithoutMarkersIsPublishedWithItsOutput(t *testing.T) {
	r := testrepo.New(t)
	r.Write(t, "means.sh", "#!/bin/sh\nawk -F, 'NR>1{s+=$2;n++} END{print \"mean,\" s/n}' data/pk.csv > out.csv\n")
	r.Write(t, "data/pk.csv", "id,v\n1,2\n2,4\n")
	r.Write(t, "out.csv", "mean,3\n")
	root, _ := filepath.EvalSymlinks(r.Root)

	l := (&logb{}).
		ev(100, "exec", "-", root, "/bin/sh ./means.sh").
		ev(100, "open", "r", root+"/means.sh", "sha256=sh").
		ev(100, "open", "w", root+"/out.csv", "new=1").
		ev(100, "closew", "w", root+"/out.csv", "sha256="+EmptySHA256).
		ev(101, "exec", "-", root, "awk -F, NR>1{s+=$2;n++} data/pk.csv").
		ev(101, "inherit", "w", root+"/out.csv", "").
		ev(101, "open", "r", root+"/data/pk.csv", "sha256=pk").
		ev(101, "closew", "w", root+"/out.csv", "sha256=out")
	s := NewSession("t", "/log.tsv", &Classifier{System: DefaultSystem, Temp: DefaultTemp})
	s.Line("#ktontrace v2\thash=" + root) // the shim names the project in the header
	for _, line := range l.lines {
		s.Line(line)
	}
	s.Close("eof", l.ts+1)
	tail := task(t, s, "tail")
	if len(tail.Outputs) != 1 || tail.Outputs[0].Path != root+"/out.csv" || tail.Outputs[0].SHA256 != "out" {
		t.Fatalf("the redirect is the script's output, not its console: %+v", tail.Outputs)
	}
	d := MakeDraft(s, tail)
	if d.Cmd != "/bin/sh ./means.sh" {
		t.Fatalf("cmd %q: the command the session ran, not the placeholder", d.Cmd)
	}
	var ins, outs []string
	for _, f := range d.Inputs {
		if f.Use {
			ins = append(ins, f.Path)
		}
	}
	for _, f := range d.Outputs {
		if f.Use {
			outs = append(outs, f.Path)
		}
	}
	b, _ := json.Marshal(map[string]any{"inputs": ins, "outputs": outs, "cmd": d.Cmd})
	if out, code := r.Cockpit(t, "publish", string(b)); code != 0 || !strings.Contains(out, "sha256:") {
		t.Fatalf("cockpit publish %s exited %d:\n%s", b, code, out)
	}
}

// ADR-010: an orchestrator's qualification needs a record per nmfe call. The inner call of a
// PsN vpc is drafted on its own (its files, its command from its directory, the licence as a
// note) and cockpit publish takes it.
func TestCallDraft_OneNmfeCallIsPublishedOnItsOwn(t *testing.T) {
	r := testrepo.New(t)
	r.Write(t, "models/run6.mod", "$PROB run6\n")
	r.Write(t, "data/pk.csv", "id,dv\n1,2\n")
	r.Write(t, "models/vpc/NM_run1/psn.mod", "$PROB psn\n")
	r.Write(t, "models/vpc/NM_run1/psn.ext", "ITERATION OBJ\n0 104.561\n")
	r.Write(t, "models/vpc/vpc_results.csv", "q,v\n")
	root, _ := filepath.EvalSymlinks(r.Root)
	run1 := root + "/models/vpc/NM_run1"
	task := &Task{ID: "16", Session: "s",
		Parents: map[int]int{21: 20, 22: 21},
		Commands: []Command{
			{PID: 20, PPID: 1, Cmdline: "perl /usr/local/bin/vpc run6.mod -samples=10", Cwd: root + "/models"},
			{PID: 22, PPID: 21, Cmdline: "/bin/bash /opt/nm/run/nmfe75 psn.mod psn.lst", Cwd: run1},
		},
		Ops: []FileOp{
			{PID: 20, Op: "r", Path: root + "/models/run6.mod", SHA256: "m6"},
			{PID: 21, Op: "w", Path: run1 + "/psn.mod"},
			{PID: 21, Op: "c", Path: run1 + "/psn.mod", SHA256: "p"},
			{PID: 22, Op: "r", Path: run1 + "/psn.mod", SHA256: "p"},
			{PID: 22, Op: "r", Path: root + "/data/pk.csv", SHA256: "d"},
			{PID: 22, Op: "r", Path: "/opt/nm/license/nonmem.lic", SHA256: "lic", Outside: true},
			{PID: 22, Op: "w", Path: run1 + "/psn.ext"},
			{PID: 22, Op: "c", Path: run1 + "/psn.ext", SHA256: "e"},
			{PID: 20, Op: "w", Path: root + "/models/vpc/vpc_results.csv"},
			{PID: 20, Op: "c", Path: root + "/models/vpc/vpc_results.csv", SHA256: "v"},
		}}
	cs := CallsOf(task)
	if len(cs) != 2 || cs[1].PID != 22 {
		t.Fatalf("calls %+v", cs)
	}
	d := CallDraft(cs[1], root, nil)
	if d.Cmd != "cd models/vpc/NM_run1 && nmfe75 psn.mod psn.lst" {
		t.Fatalf("cmd %q", d.Cmd)
	}
	var ins, outs []string
	for _, f := range d.Inputs {
		ins = append(ins, f.Path)
	}
	for _, f := range d.Outputs {
		outs = append(outs, f.Path)
	}
	if strings.Join(ins, ",") != "models/vpc/NM_run1/psn.mod,data/pk.csv" || strings.Join(outs, ",") != "models/vpc/NM_run1/psn.ext" {
		t.Fatalf("inputs %v outputs %v", ins, outs)
	}
	notes := strings.Join(d.Notes, "; ")
	if !strings.Contains(notes, "nonmem.lic") || !strings.Contains(notes, "pid 20") {
		t.Fatalf("notes %q: the licence and the enclosing vpc", notes)
	}
	b, _ := json.Marshal(map[string]any{"inputs": ins, "outputs": outs, "cmd": d.Cmd})
	if out, code := r.Cockpit(t, "publish", string(b)); code != 0 || !strings.Contains(out, "sha256:") {
		t.Fatalf("cockpit publish %s exited %d:\n%s", b, code, out)
	}
}

// metworx, 11.11.: `d <- nm_join(mod)` reads the tables and writes nothing; `p <- ggplot(d)`;
// `ggsave("fig.png", p)` reads nothing itself. The figure's draft names the tables, reached
// through p and d, so its foton keeps the lineage.
func TestDraft_FilesReachedThroughObjectsAreInputs(t *testing.T) {
	dir := t.TempDir()
	in := func(name, h string) *Input {
		return &Input{Path: filepath.Join(dir, name), SHA256: sha(h), Class: ClassProject}
	}
	s := NewSession("x", dir, &Classifier{Project: dir})
	t1 := &Task{ID: "1", Inputs: []*Input{in("106.tab", "tab"), in("pk.csv", "pk")}}
	t2 := &Task{ID: "2", Inputs: []*Input{in("theme.R", "th")}, Uses: []VarUse{{Name: "d", Task: "1"}}}
	t3 := &Task{ID: "3", Uses: []VarUse{{Name: "p", Task: "2"}},
		Inputs:  []*Input{in("pk.csv", "pk")},
		Outputs: []*Output{{Path: filepath.Join(dir, "fig.png"), SHA256: sha("png"), Class: ClassProject}}}
	other := &Task{ID: "4", Inputs: []*Input{in("unrelated.csv", "u")}}
	s.Tasks = []*Task{t1, t2, t3, other}
	d := MakeDraft(s, t3)
	var got []string
	for _, f := range d.Inputs {
		got = append(got, f.Path+"|"+f.Note)
		if !f.Use {
			t.Fatalf("%s should be preselected", f.Path)
		}
	}
	want := []string{"pk.csv|", "theme.R|read by command 2 for p", "106.tab|read by command 1 for p"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("inputs %v, want %v", got, want)
	}
}

// Positron, 11.11.: R's startup files and git's own files are environment, not the step's data.
func TestClassifier_StartupAndGitFilesAreEnvironment(t *testing.T) {
	c := &Classifier{Project: "/p"}
	for p, want := range map[string]Class{
		"/p/.Renviron": ClassEnv, "/p/.Rprofile": ClassEnv, "/p/.git/info/exclude": ClassEnv,
		"/p/script/data-prep.R": ClassProject, "/p/data/Renviron.csv": ClassProject, "/p/x.git/y": ClassProject,
	} {
		if got := c.Class(p); got != want {
			t.Errorf("%s: %s, want %s", p, got, want)
		}
	}
}

// kton-theo-pmx, 11.11.: the nmfe75 wrapper runs as `/usr/bin/env bash …/nmfe75 …` and writes the
// call itself as `nmfe75 …`; the draft names the call, which the improve shim's record names too.
func TestDraftCmd_TheToolBeforeALineThatMentionsIt(t *testing.T) {
	tk := &Task{ID: "tail", Commands: []Command{
		{Cmdline: "script/run-model.sh run6"},
		{Cmdline: "/usr/bin/env bash /p/tools/nonmem/nmfe75 model/pk/run6/run6.ctl model/pk/run6/run6.lst"},
		{Cmdline: "nmfe75 model/pk/run6/run6.ctl model/pk/run6/run6.lst"},
	}}
	if got := draftCmd(tk, "/p"); got != "nmfe75 model/pk/run6/run6.ctl model/pk/run6/run6.lst" {
		t.Fatalf("cmd %q", got)
	}
	// cockpit-improve v0.2.3 is dynamic: its own start is seen, then the call it writes itself
	shim := &Task{ID: "tail", Commands: []Command{
		{Cmdline: "bash /p/tools/nonmem/nmfe75 model/pk/run1/run1.ctl model/pk/run1/run1.lst"},
		{Cmdline: "cockpit-improve-nmfe75 model/pk/run1/run1.ctl model/pk/run1/run1.lst"},
		{Cmdline: "nmfe75 model/pk/run1/run1.ctl model/pk/run1/run1.lst"},
	}}
	if got := draftCmd(shim, "/p"); got != "nmfe75 model/pk/run1/run1.ctl model/pk/run1/run1.lst" {
		t.Fatalf("shim: %q", got)
	}
	// the short form typed by the person: the wrapper is a program named nmfe75 too; the shim's
	// own line, innermost, is the call
	short := &Task{ID: "tail", Commands: []Command{
		{Cmdline: "tools/nonmem/nmfe75 model/pk/run1/run1.ctl"},
		{Cmdline: "/usr/bin/env bash tools/nonmem/nmfe75 model/pk/run1/run1.ctl"},
		{Cmdline: "cockpit-improve-nmfe75 model/pk/run1/run1.ctl"},
		{Cmdline: "nmfe75 model/pk/run1/run1.ctl model/pk/run1/run1.lst"},
	}}
	if got := draftCmd(short, "/p"); got != "nmfe75 model/pk/run1/run1.ctl model/pk/run1/run1.lst" {
		t.Fatalf("short form: %q", got)
	}
	// the short form with its process tree: the launcher execs the wrapper, which execs the shim
	tree := &Task{ID: "tail", Commands: []Command{
		{PID: 10, PPID: 1, Cmdline: "nmfe75 model/pk/run1/run1.ctl"},
		{PID: 10, PPID: 1, Cmdline: "/bin/sh /home/u/.local/bin/nmfe75 model/pk/run1/run1.ctl"},
		{PID: 10, PPID: 1, Cmdline: "/usr/bin/env bash /p/tools/nonmem/nmfe75 model/pk/run1/run1.ctl"},
		{PID: 10, PPID: 1, Cmdline: "cockpit-improve-nmfe75 model/pk/run1/run1.ctl"},
		{PID: 10, PPID: 1, Cmdline: "nmfe75 model/pk/run1/run1.ctl model/pk/run1/run1.lst"},
	}}
	if got := draftCmd(tree, "/p"); got != "nmfe75 model/pk/run1/run1.ctl model/pk/run1/run1.lst" {
		t.Fatalf("short form, exec chain: %q", got)
	}
	// a tool call that runs another program which runs a tool: the outer call stays (quarto's Rscript)
	report := &Task{ID: "tail", Commands: []Command{
		{PID: 20, PPID: 1, Cmdline: "Rscript script/render-report.R"},
		{PID: 21, PPID: 20, Cmdline: "/bin/bash /opt/quarto/bin/quarto render report/report.qmd"},
		{PID: 21, PPID: 20, Cmdline: "/opt/quarto/bin/tools/x86_64/deno run quarto.js render report/report.qmd"},
		{PID: 22, PPID: 21, Cmdline: "/usr/lib/R/bin/Rscript /opt/quarto/share/rmd/rmd.R"},
	}}
	if got := draftCmd(report, "/p"); got != "Rscript script/render-report.R" {
		t.Fatalf("report: %q", got)
	}
	// through a shell child (a wrapper that does not exec), the inner call still counts
	sub := &Task{ID: "tail", Commands: []Command{
		{PID: 30, PPID: 1, Cmdline: "nmfe75 run1.ctl"},
		{PID: 31, PPID: 30, Cmdline: "bash -c cockpit-improve-nmfe75 run1.ctl"},
		{PID: 32, PPID: 31, Cmdline: "nmfe75 run1.ctl run1.lst"},
	}}
	if got := draftCmd(sub, "/p"); got != "nmfe75 run1.ctl run1.lst" {
		t.Fatalf("through a shell: %q", got)
	}
	tk.Commands = tk.Commands[:2]
	if got := draftCmd(tk, "/p"); !strings.HasPrefix(got, "/usr/bin/env bash") {
		t.Fatalf("without the call itself, the line that mentions it: %q", got)
	}
}

// MH 11.11.: source("script/x.R") in a console is published as `Rscript script/x.R`; a script
// that uses the console's objects says it is not self-contained.
func TestDraft_SourcedScriptIsAnRscriptCall(t *testing.T) {
	dir := t.TempDir()
	s := NewSession("x", dir, &Classifier{Project: dir})
	t1 := &Task{ID: "1", Sources: []Source{{Path: filepath.Join(dir, "script/data-prep.R"), Class: ClassProject}}}
	if d := MakeDraft(s, t1); d.Cmd != "Rscript script/data-prep.R" || len(d.Notes) != 0 {
		t.Fatalf("self-contained: %q %v", d.Cmd, d.Notes)
	}
	t2 := &Task{ID: "2", Sources: []Source{{Path: filepath.Join(dir, "script/eda.R"), Class: ClassProject}},
		Uses: []VarUse{{Name: "nm", Task: "1"}}}
	d := MakeDraft(s, t2)
	if d.Cmd != "Rscript script/eda.R" || len(d.Notes) != 1 || !strings.Contains(d.Notes[0], "not self-contained") || !strings.Contains(d.Notes[0], "nm") {
		t.Fatalf("uses nm: %q %v", d.Cmd, d.Notes)
	}
}

// 11.11.: the improve shim publishes a NONMEM run with the control stream and the dataset as its
// inputs; the panel's draft of the same call must name the same, not run-model.sh (read by the
// script's bash) or the nmfe75 wrapper (read by the bash that then exec'd the shim).
func TestDraft_ToolCallNamesWhatTheToolRead(t *testing.T) {
	dir := t.TempDir()
	p := func(r string) string { return filepath.Join(dir, r) }
	in := func(r string, pid int) *Input {
		return &Input{Path: p(r), SHA256: sha(r), Class: ClassProject, PID: pid}
	}
	s := NewSession("x", dir, &Classifier{Project: dir})
	tk := &Task{ID: "tail",
		Parents: map[int]int{11: 10, 12: 11},
		Commands: []Command{
			{PID: 10, Cmdline: "bash script/run-model.sh run1", Cwd: dir},
			{PID: 11, Cmdline: "bash " + p("tools/nonmem/nmfe75") + " model/pk/run1/run1.ctl model/pk/run1/run1.lst", Cwd: dir},
			{PID: 11, Cmdline: "cockpit-improve-nmfe75 model/pk/run1/run1.ctl model/pk/run1/run1.lst", Cwd: dir},
			{PID: 11, Cmdline: "nmfe75 model/pk/run1/run1.ctl model/pk/run1/run1.lst", Cwd: dir},
			{PID: 12, Cmdline: "python3 -I -c 'read the token'", Cwd: dir},
		},
		Inputs:  []*Input{in("script/run-model.sh", 10), in("tools/nonmem/nmfe75", 11), in("data/derived/nm_data.csv", 11), in("model/pk/run1/run1.ctl", 11)},
		Outputs: []*Output{{Path: p("model/pk/run1/run1.lst"), SHA256: sha("lst"), Class: ClassProject}},
	}
	s.Tasks = []*Task{tk}
	d := MakeDraft(s, tk)
	var got []string
	for _, f := range d.Inputs {
		got = append(got, f.Path)
	}
	if d.Cmd != "nmfe75 model/pk/run1/run1.ctl model/pk/run1/run1.lst" || strings.Join(got, ",") != "data/derived/nm_data.csv,model/pk/run1/run1.ctl" {
		t.Fatalf("cmd %q inputs %v", d.Cmd, got)
	}
}

func TestInKtonDir(t *testing.T) {
	for p, want := range map[string]bool{".kton/derivations.json": true, ".kton": true, ".kton/keys/self/MH.pub": true,
		"script/model-table.R": false, ".ktonx/a": false, "data/.kton/x": false} {
		if got := inKtonDir(p); got != want {
			t.Errorf("inKtonDir(%q) = %v, want %v", p, got, want)
		}
	}
}

// now says which file keeps a step from being signed. A file that was never to be signed (a work file of the tool, a
// file outside the repository) has none, also when it is gone: a run that cleans up behind it stays publishable.
func TestDraft_NowNamesOnlyFilesTheRecordNeeds(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "106.tab"), "other")
	s := NewSession("x", dir, &Classifier{Project: dir})
	t1 := &Task{ID: "1", Inputs: []*Input{{Path: filepath.Join(dir, "106.tab"), SHA256: sha("tab"), Class: ClassProject}}}
	t2 := &Task{ID: "2", Uses: []VarUse{{Name: "d", Task: "1"}},
		Inputs: []*Input{{Path: filepath.Join(dir, "FCON"), SHA256: sha("f"), Class: ClassProject, Rewritten: true},
			{Path: filepath.Join(t.TempDir(), "lib.R"), SHA256: sha("l"), Class: ClassProject}},
		Outputs: []*Output{{Path: filepath.Join(dir, "fig.png"), SHA256: sha("png"), Class: ClassProject}}}
	s.Tasks = []*Task{t1, t2}
	c := NewChecker()
	d := MakeDraft(s, c.Annotate([]*Task{t2})[0])
	d.compare(c)
	got := map[string]string{}
	for _, f := range append(d.Inputs, d.Outputs...) {
		if f.Use {
			t.Errorf("%s is not as the step met it, and used", f.Path)
		}
		got[filepath.Base(f.Path)] = f.Now + "|" + f.Note
	}
	for p, want := range map[string]string{"FCON": "|a work file of the tool", "lib.R": "|not in the repo", "106.tab": "changed|changed since", "fig.png": "gone|no longer there"} {
		if !strings.HasPrefix(got[p], want) {
			t.Errorf("%s: %q, want %q", p, got[p], want)
		}
	}
}

// A correction saved while the input was as read does not bring it back after it changed.
func TestAPI_ACorrectionDoesNotBringBackAChangedFile(t *testing.T) {
	repo, dir, store := editsRepo(t), t.TempDir(), t.TempDir()
	pk, rep := filepath.Join(repo, "data", "pk.csv"), filepath.Join(repo, "report.html")
	b := (&logb{}).ev(100, "ENV", "-", "/usr/lib/R", "project="+repo).
		ev(100, "open", "r", pk, "sha256="+sha("id,conc\n1,2\n")).
		ev(100, "open", "w", rep, "new=1").
		ev(100, "closew", "w", rep, "sha256="+sha("<p>report</p>")).
		task(1, "ok", "render")
	writeFile(t, filepath.Join(dir, "s1.tsv"), "#ktontrace v1\thash="+repo+"\n"+strings.Join(b.lines, "\n")+"\n")
	sv := &Service{Dir: dir, Store: store, Idle: time.Hour, NewClassifier: func() *Classifier { return &Classifier{} }}
	sv.Edits = OpenEdits(filepath.Join(store, "edits"))
	sv.Poll(time.Now())
	h := sv.Handler()
	draft := func() (d Draft) {
		t.Helper()
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", "/api/draft?session=s1&task=1", nil))
		if err := json.Unmarshal(w.Body.Bytes(), &d); err != nil || len(d.Inputs) != 1 {
			t.Fatalf("%v %s", err, w.Body)
		}
		return d
	}
	ins, outs, cmd := []string{"data/pk.csv"}, []string{"report.html"}, "quarto render"
	if err := sv.Edits.PutStep("s1/1", StepEdit{Inputs: &ins, Outputs: &outs, Cmd: &cmd}); err != nil {
		t.Fatal(err)
	}
	if d := draft(); !d.Edited || !d.Inputs[0].Use || d.Inputs[0].Now != "" {
		t.Errorf("as read: %+v", d)
	}
	writeFile(t, pk, "id,conc\n1,2\n3,4\n")
	if err := os.Remove(rep); err != nil {
		t.Fatal(err)
	}
	if d := draft(); !d.Edited || d.Inputs[0].Use || d.Inputs[0].Now != NowChanged || d.Outputs[0].Use || d.Outputs[0].Now != NowGone {
		t.Errorf("changed since: %+v", d)
	}
	// without a correction, a file the step read through an object of an earlier command is compared too
	if err := sv.Edits.PutStep("s1/1", StepEdit{}); err != nil {
		t.Fatal(err)
	}
	writeFile(t, pk, "id,conc\n1,2\n")
	derived := filepath.Join(repo, "data", "derived.csv")
	sv.With("s1", func(s *Session) {
		s.Tasks[0].Uses = []VarUse{{Name: "d", Task: "0"}}
		s.Tasks = append(s.Tasks, &Task{ID: "0", Inputs: []*Input{{Path: derived, SHA256: sha("old"), Class: ClassProject}}})
	})
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/api/draft?session=s1&task=1", nil))
	var d Draft
	if err := json.Unmarshal(w.Body.Bytes(), &d); err != nil || d.Edited || len(d.Inputs) != 2 || !d.Inputs[0].Use || d.Inputs[1].Use || d.Inputs[1].Now != NowChanged {
		t.Errorf("through an object: %v %s", err, w.Body)
	}
}
