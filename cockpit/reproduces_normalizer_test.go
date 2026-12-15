package cockpit

import (
	"context"
	"errors"
	"strings"
	"testing"

	"kton.dev/plankton/core"

	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
	"github.com/kton-protocol/kton-cockpit/internal/binaries"
	"github.com/kton-protocol/kton-cockpit/internal/config"
)

// An L1 reproduces claim names the normaliser it was compared under (kton SPEC §9, kton #362); an L0 one
// names none even when one was offered. At L1 with no normaliser known, or with a reproduces template that
// has no normalizer field, say refuses reproduces.nonormalizer rather than sign a claim a conforming reader
// rejects (SPEC §8.2).
func TestSay_AnL1ReproductionCarriesItsNormalizer(t *testing.T) {
	const via = "sha256:" + "ab12ab12ab12ab12ab12ab12ab12ab12ab12ab12ab12ab12ab12ab12ab12ab12"
	const by = "sha256:" + "cd34cd34cd34cd34cd34cd34cd34cd34cd34cd34cd34cd34cd34cd34cd34cd34"

	sets, why := reproductionFields("L1", by, via, true)
	if why != "" || sets["normalizer"] != via || sets["level"] != "L1" || sets["reproducedBy"] != by {
		t.Errorf("L1 through %s: want level, reproducedBy and normalizer, got %v (%s)", via, sets, why)
	}
	for _, lvl := range []string{"L0", "L2"} {
		sets, why := reproductionFields(lvl, by, via, true)
		if _, named := sets["normalizer"]; why != "" || named {
			t.Errorf("%s: want no normalizer even when one was offered, got %v (%s)", lvl, sets, why)
		}
		if sets, why := reproductionFields(lvl, by, "", false); why != "" || len(sets) != 2 {
			t.Errorf("%s needs no normaliser and no normalizer field, got %v (%s)", lvl, sets, why)
		}
	}
	if sets, why := reproductionFields("L1", by, "", true); sets != nil || !strings.Contains(why, "no normaliser is known") {
		t.Errorf("L1 with no normaliser known must be refused, got %v (%q)", sets, why)
	}
	if sets, why := reproductionFields("L1", by, via, false); sets != nil || !strings.Contains(why, "no normalizer field") {
		t.Errorf("L1 with a template that has no normalizer field must be refused, got %v (%q)", sets, why)
	}
}

// SayIn writes no reproduces claim: its level and normaliser are what Say measures (SPEC §8.2).
func TestSayIn_WritesNoReproducesClaim(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	ctx := context.Background()
	cfg, err := config.Load(ctx, r.Root)
	if err != nil {
		t.Fatal(err)
	}
	_, err = SayIn(ctx, cfg, binaries.New(cfg), "", "sha256:"+strings.Repeat("1", 64), "reproduces",
		map[string]string{"level": "L1", "reproducedBy": "sha256:" + strings.Repeat("2", 64)}, "")
	var ref *Refusal
	if !errors.As(err, &ref) || ref.Code != "argument" {
		t.Fatalf("SayIn must refuse a reproduces claim, got %v", err)
	}
}

// A reader warns about a reproduction claim a conforming reader rejects (kton SPEC §9): one without its
// level, or one at L1 without the normalizer it was compared under. It stays in the answer, flagged on
// its record and named in a warning, and is never passed as a well-formed one (SPEC §9.4).
func TestAsk_FlagsAnIllFormedReproduction(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	ctx := context.Background()
	pub := publishOne(t, r)
	cfg, err := config.Load(ctx, r.Root)
	if err != nil {
		t.Fatal(err)
	}
	run := binaries.New(cfg)
	signer, err := run.NewClaimSigner()
	if err != nil {
		t.Fatal(err)
	}
	sign := func(fields map[string]string) string {
		env, id, err := signer.Sign(ctx, pub.FotonID, "reproduces", fields, cfg.NektonKey, nil, binaries.Expect{})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := run.AddClaims([]core.Envelope{env}); err != nil {
			t.Fatal(err)
		}
		return id
	}
	bare := sign(map[string]string{"level": "L1", "reproducedBy": pub.FotonID})
	whole := sign(map[string]string{"level": "L1", "reproducedBy": pub.FotonID, "normalizer": pub.FotonID})
	l0 := sign(map[string]string{"level": "L0", "reproducedBy": pub.FotonID})

	out, err := New(Start{}).Ask(ctx, AskRequest{Query: "about", Ref: pub.FotonID})
	if err != nil {
		t.Fatal(err)
	}
	flagged := map[string]string{}
	for _, rec := range out.Records {
		flagged[rec.ID] = rec.IllFormed
	}
	if !strings.Contains(flagged[bare], "names no normalizer") || flagged[whole] != "" || flagged[l0] != "" {
		t.Errorf("want only the L1 claim without a normalizer flagged, got %v", flagged)
	}
	var warned int
	for _, w := range out.Warnings {
		if strings.Contains(w, "ill-formed reproduction") {
			warned++
			if !strings.Contains(w, bare) {
				t.Errorf("the warning names another claim: %s", w)
			}
		}
	}
	if warned != 1 {
		t.Errorf("want one warning, for %s, got %q", bare, out.Warnings)
	}
	if !strings.Contains(out.Raw, bare+"  predicate=") || !strings.Contains(out.Raw, "[ill-formed reproduction:") {
		t.Errorf("the line of the ill-formed claim does not say so:\n%s", out.Raw)
	}

	// A claim with no level at all (a template a reader does not control can omit it).
	noLevel := binaries.ClaimAxis{Predicate: ReproducesPredicate, Object: map[string]any{"reproducedBy": pub.FotonID}}
	if why := illFormedReproduction(noLevel); why != "it carries no level" {
		t.Errorf("want a reproduction without a level flagged, got %q", why)
	}
	if why := illFormedReproduction(binaries.ClaimAxis{Predicate: "https://kton.dev/v/working-on"}); why != "" {
		t.Errorf("a claim of another predicate is not a reproduction, got %q", why)
	}
}
