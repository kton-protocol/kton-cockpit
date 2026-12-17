package anchormod_test

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os/exec"
	"strings"
	"testing"

	nclaim "kton.dev/nekton/claim"
	nreg "kton.dev/nekton/registry"
	"kton.dev/plankton/core"
	preg "kton.dev/plankton/registry"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/anchormod"
	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
	"github.com/kton-protocol/kton-cockpit/internal/anchor"
	"github.com/kton-protocol/kton-cockpit/internal/config"
	"github.com/kton-protocol/kton-cockpit/internal/keyload"
	"github.com/kton-protocol/kton-cockpit/internal/sigstore"
)

// The tests below are kton's store_anchor_test.go (kton #103/#104), carried with `kton anchor --store` and
// adapted to `cockpit anchor <record id>`. kton was handed an envelope and had to refuse one whose bytes the
// store did not hold; the command here is handed an id and anchors the envelope the store holds, so each test
// keeps kton's premise and asserts the property kton's refusal protected: what goes to the log is the stored
// bytes, and the proof is filed on the record it is about.

// fixture is a repository with the anchor module on (claims.allowedModules), and a submitter that records what
// it was handed instead of writing to the public log.
type fixture struct {
	r         *testrepo.Repo
	cfg       *config.Config
	submitted []core.Envelope
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{r: testrepo.New(t)}
	raw := testrepo.DefaultConfig()
	raw.Claims.AllowedModules = []string{"anchor"}
	f.r.WriteConfig(t, raw)
	f.cfg = f.r.Config(t)
	t.Cleanup(anchor.Use(func(_ context.Context, _ *config.Config, env core.Envelope, _ []byte) (*sigstore.Entry, error) {
		f.submitted = append(f.submitted, env)
		return &sigstore.Entry{LogIndex: int64(len(f.submitted)), UUID: "uuid-test", IntegratedTime: 1788000000,
			Body: "eyJhcGlWZXJzaW9uIjoiMC4wLjEifQ=="}, nil
	}))
	return f
}

