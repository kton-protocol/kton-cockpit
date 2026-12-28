package listenmod

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/internal/cliargs"
	"github.com/kton-protocol/kton-cockpit/internal/termsafe"
)

// cockpit listen run [--since CURSOR|now] [--interval DURATION] [--pull-every DURATION|off] [--once] [--as NAME]
func runListen(ctx context.Context, args []string) error {
	in, err := parseListenRun(args)
	if err != nil {
		return err
	}
	enc := json.NewEncoder(os.Stdout)
	return Listen(ctx, cockpit.New(cockpit.Start{}), in, func(res *PassResult, err error) {
		if err != nil {
			fmt.Fprintf(os.Stderr, "listen: a pass failed, the next starts from the same cursor: %s\n", termsafe.Graphic(err.Error()))
			return
		}
		for _, line := range pullLines(res) {
			fmt.Fprintln(os.Stderr, line)
		}
		_ = enc.Encode(res)
	})
}

// parseListenRun reads listen run's arguments into the request Listen takes.
func parseListenRun(args []string) (ListenRequest, error) {
	a, err := cliargs.Parse(args, "--once")
	if err != nil || len(a.Pos) != 0 {
		return ListenRequest{}, fmt.Errorf("usage: %s", listenRunUsage)
	}
	in := ListenRequest{Since: a.One("--since"), Once: a.Flags["--once"], As: a.One("--as")}
	if s := a.One("--interval"); s != "" {
		if in.Interval, err = time.ParseDuration(s); err != nil || in.Interval <= 0 {
			return ListenRequest{}, fmt.Errorf("--interval %q is not a positive duration (2s, 500ms)", s)
		}
	}
	switch s := a.One("--pull-every"); s {
	case "":
	case "off":
		in.PullEvery = -1
	default:
		if in.PullEvery, err = time.ParseDuration(s); err != nil || in.PullEvery <= 0 {
			return ListenRequest{}, fmt.Errorf("--pull-every %q is neither a positive duration (30s, 5m) nor off", s)
		}
	}
	return in, nil
}

const listenRunUsage = "cockpit listen run [--since CURSOR|now] [--interval DURATION] [--pull-every DURATION|off] [--once] [--as NAME]"

// pullLines are the lines listen run writes beside a pass's JSON (to stderr, so stdout stays one JSON line per
// pass) when its pull moved a source or failed, one for each source its feed could not read (SPEC §9.8), and one
// for each call of work registered with AfterPass that failed or reported a result after it (SPEC §12.7).
func pullLines(res *PassResult) []string {
	var out []string
	for _, s := range res.Pulled {
		out = append(out, fmt.Sprintf("listen: pulled %s, now at %s (was %s)", termsafe.Graphic(s.Name),
			cliargs.Short(s.Now), orNone(cliargs.Short(s.Was))))
	}
	if res.PullError != "" {
		out = append(out, "listen: the pull failed, the pass read what was there: "+termsafe.Graphic(res.PullError))
	}
	for _, u := range res.UnreadSources {
		out = append(out, termsafe.Graphic(cockpit.UnreadLine(u)))
	}
	for _, a := range res.AfterPass {
		said := termsafe.Graphic(a.Result)
		switch {
		case a.Error != "" && said != "":
			out = append(out, fmt.Sprintf("listen: after the pass, %s failed: %s (result: %s)", termsafe.Graphic(a.Name), termsafe.Graphic(a.Error), said))
		case a.Error != "":
			out = append(out, fmt.Sprintf("listen: after the pass, %s failed: %s", termsafe.Graphic(a.Name), termsafe.Graphic(a.Error)))
		case said != "":
			out = append(out, fmt.Sprintf("listen: after the pass, %s: %s", termsafe.Graphic(a.Name), said))
		}
	}
	return out
}

func orNone(s string) string {
	if s == "" {
		return "none"
	}
	return s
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
		fmt.Println(ruleLine(r))
	}
	for _, i := range out.Ignored {
		fmt.Printf("  not followed: %s  %s\n", cliargs.ID(i.ID), termsafe.Graphic(i.Why))
	}
	return nil
}

// ruleLine is one rule as `listen rules` prints it: what it follows, then what it does — the workflow it
// runs, or the module action it calls (ADR-026 A1) — and which hole takes which value of the claim.
func ruleLine(r Rule) string {
	g := termsafe.Graphic
	var b strings.Builder
	fmt.Fprintf(&b, "  %s  on %s", g(cliargs.ID(r.ID)), g(r.On))
	if r.OnField != "" {
		fmt.Fprintf(&b, " where %s", g(r.OnField))
	}
	if r.OnSigner != "" {
		fmt.Fprintf(&b, " signed by %s", g(r.OnSigner))
	}
	if r.OnAboutSigner != "" {
		fmt.Fprintf(&b, " about what %s signed, by another key", g(r.OnAboutSigner))
	}
	if r.OnAboutField != "" {
		fmt.Fprintf(&b, " about a claim where %s", g(r.OnAboutField))
	}
	if r.NotSigner != "" {
		fmt.Fprintf(&b, " not signed by %s", g(r.NotSigner))
	}
	if r.Action != "" {
		fmt.Fprintf(&b, ": call %s", g(r.Action))
	} else {
		fmt.Fprintf(&b, ": run %s", g(r.Workflow))
	}
	fmt.Fprintf(&b, ", hole %s <- %s", g(r.Hole), g(r.Value))
	return b.String()
}
