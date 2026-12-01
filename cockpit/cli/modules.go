package cli

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/module"
)

// runModule runs `cockpit <module> <command> args…`: a module's operator command (ADR-015 section 1).
// Operator commands are CLI only; nothing here is on MCP.
func runModule(ctx context.Context, m module.Module, args []string) error {
	if len(args) == 0 || args[0] == "help" || args[0] == "--help" || args[0] == "-h" {
		if len(args) == 0 { // a mistake, so the help goes where a script does not read it as the answer
			fmt.Fprint(os.Stderr, moduleHelp(m))
			return fmt.Errorf("usage: cockpit %s <command> …", m.Name)
		}
		fmt.Print(moduleHelp(m))
		return nil
	}
	c, ok := m.Command(args[0])
	if !ok {
		fmt.Fprint(os.Stderr, moduleHelp(m))
		return fmt.Errorf("the %s module has no command %q", m.Name, args[0])
	}
	return runCommand(ctx, c, args[1:])
}

// runModuleWord runs a word of the core's own that the module m brings: `cockpit index …`, and `load` and
// `reproduce`, which are m's commands of those names. Without m the word refuses module.absent, as
// ask sparql does, rather than print usage.
func runModuleWord(ctx context.Context, m, word string, args []string) error {
	mod, ok := module.Lookup(m)
	if !ok {
		err := cockpit.ModuleAbsent("cockpit " + word)
		exitIfRefused(err)
		return err
	}
	if word == m {
		return runModule(ctx, mod, args)
	}
	c, _ := mod.Command(word)
	return runCommand(ctx, c, args)
}

// runCommand runs a module's command; its refusal exits as the core's do.
func runCommand(ctx context.Context, c module.Command, args []string) error {
	err := c.Run(ctx, args)
	exitIfRefused(err)
	return err
}

func moduleHelp(m module.Module) string {
	var b strings.Builder
	fmt.Fprintf(&b, "cockpit %s — operator commands of the %s module (CLI only)\n\n", m.Name, m.Name)
	for _, c := range m.Commands {
		fmt.Fprintf(&b, "  cockpit %s %-10s %s\n", m.Name, c.Name, c.Usage)
	}
	return b.String()
}

// moduleUsage is the usage's lines for the linked modules, one per module.
func moduleUsage() string {
	var b strings.Builder
	for _, m := range module.All() {
		names := make([]string, 0, len(m.Commands))
		for _, c := range m.Commands {
			names = append(names, c.Name)
		}
		fmt.Fprintf(&b, "  cockpit %-8s %s — module (cockpit %s help)\n", m.Name, strings.Join(names, " / "), m.Name)
	}
	return b.String()
}
