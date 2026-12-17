package recordermod

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"

	_ "github.com/kton-protocol/kton-cockpit/cockpit/executor/host" // as the cockpit binary links it (cockpit/defaults)
)

var (
	builtOnce sync.Once
	built     string
	buildErr  error
	builtDir  string // the package run's: removed by TestMain, not by the first test that built it
)

func TestMain(m *testing.M) {
	// no test reads the shared trace folder of the machine it runs on (trace.go); one that wants it sets its own
	cache, err := os.MkdirTemp("", "recordermod-cache-")
	if err != nil {
		panic(err)
	}
	traceCache = func() (string, error) { return cache, nil }
	os.Unsetenv("KTON_TRACE_LOG")
	// no test asks the machine's ktonwatch or reads the shim's folder list of the shell it runs in
	os.Unsetenv("KTON_TRACE_HASH")
	os.Setenv("KTON_WATCH", "http://127.0.0.1:1")
	code := m.Run()
	os.RemoveAll(cache)
	if builtDir != "" {
		os.RemoveAll(builtDir)
	}
	os.Exit(code)
}

// theCockpit is the recorder preset's cockpit binary (ADR-033), built once: --sign runs its own `cockpit run`.
func theCockpit(t *testing.T) string {
	t.Helper()
	builtOnce.Do(func() {
		dir, err := filepath.Abs(filepath.Join("..", "presets", "recorder", "cockpit"))
		if err != nil {
			buildErr = err
			return
		}
		if builtDir, err = os.MkdirTemp("", "recordermod-cockpit-"); err != nil {
			buildErr = err
			return
		}
		built = filepath.Join(builtDir, "cockpit")
		out, err := exec.Command("go", "build", "-o", built, dir).CombinedOutput()
		if err != nil {
			buildErr = err
			built = string(out)
		}
	})
	if buildErr != nil {
		t.Fatalf("go build cockpit: %v\n%s", buildErr, built)
	}
	return built
}

// --sign: each step with the same bytes is rerun as a run folder by the configured executor (here the host
// executor) and the reproduces claim is said; the answer line counts them.
func TestReproduceSignSignsWhatReproducesInARunFolder(t *testing.T) {
	bin := theCockpit(t)
	r, derive, fit, _ := reproRepo(t)
	raw := r.Config(t).Raw
	raw.Execution.Executor = "host"
	raw.Execution.Options = json.RawMessage(`{"name":"test-host"}`)
	raw.Execution.Network = true // the host executor cannot keep a command off the network
	raw.Runs.Dir = "runs"        // where run folders go: the reruns follow it
	r.WriteConfig(t, raw)
	was := cockpitBinary
	cockpitBinary = func() (string, error) { return bin, nil }
	t.Cleanup(func() { cockpitBinary = was })
	a := reproJSON(t, fit, "--sign")
	for _, s := range a.Steps {
		if s.Sign == nil || !s.Sign.Signed || s.Sign.Claim == "" || !strings.HasPrefix(s.Sign.RunFolder, "runs/reproduce-") {
			t.Errorf("%s (%s): %+v, want signed with a claim, in a run folder", short(s.ID), s.Cmd, s.Sign)
		}
	}
	if len(a.Steps) != 2 || a.Steps[0].ID != derive || !strings.HasSuffix(a.Answer, "· 2 signed") {
		t.Errorf("answer %q, steps %d", a.Answer, len(a.Steps))
	}
}

// --sign with nothing configured to run refuses before anything runs.
func TestReproduceSignRefusesWithoutAnExecutor(t *testing.T) {
	_, _, fit, _ := reproRepo(t)
	err := cmdReproduce(context.Background(), []string{fit, "--sign"})
	if err == nil || !strings.Contains(err.Error(), "cockpit pin <image>") || !strings.Contains(err.Error(), "nothing was run") {
		t.Errorf("--sign without an executor: %v", err)
	}
}

// Text from the core or a record is printed without control or bidi characters.
func TestCleanDropsControlAndBidi(t *testing.T) {
	if got := clean("a\x1b[31mb‮c\td"); got != "a[31mbc d" {
		t.Errorf("clean = %q", got)
	}
}

