// Package recorder holds the recorder's text sources a cockpit carries, so a released binary can put the
// recording layer in place without a source checkout (`cockpit recorder install`): the shim's C source
// (built on the machine when no prebuilt shim is given), and the R and Python hooks. All of it is text; no
// built binary is committed or embedded.
package recorder

import (
	"bytes"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"regexp"
)

// Sources are the files below, by their paths in this module.
//
//go:embed shim/ktontrace.c
//go:embed r
//go:embed python/50-kton.py python/ktonrec.py python/ktonpharmpy.py
var Sources embed.FS

var shimSource = regexp.MustCompile(`kton-shim-source:([0-9a-f]{64})`)

// ShimID is the source a built shim (or the C source itself) names as its own, "" when it names none: an older shim,
// or no shim.
func ShimID(b []byte) string {
	if m := shimSource.FindSubmatch(b); m != nil {
		return string(m[1])
	}
	return ""
}

// OwnShimID is the id of the shim source this program carries; an installed shim with another one is not its own.
func OwnShimID() string {
	src, _ := Sources.ReadFile("shim/ktontrace.c")
	return ShimID(src)
}

// shimSourceSum is what the id in the C source must be: its sha256 with the id's digits as zeros (line ends as
// git stores them, so a checkout on Windows gives the same).
func shimSourceSum(src []byte) string {
	src = bytes.ReplaceAll(src, []byte("\r\n"), []byte("\n"))
	src = shimSource.ReplaceAll(src, append([]byte("kton-shim-source:"), bytes.Repeat([]byte("0"), 64)...))
	h := sha256.Sum256(src)
	return hex.EncodeToString(h[:])
}
