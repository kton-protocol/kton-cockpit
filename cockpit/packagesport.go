package cockpit

import (
	"context"

	"github.com/kton-protocol/kton-cockpit/internal/binaries"
	"github.com/kton-protocol/kton-cockpit/internal/config"
)

// Packages is what the core needs of the packages module (cockpit/workflowmod): ask's query "ray" and
// publish's kind "ray". Without the module both refuse module.absent.
type Packages interface {
	Ray(ctx context.Context, cfg *config.Config, r binaries.Reader, in AskRequest, f *AskFilter) (*AskResult, error)
	PublishRay(ctx context.Context, cfg *config.Config, in PublishRequest) (*PublishResult, error)
}

var linkedPkgs = port[Packages]{module: "packages"}

// RegisterPackages is how the packages module makes itself known.
func RegisterPackages(p Packages) { linkedPkgs.register(p) }
