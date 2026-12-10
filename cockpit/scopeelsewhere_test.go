package cockpit

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit/source"
	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
)

// seededElsewhere is ui-shell's window: user-a seeds a scope "lanes" and shares it; user-b reads user-a's
// repository as a git source (its bare remote), trusts user-a's keys and configures no scope. It returns
// user-b's repository and the scope's id, whose seed only the source holds.
func seededElsewhere(t *testing.T) (userB *testrepo.Repo, lanes string) {
	t.Helper()
	ctx := context.Background()
	userA := testrepo.New(t)
	seed, err := New(Start{Dir: userA.Root}).ScopeSeed(ctx, ScopeSeedRequest{Name: "lanes"})
	if err != nil {
		t.Fatal(err)
	}
	userB = testrepo.New(t)
	raw := testrepo.DefaultConfig()
	var spec source.Spec
	b, _ := json.Marshal(map[string]string{"name": "user-a", "kind": "git", "url": userA.Origin})
	if err := json.Unmarshal(b, &spec); err != nil {
		t.Fatal(err)
	}
	raw.Federation.Sources = []source.Spec{spec}
	userB.WriteConfig(t, raw)
	userB.Use(t)
	if _, err := New(Start{}).TrustAdd(ctx, TrustAddRequest{Tier: "peers", Source: "user-a", Yes: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := PullSources(ctx, userB.Config(t), ""); err != nil {
		t.Fatal(err)
	}
	return userB, seed.ID
}

// Two seeds of one name are two scopes (a scope's id is its seed's hash), and a claim names its scope by
// name, never by id (SPEC §8.5): a scope id seeded elsewhere is refused, and the refusal says the two ways
// to write under it — name it in claims.scopes, or seed a child of one's own under it.
func TestSay_AScopeIDSeededElsewhereIsRefusedNamingHowToNameIt(t *testing.T) {
	_, lanes := seededElsewhere(t)
	_, err := New(Start{}).Say(context.Background(), SayRequest{Subject: "sha256:" + strings.Repeat("c", 64),
		Template: "working-on", Scope: lanes, Fields: map[string]string{"step": "b", "by-session": "user-b"}})
	ref, ok := err.(*Refusal)
	if !ok || ref.Code != "scope.unknown" {
		t.Fatalf("want scope.unknown, got %v", err)
	}
	for _, want := range []string{"is a scope id", "cockpit config claims.scopes.<name> " + lanes, "scope seed <name> --parent " + lanes} {
		if !strings.Contains(ref.Reason, want) {
			t.Errorf("the refusal does not say %q: %s", want, ref.Reason)
		}
	}
}

// The pattern docs/scopes.md gives works over a scope only a federation source holds: user-b names it in
// claims.scopes and says into it, and seeds a child of its own under it, says into the child without a
// claims.scopes entry and seals the child by its name, as `scope seed` tells it to.
func TestScope_AScopeSeededInASourceIsNamedOrHasAChildSealedByName(t *testing.T) {
	userB, lanes := seededElsewhere(t)
	ctx := context.Background()
	subject := "sha256:" + strings.Repeat("c", 64)

	child, err := New(Start{}).ScopeSeed(ctx, ScopeSeedRequest{Name: "lanes-b", Parent: lanes})
	if err != nil {
		t.Fatalf("a child under a scope a source holds: %v", err)
	}
	said, err := New(Start{}).Say(ctx, SayRequest{Subject: subject, Template: "working-on", Scope: "lanes-b",
		Fields: map[string]string{"step": "b", "by-session": "user-b"}})
	if err != nil || said.Chain == nil || said.Chain.Scope != child.ID {
		t.Fatalf("say into the own child: %+v %v", said, err)
	}
	sealed, err := New(Start{}).ScopeSeal(ctx, ScopeSealRequest{Name: "lanes-b"})
	if err != nil {
		t.Fatalf("seal the own child by its name, unconfigured: %v", err)
	}
	if sealed.Parent != lanes || sealed.Head != said.ClaimID {
		t.Errorf("want the child's head %s recorded in %s: %+v", said.ClaimID, lanes, sealed)
	}

	raw := userB.Config(t).Raw
	raw.Claims.Scopes = map[string]string{"lanes": lanes}
	userB.WriteConfig(t, raw)
	named, err := New(Start{}).Say(ctx, SayRequest{Subject: subject, Template: "working-on", Scope: "lanes",
		Fields: map[string]string{"step": "b", "by-session": "user-b"}})
	if err != nil || named.Chain == nil || named.Chain.Scope != lanes {
		t.Fatalf("say into the source's scope by the name configured for it: %+v %v", named, err)
	}
}
