// Package workflowmod is the packages module: the workflows of installed packages (propose, extract, list,
// show, run, trace), rays read out of verified runs, and the jobs journal of the runs it starts. The core
// never imports it (PRINCIPLES.md principle 1); a binary that wants it imports this package, which
// cockpit/defaults does, and its init registers it with the core. Without it, ask {query: ray},
// publish {kind: ray}, `cockpit workflow` and serve's workflow/run, run/list and run/status refuse
// module.absent, and a cockpit still reads and writes plankton and nekton.
package workflowmod

import (
	"context"
	"encoding/json"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/module"
	_ "github.com/kton-protocol/kton-cockpit/cockpit/packagesmod"
)

var ( // what the core gives a module
	refuse     = cockpit.Refuse
	persist    = cockpit.Persist
	storeCode  = cockpit.StoreCode
	unlockKeys = cockpit.UnlockKeys
)

// pkgs is the module as the core's port.
type pkgs struct{}

func init() {
	cockpit.RegisterPackages(pkgs{})
	module.Register(module.Module{
		Name:     "packages",
		Commands: []module.Command{{Name: "workflow", Usage: "propose|extract|list|show|run|runs|status|trace …   workflows from runs that happened, and runs from installed workflows", Run: runWorkflow}},
		OneShot:  true,
		Methods:  methods(),
		Events:   runEvents,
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
