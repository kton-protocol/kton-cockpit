// Package packagesmod is the packages module: it offers the templates of the installed packages the
// configuration admits (claims.allowedPackages, claims.allowedModules) to the core's template set.
//
// A binary links it by importing it for its side effect, or through cockpit/defaults:
//
//	import _ "github.com/kton-protocol/kton-cockpit/cockpit/packagesmod"
//
// The core never imports it: a cockpit that only reads and writes plankton and nekton needs no kton
// packages (PRINCIPLES.md at the repository root, principles 1 and 4). Without it, a configuration that
// admits packages is refused with module.absent.
package packagesmod

import (
	"github.com/kton-protocol/kton-cockpit/internal/packages"
	"github.com/kton-protocol/kton-cockpit/internal/vocab"
)

func init() { vocab.Register(packages.Provider{}) }
