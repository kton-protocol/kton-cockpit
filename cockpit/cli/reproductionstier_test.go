package cli

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
	"github.com/kton-protocol/kton-cockpit/internal/binaries"
	"github.com/kton-protocol/kton-cockpit/internal/cliargs"
	"kton.dev/plankton/core"
)

// coSignedByALab publishes one foton under the repository's own key, has a second key co-sign the
// same work, and trusts that key in tier "lab". It returns the foton's id and the lab's keyid.
func coSignedByALab(t *testing.T, r *testrepo.Repo) (string, string) {
	t.Helper()
	r.Write(t, "data/in.csv", "id,value\n1,42\n")
	r.Write(t, "data/out.csv", "id,result\n1,84\n")
	cfg := r.Config(t)
	run := binaries.New(cfg)
	in := binaries.AuthorInput{Inputs: []string{"data/in.csv"}, Outputs: []string{"data/out.csv"},
		Cmd: "double data/in.csv > data/out.csv"}

	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	labKey := filepath.Join(t.TempDir(), "lab.key")
	if err := os.WriteFile(labKey, []byte(hex.EncodeToString(priv.Seed())), 0o600); err != nil {
		t.Fatal(err)
	}
	ours := in
	ours.SignKey = cfg.PlanktonKey
	a, err := run.Author(context.Background(), ours)
	if err != nil {
		t.Fatal(err)
	}
	theirs := in
	theirs.SignKey = labKey
	b, err := run.Author(context.Background(), theirs)
	if err != nil || b.ID != a.ID || !b.CoSigned {
		t.Fatalf("the lab must co-sign the same foton: %+v %v (ours %s)", b, err, a.ID)
	}
	testrepo.TrustPub(t, cfg, "lab", "lab", hex.EncodeToString(pub))
	r.WriteConfig(t, cfg.Raw)
	return a.ID, core.KeyIDHex(pub)
}

// rowTiers reads the rows of a reproductions answer for id: how often each tier labels one.
func rowTiers(out, id string) map[string]int {
	tiers := map[string]int{}
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) == 2 && f[0] == cliargs.ID(id) {
			tiers[f[1]]++
		}
	}
	return tiers
}

// Two keys in different tiers sign the same foton: `ask reproductions` prints one row per verified
// signer, and each row shows the tier of that signer's key — not the one tier the record verifies
// into, which is its first verifying key's (SPEC §9.3).
func TestShellAsk_ReproductionsRowsShowEachSignersTier(t *testing.T) {
	r := testrepo.New(t)
	id, _ := coSignedByALab(t, r)

	out, code := r.Cockpit(t, "ask", "reproductions", "data/out.csv")
	if code != 0 {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	if !strings.Contains(out, "↻2") {
		t.Fatalf("two verified signers were not counted:\n%s", out)
	}
	if tiers := rowTiers(out, id); tiers["self"] != 1 || tiers["lab"] != 1 || len(tiers) != 2 {
		t.Errorf("each signer's row must show its own tier (one self, one lab), got %v:\n%s", tiers, out)
	}
}

// --tier and --signer select producers by their own key (SPEC §9.3): the lab's producer of a foton
// the reader's own key signed too is found by the lab's tier and by the lab's keyid.
func TestShellAsk_ReproductionsFiltersSelectEachProducersOwnKey(t *testing.T) {
	r := testrepo.New(t)
	id, labKeyID := coSignedByALab(t, r)

	out, code := r.Cockpit(t, "ask", "reproductions", "data/out.csv", "--tier", "lab")
	if code != 0 {
		t.Fatalf("--tier lab: exit %d:\n%s", code, out)
	}
	if !strings.Contains(out, "↻1") || strings.Contains(out, "nothing verified answers this") || strings.Contains(out, "not shown") {
		t.Errorf("--tier lab must answer ↻1 with the lab's producer shown:\n%s", out)
	}
	if tiers := rowTiers(out, id); tiers["lab"] != 1 || len(tiers) != 1 {
		t.Errorf("--tier lab must show the lab's producer only, got %v:\n%s", tiers, out)
	}

	out, code = r.Cockpit(t, "ask", "reproductions", "data/out.csv", "--signer", labKeyID)
	if code != 0 {
		t.Fatalf("--signer: exit %d:\n%s", code, out)
	}
	if strings.Contains(out, "nothing verified answers this") || strings.Contains(out, "not shown") {
		t.Errorf("--signer <lab> must show the lab's producer:\n%s", out)
	}
	if tiers := rowTiers(out, id); tiers["lab"] != 1 || len(tiers) != 1 {
		t.Errorf("--signer <lab> must show the lab's producer only, got %v:\n%s", tiers, out)
	}
}
