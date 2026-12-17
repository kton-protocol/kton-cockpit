package raymod

// cmd.go is the command line of the four ray words. Each parses, calls the Go API and prints; --json prints
// the answer whole.
//
//	cockpit ray propose <end>... [--from SOURCE] [--cut EXECUTION]... [--json]
//	cockpit ray extract <end>... --name N --reference R --proposal FP [--hole N=K]... [--param N=K]... [--from SOURCE] [--cut …] [--to DIR] [--json]
//	cockpit ray install <package-dir> [--allow] [--as KEY] [--into TARGET] [--dry-run] [--json]
//	cockpit ray export <ref> --name N [--from SOURCE] [--to DIR] [--json]

import (
	"context"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"

	"github.com/gitmick/ktonpkg"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/workflowmod"
	"github.com/kton-protocol/kton-cockpit/internal/cliargs"
	"github.com/kton-protocol/kton-cockpit/internal/termsafe"
)

const (
	proposeUsage = "<end>... [--from SOURCE] [--cut EXECUTION]... [--json]   what the runs behind the end points offer; decides nothing"
	extractUsage = "<end>... --name N --reference R --proposal FP [--hole N=K]... [--param N=K]... [--from SOURCE] [--cut EXECUTION]... [--to DIR] [--json]   the chosen ray as a sealed package, and where it came from"
	installUsage = "<package-dir> [--allow] [--as KEY] [--into repo] [--dry-run] [--json]   install a ray's package (scope format)"
	exportUsage  = "<ref> --name N [--from SOURCE] [--to DIR] [--json]   a potential a place holds, as a package"
)

// runRay is cockpit ray: one of the four words.
func runRay(ctx context.Context, args []string) error {
	if len(args) > 0 {
		switch args[0] {
		case "propose":
			return runPropose(ctx, args[1:])
		case "extract":
			return runExtract(ctx, args[1:])
		case "install":
			return runInstall(ctx, args[1:])
		case "export":
			return runExport(ctx, args[1:])
		}
	}
	return fmt.Errorf("usage: cockpit ray propose|extract|install|export …\n  propose %s\n  extract %s\n  install %s\n  export  %s",
		proposeUsage, extractUsage, installUsage, exportUsage)
}

func runPropose(ctx context.Context, args []string) error {
	return proposeCmd(ctx, cockpit.New(cockpit.Start{}), args)
}

func proposeCmd(ctx context.Context, c *cockpit.Cockpit, args []string) error {
	a, err := cliargs.Parse(args)
	if err != nil || len(a.Pos) == 0 {
		return fmt.Errorf("usage: cockpit ray propose %s", proposeUsage)
	}
	out, err := Propose(ctx, c, ProposeRequest{From: a.One("--from"), Ends: a.Pos, Cut: a.Multi["--cut"]})
	if err != nil {
		return err
	}
	// A source the ray was read past is said as ask says it (SPEC §9.8): its runs are not in the proposal. A
	// proposal decides nothing, and extract, which does, fails on that source.
	for _, u := range out.UnreadSources {
		fmt.Fprintln(os.Stderr, termsafe.Graphic(cockpit.UnreadLine(u)))
	}
	if a.Flags["--json"] {
		return cliargs.EmitJSON(out)
	}
	PrintProposal(out.Proposal, out.Endpoints, out.Fingerprint, a.Pos)
	return nil
}

