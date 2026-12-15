package cockpit

// records.go is the core's copy of this checkout's records into another plankton store (ADR-034, MH 15.12.: only the
// core touches kernel stores): the records through the plankton kernel's union, never by copying files, with their
// material, and the blobs a record names whose bytes exist only as blobs. The module mainline calls it on the
// plankton branch's store it extracted.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"

	"kton.dev/plankton/core"
	"kton.dev/plankton/foton"
	"kton.dev/plankton/registry"

	"github.com/kton-protocol/kton-cockpit/internal/binaries"
	"github.com/kton-protocol/kton-cockpit/internal/config"
)

// RecordView is one record of this checkout's store as CopyRecords shows it to a caller's hold: its foton id, its
// envelope's payload (base64, as signed) and its material (each the scheme's artifact, base64).
type RecordView struct {
	ID       string
	Payload  string
	Material []string
}

// RecordCopy is what CopyRecords did.
type RecordCopy struct {
	// Added counts the records the destination lacked (the record, a signature over the same payload, or
	// material) and now holds. A twin whose payload differs is not added and not counted: the first there wins.
	Added int
	// Held counts the records hold left out that the destination lacks.
	Held int
	// Blobs says blobs were copied, under .kton/blobs of the destination root.
	Blobs bool
	// Skipped names blobs a record names that were not copied: their bytes are not what their name says.
	Skipped []string
}

// CopyRecords unions this checkout's plankton records, with their material, into the plankton store under
// dstRoot (dstRoot/.kton/plankton) through the plankton kernel's union (Registry.Add, CarryMaterial), and copies
// into dstRoot/.kton/blobs the blobs of each record that carries no locator: the blobs it names, and the lists
// and view its manifest.json pins (CopyRecordBlobs). A record hold answers true for is left out. This checkout's
// store and blobs are only read.
func CopyRecords(ctx context.Context, cfg *config.Config, dstRoot string, hold func(RecordView) bool) (RecordCopy, error) {
	var out RecordCopy
	src, err := binaries.OpenPlanktonSource(cfg.PlanktonDir)
	if errors.Is(err, os.ErrNotExist) {
		return out, nil // no store here: nothing to copy
	}
	if err != nil {
		return out, fmt.Errorf("reading this checkout's store: %w", err)
	}
	// The destination's store, written by the kernel. Its numbering is the destination's own.
	dst, err := registry.Open(filepath.Join(dstRoot, filepath.FromSlash(config.Rel("plankton"))))
	if err != nil {
		return out, fmt.Errorf("opening the store in %s: %w", dstRoot, err)
	}
	_, statErr := os.Stat(cfg.BlobsDir) // read only: never made here
	ownBlobs := statErr == nil
	for _, r := range src.Records(0) {
		if err := ctx.Err(); err != nil {
			return out, err
		}
		id := r.FotonID
		if hold != nil {
			view := RecordView{ID: id, Payload: r.Envelope.Payload}
			for _, m := range src.Material(id) {
				view.Material = append(view.Material, m.Material)
			}
			if hold(view) {
				if lacks(dst, id, r.Envelope, src) {
					out.Held++
				}
				continue
			}
		}
		before, had := dst.Envelope(id)
		got, isNew, err := dst.Add(r.Envelope)
		if err != nil {
			if errors.Is(err, registry.ErrPersist) {
				return out, fmt.Errorf("adding %s: %w", id, err)
			}
			continue // a record the kernel refuses is not this checkout's to copy
		}
		carried, err := dst.CarryMaterial(src, got)
		if err != nil {
			return out, fmt.Errorf("carrying the material of %s: %w", got, err)
		}
		after, _ := dst.Envelope(got)
		if isNew || carried > 0 || !had || core.EnvelopeKey(before) != core.EnvelopeKey(after) {
			out.Added++
		}
		if ownBlobs {
			if f, ok := src.Foton(got); ok && blobOnly(f, src.Material(got)) {
				added, skipped, err := CopyRecordBlobs(cfg.BlobsDir, dstRoot, f)
				if err != nil {
					return out, fmt.Errorf("the blobs of %s: %w", got, err)
				}
				out.Skipped = append(out.Skipped, skipped...)
				out.Blobs = out.Blobs || added
			}
		}
	}
	return out, nil
}

