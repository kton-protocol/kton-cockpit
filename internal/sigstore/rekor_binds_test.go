package sigstore

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	ksigstore "kton.dev/kton/sigstore"
	"kton.dev/plankton/core"
)

// synthBody builds a Rekor `dsse` entry Body (base64) with the given payload hash + verifier.
func synthBody(payloadHashHex string, verifierPEM []byte) string {
	m := map[string]any{"kind": "dsse", "apiVersion": "0.0.1", "spec": map[string]any{
		"payloadHash": map[string]any{"algorithm": "sha256", "value": payloadHashHex},
		"signatures":  []any{map[string]any{"verifier": base64.StdEncoding.EncodeToString(verifierPEM)}},
	}}
	b, _ := json.Marshal(m)
	return base64.StdEncoding.EncodeToString(b)
}

// synthResponse is what Rekor answers: {uuid: entry}.
func synthResponse(body string) []byte {
	b, _ := json.Marshal(map[string]any{"u-1": map[string]any{
		"body": body, "logID": "l", "logIndex": 7, "integratedTime": 1788000000,
		"verification": map[string]any{"signedEntryTimestamp": "c2V0"},
	}})
	return b
}

// TestVerifyBinds is the kernel's test of the same name (kton's sigstore/rekor_binds_test.go), on this side of
// the split: the entry is read by this package from what a log answered and the verifier is made by this
// package, and the check is the kernel's VerifyBinds. A replayed entry about another record, or one carrying
// another verifier, must not bind.
func TestVerifyBinds(t *testing.T) {
	pub, _, _ := ed25519.GenerateKey(rand.Reader)
	vpem, err := ksigstore.Ed25519VerifierPEM(pub)
	if err != nil {
		t.Fatal(err)
	}
	payload := []byte(`{"_type":"x","subject":[]}`)
	env := core.Envelope{PayloadType: core.PayloadType, Payload: base64.StdEncoding.EncodeToString(payload)}
	sum := sha256.Sum256(payload)

	entryOf := func(body string) *Entry {
		t.Helper()
		e, err := parseEntries(synthResponse(body))
		if err != nil {
			t.Fatal(err)
		}
		return e
	}

	// genuine entry for THIS record -> binds
	if err := entryOf(synthBody(hex.EncodeToString(sum[:]), vpem)).VerifyBinds(env, vpem); err != nil {
		t.Fatalf("a matching entry must bind: %v", err)
	}
	// replayed entry for a DIFFERENT payload -> rejected
	other := sha256.Sum256([]byte("some other record"))
	if err := entryOf(synthBody(hex.EncodeToString(other[:]), vpem)).VerifyBinds(env, vpem); err == nil {
		t.Error("an entry about a different payload must be rejected (replay)")
	}
	// right payload but a DIFFERENT verifier key -> rejected
	pub2, _, _ := ed25519.GenerateKey(rand.Reader)
	vpem2, _ := ksigstore.Ed25519VerifierPEM(pub2)
	if err := entryOf(synthBody(hex.EncodeToString(sum[:]), vpem2)).VerifyBinds(env, vpem); err == nil {
		t.Error("an entry carrying a different verifier must be rejected")
	}
}

// TestAnchor_SubmitsTheWholeEnvelopeAsADSSEEntry: what goes to the log is the envelope itself with this
// verifier (SPEC §11.3, disclosure), and the entry Rekor answers is read whole, uuid included.
func TestAnchor_SubmitsTheWholeEnvelopeAsADSSEEntry(t *testing.T) {
	pub, _, _ := ed25519.GenerateKey(rand.Reader)
	vpem, _ := ksigstore.Ed25519VerifierPEM(pub)
	env := core.Envelope{PayloadType: core.PayloadType, Payload: base64.StdEncoding.EncodeToString([]byte(`{"a":1}`))}
	var got dsseProposed
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/log/entries" {
			http.Error(w, "unexpected "+r.Method+" "+r.URL.Path, http.StatusBadRequest)
			return
		}
		b, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(b, &got); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		w.WriteHeader(http.StatusCreated)
		w.Write(synthResponse("Ym9keQ=="))
	}))
	defer srv.Close()

	e, err := Anchor(srv.URL, env, vpem)
	if err != nil {
		t.Fatal(err)
	}
	if e.UUID != "u-1" || e.LogIndex != 7 || e.SET != "c2V0" || e.Body != "Ym9keQ==" {
		t.Fatalf("the entry was not read whole: %+v", e)
	}
	if got.Kind != "dsse" || got.APIVersion != "0.0.1" {
		t.Fatalf("submitted kind %q version %q", got.Kind, got.APIVersion)
	}
	var sent core.Envelope
	if err := json.Unmarshal([]byte(got.Spec.ProposedContent.Envelope), &sent); err != nil || sent.Payload != env.Payload {
		t.Fatalf("the envelope submitted is not the one given: %v", err)
	}
	if len(got.Spec.ProposedContent.Verifiers) != 1 || got.Spec.ProposedContent.Verifiers[0] != base64.StdEncoding.EncodeToString(vpem) {
		t.Fatal("the verifier submitted is not the one given")
	}

	// A log that refuses is an error, never an entry.
	refusing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "signature does not verify", http.StatusBadRequest)
	}))
	defer refusing.Close()
	if _, err := Anchor(refusing.URL, env, vpem); err == nil {
		t.Fatal("a refused submission came back as an entry")
	}
}
