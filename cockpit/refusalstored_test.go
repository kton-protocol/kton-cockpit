package cockpit

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"kton.dev/plankton/core"

	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
	"github.com/kton-protocol/kton-cockpit/internal/anchor"
	"github.com/kton-protocol/kton-cockpit/internal/binaries"
	"github.com/kton-protocol/kton-cockpit/internal/config"
	"github.com/kton-protocol/kton-cockpit/internal/sigstore"
)

func asRefusal(t *testing.T, err error) *Refusal {
	t.Helper()
	var r *Refusal
	if !errors.As(err, &r) {
		t.Fatalf("want a refusal, got %v", err)
	}
	return r
}

func failingAnchor(t *testing.T) {
	t.Helper()
	t.Cleanup(anchor.Use(func(context.Context, *config.Config, core.Envelope, []byte) (*sigstore.Entry, error) {
		return nil, errors.New("the log is down")
	}))
}

// A say that is refused after its claim was stored says so in a field, not only in prose: a client
// that reads "anchor" must not say it again (SPEC §6).
func TestSay_AnAnchorFailureAfterStoringNamesTheStoredClaim(t *testing.T) {
	r := anchoringRepo(t)
	failingAnchor(t)
	_, err := New(Start{}).Say(context.Background(), SayRequest{Subject: "urn:example:x", Template: "working-on",
		Fields: map[string]string{"step": "a", "by-session": testrepo.SessionID}})
	ref := asRefusal(t, err)
	if ref.Code != "anchor" || len(ref.Stored) != 1 || !strings.HasPrefix(ref.Stored[0], "sha256:") {
		t.Fatalf("want anchor with stored:[id], got %+v", ref)
	}
	if !strings.Contains(ref.Reason, ref.Stored[0]) {
		t.Errorf("the reason (text form, MCP) names the stored id: %q", ref.Reason)
	}
	cfg, _ := config.Load(context.Background(), "")
	claims, aerr := binaries.New(cfg).OwnAbout("urn:example:x")
	if aerr != nil || len(claims) != 1 || claims[0].ID != ref.Stored[0] {
		t.Errorf("the claim named stored is in the registry: %v %v", claims, aerr)
	}
	_ = r
	b, _ := json.Marshal(ref)
	if !strings.Contains(string(b), `"stored":["sha256:`) {
		t.Errorf("the JSON carries stored: %s", b)
	}
	// A refusal before anything is stored never carries them.
	_, err = New(Start{}).Say(context.Background(), SayRequest{Subject: "urn:example:x", Template: "not-allowed"})
	if ref := asRefusal(t, err); len(ref.Stored)+len(ref.Waiting)+len(ref.Hanging) != 0 || ref.Refused != "" {
		t.Errorf("a refusal before the store carries stored fields: %+v", ref)
	}
}

// G1-rev: the own registry holds the claim deferred, the federation source vanishes between store and
// confirm. That is not "did not register": the claim is stored and resolves once the source is back.
func TestSay_AFederationSourceLostBetweenStoreAndConfirmIsUnconfirmedNotUnregistered(t *testing.T) {
	_, theirs, _, _ := sourceHeldScope(t)
	nek := filepath.Join(theirs.Root, ".kton", "nekton")
	aside := nek + ".aside"
	beforeKeep = func() {
		if err := os.Rename(nek, aside); err != nil {
			t.Error(err)
		}
	}
	defer func() { beforeKeep = nil }()
	subj := "sha256:" + strings.Repeat("b", 64)
	_, err := New(Start{}).Say(context.Background(), SayRequest{Subject: subj, Template: "working-on", Scope: "review",
		Fields: map[string]string{"step": "mine", "by-session": "s"}})
	ref := asRefusal(t, err)
	if ref.Code != "claim.unconfirmed" || len(ref.Stored) != 1 || !slices.Equal(ref.Stored, ref.Waiting) {
		t.Fatalf("want claim.unconfirmed with stored == waiting == [id], got %+v", ref)
	}
	beforeKeep = nil
	if err := os.Rename(aside, nek); err != nil {
		t.Fatal(err)
	}
	cfg, lerr := config.Load(context.Background(), "")
	if lerr != nil {
		t.Fatal(lerr)
	}
	conf, waiting, cerr := confirmSay(context.Background(), binaries.New(cfg), ref.Stored[0], subj, newTrace("say"))
	if cerr != nil || waiting == "" || !strings.Contains(conf, "registered") {
		t.Fatalf("once the source is back the stored claim resolves: %q %q %v", conf, waiting, cerr)
	}
}

