// Package fetchmod is the fetch module: `cockpit fetch <sha256:…> --trust-keys <dir> [--allow-local]` resolves a
// content hash to its bytes through signed location claims (the claims of an installed template with a url field,
// such as located-at), dereferences each suggested location, verifies sha256(bytes) against the hash and pins the
// bytes in the repository's blob store. It moved here from `kton
// fetch` (kton #103/#104): a kernel carries a URI as an opaque signed string and never opens it, so the one place
// a locator of this kind is dereferenced is a cockpit.
//
// The core never imports it (PRINCIPLES.md 1); a binary links it through cockpit/defaults, and it is off in a
// repository until claims.allowedModules names fetch (ADR-033 section 7). It signs nothing.
package fetchmod

import (
	"github.com/kton-protocol/kton-cockpit/cockpit/module"
)

// Name is the module's name and its command's.
const Name = "fetch"

func init() {
	module.Register(module.Module{
		Name:     Name,
		Commands: []module.Command{{Name: Name, Usage: fetchUsage, Run: runFetch}},
		OneShot:  true,
	})
}
