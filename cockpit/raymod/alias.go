package raymod

import (
	"context"
	"strings"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/internal/binaries"
	"github.com/kton-protocol/kton-cockpit/internal/config"
)

// aliases are ask {query: "ray"} and publish {kind: "ray"} for one release (ADR-036 section 6): the core
// reaches them through cockpit.Rays and says on stderr that they are aliases. They are ray propose and ray
// extract from the repository, under the same ceilings.
type aliases struct{}

func (aliases) Propose(ctx context.Context, cfg *config.Config, r binaries.Reader, in cockpit.AskRequest, filter *cockpit.AskFilter) (*cockpit.AskResult, error) {
	if err := on(cfg); err != nil {
		return nil, err
	}
	ends := in.Refs
	if len(ends) == 0 && in.Ref != "" {
		ends = []string{in.Ref}
	}
	p, err := propose(ctx, cockpit.New(cockpit.Start{Dir: cfg.RepoRoot}), cfg, r, ProposeRequest{Ends: ends, Cut: in.Cut}, filter)
	if err != nil {
		return nil, err
	}
	out := &cockpit.AskResult{Query: in.Query, Ref: strings.Join(ends, ", "), FilterApplied: filter.Describe(),
		Included: p.Included, Proposal: p.Proposal, ProposalFingerprint: p.Fingerprint, Endpoints: p.Endpoints, Raw: p.Raw}
	if len(p.Executions) > 0 {
		out.Executions = p.Executions
	}
	return out, nil
}

func (aliases) Extract(ctx context.Context, cfg *config.Config, in cockpit.PublishRequest) (*cockpit.PublishResult, error) {
	rp := in.Ray
	if rp == nil {
		return nil, cockpit.Refuse("argument", "", `publish {kind: "ray"} needs ray: {refs, choice, dir}`)
	}
	if err := verb(cfg, "extract"); err != nil {
		return nil, err
	}
	choice, err := choiceOf(rp.Choice)
	if err != nil {
		return nil, cockpit.Refuse("argument", "", "%v", err)
	}
	if rp.Dir == "" {
		return nil, cockpit.Refuse("argument", "", `publish {kind: "ray"} needs ray.dir, where the package is written`)
	}
	out, err := extract(ctx, cockpit.New(cockpit.Start{Dir: cfg.RepoRoot}), cfg, ExtractRequest{Ends: rp.Refs, Choice: choice, To: rp.Dir})
	if err != nil {
		return nil, err
	}
	return &cockpit.PublishResult{
		Revision:      out.Persisted,
		Persisted:     cfg.Raw.CommitEnabled() && out.Pending == nil,
		Shared:        out.Shared,
		ShareRejected: out.ShareRejected,
		Pending:       out.Pending,
		Ray: &cockpit.RayResult{Dir: out.Dir, RayID: out.Ray, BundleID: out.Seal, DerivedFrom: out.DerivedFrom,
			ClaimID: out.ClaimID},
	}, nil
}
