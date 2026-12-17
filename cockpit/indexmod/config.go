package indexmod

import (
	_ "embed"

	"github.com/kton-protocol/kton-cockpit/cockpit/module"
)

// The sections the index module owns (ADR-033 section 1.2): index, and query, the SPARQL engine's image and
// memory, which nothing but this module reads.
var (
	//go:embed index.schema.json
	indexSchema []byte
	//go:embed query.schema.json
	querySchema []byte
)

var moduleConfig = module.Config{Sections: []module.Section{
	{Name: "index", Schema: indexSchema},
	{Name: "query", Schema: querySchema},
}}