// A batch refused after storing lists every stored id, whatever step failed (kton-review round 11).
func TestSayBatch_AnAnchorFailureAfterStoringListsAllStoredClaims(t *testing.T) {
	r, _ := scopedRepo(t)
	raw := r.Config(t).Raw
	raw.Anchor = config.Anchor{Enabled: true}
	r.WriteConfig(t, raw)
	failingAnchor(t)
	_, err := New(Start{}).SayBatch(context.Background(), SayBatchRequest{Claims: []SayRequest{working("review", 1), working("review", 2), working("review", 3)}})
	ref := asRefusal(t, err)
	if ref.Code != "anchor" || len(ref.Stored) != 3 {
		t.Fatalf("want anchor with 3 stored ids, got %+v", ref)
	}
	cfg, _ := config.Load(context.Background(), "")
	claims, aerr := binaries.New(cfg).OwnAbout("urn:example:item")
	if aerr != nil || len(claims) != 3 {
		t.Fatalf("the three are in the registry: %v %v", claims, aerr)
	}
	for _, c := range claims {
		if !slices.Contains(ref.Stored, c.ID) {
			t.Errorf("registry holds %s, not named stored: %v", c.ID, ref.Stored)
		}
	}
}

// A refusal before the store, in a batch, says nothing is stored by carrying no stored field.
func TestSayBatch_ARefusalBeforeStoringCarriesNoStoredField(t *testing.T) {
	scopedRepo(t)
	_, err := New(Start{}).SayBatch(context.Background(), SayBatchRequest{Claims: []SayRequest{working("review", 1), working("nope", 2)}})
	ref := asRefusal(t, err)
	if ref.Code != "scope.unknown" {
		t.Fatalf("want scope.unknown, got %+v", ref)
	}
	b, _ := json.Marshal(ref)
	for _, f := range []string{"stored", "waiting", "hanging", "refused"} {
		if strings.Contains(string(b), `"`+f+`"`) {
			t.Errorf("a before-store refusal carries %s: %s", f, b)
		}
	}
}

// A batch whose claims wait on a federation source that vanishes before the batch's confirm (here: while
// anchoring): unconfirmed, every claim stored, every waiting claim named.
func TestSayBatch_AFederationSourceLostBeforeConfirmIsUnconfirmed(t *testing.T) {
	ours, theirs, _, _ := sourceHeldScope(t)
	raw := ours.Config(t).Raw
	raw.Anchor = config.Anchor{Enabled: true}
	ours.WriteConfig(t, raw)
	nek := filepath.Join(theirs.Root, ".kton", "nekton")
	calls := 0
	t.Cleanup(anchor.Use(func(context.Context, *config.Config, core.Envelope, []byte) (*sigstore.Entry, error) {
		if calls++; calls == 2 { // after the last claim is anchored, before the confirm
			_ = os.Rename(nek, nek+".aside")
		}
		return &sigstore.Entry{LogIndex: 1, UUID: "u", IntegratedTime: 1788000000, Body: "eyJhcGlWZXJzaW9uIjoiMC4wLjEifQ=="}, nil
	}))
	subj := "sha256:" + strings.Repeat("b", 64)
	say := func(step string) SayRequest {
		return SayRequest{Subject: subj, Template: "working-on", Scope: "review",
			Fields: map[string]string{"step": step, "by-session": "s"}}
	}
	_, err := New(Start{}).SayBatch(context.Background(), SayBatchRequest{Claims: []SayRequest{say("one"), say("two")}})
	ref := asRefusal(t, err)
	if ref.Code != "claim.unconfirmed" || len(ref.Stored) != 2 || !slices.Equal(ref.Stored, ref.Waiting) {
		t.Fatalf("want claim.unconfirmed, stored == waiting == both ids, got %+v", ref)
	}
}
