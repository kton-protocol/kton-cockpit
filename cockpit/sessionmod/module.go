package sessionmod

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/kton-protocol/kton-cockpit/cockpit/module"
)

// The command line only parses, calls the Go API above and prints (PRINCIPLES 3). Every command takes
// --home (default DefaultHome) and runs Claude Code's adapter.
func init() {
	module.Register(module.Module{
		Name:    "session",
		OneShot: true, // every command ends; none signs anything
		// session.open: session open answers the resuming command (ui-shell checks version --json);
		// session.take-refresh: take --refresh keeps a window's take, and the host's sweep ends takes not refreshed;
		// session.take-conversation: take --conversation marks a window's conversation view's take (status conversation)
		// session.machines: list --json --machines, session machine add|remove|list, --machine on start, stop, attach, open
		// session.open-request: open-request <name> [--machine M] records, open-request --claim --dir D takes, a request to
		// open a conversation in the window that opens its folder on that machine
		Features: []string{"session.open", "session.take-refresh", "session.take-conversation", "session.machines", "session.open-request"},
		Commands: []module.Command{
			{Name: "list", Usage: "[--json [--machines [--timeout S]]] [--home H]: every session, one line each: running, busy, waiting for you, conversation, held or stopped, attached, open wakes; --json: each one's full state (running, owner, busy, attached, pending); --machines: {machines: one group per machine (machine, local or dest, asOf, stale, sessions: its --json rows), this machine first, then config order, asked over ssh in parallel, at most S seconds each (default 15); problems: {machine, why} for each that did not answer, its group then its last good read, stale}", Run: cmdList},
			{Name: "machine", Usage: "add <name> --ssh <host> [--cockpit P] [--home H] | remove <name> | list [--json]: the other machines whose sessions this instance ($KTON_SESSION_HOME) shows and drives over ssh (config.json \"machines\"): the ssh host one the person's ssh reaches, P the cockpit there (default cockpit), H the session home there (default its own). start, stop, attach and open take --machine <name>: they run `ssh -o BatchMode=yes [-t] <host> [env KTON_SESSION_HOME=H] P session <verb> …` (attach with -t), its exit status passed through; no --machine, local or this machine's name: here", Run: cmdMachine},
			{Name: "who", Usage: "<name> [--home H]: one session's state (JSON)", Run: cmdWho},
			{Name: "adopt", Usage: "<name> <dir> [id] [--hooks] [--home H]: record a session (newest conversation of dir if no id), trust the folder; --hooks writes its hook settings", Run: cmdAdopt},
			{Name: "start", Usage: "<name> [--fresh] [--machine M] [--home H]: run it in its own tmux session, resuming its conversation", Run: forwardable("start", cmdStart)},
			{Name: "attach", Usage: "<name> [--print] [--machine M] [--home H]: show it in this terminal (--print: the command line, JSON); --machine: over ssh -t, a tmux client there", Run: forwardable("attach", cmdAttach)},
			{Name: "wake", Usage: "<name> <text> [--home H]: type text if it is idle at an empty prompt (also with a terminal attached), else keep it for its next turn", Run: cmdWake},
			{Name: "flush", Usage: "<name> [--after S] [--settle] [--home H]: deliver the kept wakes as one, if it can take them now (a stopped one keeps them); --after waits S seconds first; --settle waits up to 10 s for an empty prompt with no turn running and keeps them when none comes", Run: cmdFlush},
			{Name: "stop", Usage: "<name> [--machine M] [--home H]: end it (a person's word only; never protected, busy, with typed input or background tasks)", Run: forwardable("stop", cmdStop)},
			{Name: "fresh", Usage: "<name> [text] [--home H]: start it over with a new conversation (the old id is kept)", Run: cmdFresh},
			{Name: "open", Usage: "<name> [--machine M] [--home H]: hand its conversation to a window: end it in tmux at a clean point (never busy, with typed input, background tasks or a person attached) (JSON: dir, id, program, args)", Run: forwardable("open", cmdOpen)},
			{Name: "open-request", Usage: "<name> [--machine M] [--home H] | --claim --dir D [--json] [--home H]: a request to open the session's conversation in the window that opens its folder (on machine M: there, over ssh); it waits 120 s (JSON: session, dir, at). --claim: take and remove the fresh request for the session whose folder is D, only once (JSON: the request, or {})", Run: forwardable("open-request", cmdOpenRequest)},
			{Name: "handover", Usage: "<name> [--wait-pid P] [--home H]: continue it in tmux unless a live process holds it", Run: cmdHandover},
			{Name: "wakes", Usage: "[<wake id>] [--home H]: the wakes with an id (a listen-ran's joined): which session, kept or delivered, when and how (JSON)", Run: cmdWakes},
			{Name: "tree", Usage: "[--home H]: the control tree: groups and sessions, which take holds each, and the nodes or takes ignored (JSON)", Run: cmdTree},
			{Name: "lanes", Usage: "[--home H]: each session's lane: from its signed lane claim (config.json's \"lanes\" names the repository asked, \"lanesTier\" the lead's tier, the only one whose claims count) or from config.json, and the problems: claims ignored, refused or disagreeing with the folder or config.json (JSON)", Run: cmdLanes},
			{Name: "config", Usage: "[key [value|--unset]] [--json] [--home H]: the home's config.json without opening it: every setting, one (JSON), or set one (text as written, a list or object as JSON; sessions.<name>.args for a session's); checked against what the module reads, other keys kept", Run: cmdConfig},
			{Name: "take", Usage: "<node> [--as WHO] [--refresh] [--ttl S] [--conversation] [--home H]: hold a node and everything below it: rule wakes are kept for its sessions until release (JSON: the take); --conversation (a session node only): a window's conversation view holds it, its status is conversation, not held (a refresh keeps the mark); --refresh: say the take of exactly this node, held by WHO, is still wanted (a window every 30 s); the sweep releases it once not refreshed for S seconds (default 90, or the TTL it has); --ttl without --refresh starts that lease with the take", Run: cmdTake},
			{Name: "release", Usage: "<node> [--home H]: end the take of a node; the sessions free again get their kept wakes as one look (JSON: released, free: those sessions, kept: {session: wakes kept})", Run: cmdRelease},
			{Name: "sweep", Usage: "[--json] [--home H]: the host's pass over the refreshed takes: one not refreshed within its TTL is released, its window's processes ended in their containers and those sessions handed back to tmux (no other session is started); a conversation take whose view handed its session back to tmux over 60 s ago is released too; one line per take in state/sweep.log (--json: the report)", Run: cmdSweep},
			{Name: "host-config", Usage: "[--home H] [--cockpit P] [--dir D] [--print]: map the workgroup package's Sessions source and Start, Stop and Attach acts (workgroup/sessions, workgroup/start, workgroup/stop, workgroup/attach) in the window config .kton/local/host.json of the kton checkout at D (default: here or above) to `<P> session …` lines against the instance at H (KTON_SESSION_HOME); P is this cockpit unless named (host acts run where the window runs: each path must exist there). Keeps every other entry of the file; writes only when that changes it; --print: the file it would write, on stdout, writing nothing", Run: cmdHostConfig},
			{Name: "hook", Usage: "[--home H]: the program's hook (event JSON on stdin)", Run: cmdHook},
		},
		Methods: methods(),
		Actions: map[string]module.RuleAction{"wake": {
			Usage: "hole <session> (fixed; the claim's value is not used): wake that session with config.json's look line (queued; one per session at a time; a stopped session keeps it for its next start)",
			Run:   ruleWake,
		}},
	})
}

