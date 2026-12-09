package cockpit

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"kton.dev/plankton/core"

	"github.com/kton-protocol/kton-cockpit/internal/binaries"
	"github.com/kton-protocol/kton-cockpit/internal/config"
)

// A ref field that names an id nothing holds is said, and named (SPEC §8): a whole id completed by hand
// from a short one, or mistyped, signs as readily as a real one, and a claim citing nothing was signed
// silently (userinterface's dry run on v0.5.27). The answer's warnings carry one line per such
// field, and the command line prints it on stderr. Nothing is refused and no setting turns it off: which
// ids a claim may name is not the cockpit's to decide (MH 02.12.), the line is there so the person sees
// it while the claim is still theirs to replace.
//
// Only a value that is a whole sha256 id is looked up; an IRI names something no registry need hold. The
// id is held when the own registries hold it as a claim, something a claim is about, a record, or the
// hash of a file a record names (binaries.RefsHeldHere), or when the cockpit's content store keeps its
// bytes (keptHere); only otherwise are the federation sources read (binaries.RefsInSources), once for
// the say or the batch, beside its commit and push.

// sayRef is one ref field of a claim that holds a whole id.
type sayRef struct {
	field, id string
}

// refsOf are the ref fields of template among sets that hold a whole sha256 id, normalized, in field
// order. The types come from the set say signs with; a set that cannot be read names none (say refuses
// it where the claim is built).
func refsOf(r *binaries.Runner, template string, sets map[string]string) []sayRef {
	set, err := r.Templates()
	if err != nil {
		return nil
	}
	t, ok := set.Get(template)
	if !ok {
		return nil
	}
	var out []sayRef
	for _, k := range slices.Sorted(maps.Keys(sets)) {
		if f, ok := t.Fields[k]; !ok || f.Type != "ref" {
			continue
		}
		v := strings.TrimSpace(sets[k])
		if !strings.HasPrefix(strings.ToLower(v), "sha256:") {
			continue
		}
		if id, ok := core.NormalizeContentHash(v); ok {
			out = append(out, sayRef{k, id})
		}
	}
	return out
}

// refLookup finds the ids of a say's refs: the own registries and the content store at once, the
// federation sources, for what they did not hold, in the background until wait.
type refLookup struct {
	here    map[string]bool
	sources chan sourceRefs
	srcErr  error
}

type sourceRefs struct {
	held map[string]bool
	err  error
}

// lookUpRefs starts the lookup of every id refs name. It reads the own claim registry through r (the
// open the say holds), so it runs where r is not in use elsewhere; the sources are read without r.
func lookUpRefs(ctx context.Context, cfg *config.Config, r *binaries.Runner, refs ...[]sayRef) *refLookup {
	var ids []string
	for _, rs := range refs {
		for _, x := range rs {
			if !slices.Contains(ids, x.id) {
				ids = append(ids, x.id)
			}
		}
	}
	l := &refLookup{here: map[string]bool{}}
	if len(ids) == 0 {
		return l
	}
	held, err := r.RefsHeldHere(ids)
	if err != nil {
		held = map[string]bool{} // not readable here: the sources may still hold them
	}
	var missing []string
	for _, id := range ids {
		if held[id] || keptHere(cfg, id) {
			l.here[id] = true
			continue
		}
		missing = append(missing, id)
	}
	if len(missing) == 0 || len(cfg.Raw.Federation.Sources) == 0 {
		return l
	}
	l.sources = make(chan sourceRefs, 1)
	go func() {
		h, err := r.RefsInSources(ctx, missing)
		l.sources <- sourceRefs{h, err}
	}()
	return l
}

// wait waits for the sources, when they are read; warnings may be asked after it.
func (l *refLookup) wait() {
	if l.sources == nil {
		return
	}
	s := <-l.sources
	l.sources = nil
	l.srcErr = s.err
	for id, ok := range s.held {
		if ok {
			l.here[id] = true
		}
	}
}

// warnings are the lines, one per ref of one claim, for the refs nothing holds. wait must have returned.
func (l *refLookup) warnings(refs []sayRef) []string {
	var out []string
	for _, x := range refs {
		if l.here[x.id] {
			continue
		}
		where := "in this repository's registries or its federation sources"
		if l.srcErr != nil {
			where = fmt.Sprintf("in this repository's registries, and the federation sources could not be read (%v)", l.srcErr)
		}
		out = append(out, fmt.Sprintf("field %s: %s names no claim, record or file %s; the claim is signed as given — if the id was typed, copy the whole id from ask",
			x.field, x.id, where))
	}
	return out
}
