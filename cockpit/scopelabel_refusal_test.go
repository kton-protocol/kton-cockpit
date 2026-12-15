package cockpit

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/kton-protocol/kton-cockpit/internal/binaries"
)

// badSeedReader hands out each seed with an envelope that does not read, so verifying it fails.
type badSeedReader struct{ binaries.Reader }

func (b badSeedReader) Seed(ctx context.Context, id string) (*binaries.ScopeSeed, error) {
	s, err := b.Reader.Seed(ctx, id)
	if err != nil {
		return nil, err
	}
	c := *s
	c.Envelope = []byte("not an envelope")
	return &c, nil
}

// A failure while verifying a seed is loud (SPEC §9.1), never an empty label (kton-review F1 on #646).
func TestScopeLabel_AVerifyFailureIsLoudInAnAnswer(t *testing.T) {
	r := branchScopeRepo(t, true)
	labelSay(t, "a", "", "")
	cfg := r.Config(t)
	claims := askAboutX(t).Claims
	if err := labelScopes(context.Background(), cfg, badSeedReader{binaries.OpenReader(cfg)}, claims); err == nil {
		t.Fatalf("a seed that cannot be verified: no error, labels %+v", claims)
	}
}

// ScopeLabel is refused as kernel when a trust key does not read, and as verb.disabled when ask is off
// (kton-review F1 on #646).
func TestScopeLabel_RefusesAnUnreadableTrustKeyAndADisabledAsk(t *testing.T) {
	r := branchScopeRepo(t, true)
	labelSay(t, "a", "", "")
	id := askAboutX(t).Claims[0].Scope
	if id == "" {
		t.Fatal("no scope on the claim")
	}
	keys := r.Config(t).TrustedKeys()
	if len(keys) == 0 {
		t.Fatal("no trusted key")
	}
	orig, err := os.ReadFile(keys[0].Path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keys[0].Path, []byte("not a key\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err = New(Start{}).ScopeLabel(context.Background(), id)
	var ref *Refusal
	if !errors.As(err, &ref) || ref.Code != "kernel" {
		t.Errorf("a trust key that is no key: want a kernel refusal, got %v", err)
	}
	if err := os.WriteFile(keys[0].Path, orig, 0o644); err != nil {
		t.Fatal(err)
	}
	raw := r.Config(t).Raw
	raw.Verbs.Ask = false
	r.WriteConfig(t, raw)
	_, err = New(Start{}).ScopeLabel(context.Background(), id)
	if !errors.As(err, &ref) || ref.Code != "verb.disabled" {
		t.Errorf("ask disabled: want verb.disabled, got %v", err)
	}
}
