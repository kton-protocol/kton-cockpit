package cockpit

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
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

// A dir source in repo.mode local, signing with keys of its own, is a producer in this repository's
// reproductions once its key is trusted: for what it published before `federation add`, and for what it
// publishes afterwards, with no pull in between, since a dir source is read in place (SPEC §9.3, SPEC §9.8).
func TestAsk_ReproductionsCountsADirSourceInLocalMode(t *testing.T) {
	r := testrepo.New(t)
	theirs := testrepo.NewLocal(t)
	publishAs := func(at *testrepo.Repo, out, content string) PublishResult {
		t.Helper()
		at.Use(t)
		at.Write(t, "data/in.csv", "id,value\n1,42\n")
		at.Write(t, out, content)
		result, pub, err := Publish(context.Background(), nil, PublishRequest{
			Inputs: []string{"data/in.csv"}, Outputs: []string{out}, Cmd: "double data/in.csv > " + out})
		if err != nil || result.IsError {
			t.Fatalf("publish %s in %s: %v %+v", out, at.Root, err, errText(result))
		}
		return pub
	}
	count := func(out string) int {
		t.Helper()
		r.Use(t)
		result, ans, err := Ask(context.Background(), nil, AskRequest{Query: "reproductions", Ref: out})
		if err != nil || result.IsError {
			t.Fatalf("reproductions of %s: %v %+v", out, err, errText(result))
		}
		return ans.VerifiedSigners
	}

	// Before the source is added: both publish the same step.
	before := publishAs(r, "data/before.csv", "id,result\n1,84\n")
	if b := publishAs(theirs, "data/before.csv", "id,result\n1,84\n"); b.FotonID != before.FotonID {
		t.Fatalf("the two repositories must publish the same foton: %s, %s", before.FotonID, b.FotonID)
	}
	if out, code := r.Cockpit(t, "federation", "add", "rcoon", theirs.Root); code != 0 || !strings.Contains(out, "(dir)") {
		t.Fatalf("federation add (exit %d):\n%s", code, out)
	}
	// Trust the source's own signing key, as `cockpit trust add` would.
	pub, err := os.ReadFile(filepath.Join(theirs.Keys, testrepo.SessionID+".pub"))
	if err != nil {
		t.Fatal(err)
	}
	r.Use(t)
	cfg := r.Config(t)
	testrepo.TrustPub(t, cfg, "rcoon", "rcoon", string(pub))
	r.WriteConfig(t, cfg.Raw)
	if n := count("data/before.csv"); n != 2 {
		t.Errorf("published before federation add: want 2 verified producers, got %d", n)
	}

	// After it is added: ours first, then theirs, and no pull.
	publishAs(r, "data/after.csv", "id,result\n1,85\n")
	if n := count("data/after.csv"); n != 1 {
		t.Fatalf("before the source publishes: want 1 verified producer, got %d", n)
	}
	publishAs(theirs, "data/after.csv", "id,result\n1,85\n")
	if n := count("data/after.csv"); n != 2 {
		t.Errorf("published after federation add, no pull: want 2 verified producers, got %d", n)
	}
}
