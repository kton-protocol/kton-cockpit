package cockpit

import (
	"context"

	"github.com/kton-protocol/kton-cockpit/internal/binaries"
	"github.com/kton-protocol/kton-cockpit/internal/config"
)

// Packages is what the core needs of the packages module (cockpit/workflowmod): the one place that reads
// a ray out of verified runs and writes it as a package. A binary without the module still reads and
// writes plankton and nekton; ask {query: ray} and publish {kind: ray} refuse module.absent.
type Packages interface {
	// Ray answers ask's query "ray": what the runs behind the endpoints offer, decided by nobody.
	Ray(ctx context.Context, cfg *config.Config, r binaries.Reader, in AskRequest, f *AskFilter) (*AskResult, error)
	// PublishRay answers publish's kind "ray": the chosen potential written as a package, with its claim.
	PublishRay(ctx context.Context, cfg *config.Config, in PublishRequest) (*PublishResult, error)
}

var linkedPkgs = port[Packages]{module: "packages"}

// RegisterPackages is how the packages module makes itself known.
func RegisterPackages(p Packages) { linkedPkgs.register(p) }
