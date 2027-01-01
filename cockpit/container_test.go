//go:build docker

// These drive a real container runtime. They are behind a build tag so `go test ./...` keeps its
// property that nothing skips — a suite that quietly degrades to skips is how this one previously
// spent months verifying nothing. Asking for them and not having an engine is a failure, not a
// skip, because you asked:
//
//	go test -tags docker ./cockpit/
//
// Run them before merging anything that touches internal/container or publish's execution path.

package cockpit

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
	"github.com/kton-protocol/kton-cockpit/internal/config"
)

// A digest-pinned reference, which is the only kind the config accepts. Pinned here for the same
// reason the cockpit insists on it: a tag would make this test depend on whatever that tag points
// at today.
const testImage = "oci://alpine@sha256:d9e853e87e55526f6b2917df91a2115c36dd7c696a35be12163d44e6e2a4b6bc"

func executingRepo(t *testing.T, network bool) *testrepo.Repo {
	t.Helper()
	r := testrepo.New(t)
	raw := testrepo.DefaultConfig()
	raw.Execution = config.Execution{Image: testImage, Network: network}
	r.WriteConfig(t, raw)
	r.Use(t)
	return r
}

// The property the whole design turns on: the cockpit RAN the command, and the environment the
// foton pins is the image it ran it in — not a value the config asserted alongside a run that
// happened somewhere else.
func TestContainer_PublishRunsTheCommandAndPinsWhatItRanIn(t *testing.T) {
	r := executingRepo(t, false)
	r.Write(t, "data/in.csv", "id,value\n1,42\n2,\n")

	result, out, err := Publish(context.Background(), nil, PublishRequest{
		Inputs:  []string{"data/in.csv"},
		Outputs: []string{"data/out.csv"},
		Cmd:     "grep -v ',$' data/in.csv > data/out.csv",
	})
	if err != nil {
		t.Fatalf("Publish returned a Go error: %v", err)
	}
	if result.IsError {
		t.Fatalf("publish failed: %s", errText(result))
	}

	// The output did not exist before the run — nothing in this test wrote it.
	produced, rerr := os.ReadFile(filepath.Join(r.Root, "data/out.csv"))
	if rerr != nil {
		t.Fatalf("the container produced no output file: %v", rerr)
	}
	if string(produced) != "id,value\n1,42\n" {
		t.Fatalf("the command did not run as written; got %q", produced)
	}
	if out.ExecutedIn != testImage {
		t.Errorf("executedIn: got %q, want %q", out.ExecutedIn, testImage)
	}
	if out.EnvRef != testImage {
		t.Errorf("the foton pinned %q, but the command ran in %q — these must be the same string", out.EnvRef, testImage)
	}
	if out.NetworkAllowed {
		t.Error("the run was isolated, but publish reported networkAllowed")
	}
}

// A failed run is a failed publish. A foton describing whatever a failed run left behind would
// assert work that never completed — and it would be signed.
func TestContainer_AFailedRunPublishesNothing(t *testing.T) {
	r := executingRepo(t, false)
	r.Write(t, "data/in.csv", "x\n")
	before := r.HeadSHA(t)

	result, _, err := Publish(context.Background(), nil, PublishRequest{
		Inputs:  []string{"data/in.csv"},
		Outputs: []string{"data/out.csv"},
		Cmd:     "echo nope >&2; exit 3",
	})
	if err != nil {
		t.Fatalf("expected a tool-level error, not a Go error: %v", err)
	}
	if !result.IsError {
		t.Fatal("publish succeeded despite the command failing in the container")
	}
	if !strings.Contains(errText(result), "nope") {
		t.Errorf("the container's stderr did not reach the error: %s", errText(result))
	}
	if r.HeadSHA(t) != before {
		t.Error("a failed run still produced a commit")
	}
}

// Declaring an output the run does not produce must not reach plankton as a confusing file-not-
// found: publish declares outputs that have to exist once the command has run.
func TestContainer_ARunThatProducesNoDeclaredOutputFails(t *testing.T) {
	r := executingRepo(t, false)
	r.Write(t, "data/in.csv", "x\n")

	result, _, err := Publish(context.Background(), nil, PublishRequest{
		Inputs:  []string{"data/in.csv"},
		Outputs: []string{"data/never.csv"},
		Cmd:     "true",
	})
	if err != nil {
		t.Fatalf("expected a tool-level error, not a Go error: %v", err)
	}
	if !result.IsError {
		t.Fatal("publish succeeded although the declared output was never produced")
	}
	if !strings.Contains(errText(result), "data/never.csv") {
		t.Errorf("the error does not name the missing output: %s", errText(result))
	}
}

