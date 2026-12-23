package cockpit

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"kton.dev/plankton/core"

	"github.com/kton-protocol/kton-cockpit/internal/binaries"
	"github.com/kton-protocol/kton-cockpit/internal/config"
	"github.com/kton-protocol/kton-cockpit/internal/repofile"
	"github.com/kton-protocol/kton-cockpit/internal/verify/signedby"
)

// iriSubject is a subject that names something by IRI: a scheme with an authority, or one of the
// schemes a name stands on its own in.
var iriSubject = regexp.MustCompile(`^([a-zA-Z][a-zA-Z0-9+.-]*://\S+|(urn|tag|did|mailto):\S+)$`)

// resolveSubject is what a say request's subject names (SPEC §8): a record or claim id
// (sha256:<hex>, in lower case), an IRI as it is, or a file in this repository, which stands for its
// bytes and is reported back. Anything else is refused rather than signed as a literal: a claim about
// the text "data.txt" is about nothing ask can find (userinterface's v0.5.0 probe).
func resolveSubject(cfg *config.Config, subject string) (id, resolvedFrom, why string) {
	if strings.HasPrefix(subject, "sha256:") {
		n, ok := core.NormalizeContentHash(subject)
		if !ok {
			return "", "", fmt.Sprintf("subject %q is not a sha256: id (64 hex digits)", subject)
		}
		return n, "", ""
	}
	if id, ok := contentNodeID(subject); ok {
		return id, "", ""
	}
	if iriSubject.MatchString(subject) {
		return subject, "", ""
	}
	h, rel, err := repofile.Hash(cfg.RepoRoot, subject, true)
	switch {
	case errors.Is(err, repofile.ErrNotFound):
		return "", "", fmt.Sprintf("subject %q is not a sha256: id, an IRI, or a file in this repository", subject)
	case err != nil && strings.Contains(err.Error(), "is a directory"):
		return "", "", fmt.Sprintf("subject %q is a directory; for a run folder say about its record (cockpit run list --json gives it)", subject)
	case err != nil:
		return "", "", fmt.Sprintf("subject: %v", err)
	}
	return h, rel, ""
}

// contentNodePrefix is the IRI the RDF projection gives a record or claim, https://kton.dev/o/<hex> (SPEC §9.11): the
// thread column of the threads and lane queries prints a thread so.
const contentNodePrefix = "https://kton.dev/o/"

// contentNodeID is the id a content node names: https://kton.dev/o/<64 hex> is the record or claim sha256:<hex>, so
// say signs it as that id. Signed as the IRI, an answer on a thread named as new-for prints it was about another
// subject than the thread's id, and the thread view listed it as a thread of its own (v0.5.46, real use).
func contentNodeID(v string) (string, bool) {
	h, ok := strings.CutPrefix(v, contentNodePrefix)
	if !ok || len(h) != 64 || !isBareHex(h) {
		return "", false
	}
	return "sha256:" + strings.ToLower(h), true
}

// IsIRI reports whether s names something by IRI as a say subject may (SPEC §8): a scheme with an
// authority, or urn:, tag:, did: or mailto:. The shell form uses it so every form takes the same.
func IsIRI(s string) bool { return iriSubject.MatchString(s) }

// isPartialID says v begins as a kton id (sha256:) and is not a whole one.
func isPartialID(v string) bool {
	if !strings.HasPrefix(strings.ToLower(v), "sha256:") {
		return false
	}
	_, ok := core.NormalizeContentHash(v)
	return !ok
}

// isBareHex says v is hex digits and nothing else.
func isBareHex(v string) bool {
	return v != "" && strings.Trim(strings.ToLower(v), "0123456789abcdef") == ""
}

// isRefValue says v may be the value of a ref field (SPEC §8): a record or claim named by its whole id
// (sha256: and 64 hex digits), or something named by IRI as a subject may be. A bare hex string, a short
// id or any other text is not: the kernel would sign it as a literal that links to nothing (coordination
// 20cdcf99, v0.5.28 dry run).
func isRefValue(v string) bool {
	if strings.HasPrefix(strings.ToLower(v), "sha256:") {
		_, ok := core.NormalizeContentHash(v)
		return ok
	}
	return IsIRI(v)
}

// undeclaredPrefix words why a ref value written as a CURIE names nothing: the alias file declares no such
// prefix, or the set's Resolve would have turned it into an IRI. It only words the refusal; whether a value
// resolves is the kernel set's to say. "" for a value with no prefix.
func undeclaredPrefix(v string) string {
	pfx, _, ok := strings.Cut(v, ":")
	if !ok || pfx == "" || strings.ContainsAny(pfx, " /") {
		return ""
	}
	return fmt.Sprintf(": prefix %q is not declared in its \"prefixes\"", pfx)
}

// fullIDHint names the one record or claim a short id is the start of, so the refusal says which id to
// paste; "" when none or more than one is. A short id is never signed in its place: a prefix that is
// unique today need not be tomorrow. Only this repository's own registry is searched, as it is on disk
// (no source is fetched to word a refusal), and only what a trusted key signed is offered (kton-review
// N1/N2 on #230).
func fullIDHint(ctx context.Context, cfg *config.Config, v string) string {
	prefix := strings.ToLower(strings.TrimRight(strings.TrimSpace(v), ".…"))
	switch {
	case isPartialID(v):
	case isBareHex(prefix):
		// A ref given as bare hex digits is the start of an id without its sha256: (coordination 20cdcf99).
		prefix = "sha256:" + prefix
	default:
		return ""
	}
	hexPart := strings.TrimPrefix(prefix, "sha256:")
	if len(hexPart) < 6 || strings.Trim(hexPart, "0123456789abcdef") != "" {
		return ""
	}
	keys, err := binaries.TrustKeys(cfg, "")
	if err != nil {
		return ""
	}
	idx := signedby.Index(keys)
	trusted := func(env core.Envelope) bool { return idx.Signer(env) != "" }
	seen := map[string]bool{}
	if p, err := binaries.OpenPlanktonSource(cfg.PlanktonDir); err == nil {
		for _, r := range p.Records(0) {
			id := strings.ToLower(r.FotonID)
			if strings.HasPrefix(id, prefix) {
				if env, ok := p.Envelope(r.FotonID); ok && trusted(env) {
					seen[id] = true
				}
			}
		}
	}
	if n, err := binaries.OpenNektonSource(cfg.NektonDir); err == nil {
		for _, r := range n.RawRecords() {
			id := strings.ToLower(r.ClaimID)
			if strings.HasPrefix(id, prefix) && trusted(r.Envelope) {
				seen[id] = true
			}
		}
	}
	switch len(seen) {
	case 0:
		return "; nothing a trusted key signed in this repository's registry begins so (federation sources are not searched)"
	case 1:
		for id := range seen {
			return "; the one record or claim in this repository's registry that begins so is " + id + ": give it whole"
		}
	}
	return fmt.Sprintf("; %d records and claims in this repository's registry begin so: give the whole id", len(seen))
}
