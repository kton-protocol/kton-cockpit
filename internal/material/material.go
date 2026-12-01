// Package material carries external evidence about a record, and evaluates as much of it as this
// repo is actually able to evaluate.
//
// kton §8.1 makes verification material deliberately open: the kernel stores opaque bytes under a
// scheme token it never interprets, and `plankton attach` refuses nothing for being unfamiliar,
// because "refusing unknown evidence would make this list a protocol version". This package keeps
// that stance and adds the half the kernel leaves to a cockpit — deciding what any of it is worth.
//
// It holds to three rules, and the third is the one that makes the other two safe:
//
//  1. Carry anything. A scheme nobody here has heard of is attached exactly like a familiar one.
//  2. Check whatever can be checked, by what the bytes ARE rather than by what the scheme token
//     claims. A certificate is recognised by parsing as a certificate; if it parses, it is checked,
//     whatever it was filed under.
//  3. Say which of the two happened, per item. CARRIED and VERIFIED are different answers and are
//     never collapsed: counting unevaluated evidence as verified overstates, and dropping it
//     understates, and a reader cannot tell either from a record that simply says nothing.
//
// It adds no cryptography of its own. The chain check is crypto/x509's, against roots this repo's
// config names — never the host's root store, which would make the verdict depend on which machine
// ran the query.
package material

import (
	"context"
	"crypto/ed25519"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/pem"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/kton-protocol/kton-cockpit/internal/binaries"
	"github.com/kton-protocol/kton-cockpit/internal/config"
	"github.com/kton-protocol/kton-cockpit/internal/index"
	"github.com/kton-protocol/kton-cockpit/internal/recordhook"
)

// A Report is produced HERE, for THIS query, and is never written anywhere. Nothing in this package
// stores a verdict: Attach writes the configured bytes and only those, so what a peer receives when
// a record is mirrored is the evidence, never the judgement.
//
// That is the correct behaviour and it is also the one operators assume backwards. A verdict is a
// statement about what THIS repository's configuration trusts — which roots it named, which keys are
// in its tiers — and carrying it to a peer would be asserting that repository's conclusions inside
// another one's trust boundary. A peer re-evaluates with its own roots and may legitimately reach a
// different answer about the identical bytes. Said out loud here because "verified" reads like a
// property of the record, and it is a property of the reading.

// Attach records every attachment this repo's config declares onto one record.
//
// Attaching is all-or-nothing on the first failure, and the error says the record already exists:
// material binds to a content address, so a record whose evidence failed to attach is complete and
// valid — it simply carries less than intended, and a caller must be able to tell that from a
// record that was never written.
func Attach(ctx context.Context, cfg *config.Config, r *binaries.Runner, recordID string, kind recordhook.Kind) error {
	for _, a := range cfg.Attachments() {
		var err error
		switch kind {
		case recordhook.Claim:
			err = r.AttachClaim(ctx, recordID, a.Scheme, a.MediaType, a.File)
		default:
			err = r.AttachFoton(ctx, recordID, a.Scheme, a.MediaType, a.File)
		}
		if err != nil {
			return fmt.Errorf("record %s is registered, but attaching %s evidence from %s failed: %w",
				recordID, a.Scheme, a.File, err)
		}
	}
	return nil
}

// locatorScheme is kton-locator/v1 (ffoton.LocatorScheme); spelled here so material stays free of
// the authoring package.
const locatorScheme = "kton-locator/v1"

