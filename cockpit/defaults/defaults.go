// Package defaults registers the reference modules of the cockpit: the git (github) and local
// backends and the pinned-container executor.
//
// A binary imports it for its side effect to get the reference modules:
//
//	import _ "github.com/kton-protocol/kton-cockpit/cockpit/defaults"
//
// An embedder does not have to: it registers the backends and executors it wants, or none (see
// PRINCIPLES.md, principle 1: a plain reader and writer of plankton and nekton does not pull in
// what it does not need). The core never imports this package.
//
// PRINCIPLES.md: /mnt/c/dev/workstreams/active/kton-coordination/drafts/kton-cockpit-PRINCIPLES.md
package defaults

import (
	_ "github.com/kton-protocol/kton-cockpit/cockpit/backend/github"
	_ "github.com/kton-protocol/kton-cockpit/cockpit/backend/local"
	_ "github.com/kton-protocol/kton-cockpit/cockpit/executor/container"
)
