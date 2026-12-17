package cli

import (
	"slices"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit/buildgen"
	"github.com/kton-protocol/kton-cockpit/cockpit/module"
)

// A module cannot take a name the core dispatches itself (module.Reserved), so the list must name every
// word of the core's command table, and help, except a word that is a module's own name in the catalog
// (index, which the core hands to the index module); and it names nothing the core does not dispatch.
func TestMain_EveryCoreCommandIsReserved(t *testing.T) {
	c, err := buildgen.Load()
	if err != nil {
		t.Fatal(err)
	}
	isModule := func(word string) bool {
		u, ok := c.Unit(word)
		return ok && u.Port == buildgen.PortModule
	}
	core := map[string]bool{"help": true}
	for word := range commands {
		if !isModule(word) {
			core[word] = true
		}
	}
	for word := range core {
		if !slices.Contains(module.Reserved, word) {
			t.Errorf("the core dispatches %q, which a module could take as its name: add it to module.Reserved", word)
		}
	}
	for _, word := range module.Reserved {
		if !core[word] {
			t.Errorf("module.Reserved names %q, which the core does not dispatch itself: take it out", word)
		}
	}
}
