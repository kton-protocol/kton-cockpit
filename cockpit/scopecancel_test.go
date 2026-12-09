package cockpit

import (
	"context"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
)

// A seed cancelled while git commits it is committed all the same: once the seed is in the store, the
// commit runs without the caller's cancel, so no .git/index.lock is left and the answer is the normal
// one (SPEC §6).
func TestScopeSeed_ACancelAfterTheStoreStillCommitsAndAnswers(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	before := r.HeadSHA(t)
	ctx := r.CancelInCommit(t, ".kton/nekton")
	res, err := New(Start{}).ScopeSeed(ctx, ScopeSeedRequest{Name: "review"})
	if err != nil {
		t.Fatalf("a seed cancelled after its store: want the normal answer, got %v", err)
	}
	if ctx.Err() == nil {
		t.Fatal("the commit never waited in its hook: the test cancelled nothing")
	}
	if res.ID == "" {
		t.Errorf("answer: %+v", res)
	}
	r.CommittedWhole(t, before)
}

// The same for a seal: the seal claim in the parent is committed whatever the caller cancels (SPEC §6).
func TestScopeSeal_ACancelAfterTheStoreStillCommitsAndAnswers(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	c := New(Start{})
	parent, err := c.ScopeSeed(context.Background(), ScopeSeedRequest{Name: "parent"})
	if err != nil {
		t.Fatal(err)
	}
	child, err := c.ScopeSeed(context.Background(), ScopeSeedRequest{Name: "child", Parent: parent.ID})
	if err != nil {
		t.Fatal(err)
	}
	configureScopes(t, r, map[string]string{"parent": parent.ID, "child": child.ID})
	before := r.HeadSHA(t)
	ctx := r.CancelInCommit(t, ".kton/nekton")
	res, err := c.ScopeSeal(ctx, ScopeSealRequest{Name: "child"})
	if err != nil {
		t.Fatalf("a seal cancelled after its store: want the normal answer, got %v", err)
	}
	if ctx.Err() == nil {
		t.Fatal("the commit never waited in its hook: the test cancelled nothing")
	}
	if res.ClaimID == "" || res.Head != child.ID {
		t.Errorf("answer: %+v", res)
	}
	r.CommittedWhole(t, before)
}
