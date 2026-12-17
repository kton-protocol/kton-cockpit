// Package anchormod is the anchor module: with anchor.enabled it records every record the cockpit writes in a
// transparency log (Rekor) and attaches the proof, and `cockpit anchor <record id>` does the same for a record
// already written (moved here from `kton anchor`, kton #103/#104). A binary links it through cockpit/defaults;
// without it, anchor.enabled is refused with module.absent.
package anchormod

import (
	_ "github.com/kton-protocol/kton-cockpit/cockpit/anchormod/anchorhook" // the record hook
	"github.com/kton-protocol/kton-cockpit/cockpit/module"
	"github.com/kton-protocol/kton-cockpit/internal/recordhook"
)

func init() {
	module.Register(module.Module{
		Name:     recordhook.Anchor,
		Commands: []module.Command{{Name: recordhook.Anchor, Usage: anchorUsage, Run: runAnchor}},
		OneShot:  true,
		Config:   moduleConfig,
	})
}
