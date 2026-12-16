// Package recorder holds the recorder's text sources a cockpit carries, so a released binary can put the
// recording layer in place without a source checkout (`cockpit recorder install`): the shim's C source
// (built on the machine when no prebuilt shim is given), the R and Python hooks, and the NONMEM story
// heuristic. All of it is text; no built binary is committed or embedded.
package recorder

import "embed"

// Sources are the files below, by their paths in this module.
//
//go:embed shim/ktontrace.c
//go:embed r
//go:embed python/50-kton.py python/ktonrec.py python/ktonpharmpy.py
//go:embed demo/heuristics/nonmem-runs
var Sources embed.FS