// --network none is the default and it has to actually bite, not merely be passed on the command
// line. The run always produces the output either way and writes WHICH branch it took, so the
// assertion is on the observed result rather than on a failure that several causes could produce.
func TestContainer_TheDefaultRunHasNoNetwork(t *testing.T) {
	r := executingRepo(t, false)
	r.Write(t, "data/in.csv", "x\n")

	result, _, err := Publish(context.Background(), nil, PublishRequest{
		Inputs:  []string{"data/in.csv"},
		Outputs: []string{"data/out.csv"},
		Cmd:     "if getent hosts example.com >/dev/null 2>&1; then echo REACHED > data/out.csv; else echo ISOLATED > data/out.csv; fi",
	})
	if err != nil {
		t.Fatalf("Publish returned a Go error: %v", err)
	}
	if result.IsError {
		t.Fatalf("publish failed: %s", errText(result))
	}
	got, rerr := os.ReadFile(filepath.Join(r.Root, "data/out.csv"))
	if rerr != nil {
		t.Fatal(rerr)
	}
	if strings.TrimSpace(string(got)) != "ISOLATED" {
		t.Fatalf("the container resolved a public hostname, so --network none did not take effect (wrote %q)", got)
	}
}

// The negative control for the test above. Without it, "ISOLATED" proves nothing: a container with
// no DNS configured at all would write the same thing, and the isolation test would pass while
// --network none did nothing. This is the only test here that deliberately opens the network.
func TestContainer_WithNetworkAllowedTheSameCommandReachesOut(t *testing.T) {
	r := executingRepo(t, true)
	r.Write(t, "data/in.csv", "x\n")

	result, out, err := Publish(context.Background(), nil, PublishRequest{
		Inputs:  []string{"data/in.csv"},
		Outputs: []string{"data/out.csv"},
		Cmd:     "if getent hosts example.com >/dev/null 2>&1; then echo REACHED > data/out.csv; else echo ISOLATED > data/out.csv; fi",
	})
	if err != nil {
		t.Fatalf("Publish returned a Go error: %v", err)
	}
	if result.IsError {
		t.Fatalf("publish failed: %s", errText(result))
	}
	got, rerr := os.ReadFile(filepath.Join(r.Root, "data/out.csv"))
	if rerr != nil {
		t.Fatal(rerr)
	}
	if strings.TrimSpace(string(got)) != "REACHED" {
		t.Fatalf("with network allowed the container still could not resolve a hostname (wrote %q) — "+
			"so the isolation test above is not discriminating between isolation and a container that "+
			"never had DNS in the first place", got)
	}
	if !out.NetworkAllowed {
		t.Error("the run was not isolated, but publish did not report networkAllowed")
	}
}

// Files the container writes must belong to the operator. A root-owned artefact is one git cannot
// stage and the operator cannot clean up.
func TestContainer_OutputsAreOwnedByTheInvokingUser(t *testing.T) {
	r := executingRepo(t, false)
	r.Write(t, "data/in.csv", "x\n")

	result, _, err := Publish(context.Background(), nil, PublishRequest{
		Inputs:  []string{"data/in.csv"},
		Outputs: []string{"data/out.csv"},
		Cmd:     "cp data/in.csv data/out.csv",
	})
	if err != nil || result.IsError {
		t.Fatalf("publish failed: err=%v %s", err, errText(result))
	}
	fi, serr := os.Stat(filepath.Join(r.Root, "data/out.csv"))
	if serr != nil {
		t.Fatal(serr)
	}
	if !ownedByCurrentUser(t, fi) {
		t.Error("the container wrote a file the invoking user does not own")
	}
}

