package recordermod

import (
	"context"
	"encoding/json"
	"path/filepath"
	"sort"
	"strings"

	"kton.dev/plankton/core"
	"kton.dev/plankton/registry"
)

// result is a file here that has the bytes a step recorded as its output, and that step: what was run and checked in
// in this folder, which no check-out brought.
type result struct {
	Path    string `json:"path"`
	Step    string `json:"step"`    // the backend's step (ST-n), or the version where the step is the record
	Version string `json:"version"` // the step's record
}

// resultsHere answers, for each path a step here wrote, the step whose bytes are here now. It reads the records from
// the feed, so only those a trusted key signed count, and none is read one by one. When several steps wrote the same
// bytes, the one whose inputs are here as it read them is taken (a rerun that gave the same result), else the last.
// brought are the paths to leave out.
func resultsHere(ctx context.Context, known *fotonsHere, root string, brought map[string]bool) []result {
	hashes := map[string]string{} // path -> the hash here, "" when it cannot be read
	here := func(path string) string {
		h, ok := hashes[path]
		if !ok && filepath.IsLocal(filepath.FromSlash(path)) {
			h, _ = fileHash(filepath.Join(root, filepath.FromSlash(path)))
			hashes[path] = h
		}
		return h
	}
	asRead := func(f *core.Foton) bool {
		for _, in := range f.Inputs {
			if h := here(in.Path); !strings.HasPrefix(in.Path, ".kton/") && (h == "" || !sameHash(h, in.Hash)) {
				return false
			}
		}
		return true
	}
	type found struct {
		id     string
		asRead bool
	}
	by := map[string]found{}
	for _, id := range known.all(ctx) {
		if p := publisherID(id); p != id && known.env[p] != nil {
			continue // rebuilt from a step whose own record is here too
		}
		var env core.Envelope
		if json.Unmarshal(known.env[id], &env) != nil {
			continue
		}
		f, _, err := registry.ParseFotonEnvelope(env)
		if err != nil || f == nil {
			continue
		}
		var paths []string
		for _, o := range f.Outputs {
			if o.Path == "" || brought[o.Path] || strings.HasPrefix(o.Path, ".kton/") {
				continue
			}
			if h := here(o.Path); h != "" && sameHash(h, o.Hash) {
				paths = append(paths, o.Path)
			}
		}
		if len(paths) == 0 {
			continue
		}
		ok := asRead(f)
		for _, p := range paths {
			if ok || !by[p].asRead {
				by[p] = found{id, ok}
			}
		}
	}
	steps := map[string]string{}
	out := []result{}
	for p, f := range by {
		if _, ok := steps[f.id]; !ok {
			steps[f.id] = f.id
			if r := currentResolver(); r != nil {
				if st, _, err := r.Step(ctx, root, f.id); err == nil && st != "" {
					steps[f.id] = st
				}
			}
		}
		out = append(out, result{Path: p, Step: steps[f.id], Version: f.id})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out
}
