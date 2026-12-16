package anchormod

import (
	_ "embed"

	"github.com/kton-protocol/kton-cockpit/cockpit/module"
)

// The anchor section's schema (ADR-033 section 1.2): the unit owns it, the core's schema does not hold it.
//
//go:embed anchor.schema.json
var anchorSchema []byte

func init() {
	module.RegisterConfig("anchor", module.Config{Sections: []module.Section{{Name: "anchor", Schema: anchorSchema}}})
}