type opts struct {
	home    string
	fresh   bool
	hooks   bool
	print   bool
	waitPID int
	after   float64
	as      string
	json    bool
	refresh bool
	ttl     int
	settle  bool
	// conversation: take --conversation, a window's conversation view holds the session (Take.Conversation)
	conversation bool
	// machines, timeout: list --machines, the other machines' sessions too, each asked for at most timeout seconds
	machines bool
	timeout  float64
}

// parse splits flags from positional arguments wherever they stand.
func parse(name string, args []string) (*Host, *opts, []string, error) {
	o := &opts{}
	fs := flag.NewFlagSet("session "+name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.StringVar(&o.home, "home", DefaultHome(), "")
	fs.BoolVar(&o.fresh, "fresh", false, "")
	fs.BoolVar(&o.hooks, "hooks", false, "")
	fs.BoolVar(&o.print, "print", false, "")
	fs.IntVar(&o.waitPID, "wait-pid", 0, "")
	fs.Float64Var(&o.after, "after", 0, "")
	fs.StringVar(&o.as, "as", "", "")
	fs.BoolVar(&o.json, "json", false, "")
	fs.BoolVar(&o.refresh, "refresh", false, "")
	fs.IntVar(&o.ttl, "ttl", 0, "")
	fs.BoolVar(&o.settle, "settle", false, "")
	fs.BoolVar(&o.conversation, "conversation", false, "")
	fs.BoolVar(&o.machines, "machines", false, "")
	fs.Float64Var(&o.timeout, "timeout", 0, "")
	var pos []string
	for len(args) > 0 {
		if err := fs.Parse(args); err != nil {
			return nil, nil, nil, fmt.Errorf("session %s: %w", name, err)
		}
		args = fs.Args()
		if len(args) > 0 {
			pos = append(pos, args[0])
			args = args[1:]
		}
	}
	h, err := Open(o.home, ClaudeAdapter{})
	return h, o, pos, err
}

func need(name string, pos []string, n int) error {
	if len(pos) < n {
		return fmt.Errorf("session %s: needs %d argument(s)", name, n)
	}
	return nil
}

func printJSON(v any) error { return encodeJSON(os.Stdout, v) }

// encodeJSON writes v as every command here answers in JSON: indented by two spaces, one newline at the end.
func encodeJSON(w io.Writer, v any) error {
	e := json.NewEncoder(w)
	e.SetIndent("", "  ")
	return e.Encode(v)
}

func cmdList(ctx context.Context, args []string) error {
	h, o, _, err := parse("list", args)
	if err != nil {
		return err
	}
	l, err := h.List()
	if err != nil {
		return err
	}
	h.markKeys(l)
	h.markTakes(l)
	if o.machines {
		if !o.json {
			return errors.New("session list: --machines answers JSON only (--json --machines)")
		}
		timeout := machineTimeout
		if o.timeout > 0 {
			timeout = time.Duration(o.timeout * float64(time.Second))
		}
		ml, err := h.MachineList(ctx, l, timeout)
		if err != nil {
			return err
		}
		return encodeJSON(os.Stdout, ml)
	}
	return writeList(os.Stdout, l, o.json, time.Now())
}

// writeList is session list's output: the short table (table.go), or with --json List's answer as it is.
func writeList(w io.Writer, l []State, asJSON bool, at time.Time) error {
	if !asJSON {
		return WriteTable(w, l, at)
	}
	if l == nil {
		l = []State{}
	}
	return encodeJSON(w, l)
}

func cmdWho(_ context.Context, args []string) error {
	h, _, pos, err := parse("who", args)
	if err == nil {
		err = need("who", pos, 1)
	}
	if err != nil {
		return err
	}
	st, err := h.Who(pos[0])
	if err != nil {
		return err
	}
	return printJSON(st)
}

func cmdAdopt(_ context.Context, args []string) error {
	h, o, pos, err := parse("adopt", args)
	if err == nil {
		err = need("adopt", pos, 2)
	}
	if err != nil {
		return err
	}
	id := ""
	if len(pos) > 2 {
		id = pos[2]
	}
	if err := h.Adopt(pos[0], pos[1], id); err != nil {
		return err
	}
	s := h.Config.Sessions[pos[0]]
	fmt.Printf("%s: %s, conversation %s\n", pos[0], s.Dir, orNew(s.ID))
	if o.hooks {
		p := filepath.Join(s.Dir, ".claude", "settings.local.json")
		if _, err := os.Stat(p); err == nil {
			return fmt.Errorf("session.hooks: %s exists; add the hooks yourself:\n%s", p, HookSettings(hookCommand(h)))
		}
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(p, HookSettings(hookCommand(h)), 0o644); err != nil {
			return err
		}
		fmt.Printf("hooks: %s\n", p)
	}
	return nil
}

func hookCommand(h *Host) string {
	return fmt.Sprintf("'%s' session hook --home '%s'", h.exe(), h.Home)
}

func orNew(id string) string {
	if id == "" {
		return "new at the first start"
	}
	return id
}

func cmdStart(_ context.Context, args []string) error {
	h, o, pos, err := parse("start", args)
	if err == nil {
		err = need("start", pos, 1)
	}
	if err != nil {
		return err
	}
	if err := h.Start(pos[0], o.fresh); err != nil {
		return err
	}
	warn(h)
	fmt.Printf("%s: started (tmux -L %s, session %s)\n", pos[0], h.Config.Tmux, pos[0])
	return nil
}

func cmdAttach(_ context.Context, args []string) error {
	h, o, pos, err := parse("attach", args)
	if err == nil {
		err = need("attach", pos, 1)
	}
	if err != nil {
		return err
	}
	argv, err := h.Attach(pos[0])
	if err != nil {
		return err
	}
	if o.print {
		return printJSON(argv)
	}
	bin, err := execPath(argv[0])
	if err != nil {
		return err
	}
	return syscall.Exec(bin, argv, os.Environ())
}

func execPath(name string) (string, error) {
	for _, d := range filepath.SplitList(os.Getenv("PATH")) {
		p := filepath.Join(d, name)
		if st, err := os.Stat(p); err == nil && !st.IsDir() && st.Mode()&0o111 != 0 {
			return p, nil
		}
	}
	return "", errors.New("session.tmux: tmux is not on PATH")
}

func cmdWake(_ context.Context, args []string) error {
	h, _, pos, err := parse("wake", args)
	if err == nil {
		err = need("wake", pos, 2)
	}
	if err != nil {
		return err
	}
	r, err := h.Wake(pos[0], pos[1])
	if err != nil {
		return err
	}
	warn(h)
	fmt.Printf("%s: %s\n", pos[0], r)
	return nil
}

func cmdFlush(_ context.Context, args []string) error {
	h, o, pos, err := parse("flush", args)
	if err == nil {
		err = need("flush", pos, 1)
	}
	if err != nil {
		return err
	}
	h.wait(o.after)
	r, err := h.flush(pos[0], o.settle)
	if err != nil {
		return err
	}
	fmt.Printf("%s: %s\n", pos[0], r)
	return nil
}

func cmdStop(_ context.Context, args []string) error {
	h, _, pos, err := parse("stop", args)
	if err == nil {
		err = need("stop", pos, 1)
	}
	if err != nil {
		return err
	}
	r, err := h.Stop(pos[0])
	if err != nil {
		return err
	}
	fmt.Printf("%s: %s\n", pos[0], r)
	return nil
}

func cmdFresh(_ context.Context, args []string) error {
	h, _, pos, err := parse("fresh", args)
	if err == nil {
		err = need("fresh", pos, 1)
	}
	if err != nil {
		return err
	}
	text := ""
	if len(pos) > 1 {
		text = pos[1]
	}
	r, err := h.Fresh(pos[0], text)
	if err != nil {
		return err
	}
	warn(h)
	fmt.Printf("%s: %s\n", pos[0], r)
	return nil
}

func cmdOpen(_ context.Context, args []string) error {
	h, _, pos, err := parse("open", args)
	if err == nil {
		err = need("open", pos, 1)
	}
	if err != nil {
		return err
	}
	o, err := h.Open(pos[0])
	if err != nil {
		return err
	}
	return printJSON(o)
}

func cmdHandover(_ context.Context, args []string) error {
	h, o, pos, err := parse("handover", args)
	if err == nil {
		err = need("handover", pos, 1)
	}
	if err != nil {
		return err
	}
	return handover(h, pos[0], o.waitPID, os.Stderr)
}

// handover is the command's work: hand the session back, then print what the host warns of (session.notready) on w.
func handover(h *Host, name string, waitPID int, w io.Writer) error {
	err := h.Handover(name, waitPID)
	warnTo(w, h)
	return err
}

// WakesRequest is session/wakes' parameter: one wake by its id, or every wake when empty.
type WakesRequest struct {
	Wake string `json:"wake,omitempty"`
}

// methods are what `cockpit serve` offers of the module, read only: session/list, session/tree and session/wakes, the same
// JSON as the commands. They read the instance of the serve process (DefaultHome: its KTON_SESSION_HOME) and
// take no home, so a window never reads another person's instance (plan section 0).
func methods() map[string]module.Method {
	open := func() (*Host, error) { return Open(DefaultHome(), ClaudeAdapter{}) }
	return map[string]module.Method{
		"session/list": {Params: func() any { return new(struct{}) },
			Call: func(context.Context, module.Connection, string, any) (any, error) {
				h, err := open()
				if err != nil {
					return nil, err
				}
				l, err := h.List()
				if l == nil && err == nil {
					l = []State{}
				}
				return l, err
			}},
		"session/tree": {Params: func() any { return new(struct{}) },
			Call: func(context.Context, module.Connection, string, any) (any, error) {
				h, err := open()
				if err != nil {
					return nil, err
				}
				return h.Tree()
			}},
		"session/wakes": {Params: func() any { return new(WakesRequest) },
			Call: func(_ context.Context, _ module.Connection, _ string, p any) (any, error) {
				h, err := open()
				if err != nil {
					return nil, err
				}
				w, err := h.Wakes(p.(*WakesRequest).Wake)
				if w == nil && err == nil {
					w = []WakeState{}
				}
				return w, err
			}},
	}
}

func cmdWakes(_ context.Context, args []string) error {
	h, _, pos, err := parse("wakes", args)
	if err != nil {
		return err
	}
	id := ""
	if len(pos) > 0 {
		id = pos[0]
	}
	w, err := h.Wakes(id)
	if err != nil {
		return err
	}
	if w == nil {
		w = []WakeState{}
	}
	return printJSON(w)
}

// cmdHook never fails the program's turn: an error is printed to stderr and the hook ends 0.
func cmdHook(_ context.Context, args []string) error {
	h, _, _, err := parse("hook", args)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return nil
	}
	var ev HookEvent
	if err := json.NewDecoder(os.Stdin).Decode(&ev); err != nil {
		fmt.Fprintln(os.Stderr, "session hook:", err)
		return nil
	}
	if err := h.Hook(ev, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "session hook:", err)
	}
	return nil
}

