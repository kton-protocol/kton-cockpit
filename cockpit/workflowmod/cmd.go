package workflowmod

// cmd.go is the command line for working with workflows. Each command prints for a person by default and
// the full answer with --json.
//
//	cockpit workflow propose|extract …   aliases of cockpit ray propose|extract for one release (ADR-036)
//	cockpit workflow list
//	cockpit workflow show <name>
//	cockpit workflow run <name> [--check] [--bind NAME=VALUE]... [--dir DIR]
//	cockpit workflow trace <result>

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/module"
	"github.com/kton-protocol/kton-cockpit/internal/cliargs"
	"github.com/kton-protocol/kton-cockpit/internal/termsafe"
)

// ---- workflow --------------------------------------------------------------------------------------

func runWorkflow(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: cockpit workflow propose|extract|list|show|run|runs|status|trace …")
	}
	c := cockpit.New(cockpit.Start{})
	switch args[0] {
	case "propose", "extract":
		return workflowAlias(ctx, args[0], args[1:])
	case "list":
		return workflowList(ctx, c, args[1:])
	case "show":
		return workflowShow(ctx, c, args[1:])
	case "run":
		return workflowRun(ctx, c, args[1:])
	case "trace":
		return workflowTrace(ctx, c, args[1:])
	case "runs":
		return workflowRuns(ctx, c, args[1:])
	case "status":
		return workflowStatus(ctx, c, args[1:])
	}
	return fmt.Errorf("unknown workflow command %q (propose, extract, list, show, run, runs, status, trace)", args[0])
}

// workflowAlias is workflow propose|extract for one release (ADR-036 section 6): the ray module's propose or
// extract with the same arguments, saying so on stderr. Without the ray module it refuses module.absent.
func workflowAlias(ctx context.Context, word string, args []string) error {
	m, ok := module.Lookup("ray")
	if !ok {
		return cockpit.ModuleAbsent("ray", "workflow "+word)
	}
	cmd, ok := m.Command("ray")
	if !ok {
		return cockpit.ModuleAbsent("ray", "workflow "+word)
	}
	fmt.Fprintf(os.Stderr, "cockpit: workflow %s is an alias of cockpit ray %s for one release (ADR-036)\n", word, word)
	return cmd.Run(ctx, append([]string{word}, args...))
}

func workflowList(ctx context.Context, c *cockpit.Cockpit, args []string) error {
	a, err := cliargs.Parse(args)
	if err != nil || len(a.Pos) != 0 {
		return fmt.Errorf("usage: cockpit workflow list [--json]")
	}
	out, err := WorkflowList(ctx, c)
	if err != nil {
		return err
	}
	if a.Flags["--json"] {
		return cliargs.EmitJSON(out)
	}
	if len(out.Workflows) == 0 {
		fmt.Println("no workflows installed")
		return nil
	}
	fmt.Printf("%d workflow(s) installed  (query from %s)\n", len(out.Workflows), termsafe.Graphic(out.Query))
	if out.Index != "" {
		fmt.Printf("read through %s\n", termsafe.Graphic(out.Index))
	}
	fmt.Println()
	for _, w := range out.Workflows {
		fmt.Printf("  %-16s revision %-4s ray %s  sealed %s\n", termsafe.Graphic(w["name"]), termsafe.Graphic(w["label"]), termsafe.Graphic(cliargs.ID(w["ray"])), termsafe.Graphic(cliargs.ID(w["seal"])))
	}
	return nil
}

