// Package raymod is the ray module (ADR-036): the four ray words, propose, extract, install and export, the
// same on every backend, read from a source and installed into (or exported from) a target. It runs nothing:
// running an installed workflow is the packages module's. The core never imports it (PRINCIPLES.md 1); it is
// off in a repository until a ray section or claims.allowedModules turns it on (ADR-033 section 7), and its
// three words that sign are verbs, each off until verbs names it (ADR-009).
package raymod

import (
	"context"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/module"
)

func init() {
	cockpit.RegisterRays(aliases{})
	module.Register(module.Module{
		Name:     "ray",
		Commands: []module.Command{{Name: "ray", Usage: "propose|extract|install|export …   rays: workflows from recorded runs, as packages (ADR-036)", Run: runRay}},
		OneShot:  true,
		Tools:    tools(),
		Config:   moduleConfig,
		Features: []string{"ray.propose", "ray.extract", "ray.install", "ray.export", "ray.source.git", "ray.source.local", "ray.source.dir"},
	})
}

// tools are the four words on the MCP door (SPEC §6.4): ray_propose signs nothing; the three others sign, so
// the door serves them only where verbs names them.
func tools() []module.Tool {
	at := func(dir string) *cockpit.Cockpit { return cockpit.New(cockpit.Start{Dir: dir}) }
	return []module.Tool{
		{Name: "propose", Description: "what the runs behind some end points offer, read from verified records: runs, steps, numbered " +
			"candidates (files that could be holes, command-line places that could be parameters) under a proposal fingerprint. Decides and signs nothing.",
			Input: func() any { return &ProposeRequest{} },
			Call: func(ctx context.Context, dir string, in any) (any, error) {
				return Propose(ctx, at(dir), *in.(*ProposeRequest))
			}},
		{Name: "extract", Description: "write the chosen ray as a sealed package in the scope format and sign the derived-from claim from the ray " +
			"to the reference run's executions. The proposal is computed again; picks need the fingerprint propose gave.",
			Input: func() any { return &ExtractRequest{} }, Signs: true,
			Call: func(ctx context.Context, dir string, in any) (any, error) {
				return Extract(ctx, at(dir), *in.(*ExtractRequest))
			}},
		{Name: "install", Description: "install a ray's package (scope format): kept whole, its records taken in, its scope opened, the installed claim; dryRun only reads and checks it.",
			Input: func() any { return &InstallRequest{} }, Signs: true,
			Call: func(ctx context.Context, dir string, in any) (any, error) {
				return Install(ctx, at(dir), *in.(*InstallRequest))
			}},
		{Name: "export", Description: "write a potential a place holds as a package in the scope format; for the repository an installed revision, copied out unchanged with its seal verified.",
			Input: func() any { return &ExportRequest{} }, Signs: true,
			Call: func(ctx context.Context, dir string, in any) (any, error) {
				return Export(ctx, at(dir), *in.(*ExportRequest))
			}},
	}
}