func cmdTree(_ context.Context, args []string) error {
	h, _, _, err := parse("tree", args)
	if err != nil {
		return err
	}
	t, err := h.Tree()
	if err != nil {
		return err
	}
	return printJSON(t)
}

func cmdLanes(_ context.Context, args []string) error {
	h, _, _, err := parse("lanes", args)
	if err != nil {
		return err
	}
	r, err := h.Lanes()
	if err != nil {
		return err
	}
	return printJSON(r)
}

func cmdTake(_ context.Context, args []string) error {
	h, o, pos, err := parse("take", args)
	if err == nil {
		err = need("take", pos, 1)
	}
	if err != nil {
		return err
	}
	if o.refresh {
		t, err := h.refreshTake(pos[0], o.as, o.ttl, o.conversation)
		if err != nil {
			return err
		}
		return printJSON(t)
	}
	t, merged, err := h.takeNode(pos[0], o.as, o.conversation)
	if err != nil {
		return err
	}
	// --ttl with the take starts its lease at once: a window that is gone before its first refresh still lapses.
	// Only a take of exactly this node by the same person; one held through a node above is answered as it is.
	if o.ttl != 0 && t.Node == pos[0] {
		if t, err = h.RefreshTake(pos[0], o.as, o.ttl); err != nil {
			return err
		}
	}
	return printJSON(struct {
		Take
		Merged []string `json:"merged,omitempty"` // takes below it, now part of this one
	}{t, merged})
}

