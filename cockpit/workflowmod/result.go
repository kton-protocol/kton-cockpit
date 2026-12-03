package workflowmod

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"path"
	"strings"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/internal/config"
	"github.com/kton-protocol/kton-cockpit/internal/packages"
)

// ResultMember is the member of a workflow's package that declares the workflow's result (ADR-026 A2): a
// content member, so it is sealed with the package and signed by its key. ktonpkg's ray has no place for it;
// the package carries it as content/listen-result.json beside the ray.
const ResultMember = "content/listen-result.json"

// Result is what a workflow declares of its result: the template of the claim a listener says after a
// run of it that succeeded, and the output of its last step that holds that claim's fields, one JSON
// object of field values (ADR-026 A2). Output is the file as the step names it in its outputs.
type Result struct {
	Template string `json:"template"`
	Output   string `json:"output"`
}

// WorkflowResult is the result the installed workflow name declares, or nil when it declares none.
func WorkflowResult(ctx context.Context, c *cockpit.Cockpit, name string) (*Result, error) {
	cfg, err := c.Config(ctx)
	if err != nil {
		return nil, err
	}
	return ResultOf(cfg, name)
}

// ResultOf is WorkflowResult for a configuration already read.
func ResultOf(cfg *config.Config, name string) (*Result, error) {
	in, err := packages.Find(cfg.RepoRoot, name)
	if err != nil {
		return nil, cockpit.Refuse("workflow.unknown", "", "%v", err)
	}
	files, err := in.Revision.Content()
	if err != nil {
		return nil, cockpit.Refuse("workflow.package", "", "%v", err)
	}
	body, ok := files[ResultMember]
	if !ok {
		return nil, nil
	}
	var r Result
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&r); err != nil {
		return nil, cockpit.Refuse("workflow.package", "SPEC §12.7", "%s of %s: %v", ResultMember, name, err)
	}
	r.Template, r.Output = strings.TrimSpace(r.Template), strings.TrimSpace(r.Output)
	switch out := strings.TrimPrefix(r.Output, "./"); {
	case r.Template == "" || r.Output == "":
		return nil, cockpit.Refuse("workflow.package", "SPEC §12.7", "%s of %s names no template or no output", ResultMember, name)
	case path.IsAbs(out) || path.Clean(out) != out || out == ".." || strings.HasPrefix(out, "../"):
		return nil, cockpit.Refuse("workflow.package", "SPEC §12.7", "%s of %s: the output %q is not a path inside the step's folder", ResultMember, name, r.Output)
	default:
		r.Output = out
	}
	return &r, nil
}

// ResultFile finds the declared output among the last step's recorded outputs: its repo-relative path and
// the hash the step recorded for it.
func (r *Result) ResultFile(last WorkflowRunStep) (string, string, error) {
	var hits []string
	for p := range last.Outputs {
		if p == r.Output || strings.HasSuffix(p, "/"+r.Output) {
			hits = append(hits, p)
		}
	}
	switch len(hits) {
	case 0:
		return "", "", fmt.Errorf("the last step (%s) recorded no output %s", last.ID, r.Output)
	case 1:
		return hits[0], last.Outputs[hits[0]], nil
	}
	return "", "", fmt.Errorf("the last step (%s) recorded several outputs named %s", last.ID, r.Output)
}