// A step with the same bytes here that differs where the run folder runs is not signed, and says so: here and
// there disagree (ui-design 14.12.). The host executor passes only PATH, HOME, LANG and TMPDIR, so a step that
// writes a variable of this process reproduces here and differs there.
func TestReproduceSignSaysWhenTheRunFolderDiffers(t *testing.T) {
	bin := theCockpit(t)
	t.Setenv("KTON_REPRO_MARK", "here")
	r, _, _, step := reproRepo(t)
	raw := r.Config(t).Raw
	raw.Execution.Executor = "host"
	raw.Execution.Options = json.RawMessage(`{"name":"test-host"}`)
	raw.Execution.Network = true
	r.WriteConfig(t, raw)
	r.Write(t, "R/mark.sh", "mkdir -p out && echo ${KTON_REPRO_MARK:-none} > out/mark.txt\n")
	mark := step("sh R/mark.sh", []string{"R/mark.sh"}, []string{"out/mark.txt"})
	was := cockpitBinary
	cockpitBinary = func() (string, error) { return bin, nil }
	t.Cleanup(func() { cockpitBinary = was })
	a := reproJSON(t, mark, "--sign")
	s := a.Steps[len(a.Steps)-1]
	if s.Result != "same" || s.Sign == nil || s.Sign.Signed || !strings.HasPrefix(s.Sign.Why, "differs in the host executor") {
		t.Fatalf("the mark step: %s %+v, want same here and not signed: differs in the host executor", s.Result, s.Sign)
	}
	if s.Sign.Why != "differs in the host executor: out/mark.txt" {
		t.Errorf("the reason names the output that differs there: %q", s.Sign.Why)
	}
	if !strings.Contains(a.Answer, "· 0 signed (1 not: differs in the host executor)") {
		t.Errorf("answer %q", a.Answer)
	}
}