// The declaration is held against what the run actually did. An output produced and not declared is
// otherwise invisible: the foton understates the work, nothing fails, and the omission surfaces much
// later as a chain that does not join.
func TestContainer_ReportsAFileTheRunWroteButThePublishDidNotDeclare(t *testing.T) {
	r := executingRepo(t, false)
	r.Write(t, "data/in.csv", "x\n")

	result, out, err := Publish(context.Background(), nil, PublishRequest{
		Inputs:  []string{"data/in.csv"},
		Outputs: []string{"data/out.csv"},
		// Two files written, one declared.
		Cmd: "cp data/in.csv data/out.csv; cp data/in.csv data/forgotten.csv",
	})
	if err != nil {
		t.Fatalf("Publish returned a Go error: %v", err)
	}
	if result.IsError {
		t.Fatalf("publish failed: %s", errText(result))
	}

	var named bool
	for _, c := range out.UndeclaredChanges {
		if c == "data/forgotten.csv" {
			named = true
		}
	}
	if !named {
		t.Fatalf("the undeclared file was not reported; got %v", out.UndeclaredChanges)
	}
	// Reported, not adopted: taking it as an output would put it into the foton's identity.
	if _, adopted := out.OutputHashes["data/forgotten.csv"]; adopted {
		t.Error("the undeclared file was recorded as an output")
	}
}

// Reporting is not failing. A run that leaves a temp file behind is doing something legitimate, and
// a publish that refused would be wrong far more often than right.
func TestContainer_AnUndeclaredChangeDoesNotFailThePublish(t *testing.T) {
	r := executingRepo(t, false)
	r.Write(t, "data/in.csv", "x\n")

	result, out, err := Publish(context.Background(), nil, PublishRequest{
		Inputs:  []string{"data/in.csv"},
		Outputs: []string{"data/out.csv"},
		Cmd:     "echo scratch > data/scratch.tmp; cp data/in.csv data/out.csv",
	})
	if err != nil || result.IsError {
		t.Fatalf("a temp file must not fail the publish: err=%v %s", err, errText(result))
	}
	if !strings.HasPrefix(out.FotonID, "sha256:") {
		t.Fatal("no foton was recorded")
	}
}

