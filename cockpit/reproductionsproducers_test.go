package cockpit

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
	"github.com/kton-protocol/kton-cockpit/internal/binaries"
	"kton.dev/plankton/core"
)

// A record two trusted keys signed is two producers in a reproductions answer, and each producer's
// records entry carries its own signer's tier and trust file — in the JSON answer too — and the
// tier and signer filters select producers by that key (SPEC §9.3).
func TestAsk_ReproductionsEntriesCarryEachProducersOwnTierAndKey(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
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
	if b, err := run.Author(context.Background(), theirs); err != nil || b.ID != a.ID || !b.CoSigned {
		t.Fatalf("the lab must co-sign the same foton: %+v %v", b, err)
	}
	labPath := testrepo.TrustPub(t, cfg, "lab", "lab", hex.EncodeToString(pub))
	r.WriteConfig(t, cfg.Raw)
	labKeyID := core.KeyIDHex(pub)

	ask := func(filter *AskFilter) AskResult {
		t.Helper()
		result, out, err := Ask(context.Background(), nil, AskRequest{Query: "reproductions", Ref: "data/out.csv", Filter: filter})
		if err != nil || result.IsError {
			t.Fatalf("reproductions (filter %+v) failed: %v %+v", filter, err, result)
		}
		// Read as a JSON consumer reads it: the shape is unchanged, the values are each producer's.
		b, err := json.Marshal(out)
		if err != nil {
			t.Fatal(err)
		}
		var back AskResult
		if err := json.Unmarshal(b, &back); err != nil {
			t.Fatal(err)
		}
		return back
	}
	type entry struct{ id, tier, key string }
	entries := func(out AskResult) map[entry]int {
		got := map[entry]int{}
		for _, rv := range out.Records {
			if !rv.Verified {
				t.Errorf("an unverified producer entry: %+v", rv)
			}
			got[entry{rv.ID, rv.Tier, filepath.Base(rv.Key)}]++
		}
		return got
	}
	ownKey := ""
	for _, k := range cfg.TrustedKeys() {
		if k.Tier == "self" {
			ownKey = filepath.Base(k.Path)
		}
	}

	out := ask(nil)
	got := entries(out)
	want := map[entry]int{{a.ID, "self", ownKey}: 1, {a.ID, "lab", filepath.Base(labPath)}: 1}
	if len(got) != len(want) || got[entry{a.ID, "self", ownKey}] != 1 || got[entry{a.ID, "lab", filepath.Base(labPath)}] != 1 {
		t.Errorf("records must carry each producer's own tier and key, want %v, got %v", want, got)
	}
	if out.VerifiedSigners != 2 || len(out.Fotons) != 2 || len(out.Excluded) != 0 {
		t.Errorf("two producers, both shown: signers %d, fotons %d, excluded %v", out.VerifiedSigners, len(out.Fotons), out.Excluded)
	}

	for name, filter := range map[string]*AskFilter{"tier lab": {TrustTier: "lab"}, "signer lab": {Signer: labKeyID}} {
		out := ask(filter)
		if len(out.Fotons) != 1 || len(out.Included) == 0 || out.Included[0] != a.ID || len(out.Excluded) != 0 {
			t.Errorf("%s: the lab's producer must be shown and the record not excluded: fotons %v, included %v, excluded %v",
				name, out.Fotons, out.Included, out.Excluded)
		}
		shown := 0
		for _, rv := range out.Records {
			if filter.KeepsProducer(cfg, rv) {
				shown++
				if rv.Tier != "lab" || filepath.Base(rv.Key) != filepath.Base(labPath) {
					t.Errorf("%s: the shown producer is not the lab's: %+v", name, rv)
				}
			}
		}
		if shown != 1 {
			t.Errorf("%s: %d producer(s) kept, want the lab's only", name, shown)
		}
	}
}
