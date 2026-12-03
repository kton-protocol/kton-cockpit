package oxigraph

import (
	"crypto/ed25519"
	"sync/atomic"

	nclaim "kton.dev/nekton/claim"
	"kton.dev/nekton/nanopub"
	nregistry "kton.dev/nekton/registry"
	ntemplate "kton.dev/nekton/template"
	"kton.dev/plankton/rdf"
	pregistry "kton.dev/plankton/registry"
)

// keyjoin.go: what a newly trusted key costs a registry the index holds (MH 03.12., d43c83f7 (a)).
//
// A key the registry was not attributed under yet changes nothing the registry holds: its records, their own
// quads, its chain and what its kernel says of its claims are what the index has. What it lacks is the
// attribution of those records to the new key, which exists only for the records the key signed. So, when the
// new key is the only reason a registry would be read again from 0, apply reads from its cursor as for any
// move and adds, of the records before the cursor, only the attribution graphs of the keys added. A full read
// would write the same: the same attribution graphs, numbered as arrivals the same way (they are new to the
// registry either way), and the same attestation digests (attest.go), XORed into the rows instead of written
// again. The records' own quads, which a full read loads again unchanged, are not loaded at all.

// rereadOnNewKey reads a registry from 0 when a key is added, as before keyjoin.go, for a test that measures both.
var rereadOnNewKey bool

// rereads counts the registries apply read from 0 again past a cursor it had, for a test.
var rereads atomic.Int64

// keyJoinReads counts the registries apply brought up to a new key by attribution alone, for a test.
var keyJoinReads atomic.Int64

// addedAttributionPlankton projects, of recs, only the attribution under added. A record none of added signed is
// left out. What a read from the cursor projects of the same records is projected again: an attribution graph is
// written as a set, numbered as an arrival once, and counted in the digests once (attest.go).
func addedAttributionPlankton(r *pregistry.Registry, recs []pregistry.Record, added []ed25519.PublicKey) ([]projected, error) {
	var out []projected
	seen := map[string]bool{}
	for _, rec := range recs {
		if rec.FotonID == "" {
			continue
		}
		g := rdf.RecordGraph(rec.FotonID)
		if seen[g] {
			continue // the kernel attributes a foton from every signature the registry holds of it, once
		}
		seen[g] = true
		attr, err := rdf.Attribution(r, rec.FotonID, added)
		if err != nil {
			return nil, err
		}
		if len(attr) > 0 {
			out = append(out, projected{layer: "plankton", id: rec.FotonID, graph: g, attr: attr})
		}
	}
	return out, nil
}

// addedAttributionNekton is addedAttributionPlankton for claims, with the chain records of the claims it
// attributes: their scope files the attestation digests (attest.go). A claim's co-signatures are lines of their own
// in the registry's feed, so what added signed of one claim is the union over its lines. A claim the kernel will not
// project is left out, as projectNekton leaves it out.
func addedAttributionNekton(recs []nregistry.Record, added []ed25519.PublicKey) ([]projected, []chainRecord) {
	ctx := nanopub.NewRecordContext(ntemplate.Set{})
	var out []projected
	var signed []nregistry.Record
	at := map[string]int{} // claim graph -> its index in out
	for _, rec := range recs {
		_, payload, err := nclaim.ParseEnvelope(rec.Envelope)
		if err != nil {
			continue
		}
		id := nclaim.ClaimID(payload)
		g := nanopub.RecordBase(id)
		if _, err := nanopub.Record(ctx, rec.Envelope); err != nil {
			continue
		}
		attr, err := nanopub.Attribution(ctx, rec.Envelope, added)
		if err != nil || len(attr) == 0 {
			continue
		}
		if i, ok := at[g]; ok {
			for kid, a := range attr {
				if _, has := out[i].attr[kid]; !has {
					out[i].attr[kid] = a
				}
			}
			continue
		}
		at[g] = len(out)
		out = append(out, projected{layer: "nekton", id: id, graph: g, attr: attr})
		signed = append(signed, rec)
	}
	return out, chainRecords(signed)
}
