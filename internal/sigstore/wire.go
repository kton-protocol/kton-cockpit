package sigstore

// wire.go is what the transport (rekor.go) sends to a Rekor log and how it reads the answers, copied from the
// kernel's sigstore package at v0.5.7 so it works against the current release (kton #103/#104). The next kton
// release offers each of them in kton.dev/kton/sigstore, and this file is then replaced by them:
//
//	proposedEntry       -> sigstore.ProposedEntry(env, verifierPEM)
//	parseEntries        -> sigstore.ParseEntries(raw)
//	parseRekorPublicKey -> sigstore.ParseRekorPublicKey(pem)

import (
	"crypto/ecdsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"

	ksigstore "kton.dev/kton/sigstore"
	"kton.dev/plankton/core"
)

// --- Rekor REST shapes (only the fields we use) ---

type dsseProposed struct {
	APIVersion string `json:"apiVersion"`
	Kind       string `json:"kind"`
	Spec       struct {
		ProposedContent struct {
			Envelope  string   `json:"envelope"`
			Verifiers []string `json:"verifiers"`
		} `json:"proposedContent"`
	} `json:"spec"`
}

type logEntryAnon struct {
	Body           string `json:"body"`
	LogID          string `json:"logID"`
	LogIndex       int64  `json:"logIndex"`
	IntegratedTime int64  `json:"integratedTime"`
	Verification   struct {
		SignedEntryTimestamp string                    `json:"signedEntryTimestamp"`
		InclusionProof       *ksigstore.InclusionProof `json:"inclusionProof"`
	} `json:"verification"`
}

// proposedEntry is the body of the POST to <rekor>/api/v1/log/entries: env as a `dsse` entry with verifierPEM.
func proposedEntry(env core.Envelope, verifierPEM []byte) ([]byte, error) {
	envBytes, err := json.Marshal(env)
	if err != nil {
		return nil, err
	}
	var pe dsseProposed
	pe.APIVersion = "0.0.1"
	pe.Kind = "dsse"
	pe.Spec.ProposedContent.Envelope = string(envBytes)
	pe.Spec.ProposedContent.Verifiers = []string{base64.StdEncoding.EncodeToString(verifierPEM)}
	return json.Marshal(pe)
}

// parseEntries decodes the {uuid: entry} map Rekor returns.
func parseEntries(raw []byte) (*Entry, error) {
	var m map[string]logEntryAnon
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, fmt.Errorf("decode rekor response: %w (%s)", err, string(raw))
	}
	for uuid, le := range m {
		e := &Entry{
			UUID:           uuid,
			Body:           le.Body,
			LogID:          le.LogID,
			LogIndex:       le.LogIndex,
			IntegratedTime: le.IntegratedTime,
			SET:            le.Verification.SignedEntryTimestamp,
			Inclusion:      le.Verification.InclusionProof,
		}
		return e, nil
	}
	return nil, fmt.Errorf("rekor returned no entry")
}

// parseRekorPublicKey reads Rekor's ECDSA public key from PEM, as <rekor>/api/v1/log/publicKey serves it.
func parseRekorPublicKey(pemBytes []byte) (*ecdsa.PublicKey, error) {
	blk, _ := pem.Decode(pemBytes)
	if blk == nil {
		return nil, fmt.Errorf("rekor publicKey: not PEM")
	}
	pub, err := x509.ParsePKIXPublicKey(blk.Bytes)
	if err != nil {
		return nil, err
	}
	ec, ok := pub.(*ecdsa.PublicKey)
	if !ok {
		return nil, fmt.Errorf("rekor publicKey: not ECDSA")
	}
	return ec, nil
}