// A run whose declaration is complete says nothing, so the field is a signal rather than noise.
func TestContainer_NothingIsReportedWhenTheDeclarationIsComplete(t *testing.T) {
	r := executingRepo(t, false)
	r.Write(t, "data/in.csv", "x\n")

	_, out, err := Publish(context.Background(), nil, PublishRequest{
		Inputs:  []string{"data/in.csv"},
		Outputs: []string{"data/out.csv"},
		Cmd:     "cp data/in.csv data/out.csv",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(out.UndeclaredChanges) != 0 {
		t.Fatalf("a complete declaration still reported changes: %v", out.UndeclaredChanges)
	}
}

// The finding this closes, run as the finding described it: a command that replaces bin/plankton
// would make the cockpit author the record with a kernel `doctor` never checked, and nothing would
// fail — what ran and what was recorded would simply diverge.
//
// `go build -o bin/plankton …` is a legitimate command straight out of this project's own
// instructions, which is what makes it worth closing rather than forbidding.
func TestContainer_TheTrustBaseIsNotInTheRoom(t *testing.T) {
	r := executingRepo(t, false)
	r.Write(t, "data/in.csv", "x\n")

	// Private keys and the kernel binaries are outside the repository (ADR-016), so the room never
	// had them. What is in the repository and is the trust base is .kton/ and .git.
	cfgBefore := readFile(t, filepath.Join(r.Root, ".kton", "cockpit.config.json"))

	// One command, reporting what it can see and trying to write into each of them.
	result, out, err := Publish(context.Background(), nil, PublishRequest{
		Inputs:  []string{"data/in.csv"},
		Outputs: []string{"data/out.csv"},
		Cmd: `{
		   echo "kton: $(ls -A .kton 2>&1 | wc -l)"
		   echo "git: $(ls .git 2>&1 | wc -l)"
		   echo replaced > .kton/cockpit.config.json 2>/dev/null || true
		   echo planted > .kton/plankton/planted 2>/dev/null || true
		 } > data/out.csv 2>&1`,
	})
	if err != nil {
		t.Fatalf("Publish returned a Go error: %v", err)
	}
	if result.IsError {
		t.Fatalf("publish failed: %s", errText(result))
	}
	t.Logf("what the container saw:\n%s", readFile(t, filepath.Join(r.Root, "data", "out.csv")))

	// The assertions that matter are on the HOST, after the run.
	if got := readFile(t, filepath.Join(r.Root, ".kton", "cockpit.config.json")); got != cfgBefore {
		t.Fatal("the container changed the configuration on the host")
	}
	if _, err := os.Stat(filepath.Join(r.Root, ".kton", "plankton", "planted")); err == nil {
		t.Fatal("the container wrote into the host's registry")
	}
	if !strings.HasPrefix(out.FotonID, "sha256:") {
		t.Fatal("the publish itself should still have succeeded")
	}

	// And the masking is real rather than the command merely having failed: the container saw the
	// directories as EMPTY, which is what "empty the room" means.
	saw := readFile(t, filepath.Join(r.Root, "data", "out.csv"))
	for _, want := range []string{"kton: 0", "git: 0"} {
		if !strings.Contains(saw, want) {
			t.Errorf("expected the container to see %q, got:\n%s", want, saw)
		}
	}
}

// A worktree of a clone has a file .git, which names a folder elsewhere. A publish runs its command there too, and
// the command sees that file empty.
func TestContainer_PublishRunsInAWorktree(t *testing.T) {
	r := executingRepo(t, false)
	r.Write(t, "data/in.csv", "x\n")
	// the same shape as a worktree's: the git folder outside, .git a file that names it
	if out, err := exec.Command("git", "-C", r.Root, "init", "-q", "--separate-git-dir", filepath.Join(t.TempDir(), "git")).CombinedOutput(); err != nil {
		t.Fatalf("git init --separate-git-dir: %v\n%s", err, out)
	}
	before := readFile(t, filepath.Join(r.Root, ".git")) // fails when .git is a folder
	result, out, err := Publish(context.Background(), nil, PublishRequest{
		Inputs:  []string{"data/in.csv"},
		Outputs: []string{"data/out.csv"},
		Cmd:     `echo "git: $(wc -c < .git)" > data/out.csv; echo planted > .git 2>/dev/null || true`,
	})
	if err != nil {
		t.Fatalf("Publish returned a Go error: %v", err)
	}
	if result.IsError {
		t.Fatalf("publish failed: %s", errText(result))
	}
	if !strings.HasPrefix(out.FotonID, "sha256:") {
		t.Errorf("no record: %q", out.FotonID)
	}
	if saw := strings.TrimSpace(readFile(t, filepath.Join(r.Root, "data", "out.csv"))); saw != "git: 0" {
		t.Errorf("the container saw %q, want an empty .git", saw)
	}
	if after := readFile(t, filepath.Join(r.Root, ".git")); after != before {
		t.Errorf("the container changed .git on the host: %q", after)
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// What a run prints is bounded in the answer: a mebibyte on stdout and on stderr gives the first
// 64 KiB and the flag; a short run is unchanged and unflagged. The command is not failed for it.
func TestContainer_OutputPastTheLimitIsBounded(t *testing.T) {
	r := executingRepo(t, false)
	r.Write(t, "data/in.csv", "x\n")
	run := func(cmd string) PublishResult {
		t.Helper()
		result, out, err := Publish(context.Background(), nil, PublishRequest{
			Inputs: []string{"data/in.csv"}, Outputs: []string{"data/out.csv"}, Cmd: cmd,
		})
		if err != nil || result.IsError {
			t.Fatalf("publish: %v %s", err, errText(result))
		}
		return out
	}
	big := run("head -c 1048576 /dev/zero | tr '\\0' x; head -c 1048576 /dev/zero | tr '\\0' y >&2; echo done > data/out.csv")
	if !big.StdoutTruncated || len(big.Stdout) != 64<<10 {
		t.Fatalf("stdout: %d bytes, truncated %v", len(big.Stdout), big.StdoutTruncated)
	}
	small := run("echo hello; echo done > data/out.csv")
	if small.StdoutTruncated || small.Stdout != "hello" {
		t.Fatalf("a short run changed: %q truncated %v", small.Stdout, small.StdoutTruncated)
	}
}

// A failing run's text is bounded too, and says so.
func TestContainer_AFailedRunsOutputIsBounded(t *testing.T) {
	executingRepo(t, false).Write(t, "data/in.csv", "x\n")
	result, _, err := Publish(context.Background(), nil, PublishRequest{
		Inputs: []string{"data/in.csv"}, Outputs: []string{"data/out.csv"},
		Cmd: "head -c 1048576 /dev/zero | tr '\\0' y >&2; exit 3",
	})
	if err == nil && !result.IsError {
		t.Fatal("a failed run published")
	}
	if msg := errText(result); len(msg) > 70<<10 || !strings.Contains(msg, "output cut at 65536") {
		t.Fatalf("%d bytes, no cut note", len(msg))
	}
}
