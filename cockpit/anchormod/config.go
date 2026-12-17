package anchormod

import (
	_ "embed"

	"github.com/kton-protocol/kton-cockpit/cockpit/module"
)

// The anchor section's schema (ADR-033 section 1.2): the unit owns it, the core's schema does not hold it.
//
//go:embed anchor.schema.json
var anchorSchema []byte

var moduleConfig = module.Config{Sections: []module.Section{{Name: "anchor", Schema: anchorSchema}}}

// onLine is the configuration line module.off names: allowedModules, which turns on the command alone, and
// anchor.enabled, which also anchors every record written from then on.
const onLine = `"claims": {"allowedModules": ["anchor"]} (or "anchor": {"enabled": true}, which also anchors every record written)`
