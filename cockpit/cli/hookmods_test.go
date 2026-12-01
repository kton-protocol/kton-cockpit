package cli

// The tests of the command line link the evidence, anchor and packages modules a binary gets from cockpit/defaults.
import (
	_ "github.com/kton-protocol/kton-cockpit/cockpit/anchormod"
	_ "github.com/kton-protocol/kton-cockpit/cockpit/materialmod"
	_ "github.com/kton-protocol/kton-cockpit/cockpit/workflowmod"
)
