package recordermod

import (
	"context"
	"encoding/json"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"kton.dev/plankton/core"
	"kton.dev/plankton/registry"
)

// result is a file here that has the bytes a step recorded as its output, and that step: what was run and checked in
// in this folder, which no check-out brought.
type result struct {
	Path    string `json:"path"`
	Step    string `json:"step"`    // the backend's step (ST-n), or the version where the step is the record
	Version string `json:"version"` // the step's record

	foton *cockpit.Foton // the record as the feed gave it (feedFoton), its paths from the checkout
}

// corpusName is how the core names the file a publish keeps its based-on in (cockpit/foton.go).
var corpusName = regexp.MustCompile(`(^|/)corpus/[^/]+-[0-9]+\.json$`)

// feedFoton is the foton in a feed's envelope: its command and files. Reading it from the registry again by its id
// takes longer the more records there are, so a loop over every step would grow with their square. It has no
// locators, signer or based-on ids; fotonOf has.
func feedFoton(id string, envelope json.RawMessage) *cockpit.Foton {
	var env core.Envelope
	if json.Unmarshal(envelope, &env) != nil {
		return nil
	}
	f, _, err := registry.ParseFotonEnvelope(env)
	if err != nil || f == nil {
		return nil
	}
	out := &cockpit.Foton{ID: id, Kind: f.Protocol.Kind}
	out.Cmd, _ = f.Protocol.Descriptor["cmd"].(string)
	for _, in := range f.Inputs {
		out.Files = append(out.Files, cockpit.FotonFile{Path: in.Path, Role: cockpit.RoleIn, Hash: in.Hash})
		if out.CorpusFile == "" && corpusName.MatchString(in.Path) {
			out.CorpusFile = in.Path
		}
	}
	for _, o := range f.Outputs {
		out.Files = append(out.Files, cockpit.FotonFile{Path: o.Path, Role: cockpit.RoleOut, Hash: o.Hash})
	}
	return out
}

// fromFeed is the foton of a record the feed listed, read once; nil when it holds none.
func (k *fotonsHere) fromFeed(id string) *cockpit.Foton {
	f, ok := k.fed[id]
	if !ok {
		if k.fed == nil {
			k.fed = map[string]*cockpit.Foton{}
		}
		f = feedFoton(id, k.env[id])
		k.fed[id] = f
	}
	return f
}

// makers is every foton the feed listed by the hash of each file it wrote, the first one listed.
func (k *fotonsHere) makers(ctx context.Context) map[string]*cockpit.Foton {
	out := map[string]*cockpit.Foton{}
	for _, id := range k.all(ctx) {
		f := k.fromFeed(id)
		if f == nil {
			continue
		}
		for _, x := range f.Files {
			if h := strings.TrimPrefix(x.Hash, "sha256:"); x.Role == cockpit.RoleOut && out[h] == nil {
				out[h] = f
			}
		}
	}
	return out
}

// under is the foton with its paths from the checkout, for work that ran in folder; the same one for "".
func under(f *cockpit.Foton, folder string) *cockpit.Foton {
	if folder == "" {
		return f
	}
	g := *f
	g.Files = make([]cockpit.FotonFile, len(f.Files))
	for i, x := range f.Files {
		x.Path = path.Join(folder, x.Path)
		g.Files[i] = x
	}
	if f.CorpusFile != "" {
		g.CorpusFile = path.Join(folder, f.CorpusFile)
	}
	return &g
}

// resultsHere answers, for each path a step here wrote, the step whose bytes are here now. It reads the records from
// the feed, so only those a trusted key signed count, and none is read one by one. When several steps wrote the same
// bytes, the one whose inputs are here as it read them is taken (a rerun that gave the same result), else the last.
// brought are the paths to leave out. A step checked in here that ran in a folder below is looked for there too.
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
	asRead := func(f *cockpit.Foton) bool {
		for _, in := range f.Files {
			if in.Role != cockpit.RoleIn || strings.HasPrefix(in.Path, ".kton/") || isCorpus(f, in.Path) {
				continue
			}
			if h := here(in.Path); h == "" || !sameHash(h, in.Hash) {
				return false
			}
		}
		return true
	}
	type found struct {
		foton  *cockpit.Foton
		asRead bool
	}
	by := map[string]found{}
	ranIn := openCheckInState(root).Folders
	consider := func(f *cockpit.Foton) {
		var paths []string
		for _, o := range f.Files {
			if o.Role != cockpit.RoleOut || o.Path == "" || brought[o.Path] || strings.HasPrefix(o.Path, ".kton/") {
				continue
			}
			if h := here(o.Path); h != "" && sameHash(h, o.Hash) {
				paths = append(paths, o.Path)
			}
		}
		if len(paths) == 0 {
			return
		}
		ok := asRead(f)
		for _, p := range paths {
			if ok || !by[p].asRead {
				by[p] = found{f, ok}
			}
		}
	}
	for _, id := range known.all(ctx) {
		if p := publisherID(id); p != id && known.env[p] != nil {
			continue // rebuilt from a step whose own record is here too
		}
		fed := known.fromFeed(id)
		if fed == nil {
			continue
		}
		for _, folder := range append([]string{""}, ranIn[id]...) {
			consider(under(fed, folder))
		}
	}
	steps := map[string]string{}
	out := []result{}
	for p, f := range by {
		id := f.foton.ID
		if _, ok := steps[id]; !ok {
			steps[id] = id
			if r := currentResolver(); r != nil {
				if st, _, err := r.Step(ctx, root, id); err == nil && st != "" {
					steps[id] = st
				}
			}
		}
		out = append(out, result{Path: p, Step: steps[id], Version: id, foton: f.foton})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out
}
