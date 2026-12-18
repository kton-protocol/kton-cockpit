package indexmod

// indexcmd.go is `cockpit index`: the machine's index daemon (ADR-012), an operator's business.
//
//	cockpit index status    is it running, from which image, and how many registries it holds
//	cockpit index start     start it now rather than at the first query
//	cockpit index stop      stop it; its store stays
//	cockpit index rebuild   empty it; every registry is read again at the next query that reads it
//	cockpit index sweep [--older <duration>]  forget the registries no view reads any more (evict.go)
//	cockpit index flush                       flush the write-ahead log once the index is idle (idleflush.go)
//	cockpit index registries  which registries it holds, how current, and which repositories read them
//	cockpit index ls [--json]                 every index container on the engine's host, and which are leftovers (containerscmd.go)
//	cockpit index prune [--idle <d>] [--dry-run]  remove the leftover containers (containerscmd.go)
//	cockpit index install [--from FILE] [--json]  place the pinned Oxigraph binary in the machine's cache (installcmd.go)

import (
	"context"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"sort"
	"time"

	"github.com/kton-protocol/kton-cockpit/internal/binaries"
	"github.com/kton-protocol/kton-cockpit/internal/cliargs"
	"github.com/kton-protocol/kton-cockpit/internal/config"
	"github.com/kton-protocol/kton-cockpit/internal/index/oxibin"
	"github.com/kton-protocol/kton-cockpit/internal/index/oxigraph"
	"github.com/kton-protocol/kton-cockpit/internal/packages"
	"github.com/kton-protocol/kton-cockpit/internal/termsafe"
	"github.com/kton-protocol/kton-cockpit/internal/verify"
)

// IndexRegistries is `index registries --json`: every registry the machine's index holds, and for each
// repository whose queries read one, the packages it admits (architecture view G10). Read only: it
// starts no daemon, and lists nothing when none answers.
type IndexRegistries struct {
	Kind       string              `json:"kind"`
	Answering  bool                `json:"answering"`
	Registries []oxigraph.Registry `json:"registries"`
	Roots      []IndexRoot         `json:"roots"`
}

// IndexRoot is a repository whose queries read the index, with the packages a frontend there may use.
type IndexRoot struct {
	Root     string         `json:"root"`
	Packages []IndexPackage `json:"packages"`
	Problem  string         `json:"problem,omitempty"`
}

// IndexPackage is one usable package of a repository: its name, id and sealed revision.
type IndexPackage struct {
	Name     string `json:"name"`
	Package  string `json:"package"`
	Revision string `json:"revision"`
}

func indexRegistries(ctx context.Context, cfg *config.Config) (IndexRegistries, error) {
	out := IndexRegistries{Kind: cfg.Raw.Index.KindOrDefault(), Registries: []oxigraph.Registry{}, Roots: []IndexRoot{}}
	var d *oxigraph.Daemon
	if cfg.Raw.Index.URL != "" {
		var err error
		if d, err = oxigraph.Ensure(ctx, cfg); err != nil {
			return out, err
		}
	} else {
		var err error
		if d, _, err = oxigraph.Running(ctx); err != nil || d == nil {
			return out, err
		}
	}
	regs, err := d.RegistryList(ctx)
	if err != nil {
		return out, err
	}
	out.Answering, out.Registries = true, regs
	roots := map[string]bool{}
	for _, r := range regs {
		for _, by := range r.ReadBy {
			roots[by.Root] = true
		}
	}
	names := slices.Sorted(maps.Keys(roots))
	for _, root := range names {
		out.Roots = append(out.Roots, indexRoot(ctx, cfg, root))
	}
	return out, nil
}

// indexRoot reads the packages a repository admits from its own configuration: the cockpit side of the
// join, since the store holds no packages.
func indexRoot(ctx context.Context, cfg *config.Config, root string) IndexRoot {
	out := IndexRoot{Root: root, Packages: []IndexPackage{}}
	rc := cfg
	if root != cfg.RepoRoot {
		var err error
		if rc, err = config.Load(ctx, root); err != nil {
			out.Problem = err.Error()
			return out
		}
		if rc.RepoRoot != root {
			out.Problem = fmt.Sprintf("its configuration is read from %s (COCKPIT_REPO_DIR)", rc.RepoRoot)
			return out
		}
	}
	usable, _, err := packages.Usable(rc.RepoRoot, rc.Raw.Claims.AllowedPackages)
	if err != nil {
		out.Problem = err.Error()
		return out
	}
	for _, in := range usable {
		out.Packages = append(out.Packages, IndexPackage{Name: in.Package.Name, Package: in.Package.ID, Revision: in.Revision.ID})
	}
	sort.Slice(out.Packages, func(i, j int) bool { return out.Packages[i].Name < out.Packages[j].Name })
	return out
}

