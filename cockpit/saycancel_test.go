package cockpit

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
	"github.com/kton-protocol/kton-cockpit/internal/binaries"
	"github.com/kton-protocol/kton-cockpit/internal/config"
	"github.com/kton-protocol/kton-cockpit/internal/recordhook"
)

// cancelInHook registers an anchor hook that cancels the caller's context the moment the record is stored
// (the hooks run right after the store) and notes whether the hook's own context was cancelled with it.
func cancelInHook(t *testing.T, kind recordhook.Kind) (ctx context.Context, hookCancelled *bool) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	var seen bool
	prev := recordhook.Register(recordhook.Anchor, func(hctx context.Context, _ *config.Config, _ *binaries.Runner, _ string, k recordhook.Kind) (*recordhook.Result, error) {
		if k == kind {
			cancel()
			seen = seen || hctx.Err() != nil
		}
		return nil, nil
	})
	t.Cleanup(func() { recordhook.Register(recordhook.Anchor, prev) })
	return ctx, &seen
}

// committedWhole says the write left nothing behind: no git index lock, and no registry file uncommitted.
func committedWhole(t *testing.T, r *testrepo.Repo, before string) {
	t.Helper()
	if _, err := os.Stat(filepath.Join(r.Root, ".git", "index.lock")); err == nil {
		t.Errorf(".git/index.lock is left behind")
	}
	if r.HeadSHA(t) == before {
		t.Errorf("nothing was committed")
	}
	st, _ := exec.Command("git", "-C", r.Root, "status", "--porcelain", "--", ".kton/nekton", ".kton/plankton").Output()
	if strings.TrimSpace(string(st)) != "" {
		t.Errorf("stored but not committed:\n%s", st)
	}
}

// A caller that cancels once the claim is stored does not leave it stored but uncommitted: the rest of the
// say (hooks, keeping, the commit) runs to its end, and the answer is the normal one (SPEC §6).
func TestSay_ACancelAfterTheStoreStillCommitsAndAnswers(t *testing.T) {
	r, scope := scopedRepo(t)
	before := r.HeadSHA(t)
	ctx, hookCancelled := cancelInHook(t, recordhook.Claim)
	out, err := New(Start{}).Say(ctx, working("review", 1))
	if err != nil {
		t.Fatalf("a say cancelled after its store: want the normal answer, got %v", err)
	}
	if *hookCancelled {
		t.Errorf("the hook after the store ran under the caller's cancel")
	}
	if !strings.HasPrefix(out.Confirmation, "registered") {
		t.Errorf("confirmation: %q", out.Confirmation)
	}
	if tip, length, _ := r.ScopeHead(t, scope); tip != out.ClaimID || length != 1 {
		t.Errorf("scope head %s length %d, want the claim", tip, length)
	}
	committedWhole(t, r, before)
}

// The same for a batch: cancelled after AddClaims, every claim is committed and answered (SPEC §8.9).
func TestSayBatch_ACancelAfterTheStoreStillCommitsAndAnswers(t *testing.T) {
	r, scope := scopedRepo(t)
	before := r.HeadSHA(t)
	ctx, hookCancelled := cancelInHook(t, recordhook.Claim)
	out, err := New(Start{}).SayBatch(ctx, SayBatchRequest{Claims: []SayRequest{working("review", 1), working("review", 2)}})
	if err != nil {
		t.Fatalf("a batch cancelled after its store: want the normal answer, got %v", err)
	}
	if *hookCancelled {
		t.Errorf("the hooks after the store ran under the caller's cancel")
	}
	if len(out.Claims) != 2 || out.Pending != nil {
		t.Fatalf("answer: %+v", out)
	}
	for i, c := range out.Claims {
		if !strings.HasPrefix(c.Confirmation, "registered") {
			t.Errorf("claim %d: %q", i+1, c.Confirmation)
		}
	}
	if _, length, _ := r.ScopeHead(t, scope); length != 2 {
		t.Errorf("scope length %d, want 2", length)
	}
	committedWhole(t, r, before)
}

