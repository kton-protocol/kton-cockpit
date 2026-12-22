package sessionmod

// machines.go is the other machines of an instance (MH 22.12.): a person's own machine shows and drives the
// sessions of the machines its config.json names, over ssh. The module runs nothing there but ssh and that
// machine's own cockpit, `ssh -o BatchMode=yes [-t] <ssh> [env KTON_SESSION_HOME=<home>] <cockpit> session <verb> …`,
// so the other machine's module decides everything as it does for a terminal there (a terminal attached over ssh is
// a tmux client there like any other).
//
//	cockpit session machine add buildhost --ssh buildhost [--cockpit P] [--home H]
//	cockpit session list --json --machines        this machine's sessions, then each machine's, in config order
//	cockpit session attach --machine buildhost lane-a
//	cockpit session stop --machine buildhost lane-a
//
// The machines are the instance's (config.json "machines" of the session home the folder uses), never the
// person's user settings or ~/.ssh/config: a machine names an ssh host the person already reaches (an alias of
// their own ssh configuration and a key they have). Nothing here writes outside the home; the last good read of
// each machine is kept in state/machines/<name>.json and shown, marked stale, while the machine does not answer.

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

// Machine is one entry of config.json's "machines".
type Machine struct {
	Name string `json:"name"` // what its group says
	SSH  string `json:"ssh"`  // the ssh host, as the person's ssh reaches it (an alias of their ssh configuration)
	// Cockpit is the cockpit command on that machine ("" = "cockpit", found on the PATH a non-interactive ssh
	// command gets there; give a path where that PATH lacks it).
	Cockpit string `json:"cockpit,omitempty"`
	// Home is the session home on that machine ("" = what its cockpit finds itself: KTON_SESSION_HOME as a
	// non-interactive ssh command sees it, else ~/.local/state/kton-session); given there as KTON_SESSION_HOME.
	Home string `json:"home,omitempty"`
}

// MachinesList is `session list --json --machines`: one group per machine, this machine's first, then config
// order; and the machines that did not answer this time.
type MachinesList struct {
	Machines []MachineGroup   `json:"machines"`
	Problems []MachineProblem `json:"problems"`
}

// MachineGroup is one machine's sessions, each row as that machine's `session list --json` gives it.
type MachineGroup struct {
	Machine string `json:"machine"`
	Local   bool   `json:"local,omitempty"` // this machine
	Dest    string `json:"dest,omitempty"`  // the ssh host of the machine's entry
	// AsOf: when the rows were read (RFC 3339, UTC); for a stale machine its last good read, absent if none.
	AsOf string `json:"asOf,omitempty"`
	// Stale (every other machine): it did not answer now; the rows are its last good read (none if never).
	Stale    *bool           `json:"stale,omitempty"`
	Sessions json.RawMessage `json:"sessions"`
}

// MachineProblem is a machine that did not answer: why, in one line.
type MachineProblem struct {
	Machine string `json:"machine"`
	Why     string `json:"why"`
}

// machineTimeout is how long list waits for one machine by default.
const machineTimeout = 15 * time.Second

var machineName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// check refuses an entry the module would not run ssh for.
func (m Machine) check() error {
	switch {
	case !machineName.MatchString(m.Name):
		return fmt.Errorf("session.machine: %q is not a machine name (letters, digits, '.', '_', '-')", m.Name)
	case m.SSH == "" || strings.HasPrefix(m.SSH, "-") || strings.ContainsAny(m.SSH, " \t\r\n'\"\\"):
		return fmt.Errorf("session.machine: %s: %q is not an ssh host (--ssh names one)", m.Name, m.SSH)
	case strings.HasPrefix(m.Cockpit, "-"):
		return fmt.Errorf("session.machine: %s: %q is not a program (--cockpit names one)", m.Name, m.Cockpit)
	}
	return nil
}

func (m Machine) cockpit() string {
	if m.Cockpit == "" {
		return "cockpit"
	}
	return m.Cockpit
}

// localMachine is this machine's name in a list: the tree's machine (config.json tree.machine), else the host name.
func (h *Host) localMachine() string {
	if h.Config.Tree != nil && h.Config.Tree.Machine != "" {
		return h.Config.Tree.Machine
	}
	n, _ := os.Hostname()
	return n
}

