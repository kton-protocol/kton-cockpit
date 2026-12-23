package listenmod

import (
	"context"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/module"
)

func init() {
	// The module brings no words: listen-rule and listen-ran come from an installed package (MH 03.12.).
	module.Register(module.Module{
		Name:   "listen",
		Config: moduleConfig,
		Commands: []module.Command{
			{Name: "run", Usage: "[--since CURSOR|now] [--interval DURATION] [--pull-every DURATION|off] [--once] [--as NAME]   run installed workflows on claims that match a rule, from the beginning unless --since (now: from the end its first pull that works leaves); pulls git sources every 30 s unless --pull-every; one JSON line per pass", Run: runListen},
			{Name: "rules", Usage: "[--json]   the rules the listener follows, and the ones it does not with why", Run: runRules,
				Answer: func(ctx context.Context, dir string) (any, error) {
					return Rules(ctx, cockpit.New(cockpit.Start{Dir: dir}))
				}},
		},
	})
}
