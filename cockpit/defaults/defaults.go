// Package defaults registers the reference modules of the cockpit: the git backend with its GitHub host, the local
// backends, the pinned-container executor, the host executor (ADR-028, off until execution.executor names it), the index module (the Oxigraph index and SPARQL over it), the evidence and anchor modules, the fetch module (kton #103/#104, off until claims.allowedModules names it), the packages module (the templates of the installed
// packages), the listener, the push module (ADR-029, an action off until claims.allowedModules names push) and the module mainline (ADR-034, off until persist.records configures it).
//
// A binary imports it for its side effect to get the reference modules:
//
//	import _ "github.com/kton-protocol/kton-cockpit/cockpit/defaults"
//
// An embedder does not have to: it registers the backends and executors it wants, or none. The core
// never imports this package. See PRINCIPLES.md at the repository root, principle 1.
//
// What a released cockpit holds is no longer this list: it is the catalog, cockpit/buildgen/catalog.json, whose
// presets' mains are generated (ADR-033). This package stays for one release with its import list unchanged,
// for embedders and for the repository's own test build (internal/devbuild/cockpit), and then goes.
package defaults

import (
	_ "github.com/kton-protocol/kton-cockpit/cockpit/anchormod"
	_ "github.com/kton-protocol/kton-cockpit/cockpit/backend/git"
	_ "github.com/kton-protocol/kton-cockpit/cockpit/backend/github"
	_ "github.com/kton-protocol/kton-cockpit/cockpit/backend/local"
	_ "github.com/kton-protocol/kton-cockpit/cockpit/executor/container"
	_ "github.com/kton-protocol/kton-cockpit/cockpit/executor/host"
	_ "github.com/kton-protocol/kton-cockpit/cockpit/fetchmod"
	_ "github.com/kton-protocol/kton-cockpit/cockpit/indexmod"
	_ "github.com/kton-protocol/kton-cockpit/cockpit/listenmod"
	_ "github.com/kton-protocol/kton-cockpit/cockpit/mainlinemod"
	_ "github.com/kton-protocol/kton-cockpit/cockpit/materialmod"
	_ "github.com/kton-protocol/kton-cockpit/cockpit/packagesmod"
	_ "github.com/kton-protocol/kton-cockpit/cockpit/pushmod"
	_ "github.com/kton-protocol/kton-cockpit/cockpit/workflowmod"
)