func (f *fixture) key(t *testing.T, path string) ed25519.PrivateKey {
	t.Helper()
	k, err := keyload.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func (f *fixture) anchor(t *testing.T, id string) (*anchormod.Result, error) {
	t.Helper()
	return anchormod.Anchor(context.Background(), cockpit.New(cockpit.Start{Dir: f.r.Root}), anchormod.Request{ID: id})
}

// variant builds a genuinely signed foton whose OUTPUT carries the given uri hints. `uri` is CARRIED, not
// covered (kton §6.1), so every variant here has the SAME foton id and DIFFERENT payload bytes.
func variant(t *testing.T, priv ed25519.PrivateKey, uris []string) core.Envelope {
	t.Helper()
	desc := map[string]any{"cmd": "cp in.csv out.csv"}
	ref, err := core.ComputeProtocolRef(desc)
	if err != nil {
		t.Fatal(err)
	}
	subj := map[string]any{"name": "out.csv", "digest": map[string]any{"sha256": strings.Repeat("c", 64)}}
	if len(uris) > 0 {
		subj["uri"] = uris
	}
	stmt := map[string]any{
		"_type":         "https://in-toto.io/Statement/v1",
		"predicateType": core.PredicateFoton,
		"subject":       []any{subj},
		"predicate": map[string]any{
			"inputs":   []any{map[string]any{"name": "in.csv", "digest": map[string]any{"sha256": strings.Repeat("a", 64)}}},
			"protocol": map[string]any{"kind": "script", "ref": ref, "descriptor": desc},
		},
	}
	b, err := json.Marshal(stmt)
	if err != nil {
		t.Fatal(err)
	}
	payload, err := core.CanonJSON(b)
	if err != nil {
		t.Fatal(err)
	}
	return signed(priv, payload)
}

func signed(priv ed25519.PrivateKey, payload []byte) core.Envelope {
	env := core.Envelope{PayloadType: core.PayloadType, Payload: base64.StdEncoding.EncodeToString(payload)}
	env.Signatures = append(env.Signatures, struct {
		KeyID string `json:"keyid"`
		Sig   string `json:"sig"`
	}{
		KeyID: core.KeyIDHex(priv.Public().(ed25519.PublicKey)),
		Sig:   base64.StdEncoding.EncodeToString(ed25519.Sign(priv, core.PAE(env.PayloadType, payload))),
	})
	return env
}

func fotonID(t *testing.T, env core.Envelope) string {
	t.Helper()
	st, err := env.Statement()
	if err != nil {
		t.Fatal(err)
	}
	f, err := st.ToFoton()
	if err != nil {
		t.Fatal(err)
	}
	id, err := f.FotonID()
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// TestAnchor_OffUntilConfigured: anchoring publishes the record, so the command refuses module.off until
// claims.allowedModules names anchor or anchor.enabled is set (ADR-033 section 7), and nothing reaches the log.
func TestAnchor_OffUntilConfigured(t *testing.T) {
	f := newFixture(t)
	f.r.WriteConfig(t, testrepo.DefaultConfig())
	_, err := f.anchor(t, "sha256:"+strings.Repeat("0", 64))
	var ref *cockpit.Refusal
	if !errors.As(err, &ref) || ref.Code != "module.off" || !strings.Contains(ref.Reason, "allowedModules") {
		t.Fatalf("want module.off naming the line that turns it on, got %v", err)
	}
	if len(f.submitted) != 0 {
		t.Fatal("something was submitted to the log by a module that is off")
	}
}

// TestAnchor_StoresWhatTheProofNeeds is kton's TestStoreAnchorKeepsWhatTheProofNeeds. A foton id is the COVERED
// projection and a Rekor entry binds the PAYLOAD BYTES it was handed, so two valid signed fotons differing only in
// an output `uri` share an id and carry different bytes. kton refused to file a proof for the variant its store did
// not hold; here the variant the store holds is the one submitted, the proof is on the foton after a reopen with
// the envelope it binds to, and it is committed. A foton the store does not hold is refused before anything goes
// to the log.
func TestAnchor_StoresWhatTheProofNeeds(t *testing.T) {
	f := newFixture(t)
	priv := f.key(t, f.cfg.PlanktonKey)
	a := variant(t, priv, nil)
	b := variant(t, priv, []string{"https://mirror.example/out.csv"})
	ida := fotonID(t, a)
	if ida != fotonID(t, b) {
		t.Fatal("the two variants do not share an id - `uri` is supposed to be carried, not covered, so this test's premise is gone")
	}
	if a.Payload == b.Payload {
		t.Fatal("the two variants have identical payloads, so there is nothing to mix up")
	}
	r, err := preg.Open(f.cfg.PlanktonDir)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := r.Add(a); err != nil {
		t.Fatalf("storing variant A: %v", err)
	}

	t.Run("a foton the store does not hold is refused, and nothing goes to the log", func(t *testing.T) {
		if _, err := f.anchor(t, "sha256:"+strings.Repeat("d", 64)); err == nil {
			t.Fatal("anchored a record that is not there")
		}
		if len(f.submitted) != 0 {
			t.Fatal("a record the store does not hold was submitted to the log")
		}
	})

	t.Run("the variant the store holds is what is submitted, and the proof is filed on it", func(t *testing.T) {
		got, err := f.anchor(t, ida)
		if err != nil {
			t.Fatal(err)
		}
		if got.Kind != "foton" || got.ID != ida || got.UUID != "uuid-test" {
			t.Fatalf("result: %+v", got)
		}
		if len(f.submitted) != 1 || f.submitted[0].Payload != a.Payload {
			t.Fatal("what went to the log is not the bytes the store holds")
		}
		rr, err := preg.Open(f.cfg.PlanktonDir)
		if err != nil {
			t.Fatal(err)
		}
		m := rr.Material(ida)
		if len(m) != 1 || m[0].Scheme != "rekor-entry" {
			t.Fatalf("material after reopen: %#v", m)
		}
		// The point of storing it: after a restart the proof still has its payload to bind against.
		if env, held := rr.Envelope(ida); !held || env.Payload != a.Payload {
			t.Error("the envelope the proof binds to did not survive the reopen")
		}
		// And it is committed, as the hook's proof is committed with its record.
		out, err := exec.Command("git", "-C", f.r.Root, "status", "--porcelain", "--", config.Rel("plankton")).CombinedOutput()
		if err != nil || len(bytes.TrimSpace(out)) != 0 {
			t.Fatalf("the proof is not committed: %v\n%s", err, out)
		}
	})
}

// TestAnchor_RoutesADeferredClaim is kton's TestStoreAnchorRoutesADeferredClaim. The nekton registry's Claim
// answers from the INDEX, and a deferred claim - persisted, kept out of every index because its prev/seed has not
// arrived - is not there, so it fell through to the foton branch and failed while being read as a foton. It is
// a perfectly good claim whose predecessor has not turned up.
func TestAnchor_RoutesADeferredClaim(t *testing.T) {
	f := newFixture(t)
	priv := f.key(t, f.cfg.NektonKey)
	_, seedID, err := nclaim.SignWith(nclaim.Spec{
		Subject:       []nclaim.SubjectSpec{{URI: "urn:nekton:scope:sc"}},
		PredicateType: nclaim.ScopePredicateType,
		PredicateBody: map[string]any{"scope": "sc", "genesis": true, "by": "CN=t", "when": "2026-07-16T00:00:00Z"},
	}, priv)
	if err != nil {
		t.Fatal(err)
	}
	scoped, scopedID, err := nclaim.SignWith(nclaim.Spec{
		Subject: []nclaim.SubjectSpec{{URI: "urn:x"}}, Predicate: "https://kton.dev/v/note",
		Object: map[string]any{"a": "1"}, By: "CN=t", When: "2026-07-16T00:00:00Z",
		Scope: seedID, Prev: seedID,
	}, priv)
	if err != nil {
		t.Fatal(err)
	}
	r, err := nreg.Open(f.cfg.NektonDir)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := r.Add(scoped); err != nil {
		t.Fatal(err)
	}
	if _, indexed := r.Claim(scopedID); indexed {
		t.Fatal("the claim resolved, so it is not deferred and this test proves nothing")
	}
	if _, _, ok := r.DeferredClaim(scopedID); !ok {
		t.Fatal("the claim is not deferred either - the premise is gone")
	}

	got, err := f.anchor(t, scopedID)
	if err != nil {
		t.Fatalf("anchoring a deferred claim failed: %v", err)
	}
	if got.Kind != "claim" || got.DeferredScope == "" {
		t.Fatalf("not routed as a deferred claim: %+v", got)
	}
	r2, err := nreg.Open(f.cfg.NektonDir)
	if err != nil {
		t.Fatal(err)
	}
	if m := r2.Material(scopedID); len(m) != 1 || m[0].Scheme != "rekor-entry" {
		t.Fatalf("material after reopen: %#v", m)
	}
	if rec, _, ok := r2.DeferredClaim(scopedID); !ok || rec.Envelope.Payload != scoped.Payload || f.submitted[0].Payload != scoped.Payload {
		t.Error("the envelope the proof binds to is not the one submitted, or did not survive")
	}
}

// TestAnchor_AClaimIsAnchoredWithTheBytesTheStoreHolds is kton's TestClaimAnchorChecksBytesToo. A claim id is
// sha256(canon(Statement)), the CANONICAL hash, so two signed envelopes carrying the same Statement in different
// serializations share an id and differ in bytes, and a Rekor entry binds the bytes it was handed. kton refused
// the variant its store did not hold; here the store's bytes are the ones submitted.
func TestAnchor_AClaimIsAnchoredWithTheBytesTheStoreHolds(t *testing.T) {
	f := newFixture(t)
	priv := f.key(t, f.cfg.NektonKey)
	compactEnv, id, err := nclaim.SignWith(nclaim.Spec{
		Subject: []nclaim.SubjectSpec{{URI: "urn:x"}}, Predicate: "https://kton.dev/v/note",
		Object: map[string]any{"a": "1"}, By: "CN=t", When: "2026-07-16T00:00:00Z"}, priv)
	if err != nil {
		t.Fatal(err)
	}
	compact, err := base64.StdEncoding.DecodeString(compactEnv.Payload)
	if err != nil {
		t.Fatal(err)
	}
	var pretty bytes.Buffer
	if err := json.Indent(&pretty, compact, "", "  "); err != nil {
		t.Fatal(err)
	}
	indented := signed(priv, pretty.Bytes())
	if nclaim.ClaimID(pretty.Bytes()) != id || indented.Payload == compactEnv.Payload {
		t.Fatal("the two serializations do not share an id, or do not differ - the premise is gone")
	}
	r, err := nreg.Open(f.cfg.NektonDir)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := r.Add(compactEnv); err != nil {
		t.Fatal(err)
	}

	got, err := f.anchor(t, id)
	if err != nil {
		t.Fatal(err)
	}
	if got.Kind != "claim" || got.DeferredScope != "" {
		t.Fatalf("result: %+v", got)
	}
	if len(f.submitted) != 1 || f.submitted[0].Payload != compactEnv.Payload {
		t.Fatal("what went to the log is not the bytes the store holds")
	}
	r2, err := nreg.Open(f.cfg.NektonDir)
	if err != nil {
		t.Fatal(err)
	}
	if n := len(r2.Material(id)); n != 1 {
		t.Fatalf("material after reopen: %d entries", n)
	}
}

// TestAnchor_RefusesARecordThisRepositoryDidNotSign: Rekor re-verifies the signature against the verifier it is
// handed, and the entry binds to that verifier. A record another key signed is refused before anything goes to the
// log rather than submitted under a key that is not its signer's.
func TestAnchor_RefusesARecordThisRepositoryDidNotSign(t *testing.T) {
	f := newFixture(t)
	_, stranger, _ := ed25519.GenerateKey(rand.Reader)
	env := variant(t, stranger, nil)
	r, err := preg.Open(f.cfg.PlanktonDir)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := r.Add(env); err != nil {
		t.Fatal(err)
	}
	if _, err := f.anchor(t, fotonID(t, env)); err == nil || !strings.Contains(err.Error(), "not signed by this repository") {
		t.Fatalf("want a refusal naming the signer, got %v", err)
	}
	if len(f.submitted) != 0 {
		t.Fatal("a record this repository did not sign was submitted to the log")
	}
}
