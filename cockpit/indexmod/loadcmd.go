package indexmod

import (
	"context"
	"fmt"
	"slices"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/internal/termsafe"
)

// runLoad is `cockpit load` (ADR-017, SPEC §12.6): a file's RDF into the index, as a graph named by its
// hash, for this repository's queries. An operator command: it signs nothing.
func runLoad(ctx context.Context, args []string) error {
	asJSON := slices.Contains(args, "--json")
	var files []string
	var as, drop, label string
	list := false
	for i := 0; i < len(args); i++ {
		switch a := args[i]; a {
		case "--json":
		case "--list":
			list = true
		case "--as", "--drop", "--label":
			if i+1 >= len(args) {
				return fmt.Errorf("%s needs a value", a)
			}
			i++
			switch a {
			case "--as":
				as = args[i]
			case "--label":
				label = args[i]
			default:
				drop = args[i]
			}
		default:
			files = append(files, a)
		}
	}
	c := cockpit.New(cockpit.Start{})
	switch {
	case list:
		l, err := LoadedGraphs(ctx, c)
		if err != nil {
			return err
		}
		if asJSON {
			return printJSON(l)
		}
		if len(l.Loaded) == 0 && len(l.Missing) == 0 {
			fmt.Println("nothing is loaded for this repository")
		}
		for _, g := range l.Loaded {
			by := ""
			if g.Source != "" {
				by = "  by source " + termsafe.Graphic(g.Source)
			}
			fmt.Printf("%s  %d triples  %s  from %s%s  (%s)\n", termsafe.Graphic(g.Hash), g.Triples, termsafe.Graphic(g.MediaType), termsafe.Graphic(g.From), by, termsafe.Graphic(g.Loaded))
		}
		for _, m := range l.Missing {
			list := "this repository's load list"
			if m.Source != "" {
				list = "the load list of source " + termsafe.Graphic(m.Source)
			}
			fmt.Printf("%s  NOT LOADED: on %s, from %s, but %s\n", termsafe.Graphic(m.Hash), list, termsafe.Graphic(m.From), termsafe.Graphic(m.Why))
		}
		return nil
	case drop != "":
		if err := DropLoaded(ctx, c, drop); err != nil {
			return err
		}
		if asJSON {
			return printJSON(map[string]string{"dropped": drop})
		}
		fmt.Printf("dropped %s\n", drop)
		return nil
	case len(files) == 0:
		return fmt.Errorf("usage: cockpit load <file|sha256:hex>... [--as TYPE] [--label NAME] [--json] | cockpit load --list [--json] | cockpit load --drop <sha256:hex>")
	}
	out, err := Load(ctx, c, LoadRequest{Files: files, As: as, Label: label})
	if err != nil {
		return err
	}
	if asJSON {
		return printJSON(out)
	}
	for _, g := range out.Loaded {
		fmt.Printf("loaded %s  %d triples  as %s  from %s\n  query it as GRAPH <%s> { ... }\n", termsafe.Graphic(g.Hash), g.Triples, termsafe.Graphic(g.MediaType), termsafe.Graphic(g.From), termsafe.Graphic(g.Graph))
	}
	return nil
}