// isLocal: name says this machine ("local" or its name in a list).
func (h *Host) isLocal(name string) bool { return name == "local" || name == h.localMachine() }

// machine is the configured machine name.
func (h *Host) machine(name string) (Machine, error) {
	var names []string
	for _, m := range h.Config.Machines {
		if m.Name == name {
			return m, m.check()
		}
		names = append(names, m.Name)
	}
	list := "none"
	if len(names) > 0 {
		list = strings.Join(names, ", ")
	}
	return Machine{}, fmt.Errorf("session.machine: no machine %q (configured: %s; session machine add names one)", name, list)
}

// SSHArgv is the command line that runs `<cockpit> session <args…>` on m, in BatchMode (it never waits for a
// password), with tty (an attach) -t. Each word for the other machine's shell is quoted as a POSIX shell reads it.
func SSHArgv(m Machine, tty bool, args ...string) []string {
	argv := []string{"ssh", "-o", "BatchMode=yes"}
	if tty {
		argv = append(argv, "-t")
	}
	argv = append(argv, m.SSH)
	if m.Home != "" {
		argv = append(argv, "env", shellWord("KTON_SESSION_HOME="+m.Home))
	}
	argv = append(argv, shellWord(m.cockpit()), "session")
	for _, a := range args {
		argv = append(argv, shellWord(a))
	}
	return argv
}

// The runners of ssh; tests replace them (no test runs a real ssh).
var (
	// sshOutput runs argv and answers its stdout (list).
	sshOutput = func(ctx context.Context, argv []string) ([]byte, error) {
		c := exec.CommandContext(ctx, argv[0], argv[1:]...)
		c.WaitDelay = time.Second
		return c.Output()
	}
	// sshRun runs argv on this terminal (stdin, stdout and stderr its own) and answers its exit status.
	sshRun = func(argv []string) (int, error) {
		c := exec.Command(argv[0], argv[1:]...)
		c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stdout, os.Stderr
		err := c.Run()
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			return ee.ExitCode(), nil
		}
		if err != nil {
			return 0, fmt.Errorf("session.machine: %s: %w", argv[0], err)
		}
		return 0, nil
	}
	exitProcess = os.Exit
	// clockUTC is the time asOf says.
	clockUTC = func() time.Time { return time.Now().UTC() }
)

// lastRead is state/machines/<name>.json: a machine's last good read.
type lastRead struct {
	AsOf     string          `json:"asOf"`
	Sessions json.RawMessage `json:"sessions"`
}

func (h *Host) machinesPath(name string) string {
	return filepath.Join(h.Home, "state", "machines", name+".json")
}

// MachineList is this machine's sessions (local), then each configured machine's in config order, the machines
// asked in parallel, each for at most timeout. A machine that does not answer (ssh fails, its cockpit fails, its
// answer is not a list of rows, the time is up) is a problem, and its group is its last good read marked stale.
func (h *Host) MachineList(ctx context.Context, local []State, timeout time.Duration) (MachinesList, error) {
	if local == nil {
		local = []State{}
	}
	b, err := json.Marshal(local)
	if err != nil {
		return MachinesList{}, err
	}
	out := MachinesList{Machines: []MachineGroup{{Machine: h.localMachine(), Local: true,
		AsOf: clockUTC().Format(time.RFC3339), Sessions: b}}, Problems: []MachineProblem{}}
	groups := make([]MachineGroup, len(h.Config.Machines))
	whys := make([]string, len(h.Config.Machines))
	var wg sync.WaitGroup
	for i, m := range h.Config.Machines {
		wg.Add(1)
		go func() {
			defer wg.Done()
			groups[i], whys[i] = h.machineGroup(ctx, m, timeout)
		}()
	}
	wg.Wait()
	for i, g := range groups {
		out.Machines = append(out.Machines, g)
		if whys[i] != "" {
			out.Problems = append(out.Problems, MachineProblem{Machine: g.Machine, Why: whys[i]})
		}
	}
	return out, nil
}

