// Command buildgen builds a cockpit with exactly the modules it is given (ADR-033), as `cockpit build` does, for
// CI, release.yml and anyone with a checkout and no cockpit binary yet:
//
//	go run ./cmd/buildgen --preset lanes --from . -o bin/cockpit
//	go run ./cmd/buildgen gen [--root DIR]   write the presets' checked-in mains (go generate ./cockpit/buildgen)
//	go run ./cmd/buildgen mains              one line per preset: its name and the folder of its main
//	go run ./cmd/buildgen platforms          the GOOS/GOARCH pairs every preset is released for
//
// Everything it does is cockpit/buildgen's; this is the command line around it.
package main

import (
	"context"
	"fmt"
	"os"

	"github.com/kton-protocol/kton-cockpit/cockpit/buildgen"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		if r, ok := buildgen.AsRefusal(err); ok {
			fmt.Fprintf(os.Stderr, "buildgen: refused %s: %s\n", r.Code, r.Reason)
			os.Exit(2)
		}
		fmt.Fprintln(os.Stderr, "buildgen:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	c, err := buildgen.Load()
	if err != nil {
		return err
	}
	if len(args) > 0 && args[0] == "gen" {
		root := "."
		if len(args) == 3 && args[1] == "--root" {
			root = args[2]
		} else if len(args) != 1 {
			return fmt.Errorf("usage: buildgen gen [--root DIR]")
		}
		return c.WriteMains(root)
	}
	if len(args) > 0 && args[0] == "mains" {
		ms, err := c.Mains()
		if err != nil {
			return err
		}
		for _, m := range ms {
			fmt.Printf("%s\t%s\n", m.Preset, m.Dir)
		}
		return nil
	}
	if len(args) > 0 && args[0] == "platforms" {
		for _, p := range c.Platforms {
			fmt.Println(p)
		}
		return nil
	}
	// No version of its own: a build from here names --version, or --from a checkout.
	return buildgen.Run(context.Background(), args, os.Stderr, "")
}
