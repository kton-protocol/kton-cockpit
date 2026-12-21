package fetchmod

// fetch.go is the RESOLVER - the one place a location claim's URL is dereferenced. The kernels are strictly
// neutral: they CARRY a URI as an opaque signed string and never execute it. A location is a signed nekton
// claim (subject = content hash, object = its URL); this reads those claims, dereferences each suggested URL via
// a resolver backend that lives here, and verifies sha256(bytes) == hash before trusting a byte. Multiple claims
// = multiple signed suggestions. Moved from kton's reference/cmd/kton/fetch.go (kton #103/#104); the behaviour
// is kton's, except that which claims are locations is no longer a term built in here (PRINCIPLES.md 4): it is
// read from the installed claim templates (locations.go).

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"kton.dev/nekton/claim"
	nreg "kton.dev/nekton/registry"
	"kton.dev/plankton/blobstore"
	"kton.dev/plankton/core"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/internal/binaries"
	"github.com/kton-protocol/kton-cockpit/internal/verify/signedby"
)

// Request is what Fetch is asked.
type Request struct {
	// Hash is the content hash to resolve: sha256:<hex>, or bare hex.
	Hash string `json:"hash"`
	// TrustKeys is a directory of *.pub keys (hex ed25519, as plankton and nekton write them): only a located-at
	// claim one of them signed is dereferenced. Without it nothing is.
	TrustKeys string `json:"trustKeys,omitempty"`
	// AllowLocal also accepts file:// and addresses on this host or its network. A signature about CONTENT
	// cannot vouch for a path on this machine, so this is the operator's second, explicit yes.
	AllowLocal bool `json:"allowLocal,omitempty"`
}

// Location is one location claim about the hash and what became of it.
type Location struct {
	URI string `json:"uri"`
	// Template is the installed template whose predicate the claim carries.
	Template string `json:"template"`
	// By is the claim's self-asserted `by`, never checked.
	By string `json:"by,omitempty"`
	// Signer is the keyid of a trusted key that VERIFIED the claim, never the envelope's declared keyid (kton §8:
	// that field is not covered by the signature). Empty: unverified, and never dereferenced.
	Signer string `json:"signer,omitempty"`
	// Outcome is what dereferencing it gave: "" (not tried), "ok", "unreachable: …", "HASH MISMATCH (got …) - rejected".
	Outcome string `json:"outcome,omitempty"`
}

// Result is what Fetch found and did. It is answered with an error too, so a caller can say what was tried.
type Result struct {
	Hash      string     `json:"hash"`
	Locations []Location `json:"locations"`
	// TrustKeys is how many keys --trust-keys held; 0: no trust policy was given, and nothing was dereferenced.
	TrustKeys int `json:"trustKeys"`
	// Verified is how many locations a trusted key signed.
	Verified int `json:"verified"`
	// Pinned is the location whose bytes were verified and pinned; "" when none was.
	Pinned string `json:"pinned,omitempty"`
	Bytes  int    `json:"bytes,omitempty"`
}

// Fetch resolves a content hash to its bytes via signed location claims in this repository's own claim
// registry, verifies them and pins them in its blob store (SPEC §12.12). Which claims are locations the installed
// claim templates say (locations.go); where none does, Fetch refuses naming what is missing. It is off until
// claims.allowedModules names fetch: module.off before that.
func Fetch(ctx context.Context, c *cockpit.Cockpit, in Request) (*Result, error) {
	cfg, err := c.Config(ctx)
	if err != nil {
		return nil, err
	}
	if !cockpit.ModuleOn(cfg, Name) {
		return nil, cockpit.ModuleOff(Name, `"claims": {"allowedModules": ["fetch"]}`)
	}
	set, err := binaries.New(cfg).Templates()
	if err != nil {
		return nil, err
	}
	kinds := locationTemplates(set)
	if len(kinds) == 0 {
		return nil, errNoLocationTemplate
	}
	return fetch(ctx, cfg.NektonDir, cfg.BlobsDir, kinds, in)
}

