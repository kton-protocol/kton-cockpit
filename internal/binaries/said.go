package binaries

import (
	"errors"
	"fmt"

	nregistry "kton.dev/nekton/registry"
)

// OwnSaid asks this repository's own claim registry, the one say writes to, whether a statement was
// said before (SPEC §8.10, kton §7.5). It never reads a federation source: a source's claim with
// the same statement key is someone else's record of it, not this repository's, and a say repeats only
// what it wrote itself. The registry is opened for writing, as AddClaims opens it, and only the scopes
// asked about are loaded; it is opened once, on the first question, and held for the call.
type OwnSaid struct {
	dir string
	reg *nregistry.Registry
}

// OwnSaid returns the finder for this Runner's repository. The caller holds the claims lock, so what
// it finds is what the store holds when the claim is added.
func (r *Runner) OwnSaid() *OwnSaid { return &OwnSaid{dir: r.cfg.NektonDir} }

// By is the latest claim in the scope (by position) with the statement key key whose DSSE signature
// carries keyid: the kernel's Registry.SaidBy, with the scope loaded first. The keyid is the label
// the signature carries; whether the signature verifies under that key is the caller's check.
func (o *OwnSaid) By(scope, key, keyid string) (nregistry.Record, bool, error) {
	if !Exists(o.dir) {
		return nregistry.Record{}, false, nil // nothing said here yet
	}
	if o.reg == nil {
		reg, err := nregistry.OpenForWrite(o.dir)
		if err != nil {
			return nregistry.Record{}, false, fmt.Errorf("opening the nekton registry: %w", err)
		}
		o.reg = reg
	}
	if err := o.reg.LoadScope(scope); errors.Is(err, nregistry.ErrNeedsFullOpen) {
		// A record on disk without a position yet: only a whole open numbers it as it would be, as
		// AddClaims falls back to one.
		full, oerr := nregistry.Open(o.dir)
		if oerr != nil {
			return nregistry.Record{}, false, fmt.Errorf("opening the nekton registry: %w", oerr)
		}
		o.reg = full
	} else if err != nil {
		return nregistry.Record{}, false, fmt.Errorf("reading scope %q of the nekton registry: %w", scope, err)
	}
	rec, ok := o.reg.SaidBy(key, keyid)
	return rec, ok, nil
}