func (h *Host) machineGroup(ctx context.Context, m Machine, timeout time.Duration) (MachineGroup, string) {
	g := MachineGroup{Machine: m.Name, Dest: m.SSH, Stale: new(bool)}
	rows, err := askMachine(ctx, m, timeout)
	if err == nil {
		g.AsOf, g.Sessions = clockUTC().Format(time.RFC3339), rows
		if !h.readOnly() {
			_ = writeJSON(h.machinesPath(m.Name), lastRead{AsOf: g.AsOf, Sessions: rows})
		}
		return g, ""
	}
	*g.Stale, g.Sessions = true, json.RawMessage("[]")
	var last lastRead
	if b, rerr := os.ReadFile(h.machinesPath(m.Name)); rerr == nil && json.Unmarshal(b, &last) == nil && rowsOK(last.Sessions) {
		g.AsOf, g.Sessions = last.AsOf, last.Sessions
	}
	return g, oneLine(err.Error())
}

// askMachine is m's `session list --json`, as it answers it: a list of objects.
func askMachine(ctx context.Context, m Machine, timeout time.Duration) (json.RawMessage, error) {
	if err := m.check(); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	b, err := sshOutput(ctx, SSHArgv(m, false, "list", "--json"))
	if ctx.Err() == context.DeadlineExceeded {
		return nil, fmt.Errorf("no answer within %s", timeout)
	}
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) && len(strings.TrimSpace(string(ee.Stderr))) > 0 {
			l := strings.Split(strings.TrimSpace(string(ee.Stderr)), "\n")
			return nil, fmt.Errorf("%s (%v)", strings.TrimSpace(l[len(l)-1]), err)
		}
		return nil, err
	}
	b = []byte(strings.TrimSpace(string(b)))
	if !rowsOK(b) {
		return nil, fmt.Errorf("its session list --json is not a list of sessions: %.80q", b)
	}
	return b, nil
}

