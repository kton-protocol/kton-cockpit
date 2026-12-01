package cockpit

import "github.com/gitmick/ktonpkg"

type (
	rayProposal  = ktonpkg.Proposal
	rayExecution = ktonpkg.Execution
)

// RayPublish is the ray half of a publish request. The packages module writes the package (ADR-006).
type RayPublish struct {
	// Refs are the endpoints: the results of the runs to extract from, as hashes or files. One run
	// yields a potential whose holes can only be files. Only several runs show which place on a
	// command line varied, and so which parameters there are to choose from.
	Refs []string `json:"refs" jsonschema:"the endpoints of the runs to extract from: output hashes or repo-relative files"`
	// Choice is what a person chose from the proposal. Nothing becomes a hole or a parameter
	// unless it is named here.
	Choice ktonpkg.Choice `json:"choice" jsonschema:"what was chosen from the proposal of ask {query: ray}: name, reference run, holes, params, requires"`
	// Dir is where the package is written, repo-relative. It must not exist yet.
	Dir string `json:"dir" jsonschema:"repo-relative directory for the package; must not exist yet"`
}

// RayResult reports a published ray.
type RayResult struct {
	Dir         string   `json:"dir"`
	RayID       string   `json:"rayId"`
	BundleID    string   `json:"bundleId"`
	DerivedFrom []string `json:"derivedFrom"`
	// ClaimID is the signed prov:wasDerivedFrom claim from the ray to the executions it came from.
	ClaimID string `json:"claimId"`
}
