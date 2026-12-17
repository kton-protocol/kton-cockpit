// Package sigstore is the network half of anchoring in a Sigstore Rekor transparency log: submitting a
// DSSE envelope as a `dsse` entry, fetching an entry back, and fetching the key a log serves for itself.
// It moved here from the kernel (kton.dev/kton/sigstore, kton #103/#104): a kernel opens no port, and
// submitting to a log is a request this host makes, so it is the cockpit's.
//
// The verification half stays in the kernel: the entry's Signed Entry Timestamp (VerifySET), its RFC 6962
// inclusion proof (VerifyInclusion) and that it is about this record and this verifier (VerifyBinds) are
// methods of kton.dev/kton/sigstore's Entry, and this package hands back that type. So does the verifier PEM
// (Ed25519VerifierPEM). Nothing here checks anything; internal/anchor calls the kernel's checks on what this
// package fetched.
//
// This file is the transport: the HTTP requests. What they send and how their answers are read is wire.go,
// copied from the kernel until its next release offers it.
package sigstore

import (
	"bytes"
	"crypto/ecdsa"
	"fmt"
	"io"
	"net/http"
	"time"

	ksigstore "kton.dev/kton/sigstore"
	"kton.dev/plankton/core"
)

// Entry is a Rekor log entry (as created or fetched). It is the kernel's type, so the kernel's checks
// (VerifySET, VerifyInclusion, VerifyBinds) are its methods.
type Entry = ksigstore.Entry

// DefaultRekorURL is the public Sigstore Rekor instance.
const DefaultRekorURL = "https://rekor.sigstore.dev"

func httpClient() *http.Client { return &http.Client{Timeout: 30 * time.Second} }

// Anchor submits a DSSE envelope to Rekor as a `dsse` entry and returns the created log entry.
// Rekor re-verifies the DSSE signature against verifierPEM before accepting - so a successful
// anchor is itself third-party evidence the signature is valid.
func Anchor(rekorURL string, env core.Envelope, verifierPEM []byte) (*Entry, error) {
	if rekorURL == "" {
		rekorURL = DefaultRekorURL
	}
	body, err := proposedEntry(env, verifierPEM)
	if err != nil {
		return nil, err
	}
	resp, err := httpClient().Post(rekorURL+"/api/v1/log/entries", "application/json", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("rekor POST %s: %s", resp.Status, string(raw))
	}
	return parseEntries(raw)
}

// GetByUUID fetches an entry by its UUID.
func GetByUUID(rekorURL, uuid string) (*Entry, error) {
	if rekorURL == "" {
		rekorURL = DefaultRekorURL
	}
	resp, err := httpClient().Get(rekorURL + "/api/v1/log/entries/" + uuid)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("rekor GET %s: %s", resp.Status, string(raw))
	}
	return parseEntries(raw)
}

// PublicKey fetches Rekor's ECDSA public key (PEM) used to sign the SET.
func PublicKey(rekorURL string) (*ecdsa.PublicKey, error) {
	if rekorURL == "" {
		rekorURL = DefaultRekorURL
	}
	resp, err := httpClient().Get(rekorURL + "/api/v1/log/publicKey")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	pemBytes, _ := io.ReadAll(resp.Body)
	return parseRekorPublicKey(pemBytes)
}