// Describe reads back everything attached to a record and evaluates what it can.
//
// verifyingKeyPath is the pubkey that ACTUALLY verified this record (verify.ResolveTier's second
// return), not a declared keyid. It is what an attached certificate is checked to bind to: a
// certificate that names a person but belongs to some other key says nothing about this record, and
// binding to a declared identity would reintroduce exactly the "declared, not verified" hole the
// verify package exists to close. An empty path means the record verified against no configured
// key, and then no certificate can be bound and every item reports as carried.
func Describe(ctx context.Context, cfg *config.Config, r index.Reader, recordID string, kind recordhook.Kind, verifyingKeyPath string) ([]recordhook.Report, error) {
	var stored []binaries.StoredMaterial
	var err error
	switch kind {
	case recordhook.Claim:
		stored, err = r.MaterialForClaim(ctx, recordID)
	default:
		stored, err = r.MaterialForFoton(ctx, recordID)
	}
	if err != nil {
		return nil, err
	}
	if len(stored) == 0 {
		return nil, nil
	}

	signer := signingKey(verifyingKeyPath)
	roots := cfg.X509Roots()

	out := make([]recordhook.Report, 0, len(stored))
	for _, s := range stored {
		// Locators ride the material channel (kton §8.1) but are not evidence about who signed or
		// when; ask reports them on their own, verified against the tiers (verify.Locators).
		if s.Scheme == locatorScheme {
			continue
		}
		out = append(out, evaluate(s, signer, roots))
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

// evaluate decides one item's verdict from the BYTES, not from the scheme token.
//
// The order matters: try to recognise the artifact first, and fall back to the token only for a
// note. A certificate filed under a house-specific scheme name is still a certificate and is still
// checked; a scheme this cockpit knows the name of but cannot parse is still only carried.
func evaluate(s binaries.StoredMaterial, signer ed25519.PublicKey, roots *x509.CertPool) recordhook.Report {
	rep := recordhook.Report{Scheme: s.Scheme, MediaType: s.MediaType, Verdict: recordhook.Carried}

	raw, err := base64.StdEncoding.DecodeString(s.Material)
	if err != nil {
		// Stored material that will not even base64-decode is corrupt, and saying so is the point:
		// kton §8.1 guarantees material never affects a record's validity, so the record stands — but the
		// evidence is unusable and a reader must not read silence as absence.
		rep.Verdict = recordhook.Failed
		rep.Reason = recordhook.Unreadable
		rep.CheckedBy = "base64 decode"
		rep.Detail = "the stored bytes are not valid base64, so this evidence cannot be read at all"
		return rep
	}
	rep.Bytes = len(raw)

	cert, ok := parseCertificate(raw)
	if !ok {
		rep.Detail = carriedNote(s.Scheme)
		return rep
	}
	return checkCertificate(rep, cert, signer, roots)
}

// parseCertificate accepts a certificate however it was stored — PEM or bare DER. Refusing one
// spelling would be prescribing a form, which is the thing this package does not do.
func parseCertificate(raw []byte) (*x509.Certificate, bool) {
	rest := raw
	for {
		blk, next := pem.Decode(rest)
		if blk == nil {
			break
		}
		if blk.Type == "CERTIFICATE" {
			if c, err := x509.ParseCertificate(blk.Bytes); err == nil {
				return c, true
			}
		}
		rest = next
	}
	if c, err := x509.ParseCertificate(raw); err == nil {
		return c, true
	}
	return nil, false
}

// checkCertificate answers two independent questions and reports the weaker of the two answers.
//
//  1. Does this certificate belong to the key that actually signed the record? Without that, the
//     certificate is about someone else and proves nothing here, however impeccable its chain.
//  2. Does it chain to a root THIS repo configured, within its validity window?
//
// Both must hold for VERIFIED. A binding failure is FAILED — the evidence was checked and is not
// about this record. No configured root is CARRIED, not failed: nothing was checked, and a repo
// that has declared no trust anchor has not made a judgement to report.
func checkCertificate(rep recordhook.Report, cert *x509.Certificate, signer ed25519.PublicKey, roots *x509.CertPool) recordhook.Report {
	subject := cert.Subject.String()

	if signer == nil {
		rep.Detail = fmt.Sprintf("certificate for %q; not bound, because this record verified against no configured trust-tier key", subject)
		return rep
	}
	certKey, isEd := cert.PublicKey.(ed25519.PublicKey)
	if !isEd || !certKey.Equal(signer) {
		rep.Verdict = recordhook.Failed
		rep.Reason = recordhook.NotBound
		rep.CheckedBy = "key binding"
		rep.Detail = fmt.Sprintf(
			"certificate for %q does not belong to the key that signed this record — it may be a valid "+
				"certificate for someone else, but it says nothing about this record", subject)
		return rep
	}

	if roots == nil {
		rep.CheckedBy = "key binding"
		rep.Detail = fmt.Sprintf(
			"certificate for %q belongs to the signing key; its chain was NOT checked, because this repo "+
				"configures no material.x509Roots to judge it against", subject)
		return rep
	}

	chains, err := cert.Verify(x509.VerifyOptions{
		Roots:     roots,
		KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageAny},
	})
	if err != nil {
		rep.Verdict = recordhook.Failed
		rep.Reason = recordhook.Chain
		rep.CheckedBy = "crypto/x509 chain verify against material.x509Roots"
		rep.Detail = fmt.Sprintf("certificate for %q belongs to the signing key but does not verify: %v", subject, err)
		return rep
	}

	rep.Verdict = recordhook.Verified
	rep.CheckedBy = "crypto/x509 chain verify against material.x509Roots, plus key binding"
	rep.Detail = fmt.Sprintf("%s, issued by %s, valid until %s (%d chain(s))",
		subject, cert.Issuer.String(), cert.NotAfter.UTC().Format(time.RFC3339), len(chains))
	return rep
}

// carriedNote says why an item was not evaluated, and for the one scheme this cockpit writes
// itself, when it WAS evaluated even though it is not being re-checked now.
//
// That distinction is not cosmetic: `kton anchor` verifies the inclusion proof, the Signed Entry
// Timestamp and the entry's binding to this envelope BEFORE the proof is ever attached, and refuses
// rather than prints on any of the three. So a stored rekor-entry was verified once, at write time.
// It is not re-verified on read because no kernel command re-verifies a stored entry, and doing the
// ECDSA check here would be this cockpit growing its own transparency-log cryptography. Reported
// this way, a reader learns both facts instead of guessing from a bare "carried".
func carriedNote(scheme string) string {
	if scheme == "rekor-entry" {
		return "a Rekor entry, verified by `kton anchor` (inclusion proof, SET, and binding to this " +
			"record) at the moment it was attached; not re-checked on read — kton §8.1: presence is " +
			"not a check"
	}
	return fmt.Sprintf("carried as-is: nothing here can evaluate %q evidence, and it is attached so a consumer that can, may", scheme)
}

// signingKey reads a plankton/nekton pubkey file, which holds the 32-byte Ed25519 key as hex.
// Returns nil for an empty path or anything unreadable: nil means "no binding can be checked",
// which callers already report as carried.
func signingKey(path string) ed25519.PublicKey {
	if path == "" {
		return nil
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	raw, err := hex.DecodeString(strings.TrimSpace(string(b)))
	if err != nil || len(raw) != ed25519.PublicKeySize {
		return nil
	}
	return ed25519.PublicKey(raw)
}

// Preflight evaluates the attachments a repository has configured, against that repository's own
// signing keys — the same evaluation Describe performs on a real record, run before any record
// exists.
//
// It exists because the failure it catches is silent otherwise. A certificate issued for the wrong
// key, or a repository that attached a certificate and configured no root to judge it against,
// produces records that are perfectly valid and report CARRIED forever. Nothing fails, and the
// identity the operator thought they had established is simply never asserted. `cockpit doctor` is
// where that should surface, not a query months later.
//
// Both signing keys are tried, because a certificate is normally issued for one of them and the
// other will legitimately not match: the strongest answer across the two is the one reported.
func Preflight(cfg *config.Config) []recordhook.Report {
	signers := []ed25519.PublicKey{
		signingKey(pubHalf(cfg.PlanktonKey)),
		signingKey(pubHalf(cfg.NektonKey)),
	}
	roots := cfg.X509Roots()

	out := make([]recordhook.Report, 0, len(cfg.Raw.Material.Attach))
	for _, a := range cfg.Attachments() {
		b, err := os.ReadFile(a.File)
		if err != nil {
			out = append(out, recordhook.Report{
				Scheme: a.Scheme, MediaType: a.MediaType, Verdict: recordhook.Failed, Reason: recordhook.Unreadable,
				CheckedBy: "reading the configured file",
				Detail:    fmt.Sprintf("%s cannot be read: %v", a.File, err),
			})
			continue
		}
		s := binaries.StoredMaterial{
			Scheme: a.Scheme, MediaType: a.MediaType,
			Material: base64.StdEncoding.EncodeToString(b),
		}
		out = append(out, best(s, signers, roots))
	}
	return out
}

// best reports the strongest verdict any of this repo's signing keys produces. A certificate issued
// for the plankton key does not belong to the nekton key, and reporting that as FAILED because the
// other key was tried second would be an artefact of iteration order rather than a finding.
func best(s binaries.StoredMaterial, signers []ed25519.PublicKey, roots *x509.CertPool) recordhook.Report {
	rank := map[recordhook.Verdict]int{recordhook.Failed: 0, recordhook.Carried: 1, recordhook.Verified: 2}
	var top recordhook.Report
	for i, signer := range signers {
		got := evaluate(s, signer, roots)
		if i == 0 || rank[got.Verdict] > rank[top.Verdict] {
			top = got
		}
	}
	return top
}

// pubHalf turns the configured private key path into its public half: keygen writes `x.key` and
// `x.pub` side by side.
func pubHalf(privateKeyPath string) string {
	return strings.TrimSuffix(privateKeyPath, ".key") + ".pub"
}

// Hook is the record hook of the material module: it attaches the configured evidence to a written record.
func Hook(ctx context.Context, cfg *config.Config, r *binaries.Runner, id string, kind recordhook.Kind) (*recordhook.Result, error) {
	if err := Attach(ctx, cfg, r, id, kind); err != nil {
		return nil, &recordhook.Failure{Code: "material", Clause: "SPEC §11", Err: err}
	}
	return nil, nil
}
