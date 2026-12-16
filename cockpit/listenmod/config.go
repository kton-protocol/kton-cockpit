package listenmod

import (
	_ "embed"

	"github.com/kton-protocol/kton-cockpit/cockpit/module"
)

// The listen section's schema (ADR-033 section 1.2): the module owns it, the core's schema does not hold it.
//
//go:embed listen.schema.json
var listenSchema []byte

var moduleConfig = module.Config{Sections: []module.Section{{Name: "listen", Schema: listenSchema}}}
