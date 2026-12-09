// Command cockpit is kton-cockpit's command line plus the recorder modules (recorder/sessionmod, recorder/recordermod): the stock
// binary (cmd/cockpit) with one more import. The stock cockpit never has the module (PRINCIPLES 1).
package main

import (
	"github.com/kton-protocol/kton-cockpit/cockpit/cli"
	_ "github.com/kton-protocol/kton-cockpit/cockpit/defaults"
	_ "github.com/kton-protocol/kton-cockpit/cockpit/tool"
	_ "github.com/kton-protocol/kton-cockpit/recorder/recordermod"
	_ "github.com/kton-protocol/kton-cockpit/recorder/sessionmod"
	"kton.dev/plankton/keys"
)

func main() {
	keys.TakeEnvPassphrase() // before anything starts a child (ADR-021 section 2.3)
	cli.Main()
}
