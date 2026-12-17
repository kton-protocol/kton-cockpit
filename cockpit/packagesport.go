package cockpit

import (
	"context"

	"github.com/kton-protocol/kton-cockpit/internal/binaries"
	"github.com/kton-protocol/kton-cockpit/internal/config"
)

// Packages is what the core needs of the packages module (cockpit/workflowmod): the normaliser say's
// reproduction takes from an environment class. Without the module say falls back as reproductionVia says.
type Packages interface {
	// Normalizer is the normaliser potential that comes with an environment class, found in an installed
	// package's spectrum, and the package it came from ("" when none carries it).
	Normalizer(ctx context.Context, cfg *config.Config, class string) (potential, from string, err error)
}

var linkedPkgs = port[Packages]{module: "packages"}

// RegisterPackages is how the packages module makes itself known.
func RegisterPackages(p Packages) { linkedPkgs.register(p) }

// Rays is the narrow hook through which ask's query "ray" and publish's kind "ray" reach the ray module
// (cockpit/raymod, ADR-036 section 6): aliases of `cockpit ray propose` and `cockpit ray extract` for one
// release, which say so on stderr. Without the module both refuse module.absent.
type Rays interface {
	Propose(ctx context.Context, cfg *config.Config, r binaries.Reader, in AskRequest, f *AskFilter) (*AskResult, error)
	Extract(ctx context.Context, cfg *config.Config, in PublishRequest) (*PublishResult, error)
}

var linkedRays = port[Rays]{module: "ray"}

// RegisterRays is how the ray module makes itself known.
func RegisterRays(r Rays) { linkedRays.register(r) }
