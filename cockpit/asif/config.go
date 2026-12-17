package asif

import (
	_ "embed"

	"github.com/kton-protocol/kton-cockpit/cockpit/module"
)

// The shims section's schema (ADR-033 section 1.2): the unit owns it, the core's schema does not hold it.
//
//go:embed shims.schema.json
var shimsSchema []byte

func init() {
	module.RegisterConfig("asif", module.Config{Sections: []module.Section{{Name: "shims", Schema: shimsSchema}}})
}
