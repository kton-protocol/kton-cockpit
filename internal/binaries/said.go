package binaries

import (
	"errors"
	"fmt"

	nregistry "kton.dev/nekton/registry"
)

// OwnSaid asks this repository's own claim registry, the one say writes to, whether a statement was
// said before (SPEC §8.10, kton §7.5). It never reads a federation source: a source's claim with the
// same statement key is someone else's record of it, not this repository's, and a say repeats only
// what it wrote itself. The registry is opened for writing, once per call, and only the scopes asked
// about are loaded; AddClaims then writes through the same registry, so a say reads each scope file
// once (Runner.writeReg).
type OwnSaid struct{ r *Runner }

// OwnSaid returns the finder for this Runner's repository. The caller holds the claims lock from the
// first question until the claims are added, so what it finds is what the store holds when they are.
func (r *Runner) OwnSaid() *OwnSaid { return &OwnSaid{r: r} }

// Said is every claim in the scope with the statement key key, in position order: the kernel's
// Registry.Said, with the scope loaded first. Whose they are, and whether one is still in force, is the
// caller's check.
func (o *OwnSaid) Said(scope, key string) ([]nregistry.Record, error) {
	dir := o.r.cfg.NektonDir
	if !Exists(dir) {
		return nil, nil // nothing said here yet
	}
	if o.r.writeReg == nil {
		reg, err := nregistry.OpenForWrite(dir)
		if err != nil {
			return nil, fmt.Errorf("opening the nekton registry: %w", err)
		}
		o.r.writeReg = reg
	}
	if err := o.r.writeReg.LoadScope(scope); errors.Is(err, nregistry.ErrNeedsFullOpen) {
		// A record on disk without a position yet: only a whole open numbers it as it would be, as
		// AddClaims falls back to one.
		full, oerr := nregistry.Open(dir)
		if oerr != nil {
			return nil, fmt.Errorf("opening the nekton registry: %w", oerr)
		}
		o.r.writeReg = full
	} else if err != nil {
		return nil, fmt.Errorf("reading scope %q of the nekton registry: %w", scope, err)
	}
	return o.r.writeReg.Said(key), nil
}
