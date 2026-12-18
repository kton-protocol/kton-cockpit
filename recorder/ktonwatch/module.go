package ktonwatch

import (
	"context"

	"github.com/kton-protocol/kton-cockpit/cockpit/module"
)

// The watcher as a module of its own, `cockpit ktonwatch serve|prune` (the catalog's unit ktonwatch, which
// the recorder unit needs), so a released cockpit carries it and `cockpit recorder install` can place a
// link named ktonwatch to the cockpit (started under that name, the cockpit runs this verb). recordermod
// imports this package, so every cockpit with the recorder has it, whether built from the catalog or by
// hand. It is not OneShot:
// serve runs until stopped and answers requests, so this process takes no signing-key passphrase (ADR-021
// section 2.4), unlike the recorder's own commands.
func init() {
	module.Register(module.Module{
		Name: "ktonwatch",
		Commands: []module.Command{
			{Name: "serve", Usage: "[-dir TRACE_DIR] [-store DIR] [-listen 127.0.0.1:8378] [-max-age D] [-prune-every D] …: follow the shim's logs and show them (the viewer and the read-only API, loopback only); runs until stopped", Run: func(_ context.Context, args []string) error {
				Serve(args)
				return nil
			}},
			{Name: "prune", Usage: "[-older 14d] [-keep DIR]… [-dry-run] …: delete old traces and observations nothing published needs", Run: func(_ context.Context, args []string) error {
				Prune(args)
				return nil
			}},
		},
		Features: []string{"recorder.watch"},
	})
}
