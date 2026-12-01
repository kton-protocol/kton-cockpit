package cockpit

// The tests of the core link the modules a binary gets from cockpit/defaults: evidence and anchoring.
import (
	_ "github.com/kton-protocol/kton-cockpit/cockpit/anchormod"
	_ "github.com/kton-protocol/kton-cockpit/cockpit/materialmod"
)
