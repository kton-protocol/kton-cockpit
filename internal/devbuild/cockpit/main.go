// Command cockpit is the cockpit this repository's own tests, examples, uat/cli.sh and the extension's e2e
// build: cockpit/defaults and cockpit/tool, what cmd/cockpit linked before ADR-033 made cmd/cockpit the minimal
// preset. It is written by hand and released nowhere: an embedder's main, so version --json says no preset and
// no modules. A released cockpit is one of the presets the catalog (cockpit/buildgen/catalog.json) generates.
package main

import (
	"github.com/kton-protocol/kton-cockpit/cockpit/cli"
	_ "github.com/kton-protocol/kton-cockpit/cockpit/defaults"
	_ "github.com/kton-protocol/kton-cockpit/cockpit/tool"
	"kton.dev/plankton/keys"
)

func main() {
	keys.TakeEnvPassphrase() // first, before anything starts a child (ADR-021 section 2.3)
	cli.Main()
}