// kton-review #641: a claim the core filled but say could not store is not signed, and says why.
func TestReview641AClaimNotSaidIsNotSigned(t *testing.T) {
	bin := theCockpit(t)
	r, _, fit, _ := reproRepo(t)
	raw := r.Config(t).Raw
	raw.Execution.Executor = "host"
	raw.Execution.Options = json.RawMessage(`{"name":"test-host"}`)
	raw.Execution.Network = true
	r.WriteConfig(t, raw)
	// the run folder's publish commits; the claim's commit ("claim: …") is refused
	hook := filepath.Join(r.Root, ".git", "hooks", "commit-msg")
	if err := os.WriteFile(hook, []byte("#!/bin/sh\ncase \"$(head -n1 \"$1\")\" in claim:*) echo no claims >&2; exit 1;; esac\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	was := cockpitBinary
	cockpitBinary = func() (string, error) { return bin, nil }
	t.Cleanup(func() { cockpitBinary = was })
	a := reproJSON(t, fit, "--sign")
	for _, s := range a.Steps {
		if s.Sign == nil || s.Sign.Signed || !strings.HasPrefix(s.Sign.Why, "the claim was not said") {
			t.Errorf("%s (%s): %+v, want not signed: the claim was not said", short(s.ID), s.Cmd, s.Sign)
		}
	}
}

// kton-review #641 asserted that --sign tries only the steps that gave the same bytes here, and left a step that
// differs here untried. MH 15.12. (T37, ADR-037 section 4) turns that round, deliberately: a reproduction that
// differs is signed too. The step that differs here is rerun as a run folder; in a project that does not admit
// steps@1's differs it is not signed and says that it differs there, and nothing is committed for it.
func TestReview641AStepThatDiffersHereIsTriedNow(t *testing.T) {
	r, s, _ := differingMark(t, false)
	if s.Result != "differs" || s.Sign == nil || s.Sign.Signed || s.Sign.Why != "differs in the host executor: out/mark.txt" {
		t.Errorf("the mark step: %s %+v, want differs here, tried, not signed: differs in the host executor: out/mark.txt", s.Result, s.Sign)
	}
	if log := r.Git(t, "log", "-1", "--format=%s"); strings.Contains(log, "claim:") {
		t.Errorf("a claim was committed without the differs template: %s", log)
	}
}

// T37: with steps@1's differs admitted (record on adds it), a step whose rerun gives other bytes is signed as
// differs: the claim names the reproducing run folder's record and the differing output, the commit names the
// reproduction, the answer line counts it; the story shows it in its JSON and its text, by the signer.
func TestReproduceSignSignsADifferingStepAsDiffers(t *testing.T) {
	r, s, a := differingMark(t, true)
	if s.Result != "differs" || s.Sign == nil || !s.Sign.Signed || s.Sign.Claim == "" || strings.Join(s.Sign.Differs, ",") != "out/mark.txt" {
		t.Fatalf("the mark step: %s %+v, want signed as differs naming out/mark.txt", s.Result, s.Sign)
	}
	if !strings.Contains(a.Answer, "signed, 1 of them as differs") {
		t.Errorf("answer %q", a.Answer)
	}
	if log := r.Git(t, "log", "-1", "--format=%s"); !strings.HasPrefix(log, "claim: differs on "+s.ID) || !strings.Contains(log, "out/mark.txt") {
		t.Errorf("the last commit: %s", log)
	}
	var st story
	out := capture(t, func() error { return cmdStory(context.Background(), []string{"--json", "out/mark.txt"}) })
	if err := json.Unmarshal([]byte(out), &st); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	var rep *Reproduction
	for i := range st.Steps {
		if st.Steps[i].ID == s.ID {
			for j := range st.Steps[i].Reproductions {
				if st.Steps[i].Reproductions[j].Claim == s.Sign.Claim {
					rep = &st.Steps[i].Reproductions[j]
				}
			}
		}
	}
	if rep == nil || rep.Result != "differs" || strings.Join(rep.Differs, ",") != "out/mark.txt" || !strings.HasPrefix(rep.Record, "sha256:") ||
		rep.Record == s.ID || rep.When.IsZero() {
		t.Fatalf("the story's reproduction of the mark step: %+v in %s", rep, out)
	}
	text := capture(t, func() error { return cmdStory(context.Background(), []string{"out/mark.txt"}) })
	if !strings.Contains(text, " · differs (out/mark.txt)  (signed)") || !strings.Contains(text, "reproduced "+rep.When.Local().Format("02.01.")) {
		t.Errorf("story text:\n%s", text)
	}
}

// differingMark publishes a step that writes a variable of this process, reruns it here with another value (it
// differs here) and reproduces it with --sign on the host executor, which does not pass the variable (it differs
// there too); withDiffers runs record on first, which admits steps@1's differs. The mark step's outcome.
func differingMark(t *testing.T, withDiffers bool) (*testrepo.Repo, reproStep, reproAnswer) {
	t.Helper()
	bin := theCockpit(t)
	t.Setenv("KTON_REPRO_MARK", "then")
	r, _, _, step := reproRepo(t)
	raw := r.Config(t).Raw
	raw.Execution.Executor = "host"
	raw.Execution.Options = json.RawMessage(`{"name":"test-host"}`)
	raw.Execution.Network = true
	r.WriteConfig(t, raw)
	was := cockpitBinary
	cockpitBinary = func() (string, error) { return bin, nil }
	t.Cleanup(func() { cockpitBinary = was })
	if withDiffers {
		capture(t, func() error { return cmdRecord(context.Background(), []string{"on"}) })
		r.Git(t, "add", ".kton")
		r.Git(t, "-c", "user.name=user-a", "-c", "user.email=user-a@example.invalid", "commit", "-q", "-m", "record on")
	}
	r.Write(t, "R/mark.sh", "mkdir -p out && echo ${KTON_REPRO_MARK:-none} > out/mark.txt\n")
	mark := step("sh R/mark.sh", []string{"R/mark.sh"}, []string{"out/mark.txt"})
	t.Setenv("KTON_REPRO_MARK", "now")
	a := reproJSON(t, mark, "--sign")
	return r, a.Steps[len(a.Steps)-1], a
}

// A step that fails where the run folder runs says why, from what it printed: its exit status and its stderr,
// not the empty stdout section the executor's failure ends with (lens-penguins, 17.12.). The host executor
// passes only PATH, HOME, LANG and TMPDIR, so a step that needs a variable of this process runs here and
// fails there.
func TestReproduceSignSaysWhyAStepCouldNotRunThere(t *testing.T) {
	bin := theCockpit(t)
	t.Setenv("KTON_REPRO_MARK", "here")
	r, _, _, step := reproRepo(t)
	raw := r.Config(t).Raw
	raw.Execution.Executor = "host"
	raw.Execution.Options = json.RawMessage(`{"name":"test-host"}`)
	raw.Execution.Network = true
	r.WriteConfig(t, raw)
	r.Write(t, "R/need.sh", "[ -n \"$KTON_REPRO_MARK\" ] || { echo 'KTON_REPRO_MARK is not set' >&2; echo 'stopped' >&2; exit 3; }\nmkdir -p out && echo marked > out/need.txt\n")
	need := step("sh R/need.sh", []string{"R/need.sh"}, []string{"out/need.txt"})
	was := cockpitBinary
	cockpitBinary = func() (string, error) { return bin, nil }
	t.Cleanup(func() { cockpitBinary = was })
	a := reproJSON(t, need, "--sign")
	s := a.Steps[len(a.Steps)-1]
	if s.Result != "same" || s.Sign == nil || s.Sign.Signed {
		t.Fatalf("the step: %s %+v, want same here and not signed", s.Result, s.Sign)
	}
	if want := "it could not run in the host executor: exit status 3; stderr: KTON_REPRO_MARK is not set / stopped"; s.Sign.Why != want {
		t.Errorf("why not signed: %q, want %q", s.Sign.Why, want)
	}
	if !strings.Contains(a.Answer, "(1 not: it could not run in the host executor)") {
		t.Errorf("answer %q", a.Answer)
	}
}

// failureOf on an image's failure as the container executor words it: R's reason is not its last line, and the
// stdout section is empty.
func TestFailureOfKeepsTheStatusAndTheLastLinesOfStderr(t *testing.T) {
	r := "running work/reproduce-0629/run.sh in oci://rocker/r-ver:4.4.3@sha256:3dae\n" +
		"the command failed inside oci://rocker/r-ver:4.4.3@sha256:3dae (docker): exit status 1\n--- stderr ---\n" +
		"Error in file(file, ifelse(append, \"a\", \"w\")) : \n  cannot open the connection\n" +
		"In file(file, ifelse(append, \"a\", \"w\")) :\n  cannot open file 'out/penguins.csv': No such file or directory\n" +
		"Execution halted\n--- stdout ---\n\n"
	want := `exit status 1; stderr: Error in file(file, ifelse(append, "a", "w")) : / cannot open the connection / In file(file, ifelse(append, "a", "w")) : / cannot open file 'out/penguins.csv': No such file or directory / Execution halted`
	if got := failureOf(r); got != want {
		t.Errorf("failureOf R's failure:\n got %q\nwant %q", got, want)
	}
	if got := failureOf("the command failed on host:x: exit status 2\n--- stderr ---\n\n--- stdout ---\nonly here\n"); got != "exit status 2; stdout: only here" {
		t.Errorf("stderr empty: %q", got)
	}
	if got := failureOf("the command failed on host:x: exit status 2\n--- stderr ---\n\n--- stdout ---\n"); got != "exit status 2, with no output" {
		t.Errorf("no output: %q", got)
	}
	long := "the command failed on host:x: signal: killed\n--- stderr ---\n"
	for i := 1; i <= 10; i++ {
		long += fmt.Sprintf("line %d\n", i)
	}
	if got := failureOf(long + "--- stdout ---\n"); got != "signal: killed; stderr: … / line 3 / line 4 / line 5 / line 6 / line 7 / line 8 / line 9 / line 10" {
		t.Errorf("long stderr: %q", got)
	}
	if got := failureOf("cockpit: no such run folder\n"); got != "cockpit: no such run folder" {
		t.Errorf("no sections: %q", got)
	}
}

// A second reproduction of the same step takes the next run folder name; runs.dir names where they go.
func TestRunSlugTakesTheNextFreeName(t *testing.T) {
	root := t.TempDir()
	id := "sha256:" + repeat("ab", 32)
	first := runSlug(root, "runs/here", id)
	if first != "reproduce-"+strings.TrimPrefix(short(id), "sha256:") {
		t.Fatalf("first slug %q", first)
	}
	if err := os.MkdirAll(filepath.Join(root, "runs", "here", first), 0o755); err != nil {
		t.Fatal(err)
	}
	if second := runSlug(root, "runs/here", id); second != first+"-2" {
		t.Errorf("second slug %q, want %s-2", second, first)
	}
}

// The executor's own sections come first; a step whose stdout prints the same headers (it runs cockpit run
// itself) must not move the split into its log (kton-review on #839).
func TestFailureOfTakesTheExecutorsSectionNotOneTheStepPrinted(t *testing.T) {
	for _, c := range []struct{ out, want string }{
		{"the command failed on host:x: exit status 1\n--- stderr ---\nreal reason\n--- stdout ---\nlog line\n--- stderr ---\nfake\n",
			"exit status 1; stderr: real reason"},
		{"the command failed on host:x: exit status 2\n--- stderr ---\n\n--- stdout ---\nlog line\n--- stdout ---\nfake\n",
			"exit status 2; stdout: log line / --- stdout --- / fake"},
	} {
		if got := failureOf(c.out); got != c.want {
			t.Errorf("why of %q: %q, want %q", c.out, got, c.want)
		}
	}
}
