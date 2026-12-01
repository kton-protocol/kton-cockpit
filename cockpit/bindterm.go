package cockpit

// BoundTerm is a typed value a sparql query's variable is bound to (bindTerms): an IRI, or a literal
// with a datatype. It goes into the VALUES clause as an RDF term, checked so that it is one term and
// never query text (SPEC §9.9). A plain literal stays in bind.
type BoundTerm struct {
	// Type is "iri" or "literal".
	Type  string `json:"type" jsonschema:"iri or literal"`
	Value string `json:"value" jsonschema:"the IRI, or the literal's lexical form"`
	// Datatype is, for a literal, xsd:<name> or a full IRI; an xsd type's lexical form is checked.
	Datatype string `json:"datatype,omitempty" jsonschema:"for a literal: xsd:integer, xsd:decimal, xsd:double, xsd:boolean, xsd:date, xsd:dateTime, xsd:string, or a full datatype IRI"`
}