// IndexStatus is `index status --json`: the configured index, and its daemon when one runs.
type IndexStatus struct {
	Kind     string       `json:"kind"`
	URL      string       `json:"url,omitempty"` // index.url: a daemon this cockpit does not start
	Daemon   *IndexDaemon `json:"daemon,omitempty"`
	Store    string       `json:"store,omitempty"`
	Warnings []string     `json:"warnings,omitempty"`
	// Building are this repository's views being built now, with since and phase (userinterface, T12):
	// a frontend waiting on an ask shows them rather than guessing from timeouts.
	Building []oxigraph.Building `json:"building,omitempty"`
}

// IndexDaemon is the daemon this machine runs. Answering is false when it was started but does
// not answer; the next query starts it again.
type IndexDaemon struct {
	URL       string `json:"url"`
	Container string `json:"container"`
	// PID and Binary are the process and binary of a daemon run as a process from the pinned binary (no container).
	PID        int    `json:"pid,omitempty"`
	Binary     string `json:"binary,omitempty"`
	Answering  bool   `json:"answering"`
	Image      string `json:"image,omitempty"`
	Schema     int    `json:"schema,omitempty"`
	Memory     string `json:"memory,omitempty"`
	Registries int    `json:"registries,omitempty"`
}

func indexStatus(ctx context.Context, cfg *config.Config) (IndexStatus, error) {
	// The views this repository reads hold only what its trust tiers hold: its own key outside them
	// leaves its own records out of every view (userinterface W3), whatever the daemon's state.
	st := IndexStatus{Kind: cfg.Raw.Index.KindOrDefault(), URL: cfg.Raw.Index.URL, Warnings: verify.OwnKeyWarnings(cfg)}
	if st.URL != "" {
		return st, nil
	}
	d, l, err := oxigraph.Running(ctx)
	if err != nil {
		return st, err
	}
	if l != nil {
		st.Daemon = &IndexDaemon{URL: l.URL, Container: l.Container, PID: l.PID, Binary: l.Binary}
	}
	if d != nil {
		n, err := d.Registries(ctx)
		if err != nil {
			return st, err
		}
		st.Daemon.Answering = true
		st.Daemon.Image, st.Daemon.Schema, st.Daemon.Memory, st.Daemon.Registries = l.Image, l.Schema, l.MemoryOrDefault(), n
		if want := cfg.Raw.Index.MemoryOrDefault(); config.MemoryAbove(want, l.MemoryOrDefault()) {
			st.Warnings = append(st.Warnings, fmt.Sprintf("this configuration asks for %s (index.memory): the next query restarts it with that, on the same store", want))
		}
		if l.Schema != oxigraph.Schema {
			st.Warnings = append(st.Warnings, fmt.Sprintf("its store schema is not this cockpit's (%d): cockpit index stop", oxigraph.Schema))
		}
	}
	st.Store, _ = oxigraph.Dir()
	if st.Store != "" {
		st.Building = oxigraph.BuildsRunning(st.Store, cfg.RepoRoot)
	}
	return st, nil
}