// PrintProposal prints a proposal for a person: its runs, steps, numbered candidates, conflicts and ambiguous
// inputs.
func PrintProposal(p *ktonpkg.Proposal, endpoints map[string]string, fingerprint string, ends []string) {
	fmt.Printf("%d run(s) behind %s\n", len(p.Runs), termsafe.GraphicList(ends, ", "))
	for _, r := range p.Runs {
		var names []string
		for _, e := range r.Endpoints {
			if f := endpoints[e]; f != "" {
				names = append(names, f)
			}
		}
		fmt.Printf("  %s  ends in %s  (%d executions)\n", termsafe.Graphic(r.ID), termsafe.GraphicList(names, ", "), len(r.Executions))
	}
	fmt.Printf("  (--reference takes a run or the result it ended in)\n")
	fmt.Printf("\nsteps\n")
	for _, s := range p.Steps {
		fmt.Printf("  %-18s %s\n", termsafe.Graphic(s.ID), termsafe.Graphic(s.CommandFile))
	}
	fmt.Printf("\ncandidates of proposal %s — choose with --hole NAME=N (files) and --param NAME=N (command-line places),\n"+
		"  and give extract --proposal %s, so the numbers mean these\n", fingerprint, fingerprint)
	for _, c := range Candidates(p) {
		var vals []string
		for run, v := range c.Values {
			if c.Kind == "file" {
				v = cliargs.Short(v)
			}
			vals = append(vals, run+": "+v)
		}
		sort.Strings(vals)
		vary := ""
		if c.Kind == "file" && distinct(c.Values) == 1 {
			vary = "  (same in every run)"
		}
		where := c.Step + "/" + c.Slot
		if c.Kind == "param" {
			where = fmt.Sprintf("%s, argument %d", c.Step, c.Position)
		}
		fmt.Printf("  [%d] %-5s %-28s %s%s\n", c.N, c.Kind, termsafe.Graphic(where), termsafe.GraphicList(vals, ", "), vary)
	}
	if len(p.Conflicts) > 0 {
		fmt.Printf("\nconflicts (extract will refuse)\n")
		for _, x := range p.Conflicts {
			fmt.Printf("  %s\n", termsafe.Graphic(x))
		}
	}
	// An ambiguous input (ktonpkg Proposal.Ambiguous): its bytes came out of more than one execution and none
	// lies in its own run, so ktonpkg picks no origin. The proposal is not unique there; one line per input
	// names it and its candidates.
	if len(p.Ambiguous) > 0 {
		fmt.Printf("\nambiguous inputs — the same bytes came out of several executions, none in the input's run, so the\n" +
			"  proposal picks no origin and is not unique (extract will refuse; --cut the executions it did not come from)\n")
		for _, x := range p.Ambiguous {
			fmt.Printf("  %s in %s (execution %s): came out of %s\n", termsafe.Graphic(x.Step+"/"+x.Slot),
				termsafe.Graphic(x.Run), termsafe.Graphic(x.Execution), termsafe.GraphicList(x.Producers, ", "))
		}
	}
}

func distinct(m map[string]string) int {
	seen := map[string]bool{}
	for _, v := range m {
		seen[v] = true
	}
	return len(seen)
}