// rowsOK: b is a JSON list of objects.
func rowsOK(b []byte) bool {
	var l []map[string]json.RawMessage
	return json.Unmarshal(b, &l) == nil && l != nil
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// forwardable runs a verb on the machine its --machine names (the flag and --home taken out: --home is this
// machine's instance, which names the machine), and here without one or when it names this machine. The other
// machine's exit status is this command's.
func forwardable(verb string, run func(context.Context, []string) error) func(context.Context, []string) error {
	return func(ctx context.Context, args []string) error {
		name, home, rest, ok, err := machineFlag(args)
		if err != nil {
			return fmt.Errorf("session %s: %w", verb, err)
		}
		here := rest
		if home != "" {
			here = append(append([]string(nil), rest...), "--home", home)
		}
		if !ok {
			return run(ctx, here)
		}
		if home == "" {
			home = DefaultHome()
		}
		h, err := Open(home, ClaudeAdapter{})
		if err != nil {
			return err
		}
		if h.isLocal(name) {
			return run(ctx, here)
		}
		code, err := forward(os.Stdout, h, name, verb, rest)
		if err != nil {
			return err
		}
		if code != 0 {
			exitProcess(code)
		}
		return nil
	}
}

// forward runs `session <verb> <args>` on machine name: attach with a terminal (attach --print prints the ssh
// command line on w and runs nothing).
func forward(w io.Writer, h *Host, name, verb string, args []string) (int, error) {
	m, err := h.machine(name)
	if err != nil {
		return 0, err
	}
	if verb != "attach" {
		return sshRun(SSHArgv(m, false, append([]string{verb}, args...)...))
	}
	rest, print := []string{"attach"}, false
	for _, a := range args {
		if a == "--print" || a == "-print" {
			print = true
			continue
		}
		rest = append(rest, a)
	}
	argv := SSHArgv(m, true, rest...)
	if print {
		return 0, encodeJSON(w, argv)
	}
	return sshRun(argv)
}

// machineFlag takes --machine and --home out of args (--flag v or --flag=v, one dash or two).
func machineFlag(args []string) (machine, home string, rest []string, ok bool, err error) {
	for i := 0; i < len(args); i++ {
		a := args[i]
		key, val, hasVal := strings.Cut(strings.TrimLeft(a, "-"), "=")
		if !strings.HasPrefix(a, "-") || (key != "machine" && key != "home") {
			rest = append(rest, a)
			continue
		}
		if !hasVal {
			if i+1 >= len(args) {
				return "", "", nil, false, fmt.Errorf("flag needs an argument: %s", a)
			}
			val = args[i+1]
			i++
		}
		if key == "machine" {
			machine, ok = val, true
		} else {
			home = val
		}
	}
	return machine, home, rest, ok, nil
}

// cmdMachine is `session machine add|remove|list`: config.json's machines without opening the file. Its instance
// is the folder's session home ($KTON_SESSION_HOME, else the default): --home here is the session home on the
// machine added.
func cmdMachine(_ context.Context, args []string) error {
	return runMachine(os.Stdout, DefaultHome(), args)
}

func runMachine(w io.Writer, home string, args []string) error {
	var m Machine
	var asJSON bool
	fs := flag.NewFlagSet("session machine", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.StringVar(&m.SSH, "ssh", "", "")
	fs.StringVar(&m.Cockpit, "cockpit", "", "")
	fs.StringVar(&m.Home, "home", "", "")
	fs.BoolVar(&asJSON, "json", false, "")
	var pos []string
	for len(args) > 0 {
		if err := fs.Parse(args); err != nil {
			return fmt.Errorf("session machine: %w", err)
		}
		args = fs.Args()
		if len(args) > 0 {
			pos = append(pos, args[0])
			args = args[1:]
		}
	}
	usage := errors.New("usage: cockpit session machine add <name> --ssh <host> [--cockpit P] [--home H] | remove <name> | list [--json]")
	adding := len(pos) > 0 && pos[0] == "add"
	if len(pos) == 0 || (!adding && (m.SSH != "" || m.Cockpit != "" || m.Home != "")) {
		return usage
	}
	h, err := Open(home, ClaudeAdapter{})
	if err != nil {
		return err
	}
	switch {
	case pos[0] == "list" && len(pos) == 1:
		l := h.Config.Machines
		if l == nil {
			l = []Machine{}
		}
		if asJSON {
			return encodeJSON(w, l)
		}
		if len(l) == 0 {
			fmt.Fprintln(w, "no other machines (cockpit session machine add <name> --ssh <host>)")
		}
		for _, x := range l {
			there := "its own session home"
			if x.Home != "" {
				there = "session home " + x.Home
			}
			fmt.Fprintf(w, "%s: ssh %s, %s session …, %s\n", x.Name, x.SSH, x.cockpit(), there)
		}
		return nil
	case adding && len(pos) == 2:
		m.Name = pos[1]
		if err := m.check(); err != nil {
			return err
		}
		if h.isLocal(m.Name) {
			return fmt.Errorf("session.machine: %q is this machine's name in a list", m.Name)
		}
		l, word := append([]Machine(nil), h.Config.Machines...), "added"
		for i := range l {
			if l[i].Name == m.Name {
				l[i], word = m, "changed"
			}
		}
		if word == "added" {
			l = append(l, m)
		}
		if err := setMachines(home, l); err != nil {
			return err
		}
		fmt.Fprintf(w, "%s: %s (ssh %s, %s session …)\n", m.Name, word, m.SSH, m.cockpit())
		return nil
	case pos[0] == "remove" && len(pos) == 2:
		found := false
		var l []Machine
		for _, x := range h.Config.Machines {
			if x.Name == pos[1] {
				found = true
				continue
			}
			l = append(l, x)
		}
		if !found {
			_, err := h.machine(pos[1])
			return err
		}
		if len(l) == 0 {
			err = UnsetConfig(home, "machines")
		} else {
			err = setMachines(home, l)
		}
		if err != nil {
			return err
		}
		_ = os.Remove(h.machinesPath(pos[1]))
		fmt.Fprintf(w, "%s: removed\n", pos[1])
		return nil
	}
	return usage
}

// setMachines writes l as config.json's machines, the other keys kept (session config's way).
func setMachines(home string, l []Machine) error {
	b, err := json.Marshal(l)
	if err != nil {
		return err
	}
	_, err = SetConfig(home, "machines", string(b))
	return err
}
