package cockpit

// QueryRun is what a query run recorded.
type QueryRun struct {
	FotonID  string `json:"fotonId"`
	Manifest string `json:"manifest"` // sha256 of the manifest in the content store
	Query    string `json:"query"`    // sha256 of the query text
	Result   string `json:"result"`   // sha256 of the canonical result
	Revision string `json:"revision,omitempty"`
}
