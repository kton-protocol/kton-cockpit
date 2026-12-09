package binaries

import (
	"context"
	"sync/atomic"

	nregistry "kton.dev/nekton/registry"
	pregistry "kton.dev/plankton/registry"
)

// A ref a say signs names something by id (SPEC §8): a claim, a record, or the bytes of a file. Whether
// anything the say can see holds that id is answered here, by the kernels' own lookups (Claim,
// DeferredClaim, About; Foton, Producer, Uses) over registries opened read-only. Nothing is decided on
// the answer: say signs the claim either way and names the ref it could not find.
//
// The kernels have no lookup of an id across stores short of opening them, so the cost is the opens:
// the own registries first (the claim registry a say opened anyway to keep its files; the plankton
// registry held for the process), and the federation sources only for an id the own registries do not
// hold (RefsInSources).

// RefSourceReads counts the reads of the federation sources RefsInSources made, so a test can hold that a
// say whose refs the own registries hold reads no source.
var RefSourceReads atomic.Int64

// holdsRef says whether one claim registry or one plankton registry holds id: a claim (resolved, or held
// waiting for its predecessor), something a claim is about, a record, or the hash of a file a record names
// as an input or an output. A nil registry holds nothing.
func holdsRef(n *nregistry.Registry, p *pregistry.Registry, id string) bool {
	if n != nil {
		if _, ok := n.Claim(id); ok {
			return true
		}
		if _, _, ok := n.DeferredClaim(id); ok {
			return true
		}
		if len(n.About(id)) > 0 {
			return true
		}
	}
	if p != nil {
		if _, ok := p.Foton(id); ok {
			return true
		}
		if len(p.Producer(id)) > 0 || len(p.Uses(id)) > 0 {
			return true
		}
	}
	return false
}

// RefsHeldHere says which of ids (normalized: sha256: and 64 lower-case hex digits) this repository's own
// registries hold, as holdsRef counts it. The claim registry is the one the call holds (OwnClaims), the
// plankton registry the one held for the process until it moves. A registry that is not there holds
// nothing; one that cannot be opened is the error.
func (r *Runner) RefsHeldHere(ids []string) (map[string]bool, error) {
	out := map[string]bool{}
	if len(ids) == 0 {
		return out, nil
	}
	var n *nregistry.Registry
	if Exists(r.cfg.NektonDir) {
		reg, err := r.OwnClaims()
		if err != nil {
			return nil, err
		}
		n = reg
	}
	var p *pregistry.Registry
	if Exists(r.cfg.PlanktonDir) {
		reg, err := heldPlanktonSource(r.cfg.PlanktonDir)
		if err != nil {
			return nil, err
		}
		p = reg
	}
	for _, id := range ids {
		out[id] = holdsRef(n, p, id)
	}
	return out, nil
}

// RefsInSources says which of ids a federation source holds, as holdsRef counts it: the sources' claim
// registries opened once as the kernel's union, read-only and in place, and each source's plankton
// registry as held for the process. Only the sources are read (the own registries answer RefsHeldHere),
// and nothing when no source is configured. It reads only what the configuration and the source cache
// hold, never the Runner, so it runs beside a say's commit and push.
func (r *Runner) RefsInSources(ctx context.Context, ids []string) (map[string]bool, error) {
	out := map[string]bool{}
	if len(ids) == 0 || len(r.cfg.Raw.Federation.Sources) == 0 {
		return out, nil
	}
	RefSourceReads.Add(1)
	inputs, err := Inputs(ctx, r.cfg)
	if err != nil {
		return nil, err
	}
	unlock, err := readSources(r.cfg)
	if err != nil {
		return nil, err
	}
	defer unlock()
	var ndirs []string
	var pregs []*pregistry.Registry
	for _, in := range inputs[1:] { // inputs[0] is the own registries
		if Exists(in.NektonDir) {
			ndirs = append(ndirs, in.NektonDir)
		}
		if Exists(in.PlanktonDir) {
			p, err := heldPlanktonSource(in.PlanktonDir)
			if err != nil {
				return nil, err
			}
			pregs = append(pregs, p)
		}
	}
	var n *nregistry.Registry
	if len(ndirs) > 0 {
		if n, err = nregistry.OpenUnion(ndirs...); err != nil {
			return nil, err
		}
	}
	for _, id := range ids {
		held := holdsRef(n, nil, id)
		for _, p := range pregs {
			held = held || holdsRef(nil, p, id)
		}
		out[id] = held
	}
	return out, nil
}
