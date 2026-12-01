package binaries

import (
	"context"
	"encoding/json"

	"github.com/kton-protocol/kton-cockpit/internal/config"
	"kton.dev/plankton/core"
)

// Reader is the cockpit's read side as a port (ADR-012): everything ask, verify, material and
// scope read about records goes through a Reader, so how records are found can change without any
// of them changing.
//
// "none" is a Runner, which reads the registries through the substrate on every call and
// holds nothing between calls. It stays the reference every other implementation must answer
// identically to, and the fallback when one is unavailable. "memory" is the same Runner with the
// opened registries kept between calls, as long as none of them has changed (held.go). A later
// index (oxigraph) adds digesting — heads and deltas from the kernel's sync feed — and overrides
// the reads it can answer faster; anything it does not, it passes to a Runner.
//
// A Reader never decides trust. Tiers come from the calling repository's configuration at answer
// time (internal/verify), so the same record can be trusted in one repository and not in another.
//
// Reader is what the read side of the verbs asks. Records come from the union the configuration
// defines: the own registries and every configured federation source (SPEC §9.8).
type Reader interface {
	// Records is every record in the union, both kernels.
	Records(ctx context.Context) ([]Record, error)
	// EnvelopeFor is the signed envelope stored for a foton or claim id.
	EnvelopeFor(ctx context.Context, recordID string) (json.RawMessage, error)
	// Foton is the kernel's foton for an id; FotonByID is the same record as an answer shape.
	Foton(ctx context.Context, id string) (*core.Foton, error)
	FotonByID(ctx context.Context, id string) (*FotonDetail, error)

	// Lineage joins, by content hash (kton §11).
	Producer(ctx context.Context, hash string) (*LineageResult, error)
	Uses(ctx context.Context, hash string) (*LineageResult, error)
	Lineage(ctx context.Context, hash string) (*LineageResult, error)
	Reproductions(ctx context.Context, outputHash, tier string) (*ReproductionsResult, error)

	// Claims, by subject or by an axis.
	About(ctx context.Context, subject string) ([]ClaimAxis, error)
	By(ctx context.Context, axis ByAxis, value string) ([]ClaimAxis, error)

	// Verification material attached to a record (SPEC §8.1).
	MaterialForFoton(ctx context.Context, fotonID string) ([]StoredMaterial, error)
	MaterialForClaim(ctx context.Context, claimID string) ([]StoredMaterial, error)

	// Scopes, over the union of sources (SPEC §9.6).
	Head(ctx context.Context, scopeID string) (*ScopeHead, error)
	ScopeChain(ctx context.Context, scopeID string) ([]ScopeClaim, error)
	Seed(ctx context.Context, scopeID string) (*ScopeSeed, error)

	// Two substrate computations every read path needs and no index changes: the keyid of a public
	// key, and the content hash of a file.
	KeyID(ctx context.Context, pubkeyPath string) (string, error)
	HashFile(ctx context.Context, absPath string) (string, error)
}

// The reference implementation is a Runner.
var _ Reader = (*Runner)(nil)

// OpenReader returns the Reader for one call, of the kind cfg names (index.kind).
func OpenReader(cfg *config.Config) Reader {
	// oxigraph reads records the way memory does; only SPARQL queries go to the daemon.
	if k := cfg.Raw.Index.KindOrDefault(); k == "memory" || k == "oxigraph" {
		o := &memOpener{m: mem}
		return memReader{NewWith(cfg, o), o}
	}
	return New(cfg)
}

// OpenHeldReader is OpenReader for a process that keeps what it opened between calls: the memory index at
// least, oxigraph when configured.
func OpenHeldReader(cfg *config.Config) Reader {
	if cfg.Raw.Index.KindOrDefault() == "none" {
		o := &memOpener{m: mem}
		return memReader{NewWith(cfg, o), o}
	}
	return OpenReader(cfg)
}

// AnsweredBy says where a Reader's answers came from: nil for "none", which reads the registries.
func AnsweredBy(r Reader) *Answered {
	if a, ok := r.(interface{ Answered() *Answered }); ok {
		return a.Answered()
	}
	return nil
}
