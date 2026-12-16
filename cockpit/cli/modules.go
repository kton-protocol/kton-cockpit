package cli

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/buildgen"
	"github.com/kton-protocol/kton-cockpit/cockpit/module"
)

// runModule runs `cockpit <module> <command> args…`: a module's operator command (ADR-015 section 1).
// Operator commands are CLI only; nothing here is on MCP.
func runModule(ctx context.Context, m module.Module, args []string) error {
	if c, ok := m.Command(m.Name); ok && len(m.Commands) == 1 && (len(args) == 0 || args[0] != "help") {
		// A module that is one command of its own name takes its arguments whole: `cockpit build --preset lanes`.
		err := c.Run(ctx, args)
		exitIfRefused(err)
		return err
	}
	if len(args) == 0 || args[0] == "help" || args[0] == "--help" || args[0] == "-h" {
		if len(args) == 0 { // a mistake: the help goes with the error, not to stdout, where a script reads the answer
			return fmt.Errorf("usage: cockpit %s <command> …\n%s", m.Name, moduleHelp(m))
		}
		fmt.Print(moduleHelp(m))
		return nil
	}
	c, ok := m.Command(args[0])
	if !ok {
		return fmt.Errorf("the %s module has no command %q\n%s", m.Name, args[0], moduleHelp(m))
	}
	err := c.Run(ctx, args[1:])
	exitIfRefused(err) // a module's refusal exits as the core's do
	return err
}

// runModuleWord runs a word of the core's own that the module m brings: `cockpit index …`, and `load` and
// `reproduce`, which are m's commands of those names. Without m the word refuses module.absent, as
// ask sparql does, rather than print usage.
func runModuleWord(ctx context.Context, m, word string, args []string) error {
	mod, ok := module.Lookup(m)
	if !ok {
		err := cockpit.ModuleAbsent(m, "cockpit "+word)
		exitIfRefused(err)
		return err
	}
	if word != m {
		args = append([]string{word}, args...)
	}
	return runModule(ctx, mod, args)
}

func moduleHelp(m module.Module) string {
	var b strings.Builder
	fmt.Fprintf(&b, "cockpit %s — operator commands of the %s module (CLI only)\n\n", m.Name, m.Name)
	for _, c := range m.Commands {
		if c.Name == m.Name && len(m.Commands) == 1 {
			fmt.Fprintf(&b, "  cockpit %s %s\n", m.Name, c.Usage)
			continue
		}
		fmt.Fprintf(&b, "  cockpit %s %-10s %s\n", m.Name, c.Name, c.Usage)
	}
	// A module's actions run only from a listen rule (ADR-026 A1), never from here: they are named so the
	// operator knows what a rule may name.
	for _, name := range actionNames(m) {
		fmt.Fprintf(&b, "  rule action %s.%s   %s\n", m.Name, name, m.Actions[name].Usage)
	}
	return b.String()
}

func actionNames(m module.Module) []string {
	return slices.Sorted(maps.Keys(m.Actions))
}

// moduleUsage is the usage's lines for the linked modules, one per module. cockpit/buildgen reads a build's
// registered modules from these lines ("— module (cockpit <name> help)"), to check a binary holds what it was
// built with.
func moduleUsage() string {
	var b strings.Builder
	for _, m := range module.All() {
		names := make([]string, 0, len(m.Commands))
		for _, c := range m.Commands {
			names = append(names, c.Name)
		}
		if len(names) == 0 { // a module with only rule actions (push)
			for _, a := range actionNames(m) {
				names = append(names, "rule action "+m.Name+"."+a)
			}
		}
		fmt.Fprintf(&b, "  cockpit %-8s %s — module (cockpit %s help)\n", m.Name, strings.Join(names, " / "), m.Name)
	}
	return b.String()
}

// catalogUnit reports whether name is a unit of the build catalog (cockpit/buildgen), linked here or not.
func catalogUnit(name string) bool {
	c, err := buildgen.Load()
	if err != nil {
		return false
	}
	_, ok := c.Unit(name)
	return ok
}