// lacks says whether the plankton branch's store lacks what this checkout holds of id, without writing: the record,
// or a signature over the same payload. A twin whose payload differs does not count: the first on the branch wins.
func lacks(dst *registry.Registry, id string, env core.Envelope, src *registry.Registry) bool {
	have, ok := dst.Envelope(id)
	if !ok {
		return true
	}
	if have.PayloadType != env.PayloadType || have.Payload != env.Payload {
		return false
	}
	sigs := map[string]bool{}
	for _, s := range have.Signatures {
		sigs[s.KeyID+"\x00"+s.Sig] = true
	}
	for _, s := range env.Signatures {
		if !sigs[s.KeyID+"\x00"+s.Sig] {
			return true
		}
	}
	held := map[registry.VerificationMaterial]bool{}
	for _, m := range dst.Material(id) {
		held[m] = true
	}
	for _, m := range src.Material(id) {
		if !held[m] {
			return true
		}
	}
	return false
}

// blobOnly says a foton carries no locator, in its payload or as locator material: its bytes exist, if anywhere,
// only as blobs (ADR-034 item 3).
func blobOnly(f *core.Foton, material []registry.VerificationMaterial) bool {
	for _, m := range material {
		if m.Scheme == foton.LocatorScheme {
			return false
		}
	}
	for _, refs := range [][]core.FileRef{f.Inputs, f.Outputs} {
		for _, r := range refs {
			if len(r.URI) > 0 {
				return false
			}
		}
	}
	return true
}

// pinnedLists is what a query run's or a reproduction's manifest.json pins in the content store (indexmod's
// QueryManifest): the record and claim lists of each registry it read, and its view. Its loaded files (loaded[].hash)
// are work files and are not followed, nor is any other hash in any other blob: a work file reaches the plankton
// branch only when published (ADR-034 items 3 and 4).
type pinnedLists struct {
	Registries []struct {
		Records string `json:"records"`
		Claims  string `json:"claims"`
	} `json:"registries"`
	View string `json:"view"`
}

// CopyRecordBlobs copies into dstRoot's blob store (dstRoot/.kton/blobs) the blobs f names and, from an input named manifest.json, the lists and
// the view it pins, as long as this checkout holds them. It says whether it copied any, and names the blobs it did
// not send because their bytes are not the bytes their name says (damage, or a file planted under a hash).
func CopyRecordBlobs(blobsDir, dstRoot string, f *core.Foton) (added bool, skipped []string, err error) {
	var named []string
	for _, refs := range [][]core.FileRef{f.Inputs, f.Outputs} {
		for _, r := range refs {
			named = append(named, r.Hash)
		}
	}
	put := func(hash string) ([]byte, error) {
		h := strings.TrimPrefix(strings.ToLower(hash), "sha256:")
		if len(h) != 64 {
			return nil, nil
		}
		b, err := os.ReadFile(filepath.Join(blobsDir, h[:2], h))
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		if core.HashBytes(b) != "sha256:"+h {
			skipped = append(skipped, "sha256:"+h) // not the bytes the name says: never sent
			return nil, nil
		}
		to := filepath.Join(dstRoot, filepath.FromSlash(config.Rel("blobs")), h[:2], h)
		if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
			return nil, err
		}
		if err := os.WriteFile(to, b, 0o644); err != nil {
			return nil, err
		}
		added = true
		return b, nil
	}
	for _, h := range named {
		if _, err := put(h); err != nil {
			return added, skipped, err
		}
	}
	for _, in := range f.Inputs {
		if path.Base(in.Path) != "manifest.json" {
			continue
		}
		b, err := put(in.Hash)
		if err != nil {
			return added, skipped, err
		}
		if b == nil {
			continue
		}
		var m pinnedLists
		if json.Unmarshal(b, &m) != nil {
			continue
		}
		pins := []string{m.View}
		for _, r := range m.Registries {
			pins = append(pins, r.Records, r.Claims)
		}
		for _, h := range pins {
			if _, err := put(h); err != nil {
				return added, skipped, err
			}
		}
	}
	return added, skipped, nil
}
