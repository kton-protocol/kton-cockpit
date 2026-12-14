package recordermod

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
)

// `cockpit recorder record on` is the operator's act that turns the recorder on in a project (MH 14.12.,
// through ui-design): it admits the recorder in claims.allowedModules when missing, so publish signs what a
// result is based on (K3, ADR-032), and says so in one line. Nothing in init, nothing silent. The setting is
// written by the core's own `cockpit config` (this binary), which checks it and restores the file if the
// configuration no longer loads.

// cockpitBinary is the cockpit this command runs in; a test puts a stand-in.
var cockpitBinary = os.Executable

type recordOnAnswer struct {
	Admitted bool   `json:"admitted"` // this call added the recorder
	Already  bool   `json:"already"`  // it was admitted before
	Config   string `json:"config"`
	Says     string `json:"says"`
}

func cmdRecord(ctx context.Context, args []string) error {
	o, pos, err := parse("record", args)
	if err != nil {
		return err
	}
	if len(pos) != 1 || pos[0] != "on" {
		return usage("record")
	}
	c, err := open(ctx)
	if err != nil {
		return err
	}
	cfg, err := c.Config(ctx)
	c.Close()
	if err != nil {
		return err
	}
	a := recordOnAnswer{Config: ".kton/cockpit.config.json"}
	mods := append([]string{}, cfg.Raw.Claims.AllowedModules...)
	if slices.Contains(mods, "recorder") {
		a.Already, a.Says = true, "recorder already admitted in .kton/cockpit.config.json, so publish signs what results are based on"
	} else {
		mods = append(mods, "recorder")
		v, _ := json.Marshal(mods)
		self, err := cockpitBinary()
		if err != nil {
			return err
		}
		cmd := exec.CommandContext(ctx, self, "config", "claims.allowedModules", string(v))
		cmd.Dir = cfg.RepoRoot
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("recorder record on: the configuration was not changed: %s", strings.TrimSpace(string(out)))
		}
		a.Admitted, a.Says = true, "recorder admitted in .kton/cockpit.config.json, so publish signs what results are based on (commit it to keep it)"
	}
	if o.json {
		return printJSON(a)
	}
	fmt.Println(a.Says)
	return nil
}
