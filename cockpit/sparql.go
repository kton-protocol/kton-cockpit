package cockpit

// A free query (SPEC §9.9) is SPARQL someone wrote, read over the dataset a vocabulary query reads:
// every plankton record of the union, attributed only where a key of this repository's trust tiers
// verifies it, and the claims such a key signed. It narrows itself, so ref and filter are refused
// beside it, and what it may not do is checked before it runs: only SELECT and ASK, no SERVICE, no
// FROM.

// SparqlAnswer is a free query's answer.
type SparqlAnswer struct {
	// Form is SELECT or ASK.
	Form string `json:"form"`
	// Dataset is the projection it read: claims (a claim is a node, ADR-013) or nanopub.
	Dataset string `json:"dataset"`
	// Vars are a SELECT's variables in the query's order; Rows bind them by name, each value in its
	// lexical form (an IRI, a literal's text). A content node is https://kton.dev/o/<hex>, the
	// record or file sha256:<hex>.
	Vars []string            `json:"vars"`
	Rows []map[string]string `json:"rows"`
	// Boolean is an ASK's answer.
	Boolean *bool `json:"boolean,omitempty"`
	// Results is the same answer in the standard SPARQL 1.1 Query Results JSON, where every value
	// keeps its type (uri, literal, bnode), datatype and language; only with format
	// "sparql-results+json".
	Results *SparqlResults `json:"results,omitempty"`
	// LoadedGraphs is how many graphs `cockpit load` put in for this repository the query's named graphs
	// were, and LoadMissing how many on the checkout's load list could not be loaded again (ADR-017).
	LoadedGraphs int `json:"loadedGraphs,omitempty"`
	LoadMissing  int `json:"loadMissing,omitempty"`
	// ClaimGraphs are the claim graphs the query's named graphs were, one per scope and one for the
	// unscoped claims (ADR-018): an answer is stamped with exactly the graphs it was computed over.
	// RepeatedLabels are the names more than one of them carries: read by name, such a scope reads all
	// of them.
	ClaimGraphs []ClaimGraph `json:"claimGraphs,omitempty"`
	// Graphs are the scopes (their seed ids) and loaded files (their sha256) a query narrowed by graphs read,
	// resolved from the names it was given (SPEC §9.9); absent: it was not narrowed.
	Graphs []string `json:"graphs,omitempty"`
	// Run is the record a reproducible query left (ADR-020): its foton, its manifest, its result.
	Run            *QueryRun `json:"run,omitempty"`
	RepeatedLabels []string  `json:"repeatedLabels,omitempty"`
	// Truncated says Rows stop at the limit and the query had more.
	Truncated bool `json:"truncated,omitempty"`
	Limit     int  `json:"limit"`
	// Via says where it was evaluated: the index daemon and how many registries it read, or a
	// container for this query alone.
	Via string `json:"via"`
	// From is the package a named query came from, and where it is installed.
	From string `json:"from,omitempty"`
}

// SparqlResults is a document in SPARQL 1.1 Query Results JSON (W3C).
type SparqlResults struct {
	Head struct {
		Vars []string `json:"vars,omitempty"`
	} `json:"head"`
	Results *struct {
		Bindings []map[string]SparqlTerm `json:"bindings"`
	} `json:"results,omitempty"`
	Boolean *bool `json:"boolean,omitempty"`
}

// SparqlTerm is one bound value: type uri, literal or bnode, its value, and a literal's datatype or
// language.
type SparqlTerm struct {
	Type     string `json:"type"`
	Value    string `json:"value"`
	Datatype string `json:"datatype,omitempty"`
	Lang     string `json:"xml:lang,omitempty"`
}

// SparqlFormatStandard asks for Results beside Rows.
const SparqlFormatStandard = "sparql-results+json"

// ClaimGraph describes one claim graph of a view as its metadata does (ADR-018, section 3): what
// ask --json lists as the graphs a query read.
type ClaimGraph struct {
	// Graph is the graph's name in the index, as an indexMoved event names it (SPEC §12.5); absent when the
	// query ran in a container.
	Graph    string   `json:"graph,omitempty"`
	Label    string   `json:"label,omitempty"`
	Seed     string   `json:"seed,omitempty"`
	Parent   string   `json:"parent,omitempty"`
	Source   []string `json:"source,omitempty"`
	Claims   int      `json:"claims"`
	Unscoped bool     `json:"unscoped,omitempty"`
}