func cmdRelease(_ context.Context, args []string) error {
	h, _, pos, err := parse("release", args)
	if err == nil {
		err = need("release", pos, 1)
	}
	if err != nil {
		return err
	}
	freed, kept, err := h.Release(pos[0])
	if freed == nil {
		freed = []string{}
	}
	if err != nil && len(freed) == 0 {
		return err
	}
	// kept: per freed session, the wakes kept while it was held, delivered now as one look (absent: none)
	if perr := printJSON(map[string]any{"released": pos[0], "free": freed, "kept": kept}); perr != nil {
		return perr
	}
	return err
}

func cmdSweep(ctx context.Context, args []string) error {
	h, o, _, err := parse("sweep", args)
	if err != nil {
		return err
	}
	r, err := h.Sweep(ctx)
	if err != nil {
		return err
	}
	if o.json {
		return printJSON(r)
	}
	for _, s := range r.Released {
		fmt.Printf("released %s (take %s, by %s, refreshed %s): ended %d, handed back %s", s.Node, s.Take, s.By, s.RefreshedAt, len(s.Ended), strings.Join(s.HandedBack, " "))
		if len(s.Errors) > 0 {
			fmt.Printf("; errors: %s", strings.Join(s.Errors, "; "))
		}
		fmt.Println()
	}
	for _, s := range r.HeldNothing {
		fmt.Printf("released %s (take %s, by %s): %s\n", s.Node, s.Take, s.By, s.Why)
	}
	for _, s := range r.Skipped {
		fmt.Printf("left held %s (take %s): %s\n", s.Node, s.Take, s.Reason)
	}
	for _, name := range r.Delivered {
		fmt.Printf("delivered kept wakes to %s\n", name)
	}
	return nil
}

// warn prints what a start went ahead despite (Host.Warnings) on stderr, one line each.
func warn(h *Host) { warnTo(os.Stderr, h) }

func warnTo(out io.Writer, h *Host) {
	for _, w := range h.Warnings {
		fmt.Fprintln(out, w)
	}
}
