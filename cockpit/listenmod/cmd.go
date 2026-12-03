package listenmod

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"time"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/internal/cliargs"
	"github.com/kton-protocol/kton-cockpit/internal/termsafe"
)

// cockpit listen run [--since CURSOR] [--interval DURATION] [--once]
func runListen(ctx context.Context, args []string) error {
	a, err := cliargs.Parse(args, "--once")
	if err != nil || len(a.Pos) != 0 {
		return fmt.Errorf("usage: cockpit listen run [--since CURSOR] [--interval DURATION] [--once]")
	}
	in := ListenRequest{Since: a.One("--since"), Once: a.Flags["--once"]}
	if s := a.One("--interval"); s != "" {
		if in.Interval, err = time.ParseDuration(s); err != nil || in.Interval <= 0 {
			return fmt.Errorf("--interval %q is not a positive duration (2s, 500ms)", s)
		}
	}
	enc := json.NewEncoder(os.Stdout)
	return Listen(ctx, cockpit.New(cockpit.Start{}), in, func(res *PassResult, err error) {
		if err != nil {
			fmt.Fprintf(os.Stderr, "listen: a pass failed, the next starts from the same cursor: %s\n", termsafe.Graphic(err.Error()))
			return
		}
		_ = enc.Encode(res)
	})
}

// cockpit listen rules [--json]
func runRules(ctx context.Context, args []string) error {
	a, err := cliargs.Parse(args)
	if err != nil || len(a.Pos) != 0 {
		return fmt.Errorf("usage: cockpit listen rules [--json]")
	}
	out, err := Rules(ctx, cockpit.New(cockpit.Start{}))
	if err != nil {
		return err
	}
	if a.Flags["--json"] {
		return cliargs.EmitJSON(out)
	}
	if out.Note != "" {
		fmt.Println(termsafe.Graphic(out.Note))
	}
	fmt.Printf("%d rule(s) in force\n", len(out.Rules))
	for _, r := range out.Rules {
		g := termsafe.Graphic
		fmt.Printf("  %s  on %s", cliargs.Short(r.ID), g(r.On))
		if r.OnField != "" {
			fmt.Printf(" where %s", g(r.OnField))
		}
		if r.OnSigner != "" {
			fmt.Printf(" signed by %s", g(r.OnSigner))
		}
		fmt.Printf(": run %s, hole %s <- %s\n", g(r.Workflow), g(r.Hole), g(r.Value))
	}
	for _, i := range out.Ignored {
		fmt.Printf("  not followed: %s  %s\n", cliargs.Short(i.ID), termsafe.Graphic(i.Why))
	}
	return nil
}
