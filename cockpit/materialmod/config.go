package materialmod

import (
	_ "embed"

	"github.com/kton-protocol/kton-cockpit/cockpit/module"
)

// The material section's schema (ADR-033 section 1.2): the unit owns it, the core's schema does not hold it.
//
//go:embed material.schema.json
var materialSchema []byte

func init() {
	module.RegisterConfig("material", module.Config{Sections: []module.Section{{Name: "material", Schema: materialSchema}}})
}
