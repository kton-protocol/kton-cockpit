package cockpit

// The tests of the core link the modules a binary gets from cockpit/defaults: evidence and anchoring. Of the
// anchor module only its record hook: the module's command imports the core.
import (
	_ "github.com/kton-protocol/kton-cockpit/cockpit/anchormod/anchorhook"
	_ "github.com/kton-protocol/kton-cockpit/cockpit/materialmod"
)
