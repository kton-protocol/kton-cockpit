package recordermod

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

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
	// record on puts the folder among the recorded folders: in this cache, never through the machine's ktonwatch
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

// kton-review #641: --sign tries only the steps that gave the same bytes here; a step that differs here is not
// rerun as a run folder.
func TestReview641AStepThatDiffersHereIsNotTried(t *testing.T) {
	bin := theCockpit(t)
	t.Setenv("KTON_REPRO_MARK", "then")
	r, _, _, step := reproRepo(t)
	raw := r.Config(t).Raw
	raw.Execution.Executor = "host"
	raw.Execution.Options = json.RawMessage(`{"name":"test-host"}`)
	raw.Execution.Network = true
	r.WriteConfig(t, raw)
	r.Write(t, "R/mark.sh", "mkdir -p out && echo ${KTON_REPRO_MARK:-none} > out/mark.txt\n")
	mark := step("sh R/mark.sh", []string{"R/mark.sh"}, []string{"out/mark.txt"})
	t.Setenv("KTON_REPRO_MARK", "now")
	was := cockpitBinary
	cockpitBinary = func() (string, error) { return bin, nil }
	t.Cleanup(func() { cockpitBinary = was })
	a := reproJSON(t, mark, "--sign")
	s := a.Steps[len(a.Steps)-1]
	if s.Result != "differs" || s.Sign != nil {
		t.Errorf("the mark step: %s %+v, want differs here and not tried", s.Result, s.Sign)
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
