package cockpit

import (
	"context"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
	"github.com/kton-protocol/kton-cockpit/internal/binaries"
	"github.com/kton-protocol/kton-cockpit/internal/config"
)

// A say, and a batch however many claims it holds, resolve the template set once and open this
// repository's own claim registry once (coordination fc81aa89: a batch resolved the packages' templates and
// opened the whole store once per claim, so each claim cost grew with the history).
func TestSay_ResolvesTheTemplatesAndOpensTheOwnRegistryOncePerCall(t *testing.T) {
	r, _ := scopedRepo(t)
	ctx := context.Background()
	c := New(Start{})
	sayInScope(t, publishOne(t, r).FotonID, "review")

	tmpl, opens := binaries.TemplateResolutions.Load(), binaries.OwnClaimOpens.Load()
	if _, err := c.Say(ctx, working("review", 0)); err != nil {
		t.Fatal(err)
	}
	if got := binaries.TemplateResolutions.Load() - tmpl; got != 1 {
		t.Errorf("one say resolved the template set %d times, want 1", got)
	}
	if got := binaries.OwnClaimOpens.Load() - opens; got != 1 {
		t.Errorf("one say opened the own claim registry %d times, want 1", got)
	}

	const n = 30
	var in SayBatchRequest
	for i := 0; i < n; i++ {
		in.Claims = append(in.Claims, working("review", i+1))
	}
	tmpl, opens = binaries.TemplateResolutions.Load(), binaries.OwnClaimOpens.Load()
	out, err := c.SayBatch(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	if got := binaries.TemplateResolutions.Load() - tmpl; got != 1 {
		t.Errorf("a batch of %d resolved the template set %d times, want 1", n, got)
	}
	if got := binaries.OwnClaimOpens.Load() - opens; got != 1 {
		t.Errorf("a batch of %d opened the own claim registry %d times, want 1", n, got)
	}
	// Read through the one open, every claim is confirmed and chains onto the one before it in the batch.
	for i := 1; i < n; i++ {
		if out.Claims[i].Chain == nil || out.Claims[i].Chain.Prev != out.Claims[i-1].ClaimID || !strings.Contains(out.Claims[i].Confirmation, out.Claims[i].ClaimID) {
			t.Fatalf("claim %d: %+v", i+1, out.Claims[i])
		}
	}
}

// The template set is held for one call only: a template changed between two says is what the second
// signs with, and what it refuses by. The same for a batch.
func TestSay_ATemplateChangedBetweenCallsIsSeenByTheNext(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	ctx := context.Background()
	c := New(Start{})
	req := SayRequest{Subject: "urn:example:item", Template: "working-on",
		Fields: map[string]string{"step": "one", "by-session": testrepo.SessionID}}
	if _, err := c.Say(ctx, req); err != nil {
		t.Fatal(err)
	}
	if _, err := c.SayBatch(ctx, SayBatchRequest{Claims: []SayRequest{req}}); err != nil {
		t.Fatal(err)
	}
	// The template now requires a field the request does not give.
	r.Write(t, filepath.Join(config.Dir, "templates", "working-on.json"), `{"name": "working-on", "target": "either",
  "predicate": "https://kton.dev/v/working-on", "fields": {"step": {"type": "string", "required": true},
  "by-session": {"type": "string", "required": true}, "ticket": {"type": "string", "required": true}}}`)
	if _, err := c.Say(ctx, req); err == nil || !strings.Contains(err.Error(), "ticket") {
		t.Errorf("a say after the template changed: want the new required field refused, got %v", err)
	}
	if _, err := c.SayBatch(ctx, SayBatchRequest{Claims: []SayRequest{req}}); err == nil || !strings.Contains(err.Error(), "ticket") {
		t.Errorf("a batch after the template changed: want the new required field refused, got %v", err)
	}
	req.Fields["ticket"] = "T-1"
	if _, err := c.Say(ctx, req); err != nil {
		t.Errorf("a say that gives the new field: %v", err)
	}
}

// A write through the Runner drops the own registry it opened: the next read opens the store again and
// sees the claim just written (kton-review's nit on #362).
func TestOwnClaims_AWriteDropsTheOpenedRegistry(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	b := binaries.New(r.Config(t))
	if _, err := b.OwnClaims(); err != nil {
		t.Fatal(err)
	}
	id, err := b.Annotate(context.Background(), "urn:example:item", "working-on",
		map[string]string{"step": "one", "by-session": testrepo.SessionID}, r.Config(t).NektonKey, nil)
	if err != nil {
		t.Fatal(err)
	}
	own, err := b.OwnClaims()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := own.Claim(id); !ok {
		t.Fatalf("the own registry read after a write does not hold the claim written: %s", id)
	}
}

// A claim the own registry holds deferred (its predecessor is a federation source's) keeps its files like
// any other: the keeping finds it among the deferred claims of the one open (kton-review's nit on #362).
func TestSay_AClaimStoredDeferredKeepsItsFiles(t *testing.T) {
	ours, _, scope, _ := sourceHeldScope(t)
	ours.Write(t, "data/report.txt", "results\n")
	if out, err := exec.Command("git", "-C", ours.Root, "add", "--", "data/report.txt").CombinedOutput(); err != nil {
		t.Fatalf("git add: %v %s", err, out)
	}
	ctx := context.Background()
	res, err := New(Start{}).Say(ctx, SayRequest{Subject: "data/report.txt", Template: "working-on", Scope: "review",
		Fields: map[string]string{"step": "mine", "by-session": "s"}})
	if err != nil {
		t.Fatal(err)
	}
	if res.WaitingOn != scope || len(res.Kept) != 1 || res.Kept[0].Where == "no" {
		t.Fatalf("a deferred say: want its subject kept, got waitingOn %q kept %+v", res.WaitingOn, res.Kept)
	}
	ours.Write(t, "data/other.txt", "more\n")
	if out, err := exec.Command("git", "-C", ours.Root, "add", "--", "data/other.txt").CombinedOutput(); err != nil {
		t.Fatalf("git add: %v %s", err, out)
	}
	batch, err := New(Start{}).SayBatch(ctx, SayBatchRequest{Claims: []SayRequest{{Subject: "data/other.txt", Template: "working-on",
		Scope: "review", Fields: map[string]string{"step": "mine too", "by-session": "s"}}}})
	if err != nil {
		t.Fatal(err)
	}
	if c := batch.Claims[0]; c.WaitingOn != scope || len(c.Kept) != 1 || c.Kept[0].Where == "no" {
		t.Fatalf("a deferred claim of a batch: want its subject kept, got %+v", c)
	}
}