func runExtract(ctx context.Context, args []string) error {
	a, err := cliargs.Parse(args)
	usage := fmt.Errorf("usage: cockpit ray extract %s   (N, K: the numbers propose prints, under the fingerprint it prints; or STEP/SLOT, STEP/POSITION)", extractUsage)
	if err != nil || len(a.Pos) == 0 || a.One("--name") == "" || a.One("--reference") == "" {
		return usage
	}
	ch := ktonpkg.Choice{Name: a.One("--name"), Reference: a.One("--reference")}
	var picks []Pick
	for _, kind := range []string{"hole", "param"} {
		flag := "--" + kind
		for _, v := range a.Multi[flag] {
			name, where, ok := strings.Cut(v, "=")
			if !ok {
				return fmt.Errorf("%s wants NAME=N (a number from propose), got %q", flag, v)
			}
			if n, err := strconv.Atoi(where); err == nil {
				picks = append(picks, Pick{Name: name, Kind: kind, Number: n})
				continue
			}
			step, rest, ok := strings.Cut(where, "/")
			if !ok {
				return fmt.Errorf("%s wants NAME=N, or NAME=STEP/%s, got %q", flag, map[string]string{"hole": "SLOT", "param": "POSITION"}[kind], v)
			}
			if kind == "hole" {
				ch.Holes = append(ch.Holes, ktonpkg.HoleChoice{Name: name, Step: step, Slot: rest})
			} else {
				n, err := strconv.Atoi(rest)
				if err != nil {
					return fmt.Errorf("--param wants NAME=N or NAME=STEP/POSITION, got %q", v)
				}
				ch.Params = append(ch.Params, ktonpkg.ParamChoice{Name: name, Step: step, Position: n})
			}
		}
	}
	out, err := Extract(ctx, cockpit.New(cockpit.Start{}), ExtractRequest{From: a.One("--from"), Ends: a.Pos, Choice: ch,
		Picks: picks, Cut: a.Multi["--cut"], Proposal: a.One("--proposal"), To: a.One("--to")})
	if err != nil {
		return err
	}
	if a.Flags["--json"] {
		return cliargs.EmitJSON(out)
	}
	fmt.Printf("extracted %s  →  %s\n", termsafe.Graphic(ch.Name), termsafe.Graphic(out.Dir))
	fmt.Printf("  package     %s\n", termsafe.Graphic(out.Package))
	fmt.Printf("  ray         %s\n", termsafe.Graphic(out.Ray))
	fmt.Printf("  holes       %s\n", termsafe.GraphicList(out.Holes, ", "))
	fmt.Printf("  parameters  %s\n", termsafe.GraphicList(out.Params, ", "))
	fmt.Printf("  reference   %d run(s) of %s packed with it\n", len(out.References), termsafe.Graphic(ch.Reference))
	fmt.Printf("  sealed      %s\n", termsafe.Graphic(cliargs.ID(out.Seal)))
	fmt.Printf("  recorded    derived-from, claim %s\n", termsafe.Graphic(cliargs.ID(out.ClaimID)))
	return nil
}

func runInstall(ctx context.Context, args []string) error {
	a, err := cliargs.Parse(args, "--allow", "--dry-run")
	if err != nil || len(a.Pos) != 1 {
		return fmt.Errorf("usage: cockpit ray install %s", installUsage)
	}
	out, err := Install(ctx, cockpit.New(cockpit.Start{}), InstallRequest{Path: a.Pos[0], Allow: a.Flags["--allow"],
		As: a.One("--as"), Into: a.One("--into"), DryRun: a.Flags["--dry-run"]})
	if err != nil {
		return err
	}
	if a.Flags["--json"] {
		return cliargs.EmitJSON(out)
	}
	if out.DryRun {
		fmt.Printf("would install %s, revision %s  →  %s (nothing written)\n", termsafe.Graphic(out.Name),
			termsafe.Graphic(out.Label), termsafe.Graphic(out.Dir))
		fmt.Printf("  package   %s\n  sealed    %s\n", termsafe.Graphic(out.Package), termsafe.Graphic(cliargs.ID(out.Seal)))
		if out.Ray != "" {
			fmt.Printf("  ray       %s\n", termsafe.Graphic(out.Ray))
		}
		return nil
	}
	fmt.Print(workflowmod.FormatInstall(out.InstallResult))
	fmt.Printf("  runnable  %s\n", termsafe.Graphic(out.Where))
	return nil
}

func runExport(ctx context.Context, args []string) error {
	a, err := cliargs.Parse(args)
	if err != nil || len(a.Pos) != 1 || a.One("--name") == "" {
		return fmt.Errorf("usage: cockpit ray export %s", exportUsage)
	}
	to := a.One("--to")
	if to == "" {
		to = a.One("--name")
	}
	out, err := Export(ctx, cockpit.New(cockpit.Start{}), ExportRequest{From: a.One("--from"), Ref: a.Pos[0], Name: a.One("--name"), To: to})
	if err != nil {
		return err
	}
	if a.Flags["--json"] {
		return cliargs.EmitJSON(out)
	}
	fmt.Printf("exported %s, revision %s  →  %s\n", termsafe.Graphic(out.Name), termsafe.Graphic(out.Label), termsafe.Graphic(out.Dir))
	fmt.Printf("  package   %s\n  sealed    %s\n", termsafe.Graphic(out.Package), termsafe.Graphic(cliargs.ID(out.Seal)))
	return nil
}
