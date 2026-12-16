package indexmod

// containerscmd.go is `cockpit index ls` and `cockpit index prune`: every index container on the engine's host,
// not only this configuration's (oxigraph/containers.go).

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/kton-protocol/kton-cockpit/internal/config"
	"github.com/kton-protocol/kton-cockpit/internal/index/oxigraph"
	"github.com/kton-protocol/kton-cockpit/internal/termsafe"
)

// containersEngine is the container engine and this cockpit's index directory: the configuration's engine where there
// is a configuration here, else the default; the index directory whatever the configuration (COCKPIT_INDEX_DIR or the
// machine's), so prune never mistakes it for another's.
func containersEngine(ctx context.Context) (engine, own string) {
	engine = config.Execution{}.EngineOrDefault()
	if cfg, err := config.Load(ctx, "."); err == nil {
		engine = cfg.Raw.Execution.EngineOrDefault()
	}
	own, _ = oxigraph.DirPath()
	return engine, own
}

// runIndexLs is `cockpit index ls [--json]`. Read only.
func runIndexLs(ctx context.Context, args []string) error {
	asJSON := len(args) == 1 && args[0] == "--json"
	if len(args) > 0 && !asJSON {
		return fmt.Errorf("usage: cockpit index ls [--json]")
	}
	engine, own := containersEngine(ctx)
	list, err := oxigraph.Containers(ctx, engine, own, time.Now())
	if err != nil {
		return err
	}
	if asJSON {
		return printJSON(list)
	}
	printContainers(list, time.Now())
	return nil
}

// printContainers is ls's table: one line per container, its directory below it.
func printContainers(list []oxigraph.Container, now time.Time) {
	if len(list) == 0 {
		fmt.Println("no index container on this engine's host")
		return
	}
	fmt.Printf("  %-12s  %-7s  %-6s  %-6s  %s\n", "CONTAINER", "STATE", "UP", "USED", "VERDICT")
	var leftovers int
	var anyOwn bool
	for _, c := range list {
		mark := " "
		if c.Own {
			mark, anyOwn = "*", true
		}
		if c.Leftover {
			leftovers++
		}
		up := "-"
		if c.State == "running" {
			up = age(c.Since, now)
		}
		fmt.Printf("%s %-12s  %-7s  %-6s  %-6s  %s\n", mark, termsafe.Graphic(strings.TrimPrefix(c.Name, "kton-cockpit-index-")),
			termsafe.Graphic(c.State), up, age(c.LastUse, now), c.Verdict)
		dir := c.Dir
		if dir == "" {
			dir = "(mounts no store)"
		}
		if c.Test {
			dir = "test daemon · " + dir
		}
		fmt.Printf("    %s\n", termsafe.Graphic(dir))
	}
	if anyOwn {
		fmt.Println("* this cockpit's index directory")
	}
	fmt.Printf("%d container(s), %d leftover(s)", len(list), leftovers)
	if leftovers > 0 {
		fmt.Print(": cockpit index prune removes them")
	}
	fmt.Println()
}

// age is how long ago t was, short: 3d, 5h, 12m; "-" for none.
func age(t, now time.Time) string {
	if t.IsZero() {
		return "-"
	}
	switch d := now.Sub(t); {
	case d >= 48*time.Hour:
		return fmt.Sprintf("%dd", int(d/(24*time.Hour)))
	case d >= time.Hour:
		return fmt.Sprintf("%dh", int(d/time.Hour))
	default:
		return fmt.Sprintf("%dm", int(max(d, 0)/time.Minute))
	}
}

// runIndexPrune is `cockpit index prune [--idle <duration>] [--dry-run]`.
func runIndexPrune(ctx context.Context, args []string) error {
	var idle time.Duration
	var dryRun bool
	usage := fmt.Errorf("usage: cockpit index prune [--idle <duration>] [--dry-run]")
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--dry-run":
			dryRun = true
		case "--idle":
			if i+1 >= len(args) {
				return usage
			}
			i++
			d, err := time.ParseDuration(args[i])
			if err != nil || d <= 0 {
				return fmt.Errorf("--idle takes a duration above 0, such as 72h: %q", args[i])
			}
			idle = d
		default:
			return usage
		}
	}
	engine, own := containersEngine(ctx)
	verb := "removing"
	if dryRun {
		verb = "would remove"
	}
	done, err := oxigraph.Prune(ctx, engine, own, idle, dryRun, func(p oxigraph.Pruned) {
		dir := p.Dir
		if dir == "" {
			dir = "(mounts no store)"
		}
		fmt.Printf("%s %s (%s, %s): %s\n", verb, termsafe.Graphic(p.Name), termsafe.Graphic(p.State), p.Why, termsafe.Graphic(dir))
	})
	if err != nil {
		return err
	}
	var removed int
	for _, p := range done {
		if p.Removed {
			removed++
		}
		if p.Skipped != "" {
			fmt.Printf("  left %s: %s\n", termsafe.Graphic(p.Name), termsafe.Graphic(p.Skipped))
		}
	}
	switch {
	case len(done) == 0:
		fmt.Println("nothing to prune")
	case dryRun:
		fmt.Printf("%d container(s) would be removed (dry run: none was); no index directory is removed\n", len(done))
	default:
		fmt.Printf("removed %d of %d container(s); no index directory was removed\n", removed, len(done))
	}
	return nil
}
