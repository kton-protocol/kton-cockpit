package cli

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
)

// say prints on stderr the line the answer carries when a claim chained onto a head another key signed,
// once per scope, and the claim is signed and stored as always (SPEC §8.5): a single say, and a batch of
// three into one scope with one line.
func TestShellSay_AnotherWritersHeadIsOneLineOnStderr(t *testing.T) {
	r := testrepo.New(t)
	ring := t.TempDir()
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	os.WriteFile(filepath.Join(ring, "lane-a-claims.key"), []byte(hex.EncodeToString(priv.Seed())+"\n"), 0o600)
	os.WriteFile(filepath.Join(ring, "lane-a-claims.pub"), []byte(hex.EncodeToString(pub)+"\n"), 0o644)
	r.Write(t, ".kton/keys/lanes/lane-a-claims.pub", hex.EncodeToString(pub)+"\n")
	scope := r.SeedScope(t, "review-2026-12")
	r.SetKeyring(t, ring)
	raw := testrepo.DefaultConfig()
	raw.Claims.Scopes = map[string]string{"review": scope}
	raw.Trust.Tiers = append(raw.Trust.Tiers, "lanes")
	r.WriteConfig(t, raw)
	r.Use(t)

	subj := "sha256:" + strings.Repeat("f", 64)
	if _, stderr, code := r.CockpitSplit(t, "say", "working-on", subj, "step=a", "--scope", "review"); code != 0 || strings.Contains(stderr, "not by the key signing now") {
		t.Fatalf("the first claim, onto the seed: want no warning (exit %d): %s", code, stderr)
	}
	stdout, stderr, code := r.CockpitSplit(t, "say", "working-on", subj, "step=b", "--scope", "review", "--as", "lane-a", "--json")
	var one struct {
		ClaimID string `json:"claimId"`
		Chain   struct {
			HeadSigner, Warning string
		} `json:"chain"`
	}
	if code != 0 || json.Unmarshal([]byte(stdout), &one) != nil || !strings.HasPrefix(one.ClaimID, "sha256:") {
		t.Fatalf("say --as lane-a (exit %d): %s\n%s", code, stdout, stderr)
	}
	want := "scope review: its head "
	if strings.Count(stderr, want) != 1 || !strings.Contains(stderr, "keyid "+one.Chain.HeadSigner+", not by the key signing now") ||
		one.Chain.Warning == "" || !strings.Contains(stderr, one.Chain.Warning) {
		t.Errorf("want the answer's warning as one stderr line: %+v\n%s", one.Chain, stderr)
	}

	file := filepath.Join(t.TempDir(), "claims.jsonl")
	line := func(step string) string {
		return `{"template": "working-on", "subject": "` + subj + `", "scope": "review", "fields": {"step": "` + step + `"}}`
	}
	os.WriteFile(file, []byte(line("c")+"\n"+line("d")+"\n"+line("e")+"\n"), 0o644)
	stdout, stderr, code = r.CockpitSplit(t, "say", "--batch", file)
	var batch struct {
		Claims []struct {
			ClaimID string `json:"claimId"`
		} `json:"claims"`
	}
	if code != 0 || json.Unmarshal([]byte(stdout), &batch) != nil || len(batch.Claims) != 3 {
		t.Fatalf("say --batch (exit %d): %s\n%s", code, stdout, stderr)
	}
	if n := strings.Count(stderr, want); n != 1 {
		t.Errorf("a batch of three after another writer: want one line, got %d:\n%s", n, stderr)
	}
	if tip, length, _ := r.ScopeHead(t, scope); tip != batch.Claims[2].ClaimID || length != 5 {
		t.Errorf("want every claim stored and chained: tip=%s length=%d", tip, length)
	}
}
