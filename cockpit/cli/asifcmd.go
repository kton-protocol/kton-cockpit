package cli

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"strings"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/asif"
	"github.com/kton-protocol/kton-cockpit/internal/httpguard"
	"github.com/kton-protocol/kton-cockpit/internal/keyload"
)

// asifUsage is `cockpit asif`'s line of the usage, and its help.
const asifUsage = "  cockpit asif     serve --socket PATH | --listen 127.0.0.1:PORT — answer asif, the tool shim (ADR-014)\n"

// shimDeprecated is what `cockpit shim` says on stderr: the word is asif since MH's cleanup of 15.12., and
// shim stays an alias for one release.
const shimDeprecated = "cockpit: 'shim' is now 'asif' (cockpit asif serve …); 'shim' goes in the next release\n"

// runAsif serves the dispatcher of asif, the cockpit's tool shim (ADR-014): `cockpit asif serve --socket
// PATH` for a unix socket a container mounts, or `--listen ADDR` for TCP on this machine.
func runAsif(ctx context.Context, args []string) error {
	keyload.SetServer()
	const use = "usage: cockpit asif serve --socket PATH | --listen ADDR"
	if len(args) != 3 || args[0] != "serve" {
		return fmt.Errorf(use)
	}
	var ln net.Listener
	var err error
	switch args[1] {
	case "--socket":
		if len(args[2]) > 100 {
			return fmt.Errorf("--socket %s: a unix socket path may have about 100 characters, this one has %d — choose a shorter one", args[2], len(args[2]))
		}
		os.Remove(args[2]) // a socket left by an earlier serve
		ln, err = net.Listen("unix", args[2])
	case "--listen":
		if host, _, _ := strings.Cut(args[2], ":"); host != "127.0.0.1" && host != "localhost" && host != "[::1]" {
			return fmt.Errorf("--listen %s: the dispatcher signs records; serve it on this machine only (127.0.0.1:PORT), or over --socket", args[2])
		}
		ln, err = net.Listen("tcp", args[2])
	default:
		return fmt.Errorf(use)
	}
	if err != nil {
		return err
	}
	c, err := cockpit.Open(ctx, cockpit.Start{})
	if err != nil {
		return err
	}
	defer c.Close()
	fmt.Fprintf(os.Stderr, "cockpit: asif answered at %s\n", ln.Addr())
	h := asif.New(c).Handler()
	if args[1] == "--listen" {
		// A browser on this machine reaches a TCP loopback port too: no rebinding Host, no other page's
		// Origin (kton-review on #236). A unix socket no page reaches.
		h = httpguard.LoopbackOnly("asif's dispatcher", h)
	}
	return http.Serve(ln, h)
}