// fetch resolves a content hash to its bytes via signed location claims of the given kinds, verifies, and pins.
func fetch(ctx context.Context, nektonDir, blobsDir string, kinds []locationTemplate, in Request) (*Result, error) {
	hash := normalizeHash(in.Hash)
	res := &Result{Hash: hash, Locations: []Location{}}
	var trusted []ed25519.PublicKey
	if in.TrustKeys != "" {
		var kerr error
		if trusted, kerr = loadTrustKeys(in.TrustKeys); kerr != nil {
			return res, kerr
		}
		if len(trusted) == 0 {
			return res, fmt.Errorf("--trust-keys %s holds no *.pub keys; refusing to dereference on an empty trust policy", in.TrustKeys)
		}
		res.TrustKeys = len(trusted)
	}
	r, err := binaries.OpenNektonSource(nektonDir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return res, err
	}
	var locs []Location
	if r != nil {
		locs = locatedAt(r, hash, trusted, kinds)
	}
	if len(locs) == 0 {
		return res, fmt.Errorf("no location claim (%s) for %s in %s (nothing suggests where it is)", kindNames(kinds), hash, nektonDir)
	}
	res.Locations = locs
	if len(trusted) == 0 {
		// Without a trust policy this LISTS and dereferences nothing. Opening a URI a stranger
		// named is a request made from this host and, for file://, a read of this host's disk -
		// neither is undone by the hash check that follows.
		return res, fmt.Errorf("refusing to dereference an unverified locator: pass --trust-keys <dir> naming the signers whose locations you accept")
	}
	for _, l := range locs {
		if l.Signer != "" {
			res.Verified++
		}
	}
	if res.Verified == 0 {
		return res, fmt.Errorf("no location claim for %s verifies against --trust-keys", hash)
	}

	bs, err := blobstore.Open(blobsDir)
	if err != nil {
		return res, err
	}
	for i := range res.Locations {
		l := &res.Locations[i]
		if l.Signer == "" {
			continue
		}
		b, err := deref(ctx, l.URI, in.AllowLocal)
		if err != nil {
			l.Outcome = "unreachable: " + err.Error()
			continue
		}
		if got := core.HashBytes(b); got != hash {
			l.Outcome = "HASH MISMATCH (got " + got + ") - rejected"
			continue
		}
		if err := bs.PutVerified(hash, b); err != nil {
			return res, err
		}
		l.Outcome = "ok"
		res.Pinned, res.Bytes = l.URI, len(b)
		return res, nil
	}
	return res, fmt.Errorf("no suggested location resolved to bytes matching %s", hash)
}

// normalizeHash canonicalizes a content-hash argument so equivalent spellings compare equal: trims
// surrounding whitespace, adds the implicit "sha256:" for a bare hex digest, and lowercases (hex is
// lowercase by convention). Without this, an authentic blob given as bare hex, UPPERCASE hex, or with a
// stray newline read as CORRUPT / MISMATCH / absent.
func normalizeHash(h string) string {
	h = strings.TrimSpace(h)
	if !strings.Contains(h, ":") {
		h = "sha256:" + h
	}
	return strings.ToLower(h)
}

// locatedAt collects the signed location suggestions for `hash`: claims whose subject is that hash and whose
// predicate is one of the location templates', read through that template's URL field. Nothing else is read into
// them.
func locatedAt(r *nreg.Registry, hash string, trusted []ed25519.PublicKey, kinds []locationTemplate) []Location {
	var out []Location
	for _, rec := range r.About(hash) {
		st, _, err := claim.ParseEnvelope(rec.Envelope)
		if err != nil {
			continue
		}
		// Ingest stores signed claims WITHOUT verifying them (kton §8: the wire carries a keyid, not a key), so
		// "it is in the registry" says nothing about who put it there. Anyone able to put a claim in front of
		// this registry could otherwise choose the URI this process opens.
		signer := signedby.Signer(rec.Envelope, trusted)
		var body map[string]any
		if err := json.Unmarshal(st.Predicate, &body); err != nil {
			continue
		}
		pred := predURI(body)
		obj, _ := body["object"].(map[string]any)
		by, _ := body["by"].(string)
		for _, k := range kinds {
			if pred != k.Predicate {
				continue
			}
			uri, _ := obj[k.Field].(string)
			if uri == "" {
				continue
			}
			out = append(out, Location{URI: uri, Template: k.Name, By: by, Signer: signer})
			break
		}
	}
	return out
}

func predURI(body map[string]any) string {
	if p, ok := body["predicate"].(map[string]any); ok {
		if u, ok := p["uri"].(string); ok {
			return u
		}
	}
	return ""
}

// loadTrustKeys reads a directory of *.pub keys. Mirrors plankton's loader deliberately: a consumer
// should be able to point both tools at the same directory and mean the same thing by it.
func loadTrustKeys(dir string) ([]ed25519.PublicKey, error) {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var keys []ed25519.PublicKey
	for _, e := range ents {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".pub") {
			continue
		}
		b, rerr := os.ReadFile(filepath.Join(dir, e.Name()))
		if rerr != nil {
			return nil, rerr
		}
		pub, perr := core.ParsePublicKeyHex(strings.TrimSpace(string(b)))
		if perr != nil {
			return nil, fmt.Errorf("trust-keys: %s: %w", e.Name(), perr)
		}
		keys = append(keys, pub)
	}
	return keys, nil
}