func workflowShow(ctx context.Context, c *cockpit.Cockpit, args []string) error {
	a, err := cliargs.Parse(args)
	if err != nil || len(a.Pos) != 1 {
		return fmt.Errorf("usage: cockpit workflow show <name> [--json]")
	}
	out, err := WorkflowShow(ctx, c, a.Pos[0])
	if err != nil {
		return err
	}
	if a.Flags["--json"] {
		return cliargs.EmitJSON(out)
	}
	fmt.Printf("%s, revision %s  (%s)\n", termsafe.Graphic(out.Name), termsafe.Graphic(out.Label), termsafe.Graphic(out.Dir))
	fmt.Printf("  ray     %s\n  sealed  %s\n\n", termsafe.Graphic(out.Ray), termsafe.Graphic(cliargs.ID(out.Seal)))
	fmt.Println("steps")
	for i, s := range out.Steps {
		fmt.Printf("  %d. %-16s %s\n", i+1, termsafe.Graphic(s.ID), termsafe.Graphic(s.Command))
		if s.Label != "" && s.Label != s.ID {
			fmt.Printf("     %s\n", termsafe.Graphic(s.Label))
		}
		if s.Rationale != "" {
			fmt.Printf("     why: %s\n", termsafe.Graphic(s.Rationale))
		}
		fmt.Printf("     in:  %s\n", termsafe.GraphicList(s.Inputs, ", "))
		if r := out.References[s.ID]; len(r) > 0 {
			fmt.Printf("     out: %s  (reference packed)\n", termsafe.GraphicList(r, ", "))
		}
	}
	fmt.Println("\nholes (--bind NAME=VALUE)")
	for _, h := range out.Holes {
		req := "optional"
		if h.Required {
			req = "required"
		}
		def := ""
		if h.Default != "" {
			def = "  test data: " + termsafe.Graphic(h.Default)
		}
		fmt.Printf("  %-12s %-6s %s%s\n", termsafe.Graphic(h.Name), termsafe.Graphic(h.Type), req, def)
	}
	if out.Result != nil {
		fmt.Printf("\nresult (a listener says it after a run that succeeded)\n  %s from the last step's %s\n",
			termsafe.Graphic(out.Result.Template), termsafe.Graphic(out.Result.Output))
	}
	return nil
}

func workflowRun(ctx context.Context, c *cockpit.Cockpit, args []string) error {
	a, err := cliargs.Parse(args, "--check")
	if err != nil || len(a.Pos) != 1 {
		return fmt.Errorf("usage: cockpit workflow run <name> [--check] [--bind NAME=VALUE]... [--dir DIR] [--origin JSON] [--json]")
	}
	req := WorkflowRunRequest{Name: a.Pos[0], Check: a.Flags["--check"], Dir: a.One("--dir"),
		Bindings: map[string]string{}}
	if o := a.One("--origin"); o != "" {
		req.Origin = json.RawMessage(o)
	}
	for _, b := range a.Multi["--bind"] {
		k, v, ok := strings.Cut(b, "=")
		if !ok {
			return fmt.Errorf("--bind wants NAME=VALUE, got %q", b)
		}
		req.Bindings[k] = v
	}
	out, err := WorkflowRun(ctx, c, req)
	if err != nil {
		return err
	}
	if a.Flags["--json"] {
		return cliargs.EmitJSON(out)
	}
	var bs []string
	for k, v := range out.Bindings {
		bs = append(bs, k+"="+v)
	}
	sort.Strings(bs)
	fmt.Printf("ran %s in %s  (%s), run %s\n", termsafe.Graphic(out.Name), termsafe.Graphic(out.Dir), termsafe.GraphicList(bs, ", "), termsafe.Graphic(out.RunID))
	if out.InReferenceDir {
		fmt.Printf("  %s is where the reference ran: paths are part of a record's identity, so only there\n"+
			"  is the same work the same record — and your run signs the reference instead of standing beside it\n", termsafe.Graphic(out.Dir))
	}
	for _, s := range out.Steps {
		line := fmt.Sprintf("  %-16s foton %s", termsafe.Graphic(s.ID), termsafe.Graphic(cliargs.ID(s.FotonID)))
		if req.Check {
			switch {
			case s.Level != "" && s.SameRecord:
				line += fmt.Sprintf("  reproduces the reference (%s, same record, co-signed)", s.Level)
			case s.Level != "":
				line += fmt.Sprintf("  reproduces the reference (%s)", s.Level)
			default:
				line += "  no reference for this step"
			}
		}
		fmt.Println(line)
	}
	return nil
}