func runIndex(ctx context.Context, args []string) error {
	if len(args) > 0 && args[0] == "sweep" {
		return runIndexSweep(ctx, args[1:])
	}
	if len(args) > 0 && args[0] == "flush" {
		return runIndexFlush(ctx, args[1:])
	}
	if len(args) > 0 && args[0] == "ls" {
		return runIndexLs(ctx, args[1:])
	}
	if len(args) > 0 && args[0] == "prune" {
		return runIndexPrune(ctx, args[1:])
	}
	if len(args) > 0 && args[0] == "install" {
		return runIndexInstall(ctx, args[1:])
	}
	asJSON := len(args) == 2 && (args[0] == "status" || args[0] == "registries") && args[1] == "--json"
	if len(args) != 1 && !asJSON {
		return fmt.Errorf("usage: cockpit index status [--json]|registries [--json]|sweep [--older <duration>]|flush|start|stop|rebuild|ls [--json]|prune [--idle <duration>] [--dry-run]")
	}
	cfg, err := config.Load(ctx, ".")
	if err != nil {
		return err
	}
	if args[0] == "registries" {
		l, err := indexRegistries(ctx, cfg)
		if err != nil {
			return err
		}
		if asJSON {
			return printJSON(l)
		}
		printIndexRegistries(l)
		return nil
	}
	if asJSON {
		st, err := indexStatus(ctx, cfg)
		if err != nil {
			return err
		}
		return printJSON(st)
	}
	fmt.Printf("index.kind: %s\n", cfg.Raw.Index.KindOrDefault())
	switch args[0] {
	case "status":
		st, err := indexStatus(ctx, cfg)
		if err != nil {
			return err
		}
		if st.URL != "" {
			fmt.Printf("connects to %s (index.url); this cockpit starts nothing\n", st.URL)
			printIndexWarnings(st.Warnings)
			return nil
		}
		switch d := st.Daemon; {
		case d == nil:
			fmt.Println("daemon: not started")
		case !d.Answering:
			fmt.Printf("daemon: not answering at %s (%s) — the next query starts it again\n", termsafe.Graphic(d.URL), runsAs(d))
		case d.PID > 0:
			fmt.Printf("daemon: %s, %s\n  binary %s\n  pinned %s\n  schema %d\n  memory %s recorded, not enforced (a process has no ceiling)\n  registries %d\n",
				termsafe.Graphic(d.URL), runsAs(d), termsafe.Graphic(d.Binary), termsafe.Graphic(d.Image), d.Schema, termsafe.Graphic(d.Memory), d.Registries)
		default:
			fmt.Printf("daemon: %s, container %s\n  image  %s\n  schema %d\n  memory %s\n  registries %d\n", termsafe.Graphic(d.URL), termsafe.Graphic(d.Container), termsafe.Graphic(d.Image), d.Schema, termsafe.Graphic(d.Memory), d.Registries)
		}
		printIndexWarnings(st.Warnings)
		fmt.Printf("store: %s\n", termsafe.Graphic(st.Store))
		for _, b := range st.Building {
			fmt.Printf("building: view %s since %s (%s), %s\n", b.Slot, b.Since.Local().Format("15:04:05"), time.Since(b.Since).Round(time.Second), b.Phase)
		}
		return nil
	case "start":
		d, err := oxigraph.Ensure(ctx, cfg)
		if err != nil {
			return err
		}
		fmt.Printf("daemon: %s\n", d.URL)
		return nil
	case "stop":
		if cfg.Raw.Index.URL != "" {
			return fmt.Errorf("index.url names a daemon this cockpit did not start; stop it where it runs")
		}
		if err := oxigraph.Stop(ctx, cfg); err != nil {
			return err
		}
		fmt.Println("daemon: stopped (its store stays)")
		return nil
	case "rebuild":
		d, err := oxigraph.Ensure(ctx, cfg)
		if err != nil {
			return err
		}
		if err := d.Clear(ctx); err != nil {
			return err
		}
		fmt.Printf("emptied %s; each registry is read again at the next query that reads it\n", redact(d.URL))
		return nil
	}
	return fmt.Errorf("usage: cockpit index status|registries|start|stop|rebuild")
}

// runsAs is what runs the daemon: its container, or its process.
func runsAs(d *IndexDaemon) string {
	if d.PID > 0 {
		return fmt.Sprintf("process %d", d.PID)
	}
	return "container " + termsafe.Graphic(d.Container)
}

func printIndexRegistries(l IndexRegistries) {
	if !l.Answering {
		fmt.Println("no index daemon answers: nothing to list (cockpit index status)")
		return
	}
	if len(l.Registries) == 0 {
		fmt.Println("the index holds no registry yet")
	}
	for _, r := range l.Registries {
		where := r.Dir
		if where == "" {
			where = r.ID + " (directory not noted yet)"
		}
		state := ""
		if r.Stale != nil && *r.Stale {
			state = "  stale: read again at the next query"
		}
		fmt.Printf("%s\n  %d record(s), %d key(s), cursor %d%s\n", termsafe.Graphic(where), r.Records, len(r.Keys), r.Cursor, state)
		for _, by := range r.ReadBy {
			fmt.Printf("  read for %s, last %s\n", termsafe.Graphic(by.Root), termsafe.Graphic(by.LastRead))
		}
	}
	for _, root := range l.Roots {
		if root.Problem != "" {
			fmt.Printf("\n%s: %s\n", termsafe.Graphic(root.Root), termsafe.Graphic(root.Problem))
			continue
		}
		fmt.Printf("\n%s admits %d package(s)\n", termsafe.Graphic(root.Root), len(root.Packages))
		for _, p := range root.Packages {
			fmt.Printf("  %s  %s\n", termsafe.Graphic(p.Name), termsafe.Graphic(p.Revision[:min(16, len(p.Revision))]))
		}
	}
}

// redact drops credentials an index.url might carry.
func redact(u string) string {
	p, err := url.Parse(u)
	if err != nil {
		return u
	}
	p.User = nil
	return p.String()
}

var printJSON = cliargs.EmitJSON

func indexWord(sub string) func(ctx context.Context, args []string) error {
	return func(ctx context.Context, args []string) error { return runIndex(ctx, append([]string{sub}, args...)) }
}

