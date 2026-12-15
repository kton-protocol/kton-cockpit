// Package buildmod is the build module (ADR-033 section 3): `cockpit build …` builds a cockpit with exactly the
// modules it is given, through cockpit/buildgen. It touches no repository, so there is nothing to turn on; it is
// in the full preset, and from any other build the same is `go run ./cmd/buildgen` in a checkout.
package buildmod

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/buildgen"
	"github.com/kton-protocol/kton-cockpit/cockpit/module"
)

// Name is the module's name and its one command's: `cockpit build …`.
const Name = "build"

func init() {
	module.Register(module.Module{
		Name:     Name,
		OneShot:  true, // it runs to completion and ends; it reads no key
		Commands: []module.Command{{Name: Name, Usage: buildgen.Usage, Run: run}},
	})
}

func run(ctx context.Context, args []string) error {
	err := buildgen.Run(ctx, args, os.Stderr, ownVersion(ctx))
	if r, ok := buildgen.AsRefusal(err); ok {
		return cockpit.Refuse(r.Code, "SPEC §6.3", "%s", r.Reason)
	}
	return err
}

// ownVersion is the running cockpit's version, the default of --version: `cockpit build --preset lanes` builds
// the same cockpit version with the lanes' modules. It is what this binary's own version --json says.
func ownVersion(ctx context.Context) string {
	self, err := os.Executable()
	if err != nil {
		return ""
	}
	out, err := exec.CommandContext(ctx, self, "version", "--json").Output()
	if err != nil {
		return ""
	}
	var v struct {
		Cockpit string `json:"cockpit"`
	}
	if json.Unmarshal(out, &v) != nil {
		return ""
	}
	return v.Cockpit
}
