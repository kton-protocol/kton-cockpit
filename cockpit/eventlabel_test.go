package cockpit

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
	"github.com/kton-protocol/kton-cockpit/internal/binaries"
)

// saidScopes watches from now, runs say, and returns the scope events/said names for the claim say made
// (a first say into a branch scope also seeds it, a claim of its own).
func saidScopes(t *testing.T, r *testrepo.Repo, say func() string) []EventScope {
	t.Helper()
	ctx := context.Background()
	since, err := New(Start{}).EventsCursor(ctx)
	noErr(t, err)
	var scopes []EventScope
	var id string
	w := &watcher{cfg: r.Config(t), cursor: since, labels: map[string]string{},
		emit: func(m string, p any) {
			if ev, ok := p.(SaidEvent); ok && m == EventSaid {
				for _, c := range ev.Claims {
					if c.ID == id && c.Scope != nil {
						scopes = append(scopes, *c.Scope)
					}
				}
			}
		},
		update: func(context.Context) (string, ViewState, error) { return "slot", nil, nil }}
	id = say()
	noErr(t, w.tick(ctx))
	return scopes
}

// seedIRI is the seed IRI events name a scope id by.
func seedIRI(id string) string {
	return "https://kton.dev/o/" + strings.TrimPrefix(strings.ToLower(id), "sha256:")
}

// A said claim in a scope whose seed no tier holds is named with its seed and no label: what an unverified
// seed says does not reach the events, as it does not reach an answer (SPEC §9.6, SPEC §12.5).
func TestEvents_AnUntrustedSeedLabelsNoSaidClaim(t *testing.T) {
	ring := t.TempDir()
	keyringKey(t, ring, "stranger")
	r := testrepo.New(t)
	id, err := binaries.New(r.Config(t)).SeedScope(context.Background(), "shared", filepath.Join(ring, "stranger-claims.key"), "")
	noErr(t, err)
	raw := testrepo.DefaultConfig()
	raw.Claims.Scopes = map[string]string{"shared": id}
	r.WriteConfig(t, raw)
	r.Use(t)
	got := saidScopes(t, r, func() string { return labelSay(t, "a", "", "shared").ClaimID })
	if len(got) != 1 || got[0].Seed != seedIRI(id) || got[0].Label != "" {
		t.Errorf("want the claim in %s without a label (its seed is no tier's), got %+v", seedIRI(id), got)
	}
}

// A said claim in a scope whose seed a tier holds is named with its seed and the seed's name.
func TestEvents_ATrustedSeedLabelsASaidClaim(t *testing.T) {
	r := branchScopeRepo(t, true)
	got := saidScopes(t, r, func() string { return labelSay(t, "a", "", "").ClaimID })
	id := branchScopeBy(t, r, "branch/main", r.Key(testrepo.SessionID+"-claims"))
	if len(got) != 1 || got[0].Seed != seedIRI(id) || got[0].Label != "branch/main" {
		t.Errorf("want the claim in %s labelled branch/main, got %+v", seedIRI(id), got)
	}
}

// A seed whose verification fails does not stop the events: the claim is named with its seed and no label,
// and the label is not kept, so the scope's next claim reads it again (SPEC §12.5).
func TestEvents_AVerifyFailureLeavesTheLabelUnreadNotTheEvent(t *testing.T) {
	r := branchScopeRepo(t, true)
	ctx := context.Background()
	cfg := r.Config(t)
	since, err := New(Start{}).EventsCursor(ctx)
	noErr(t, err)
	said := labelSay(t, "a", "", "")
	w := &watcher{cfg: cfg, cursor: since, labels: map[string]string{}}
	page, err := w.page(ctx)
	noErr(t, err)
	var rec FeedRecord
	for _, x := range page.Records {
		if x.ID == said.ClaimID {
			rec = x
		}
	}
	if rec.ID == "" {
		t.Fatalf("the said claim %s is not in the feed", said.ClaimID)
	}
	id := branchScopeBy(t, r, "branch/main", r.Key(testrepo.SessionID+"-claims"))
	sc := w.claim(ctx, badSeedReader{binaries.OpenReader(cfg)}, rec, nil)
	if sc.Scope == nil || sc.Scope.Seed != seedIRI(id) || sc.Scope.Label != "" {
		t.Fatalf("a seed that cannot be verified: want the claim in %s without a label, got %+v", seedIRI(id), sc.Scope)
	}
	if _, kept := w.labels[seedIRI(id)]; kept {
		t.Errorf("a label that could not be verified was kept: %q", w.labels[seedIRI(id)])
	}
	sc = w.claim(ctx, binaries.OpenReader(cfg), rec, nil)
	if sc.Scope == nil || sc.Scope.Label != "branch/main" {
		t.Errorf("once the seed verifies: want branch/main, got %+v", sc.Scope)
	}
}