// Publish too: once the foton is in the registry a cancel does not stop the registry commit.
func TestPublish_ACancelAfterTheRecordStillCommitsAndAnswers(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	r.Write(t, "data/in.csv", "id,value\n1,42\n")
	r.Write(t, "data/out.csv", "id,result\n1,84\n")
	before := r.HeadSHA(t)
	ctx, hookCancelled := cancelInHook(t, recordhook.Foton)
	out, err := New(Start{}).Publish(ctx, PublishRequest{Inputs: []string{"data/in.csv"}, Outputs: []string{"data/out.csv"}, Cmd: "double"})
	if err != nil {
		t.Fatalf("a publish cancelled after its record: want the normal answer, got %v", err)
	}
	if *hookCancelled {
		t.Errorf("the hook after the record ran under the caller's cancel")
	}
	if !out.Persisted || out.Pending != nil || out.Revision != r.HeadSHA(t) {
		t.Errorf("want the registry committed as the answer's revision: %+v", out)
	}
	committedWhole(t, r, before)
}

// A retried batch whose claims carry the expectHead of the first try is answered as repeats with
// unlessSaid, not refused scope.moved: the repeat is looked for before the head (SPEC §8.10). A claim that
// is no repeat is still held to its expectHead.
func TestSayBatch_ARetryWithAStaleExpectHeadIsAnsweredAsRepeats(t *testing.T) {
	r, scope := scopedRepo(t)
	ctx := context.Background()
	c := New(Start{})
	a, b := working("review", 1), working("review", 2)
	a.ExpectHead = scope
	first, err := c.SayBatch(ctx, SayBatchRequest{Claims: []SayRequest{a, b}})
	if err != nil {
		t.Fatal(err)
	}
	b.ExpectHead = first.Claims[0].ClaimID // what the first try named for it
	nextSecond()
	before := storeState(t, r)
	again, err := c.SayBatch(ctx, SayBatchRequest{Claims: []SayRequest{a, b}, UnlessSaid: true})
	if err != nil {
		t.Fatalf("the retried batch: want repeats, got %v", err)
	}
	if again.Repeated != 2 || again.Skipped != 2 {
		t.Errorf("want 2 repeats, got %+v", again)
	}
	for i, cl := range again.Claims {
		if !cl.Skipped || cl.RepeatOf != first.Claims[i].ClaimID {
			t.Errorf("claim %d: want a repeat of %s, got %+v", i+1, first.Claims[i].ClaimID, cl)
		}
	}
	if storeState(t, r) != before {
		t.Errorf("the retried batch wrote something")
	}

	// A claim that is no repeat, with the stale head, is refused scope.moved and nothing is written.
	n := working("review", 3)
	n.ExpectHead = scope
	_, err = c.SayBatch(ctx, SayBatchRequest{Claims: []SayRequest{a, n}, UnlessSaid: true})
	var ref *Refusal
	if !errors.As(err, &ref) || ref.Code != "scope.moved" || !strings.Contains(ref.Reason, "claim 2") {
		t.Fatalf("a new claim on a moved head: want scope.moved at claim 2, got %v", err)
	}
	if storeState(t, r) != before {
		t.Errorf("the refused batch wrote something")
	}
}

// One say the same: with unlessSaid a repeat carrying a stale expectHead is the repeat.
func TestSay_ARetryWithAStaleExpectHeadIsAnsweredAsTheRepeat(t *testing.T) {
	r, scope := scopedRepo(t)
	in := working("review", 1)
	in.ExpectHead = scope
	first := sayOne(t, in)
	sayOne(t, working("review", 2)) // the head moves on
	nextSecond()
	before := storeState(t, r)
	in.UnlessSaid = true
	again := sayOne(t, in)
	if !again.Skipped || again.RepeatOf != first.ClaimID {
		t.Fatalf("want a repeat of %s, got %+v", first.ClaimID, again)
	}
	if storeState(t, r) != before {
		t.Errorf("the repeat wrote something")
	}
	n := working("review", 3)
	n.ExpectHead, n.UnlessSaid = scope, true
	var ref *Refusal
	if _, err := New(Start{}).Say(context.Background(), n); !errors.As(err, &ref) || ref.Code != "scope.moved" {
		t.Errorf("a new claim on a moved head: want scope.moved, got %v", err)
	}
}
