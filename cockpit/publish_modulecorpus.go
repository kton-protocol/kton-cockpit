package cockpit

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"unicode"

	"github.com/kton-protocol/kton-cockpit/cockpit/module"
	"github.com/kton-protocol/kton-cockpit/internal/config"
)

// CorpusSource is one corpus entry a module proposed and a publish signed (ADR-032): the id the record
// holds, the module that proposed it, the module's rule and what it says.
type CorpusSource struct {
	ID     string `json:"id"`
	Module string `json:"module"`
	Rule   string `json:"rule,omitempty"`
	Says   string `json:"says,omitempty"`
}

// corpusOut is where publish prints the entries the modules proposed, before it signs; a variable so a
// test can read it.
var corpusOut io.Writer = os.Stderr

// moduleCorpus asks every linked module with a Corpus hook that claims.allowedModules names, by name, what
// the publish in stands on (ADR-032, SPEC §7.1). Each entry is checked as a hand-given one is; an id a
// module before it proposed is left out, so the first proposal wins. Each kept entry is printed on
// corpusOut before anything is signed. A module's refusal is passed through as it is, any other error is
// refused naming the module: either stops the publish before anything is written.
func moduleCorpus(ctx context.Context, cfg *config.Config, in PublishRequest) ([]CorpusSource, error) {
	ask := module.CorpusAsk{
		Root:    cfg.RepoRoot,
		Cmd:     in.Cmd,
		Inputs:  slices.Clone(in.Inputs),
		Outputs: slices.Clone(in.Outputs),
	}
	var out []CorpusSource
	seen := map[string]bool{}
	for _, m := range module.All() {
		if m.Corpus == nil || !slices.Contains(cfg.Raw.Claims.AllowedModules, m.Name) {
			continue
		}
		entries, err := m.Corpus(ctx, ask)
		if err != nil {
			var ref *Refusal
			if errors.As(err, &ref) {
				return nil, ref
			}
			return nil, Refuse("module.corpus", "SPEC §7.1", "the module %s could not propose a corpus: %v", m.Name, err)
		}
		for _, e := range entries {
			what := fmt.Sprintf("corpus entry %q the module %s proposed", e.ID, m.Name)
			if err := checkCorpusRef(ctx, cfg, what, e.ID); err != nil {
				return nil, err
			}
			if !oneLine(e.Rule) || !oneLine(e.Says) {
				return nil, Refuse("module.corpus", "SPEC §7.1", "the module %s proposed the corpus entry %s with a rule or a text that is not one line", m.Name, e.ID)
			}
			if seen[e.ID] {
				continue
			}
			seen[e.ID] = true
			out = append(out, CorpusSource{ID: e.ID, Module: m.Name, Rule: e.Rule, Says: e.Says})
		}
	}
	// The person reads the reason, not the id: the words first, then the id short (the whole one is in
	// corpusFrom), then the module (ui-design on #633).
	for _, e := range out {
		if e.Says != "" {
			fmt.Fprintf(corpusOut, "corpus: %s · %s (%s)\n", e.Says, shortCorpusID(e.ID), e.Module)
		} else {
			fmt.Fprintf(corpusOut, "corpus: %s (%s)\n", shortCorpusID(e.ID), e.Module)
		}
	}
	return out, nil
}

// oneLine reports whether s is one line of printable text: no line break and no other control character,
// so what the module says prints as the one line it is shown as.
func oneLine(s string) bool {
	return !strings.ContainsFunc(s, unicode.IsControl)
}

// shortCorpusID shortens a whole id to sha256: and its first 8 hex digits, the short id say answers;
// an IRI is shown whole.
func shortCorpusID(id string) string {
	if strings.HasPrefix(id, "sha256:") && len(id) > len("sha256:")+8 {
		return id[:len("sha256:")+8]
	}
	return id
}
