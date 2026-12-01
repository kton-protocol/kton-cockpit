package cockpit

import (
	"context"

	"github.com/kton-protocol/kton-cockpit/internal/binaries"
	"github.com/kton-protocol/kton-cockpit/internal/config"
)

// Packages is what the core needs of the packages module (cockpit/workflowmod): ask's query "ray" and
// publish's kind "ray", and the normaliser say's reproduction takes from an environment class. Without the
// module the first two refuse module.absent; say falls back as reproductionVia says.
type Packages interface {
	Ray(ctx context.Context, cfg *config.Config, r binaries.Reader, in AskRequest, f *AskFilter) (*AskResult, error)
	PublishRay(ctx context.Context, cfg *config.Config, in PublishRequest) (*PublishResult, error)
	// Normalizer is the normaliser potential that comes with an environment class, found in an installed
	// package's spectrum, and the package it came from ("" when none carries it).
	Normalizer(ctx context.Context, cfg *config.Config, class string) (potential, from string, err error)
}

var linkedPkgs = port[Packages]{module: "packages"}

// RegisterPackages is how the packages module makes itself known.
func RegisterPackages(p Packages) { linkedPkgs.register(p) }
