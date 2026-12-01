// Package materialmod is the material module: it attaches the evidence a configuration names (material.attach)
// to every record the cockpit writes and describes it for ask. A binary links it through cockpit/defaults;
// without it, material.attach is refused with module.absent.
package materialmod

import (
	"github.com/kton-protocol/kton-cockpit/internal/material"
	"github.com/kton-protocol/kton-cockpit/internal/recordhook"
)

func init() {
	recordhook.Register(recordhook.Material, material.Hook)
	recordhook.Describe = material.Describe
}
