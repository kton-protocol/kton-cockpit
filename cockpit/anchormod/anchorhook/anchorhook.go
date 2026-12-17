// Package anchorhook is the anchor module's record hook alone: with anchor.enabled it anchors every record the
// cockpit writes (internal/anchor). The module (cockpit/anchormod) links it; it is a package of its own so the
// core's tests can link the hook without the module's command, which imports the core.
package anchorhook

import (
	"github.com/kton-protocol/kton-cockpit/internal/anchor"
	"github.com/kton-protocol/kton-cockpit/internal/recordhook"
)

func init() { recordhook.Register(recordhook.Anchor, anchor.Hook) }