func workflowTrace(ctx context.Context, c *cockpit.Cockpit, args []string) error {
	a, err := cliargs.Parse(args)
	if err != nil || len(a.Pos) != 1 {
		return fmt.Errorf("usage: cockpit workflow trace <result> [--json]")
	}
	out, err := WorkflowTrace(ctx, c, a.Pos[0])
	if err != nil {
		return err
	}
	if a.Flags["--json"] {
		return cliargs.EmitJSON(out)
	}
	fmt.Printf("%s comes from %d step(s), each verified against this repo's trust tiers:\n", termsafe.Graphic(out.Ref), len(out.Steps))
	for i, s := range out.Steps {
		fmt.Printf("\n  %d. %-16s %s   (foton %s, signed by %s)\n", i+1, termsafe.Graphic(s.Step), termsafe.Graphic(s.Cmd), termsafe.Graphic(cliargs.ID(s.FotonID)), termsafe.GraphicList(s.Tiers, " + "))
		fmt.Printf("     in:  %s\n", termsafe.GraphicList(s.Inputs, ", "))
		fmt.Printf("     out: %s\n", termsafe.GraphicList(s.Outputs, ", "))
		if s.Reference != "" {
			fmt.Printf("     this is the reference run of %s\n", termsafe.Graphic(s.Reference))
		}
	}
	return nil
}

// workflowRuns lists the runs of the checkout's jobs journal (SPEC §12.5): `cockpit workflow runs
// [--origin JSON] [--limit N] [--json]`.
func workflowRuns(ctx context.Context, c *cockpit.Cockpit, args []string) error {
	a, err := cliargs.Parse(args)
	if err != nil || len(a.Pos) != 0 {
		return fmt.Errorf("usage: cockpit workflow runs [--origin JSON] [--limit N] [--json]")
	}
	req := RunListRequest{Origin: json.RawMessage(a.One("--origin"))}
	if n := a.One("--limit"); n != "" {
		if req.Limit, err = strconv.Atoi(n); err != nil {
			return fmt.Errorf("--limit wants a number, got %q", n)
		}
	}
	out, err := ListRuns(ctx, c, req)
	if err != nil {
		return err
	}
	if a.Flags["--json"] {
		return cliargs.EmitJSON(out)
	}
	if len(out.Runs) == 0 {
		fmt.Println("no runs in this checkout's jobs journal")
	}
	for _, r := range out.Runs {
		what := r.Kind
		if r.Ray != nil {
			what = r.Ray.Package + "@" + r.Ray.Revision
		}
		fmt.Printf("%s  %-9s  %s  %s\n", termsafe.Graphic(r.ID), termsafe.Graphic(r.State), termsafe.Graphic(what), termsafe.Graphic(r.Start))
	}
	return nil
}

// workflowStatus is one run: `cockpit workflow status <run-id> [--json]`.
func workflowStatus(ctx context.Context, c *cockpit.Cockpit, args []string) error {
	a, err := cliargs.Parse(args)
	if err != nil || len(a.Pos) != 1 {
		return fmt.Errorf("usage: cockpit workflow status <run-id> [--json]")
	}
	r, err := RunStatus(ctx, c, a.Pos[0])
	if err != nil {
		return err
	}
	if a.Flags["--json"] {
		return cliargs.EmitJSON(r)
	}
	fmt.Printf("%s  %s  started %s", termsafe.Graphic(r.ID), termsafe.Graphic(r.State), termsafe.Graphic(r.Start))
	if r.End != "" {
		fmt.Printf(", ended %s", termsafe.Graphic(r.End))
	}
	fmt.Println()
	if r.Error != "" {
		fmt.Println("  " + termsafe.Graphic(r.Error))
	}
	for _, s := range r.Steps {
		fmt.Println("  step " + termsafe.Graphic(s))
	}
	return nil
}
