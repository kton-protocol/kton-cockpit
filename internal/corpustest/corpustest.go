// Package corpustest links two modules whose Corpus hooks (ADR-032) answer what a file says, for the tests
// that run a built cockpit: cockpit/cli builds a binary that imports it. No binary that ships imports it.
//
// The file is named by COCKPIT_CORPUSTEST and maps a module's name to its Plan. Each call appends the
// module's name as a line to the file's name with ".calls" added, so a test sees whether a hook was asked.
// Without the variable the hooks propose nothing and count nothing.
package corpustest

import (
	"context"
	"encoding/json"
	"errors"
	"os"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/module"
)

// Env names the file of plans.
const Env = "COCKPIT_CORPUSTEST"

// The modules' names, in the order the core asks them (by name).
const (
	First  = "corpustest-a"
	Second = "corpustest-b"
)

// Plan is what one module's hook answers: its refusal, else an error of Fail's text, else Entries.
type Plan struct {
	Entries []module.CorpusEntry `json:"entries,omitempty"`
	Refuse  *cockpit.Refusal     `json:"refuse,omitempty"`
	Fail    string               `json:"fail,omitempty"`
}

func init() {
	for _, name := range []string{First, Second} {
		module.Register(module.Module{Name: name, Corpus: hook(name)})
	}
}

func hook(name string) func(context.Context, module.CorpusAsk) ([]module.CorpusEntry, error) {
	return func(_ context.Context, ask module.CorpusAsk) ([]module.CorpusEntry, error) {
		path := os.Getenv(Env)
		if path == "" {
			return nil, nil
		}
		f, err := os.OpenFile(path+".calls", os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
		if err != nil {
			return nil, err
		}
		_, werr := f.WriteString(name + " " + ask.Cmd + "\n")
		if cerr := f.Close(); werr == nil {
			werr = cerr
		}
		if werr != nil {
			return nil, werr
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		var plans map[string]Plan
		if err := json.Unmarshal(b, &plans); err != nil {
			return nil, err
		}
		p := plans[name]
		switch {
		case p.Refuse != nil:
			return nil, p.Refuse
		case p.Fail != "":
			return nil, errors.New(p.Fail)
		}
		return p.Entries, nil
	}
}
