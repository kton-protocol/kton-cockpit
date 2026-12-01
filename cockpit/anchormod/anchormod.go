// Package anchormod is the anchor module: with anchor.enabled it records every record the cockpit writes in a
// transparency log (Rekor) and attaches the proof. A binary links it through cockpit/defaults; without it,
// anchor.enabled is refused with module.absent.
package anchormod

import (
	"github.com/kton-protocol/kton-cockpit/internal/anchor"
	"github.com/kton-protocol/kton-cockpit/internal/recordhook"
)

func init() { recordhook.Register(recordhook.Anchor, anchor.Hook) }
