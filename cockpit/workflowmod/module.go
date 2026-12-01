// Package workflowmod is the packages module: workflows, rays and the jobs journal of the runs it starts.
// The core never imports it (PRINCIPLES.md principle 1); cockpit/defaults does, and without it what needs it
// refuses module.absent (SPEC §9.7).
package workflowmod

import (
	"context"
	"encoding/json"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/module"
	_ "github.com/kton-protocol/kton-cockpit/cockpit/packagesmod"
	"github.com/kton-protocol/kton-cockpit/internal/show"
)

type pkgs struct{}

func init() {
	cockpit.RegisterPackages(pkgs{})
	show.Packages = packageLabels
	module.Register(module.Module{
		Name: "packages",
		Commands: []module.Command{
			{Name: "install", Usage: "<package-dir> [--allow] [--json]   install a package in the scope format", Run: runInstall},
			{Name: "workflow", Usage: "propose|extract|list|show|run|runs|status|trace …   workflows from runs, and runs from installed workflows", Run: runWorkflow}},
		OneShot: true,
		Methods: methods(),
		Events:  runEvents,
		ShowWorkflow: func(ctx context.Context, dir, name string) (json.RawMessage, error) {
			out, err := WorkflowShow(ctx, cockpit.New(cockpit.Start{Dir: dir}), name)
			if err != nil {
				return nil, err
			}
			return json.Marshal(out)
		},
		RunWorkflow: func(ctx context.Context, dir, name, workdir string, bindings map[string]string) (any, error) {
			return WorkflowRun(ctx, cockpit.New(cockpit.Start{Dir: dir}), WorkflowRunRequest{Name: name, Dir: workdir, Bindings: bindings})
		},
	})
}