func asAnswer[T any](f func(context.Context, *config.Config) (T, error)) func(context.Context, string) (any, error) {
	return func(ctx context.Context, dir string) (any, error) {
		cfg, err := config.Load(ctx, dir)
		if err != nil {
			return nil, err
		}
		return f(ctx, cfg)
	}
}

// notes are what `cockpit doctor` says about the index: a daemon near its memory limit stops answering
// (userinterface, 21.11.), and the machine's shared index (cockpit-runtime, 20.11.).
func notes(ctx context.Context, dir string) []string {
	cfg, err := config.Load(ctx, dir)
	if err != nil || cfg.Raw.Index.Kind != "oxigraph" {
		return nil
	}
	var out []string
	if cfg.Raw.Index.URL == "" && cfg.Raw.Query.Image == "" && !oxibin.Present() {
		out = append(out, "index.kind oxigraph with neither query.image nor index.url runs the pinned Oxigraph binary as a process, "+
			"and it is not installed on this machine: cockpit index install")
	}
	if p, limit, ok := oxigraph.MemoryInUse(ctx, cfg); ok && p >= 85 {
		out = append(out, fmt.Sprintf("the index daemon uses %.0f%% of its %s of memory: raise index.memory (or the machine's index memory file), then cockpit index stop; the next query starts it with more", p, limit))
	}
	if oxigraph.SharedIndex(cfg) {
		running, from, problem := oxigraph.SharedMemory(cfg)
		if problem != "" {
			out = append(out, problem)
		}
		if running != "" {
			if from == "" {
				from = "not recorded: started by an older cockpit"
			}
			out = append(out, fmt.Sprintf("the machine's shared index runs with %s of memory (from %s)", running, from))
		}
	}
	return out
}

// runIndexSweep is `cockpit index sweep [--older <duration>]`: oxigraph.Sweep, printed. The registries of
// this repository's configuration are never evicted.
func runIndexSweep(ctx context.Context, args []string) error {
	older := 7 * 24 * time.Hour
	switch {
	case len(args) == 0:
	case len(args) == 2 && args[0] == "--older":
		var err error
		if older, err = time.ParseDuration(args[1]); err != nil || older < 0 {
			return fmt.Errorf("--older takes a duration such as 168h or 0s: %q", args[1])
		}
	default:
		return fmt.Errorf("usage: cockpit index sweep [--older <duration>]")
	}
	cfg, err := config.Load(ctx, ".")
	if err != nil {
		return err
	}
	var d *oxigraph.Daemon
	if cfg.Raw.Index.URL != "" {
		return fmt.Errorf("index.url names a daemon this cockpit did not start; sweep it where it runs")
	}
	if d, _, err = oxigraph.Running(ctx); err != nil || d == nil {
		fmt.Println("no index daemon answers: nothing to sweep (cockpit index status)")
		return err
	}
	inputs, err := binaries.Inputs(ctx, cfg)
	if err != nil {
		return err
	}
	var protect []string
	for _, in := range inputs {
		protect = append(protect, in.PlanktonDir, in.NektonDir)
	}
	slot, err := IndexSlot(ctx, cfg)
	if err != nil {
		return err
	}
	rep, err := d.Sweep(ctx, protect, []string{slot}, older)
	if err != nil {
		return err
	}
	if f := rep.Flushed; f != nil {
		fmt.Printf("flushed %.2f GB of the store's write-ahead log: the daemon restarted on it in %.0f s\n", float64(f.WAL)/(1<<30), f.Seconds)
	}
	if rep.Skipped != "" {
		fmt.Printf("nothing swept: %s\n", rep.Skipped)
		return nil
	}
	for _, e := range rep.Evicted {
		where := e.Dir
		if where == "" {
			where = e.ID + " (directory not noted)"
		}
		fmt.Printf("evicted %s: %d record(s), %d attribution(s)\n", termsafe.Graphic(where), e.Records, e.Attributions)
	}
	for _, v := range rep.Views {
		why := ""
		if v.Superseded {
			why = " (superseded: no repository reads through it any more)"
		}
		fmt.Printf("dropped view %s: %d graph(s)%s\n", termsafe.Graphic(v.Slot), v.Graphs, why)
	}
	fmt.Printf("%d registr(ies) evicted, %d view(s) dropped, %d shared graph(s) no view lists emptied; %d without a read note marked unread (evicted once unread for %s)\n",
		len(rep.Evicted), len(rep.Views), rep.Shared, rep.Noted+rep.ViewsNoted, older)
	return nil
}

func printIndexWarnings(ws []string) {
	for _, w := range ws {
		fmt.Printf("  ! %s\n", termsafe.Graphic(w))
	}
}
