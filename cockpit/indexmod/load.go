package indexmod

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/kton-protocol/kton-cockpit/cockpit"

	"kton.dev/plankton/core"

	"github.com/kton-protocol/kton-cockpit/internal/binaries"
	"github.com/kton-protocol/kton-cockpit/internal/config"
	"github.com/kton-protocol/kton-cockpit/internal/flock"
	"github.com/kton-protocol/kton-cockpit/internal/index/oxigraph"
)

// Loading derived RDF (ADR-017, SPEC §12.6): `cockpit load` puts a file's RDF into the index as a graph
// named by the file's hash, for this repository's queries. It is an operator command, not a verb: it
// signs nothing. The repository's load list (.kton/loaded.json, unsigned) names what it loaded, so the
// index loads it again after a rebuild, and a reader that has this repository as a federation source
// loads it too (section 6, loadsources.go).

// LoadRequest names the files to load: repository paths, or sha256:<hex> of bytes in the repository's
// content store (.kton/blobs). As is the media type to read them as; empty takes it from each file's
// extension.
type LoadRequest struct {
	Files []string `json:"files"`
	As    string   `json:"as,omitempty"`
	// Label names the loaded graphs for a query (rdfs:label on their description, ADR-018 section 4a).
	Label string `json:"label,omitempty"`
}

// LoadResult is what was loaded, in the order asked.
type LoadResult struct {
	Loaded []oxigraph.LoadedGraph `json:"loaded"`
}

// loadTypes are the media types a load reads, by the extension that names them.
var loadTypes = map[string]string{
	".ttl":    "text/turtle",
	".nt":     "application/n-triples",
	".rdf":    "application/rdf+xml",
	".owl":    "application/rdf+xml",
	".jsonld": "application/ld+json",
}

// checkLoadedBytes is what a load checks of a file's bytes before the engine reads them: a type a load
// reads, no XML entities, within index.derived.maxBytes. A query run checks every loaded file it reads
// again, at the run and at each reproduction, under the reader's own limits: a run made elsewhere may
// list bytes no load of this cockpit would take (kton-review L1 on #235).
func checkLoadedBytes(cfg *config.Config, b []byte, mt, name string) error {
	known := false
	for _, t := range loadTypes {
		known = known || t == mt
	}
	if !known {
		return refuse("derived.type", "SPEC §12.6", "%s: %q is not a type a load reads", name, mt)
	}
	// The entity check reads bytes as UTF-8: a file in another encoding (UTF-16 with its BOM) would pass it
	// unread, so it is refused here rather than left to the engine (kton-review on #235).
	// UTF-16 without a BOM, or UTF-32, of ASCII characters is valid UTF-8 with NULs between; XML never allows
	// U+0000, so a NUL byte refuses it (kton-review's nit on #235).
	if mt == "application/rdf+xml" && (!utf8.Valid(b) || bytes.IndexByte(b, 0) >= 0) {
		return refuse("derived.refused", "SPEC §12.6", "%s is not UTF-8 without NUL bytes; a load reads RDF/XML in UTF-8 only", name)
	}
	// A DTD's nested entities expand without bound while the engine parses (kton-review on ADR-017).
	if mt == "application/rdf+xml" && bytes.Contains(bytes.ToUpper(b), []byte("<!ENTITY")) {
		return refuse("derived.refused", "SPEC §12.6", "%s declares XML entities; a load does not read RDF/XML with a DTD", name)
	}
	if limit := cfg.Raw.Index.Derived.MaxBytesOrDefault(); int64(len(b)) > limit {
		return refuse("derived.refused", "SPEC §12.6", "%s is %d bytes, more than index.derived.maxBytes (%d)", name, len(b), limit)
	}
	return nil
}

// quadTypes carry graph names of their own, which would compete with the hash as the graph's name.
var quadTypes = map[string]bool{"application/n-quads": true, "application/trig": true}

func mediaTypeFor(as, name string) (string, error) {
	if as != "" {
		if quadTypes[as] {
			return "", refuse("derived.quads", "SPEC §12.6", "%s carries graph names of its own; a load names the graph by the file's hash", as)
		}
		for _, t := range loadTypes {
			if t == as {
				return as, nil
			}
		}
		return "", refuse("derived.type", "SPEC §12.6", "%q is not a type a load reads (text/turtle, application/n-triples, application/rdf+xml, application/ld+json)", as)
	}
	ext := strings.ToLower(filepath.Ext(name))
	if t, ok := loadTypes[ext]; ok {
		return t, nil
	}
	return "", refuse("derived.type", "SPEC §12.6", "%s: say what it is with --as; the extension %q names no type a load reads (.ttl, .nt, .rdf, .owl, .jsonld)", name, ext)
}

// loadIndex is the running index a load writes into, refused unless the configuration has one and
// lets loads into it.
func loadIndex(ctx context.Context, cfg *config.Config) (*oxigraph.Daemon, error) {
	if cfg.Raw.Index.Kind != "oxigraph" {
		return nil, refuse("index.not-configured", "SPEC §12.6", "a load goes into the index: set index.kind to oxigraph in cockpit.config.json")
	}
	if !cfg.Raw.Index.Derived.Enabled {
		return nil, refuse("derived.disabled", "SPEC §12.6", "loading is off: set index.derived.enabled in cockpit.config.json")
	}
	d, err := oxigraph.Ensure(ctx, cfg)
	if err != nil {
		return nil, refuse("index", "SPEC §12.6", "%v", err)
	}
	return d, nil
}

// Load reads each file, checks its bytes against its hash and the limits, and loads it into the
// index. Every file is read and checked before any is loaded.
func Load(ctx context.Context, c *cockpit.Cockpit, in LoadRequest) (*LoadResult, error) {
	cfg, err := c.Config(ctx)
	if err != nil {
		return nil, err
	}
	if len(in.Files) == 0 {
		return nil, refuse("argument", "SPEC §12.6", "load needs at least one file or sha256")
	}
	type file struct {
		ref, hex, mediaType string
		data                []byte
	}
	run := binaries.New(cfg)
	var files []file
	for _, ref := range in.Files {
		b, hex, err := loadBytes(cfg, ref)
		if err != nil {
			return nil, err
		}
		mt, err := mediaTypeFor(in.As, ref)
		if err != nil {
			return nil, err
		}
		// A file whose hash is a record id of the union would take that record's graph name; its graph may
		// not be in the index yet, so the registries are asked (kton-review L1 on #192).
		if _, err := run.EnvelopeFor(ctx, "sha256:"+hex); err == nil {
			return nil, refuse("derived.clash", "SPEC §12.6", "%s hashes to sha256:%s, the id of a record of this repository: a record's graph has that name", ref, hex)
		}
		if err := checkLoadedBytes(cfg, b, mt, ref); err != nil {
			return nil, err
		}
		files = append(files, file{ref, hex, mt, b})
	}
	// One large load can restart the machine's shared index under every lane that reads it
	// (qm-dev-provenance, 20.11.; agreed with cockpit-runtime): a load there is bounded, all its files
	// together, and the way out named.
	if oxigraph.SharedIndex(cfg) {
		var total int64
		for _, f := range files {
			total += int64(len(f.data))
		}
		if limit := cfg.Raw.Index.Derived.MaxBytesSharedOrDefault(); limit > 0 && total > limit {
			return nil, refuse("derived.shared-too-large", "SPEC §12.6", "%d bytes into the machine's shared index, more than index.derived.maxBytesShared (%d): "+
				"give this repository an index of its own (COCKPIT_INDEX_DIR and index.memory), or raise the limit", total, limit)
		}
	}
	d, err := loadIndex(ctx, cfg)
	if err != nil {
		return nil, err
	}
	unlock, err := lockLoads(cfg)
	if err != nil {
		return nil, refuse("io", "SPEC §12.6", "%v", err)
	}
	defer unlock()
	out := &LoadResult{Loaded: []oxigraph.LoadedGraph{}}
	root, _ := filepath.Abs(cfg.RepoRoot)
	for _, f := range files {
		// The graph's name is the hash of exactly these bytes, the ones sent to the engine.
		g, err := d.LoadGraph(ctx, cfg, f.hex, f.data, f.mediaType, f.ref, describe(ctx, run, f.hex, in.Label))
		if errors.Is(err, oxigraph.ErrClash) {
			return nil, refuse("derived.clash", "SPEC §12.6", "%s: %v", f.ref, err)
		} else if errors.Is(err, oxigraph.ErrLoadRefused) {
			return nil, refuse("derived.refused", "SPEC §12.6", "%s: %v", f.ref, err)
		} else if err != nil {
			return nil, refuse("index", "SPEC §12.6", "%s: %v", f.ref, err)
		}
		out.Loaded = append(out.Loaded, *g)
		// Remembered by the repository, unsigned, so the index loads it again after a rebuild (ADR-017,
		// section 9), and a reader of this repository as a source loads it as well (section 6). A path is
		// kept relative to the repository: a reader finds it in its copy.
		from := f.ref
		if !strings.HasPrefix(from, "sha256:") && filepath.IsAbs(from) {
			if rel, err := filepath.Rel(root, filepath.Clean(from)); err == nil && !strings.HasPrefix(rel, "..") {
				from = filepath.ToSlash(rel)
			}
		}
		if err := rememberLoad(cfg, loadEntry{Hash: g.Hash, From: from, MediaType: f.mediaType, Label: in.Label}); err != nil {
			return nil, refuse("io", "SPEC §12.6", "%v", err)
		}
	}
	if err := persistLoadList(ctx, cfg, "load: "+strings.Join(in.Files, " ")); err != nil {
		return nil, err
	}
	return out, nil
}

// persistLoadList shares the load list the way every write of the repository is shared (ADR-008): a commit
// and a push in git mode, nothing in local mode.
func persistLoadList(ctx context.Context, cfg *config.Config, message string) error {
	if _, err := cockpit.Persist(ctx, cfg, []string{config.Rel(loadListName)}, message); err != nil {
		return refuse("io", "SPEC §12.6", "sharing the load list: %v", err)
	}
	return nil
}

// loadEntry is one line of the checkout's load list.
type loadEntry struct {
	Hash      string `json:"hash"`
	From      string `json:"from"`
	MediaType string `json:"mediaType"`
	Label     string `json:"label,omitempty"`
}

type fileMark struct {
	Size    int64 `json:"size"`
	ModTime int64 `json:"modTime"` // Unix nanoseconds
}

// markOf is the size and modification time of the file a load-list entry names; nil for a file in
// the content store (its name is its hash, so it cannot change) or one that cannot be read.
func markOf(cfg *config.Config, from string) *fileMark {
	if strings.HasPrefix(from, "sha256:") {
		return nil
	}
	p := from
	if !filepath.IsAbs(p) {
		p = filepath.Join(cfg.RepoRoot, from)
	}
	st, err := os.Stat(p)
	if err != nil {
		return nil
	}
	return &fileMark{st.Size(), st.ModTime().UnixNano()}
}

// describe is how a loaded file's graph is found (ADR-018, section 4a): the output paths the steps
// that produced it record for it, and the label the load gave it. A file no step produced has none.
// Only steps a key of the trust tiers signed name a path: an untrusted step writing the same bytes
// elsewhere would otherwise name this repository's graph (kton-review F1 on #208).
func describe(ctx context.Context, run *binaries.Runner, hex, label string) oxigraph.Description {
	desc := oxigraph.Description{Label: label}
	prod, err := run.Producer(ctx, "sha256:"+hex)
	if err != nil {
		return desc
	}
	seen := map[string]bool{}
	for _, rec := range prod.Records {
		f, err := run.FotonByID(ctx, rec.ID)
		if err != nil || f.SignerKeyID == "" {
			continue
		}
		for _, o := range f.Outputs {
			if strings.EqualFold(o.Hash, "sha256:"+hex) && o.Path != "" && !seen[o.Path] {
				seen[o.Path] = true
				desc.Paths = append(desc.Paths, o.Path)
			}
		}
	}
	sort.Strings(desc.Paths)
	return desc
}

// loadListName is the repository's load list, under .kton/: shared with the repository, unsigned (ADR-017,
// sections 6 and 9; ADR-016's one exception to "what the cockpit keeps of a checkout stays in .kton/local").
const loadListName = "loaded.json"

func loadListPath(cfg *config.Config) string { return filepath.Join(cfg.KtonDir, loadListName) }

// oldLoadListPath is where the load list was kept before it was shared (v0.5.21 and earlier): read while
// there is no shared one, and removed when the shared one is written.
func oldLoadListPath(cfg *config.Config) string { return filepath.Join(cfg.LocalDir, loadListName) }

func readLoadList(cfg *config.Config) ([]loadEntry, error) {
	l, err := readLoadListAt(loadListPath(cfg))
	if errors.Is(err, os.ErrNotExist) {
		l, err = readLoadListAt(oldLoadListPath(cfg))
	}
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	return l, err
}

// readLoadListAt reads a load list; an error wrapping os.ErrNotExist when there is none.
func readLoadListAt(path string) ([]loadEntry, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var l struct {
		Loaded []loadEntry `json:"loaded"`
	}
	if err := json.Unmarshal(b, &l); err != nil {
		return nil, fmt.Errorf("%s: %v", path, err)
	}
	return l.Loaded, nil
}

func writeLoadList(cfg *config.Config, l []loadEntry) error {
	b, err := json.MarshalIndent(struct {
		Loaded []loadEntry `json:"loaded"`
	}{l}, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(cfg.KtonDir, 0o755); err != nil {
		return err
	}
	tmp := loadListPath(cfg) + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, loadListPath(cfg)); err != nil {
		return err
	}
	if err := os.Remove(oldLoadListPath(cfg)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// Marks of files whose bytes did not hash to what was loaded: the file as it was then. While it is still
// that size and that modification time, it is not read and hashed again before every query (kton-review N1
// on #192). The checkout's own, by catalogue and hash, in .kton/local/loaded-marks.json.
func marksPath(cfg *config.Config) string { return filepath.Join(cfg.LocalDir, "loaded-marks.json") }

func markKey(source, hash string) string { return source + " " + hash }

func readMarks(cfg *config.Config) map[string]fileMark {
	m := map[string]fileMark{}
	if b, err := os.ReadFile(marksPath(cfg)); err == nil {
		_ = json.Unmarshal(b, &m) // unreadable marks only cost a hash each
	}
	return m
}

func writeMarks(cfg *config.Config, m map[string]fileMark) error {
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(cfg.LocalDir, 0o755); err != nil {
		return err
	}
	tmp := marksPath(cfg) + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, marksPath(cfg))
}

func rememberLoad(cfg *config.Config, e loadEntry) error {
	l, err := readLoadList(cfg)
	if err != nil {
		return err
	}
	for i := range l {
		if l[i].Hash == e.Hash {
			l[i] = e
			return writeLoadList(cfg, l)
		}
	}
	return writeLoadList(cfg, append(l, e))
}

func forgetLoad(cfg *config.Config, hash string) error {
	l, err := readLoadList(cfg)
	if err != nil {
		return err
	}
	kept := l[:0]
	for _, e := range l {
		if e.Hash != hash {
			kept = append(kept, e)
		}
	}
	return writeLoadList(cfg, kept)
}

// lockLoads serialises what writes this repository's loads: a load, a drop, and a reload after a
// rebuild, across processes (kton-review on ADR-017).
func lockLoads(cfg *config.Config) (func(), error) {
	return flock.Lock(flock.InCheckout(cfg.RepoRoot, "load"))
}

// reloadMissing loads again what the load lists name and the index's catalogues lack: the repository's own
// after a rebuild, a schema change or a cleared cache, and its federation sources' (ADR-017, sections 6 and
// 9). Each file is read again and checked against its hash; one that is gone or changed is not loaded and is
// counted.
func reloadMissing(ctx context.Context, cfg *config.Config, d *oxigraph.Daemon) (missing int, err error) {
	// Read under the lock: the marks are written back when an entry is (un)marked, and a load running
	// meanwhile adds its entry under the same lock (kton-review L1 on #211).
	unlock, err := lockLoads(cfg)
	if err != nil {
		return 0, err
	}
	defer unlock()
	sets, err := allLoads(ctx, cfg)
	if err != nil {
		return 0, err
	}
	marks := readMarks(cfg)
	marked := false
	held := map[string]bool{} // graphs an earlier catalogue of the repository lists: each graph in one only
	for _, set := range sets {
		c := oxigraph.Catalogue{Root: cfg.RepoRoot, Source: set.source}
		have, err := d.LoadedIn(ctx, c)
		if err != nil {
			return 0, err
		}
		in := map[string]bool{}
		for _, g := range have {
			in[g.Hash] = true
		}
		before := maps.Clone(held)
		listed := map[string]bool{}
		for _, e := range set.entries {
			listed[e.Hash] = true
			if before[e.Hash] {
				continue
			}
			if in[e.Hash] {
				held[e.Hash] = true
				continue
			}
			key := markKey(set.source, e.Hash)
			if m, ok := marks[key]; ok {
				if now := e.mark(); now != nil && *now == m {
					missing++ // still the file whose bytes did not match: not read again
					continue
				}
			}
			b, hex, err := e.read()
			if err == nil && "sha256:"+hex != e.Hash {
				if now := e.mark(); now != nil {
					marks[key], marked = *now, true
				}
			}
			if err != nil || "sha256:"+hex != e.Hash {
				missing++
				continue
			}
			if _, ok := marks[key]; ok {
				delete(marks, key)
				marked = true
			}
			if set.source != "" {
				// A source's file is checked as a load of this repository checks its own: under this
				// repository's limits, and never under a record's name (ADR-017, section 6).
				if err := checkLoadedBytes(cfg, b, e.MediaType, e.Hash); err != nil {
					missing++
					continue
				}
				if _, err := binaries.New(cfg).EnvelopeFor(ctx, e.Hash); err == nil {
					missing++
					continue
				}
			}
			if _, err := d.LoadGraphIn(ctx, cfg, c, hex, b, e.MediaType, e.From, describe(ctx, binaries.New(cfg), hex, e.Label)); err != nil {
				missing++
				continue
			}
			held[e.Hash] = true
		}
		// What a source no longer lists, or an earlier catalogue of the repository holds, leaves the source's
		// catalogue (section 6): a source's --drop reaches its readers, and no graph is described twice.
		if set.source != "" {
			for _, g := range have {
				if listed[g.Hash] && !before[g.Hash] {
					continue
				}
				if _, err := d.DropLoadedIn(ctx, c, strings.TrimPrefix(g.Hash, "sha256:")); err != nil {
					return missing, err
				}
			}
		}
	}
	// Catalogues of sources no longer configured, or whose loads no longer come along, are dropped.
	cats, err := d.SourceCatalogues(ctx, cfg.RepoRoot)
	if err != nil {
		return missing, err
	}
	for _, c := range cats {
		if !sourceLoadsOn(cfg, c.Source) {
			if err := d.DropCatalogue(ctx, c); err != nil {
				return missing, err
			}
		}
	}
	if marked {
		if err := writeMarks(cfg, marks); err != nil {
			return missing, err
		}
	}
	return missing, nil
}

// LoadList is what is loaded for this repository, its own loads and its sources', and what a load list
// names that could not be loaded.
type LoadList struct {
	Loaded  []oxigraph.LoadedGraph `json:"loaded"`
	Missing []LoadMissing          `json:"missing"`
}

// LoadMissing is a hash on a load list the index does not hold for this repository, and why.
type LoadMissing struct {
	Hash string `json:"hash"`
	From string `json:"from"`
	Why  string `json:"why"`
	// Source is the federation source whose load list names it, "" for this repository's own.
	Source string `json:"source,omitempty"`
}

// LoadedGraphs lists what was loaded for this repository, after loading again what the load lists name
// and the index lacks.
func LoadedGraphs(ctx context.Context, c *cockpit.Cockpit) (*LoadList, error) {
	cfg, err := c.Config(ctx)
	if err != nil {
		return nil, err
	}
	d, err := loadIndex(ctx, cfg)
	if err != nil {
		return nil, err
	}
	if _, err := reloadMissing(ctx, cfg, d); err != nil {
		return nil, refuse("index", "SPEC §12.6", "%v", err)
	}
	out := &LoadList{Loaded: []oxigraph.LoadedGraph{}, Missing: []LoadMissing{}}
	have := map[string]bool{}
	for _, cat := range oxigraph.Catalogues(cfg) {
		l, err := d.LoadedIn(ctx, cat)
		if err != nil {
			return nil, refuse("index", "SPEC §12.6", "%v", err)
		}
		for _, g := range l {
			have[g.Hash] = true
		}
		out.Loaded = append(out.Loaded, l...)
	}
	sets, err := allLoads(ctx, cfg)
	if err != nil {
		return nil, refuse("io", "SPEC §12.6", "%v", err)
	}
	for _, set := range sets {
		for _, e := range set.entries {
			if have[e.Hash] {
				continue
			}
			why := "it could not be read as " + e.MediaType
			if _, hex, err := e.read(); err != nil {
				why = err.Error()
			} else if "sha256:"+hex != e.Hash {
				why = "its bytes changed (now sha256:" + hex + ")"
			}
			out.Missing = append(out.Missing, LoadMissing{Hash: e.Hash, From: e.From, Why: why, Source: set.source})
		}
	}
	return out, nil
}

// DropLoaded takes a graph this repository loaded out of its queries, and off its load list: its readers drop
// it at their next query. A source's graph is dropped by the source, or by "loads": false on its entry.
func DropLoaded(ctx context.Context, c *cockpit.Cockpit, ref string) error {
	cfg, err := c.Config(ctx)
	if err != nil {
		return err
	}
	h, ok := core.NormalizeContentHash(ref)
	if !ok {
		return refuse("argument", "SPEC §12.6", "drop takes the sha256 of a loaded file, not %q", ref)
	}
	d, err := loadIndex(ctx, cfg)
	if err != nil {
		return err
	}
	unlock, err := lockLoads(cfg)
	if err != nil {
		return refuse("io", "SPEC §12.6", "%v", err)
	}
	defer unlock()
	listed, err := readLoadList(cfg)
	if err != nil {
		return refuse("io", "SPEC §12.6", "%v", err)
	}
	onList := false
	for _, e := range listed {
		onList = onList || e.Hash == h
	}
	had, err := d.DropLoaded(ctx, cfg.RepoRoot, strings.TrimPrefix(h, "sha256:"))
	if err != nil {
		return refuse("index", "SPEC §12.6", "%v", err)
	}
	if !had && !onList {
		return refuse("argument", "SPEC §12.6", "%s is not loaded for this repository", h)
	}
	if err := forgetLoad(cfg, h); err != nil {
		return refuse("io", "SPEC §12.6", "%v", err)
	}
	return persistLoadList(ctx, cfg, "load --drop "+h)
}

// loadBytes reads a load's file: a path inside the repository, or a hash in its content store. It
// refuses what leaves the repository, a signing key, a file past index.derived.maxBytes, and a hash
// the store does not hold.
func loadBytes(cfg *config.Config, ref string) ([]byte, string, error) {
	limit := cfg.Raw.Index.Derived.MaxBytesOrDefault()
	var path string
	if h, ok := core.NormalizeContentHash(ref); ok && strings.HasPrefix(ref, "sha256:") {
		hex := strings.TrimPrefix(h, "sha256:")
		path = filepath.Join(cfg.BlobsDir, hex[:2], hex)
		if _, err := os.Stat(path); err != nil {
			return nil, "", refuse("derived.missing", "SPEC §12.6", "%s is not in this repository's content store (%s)", h, config.Rel("blobs"))
		}
		// A blob is judged where it leads, as a path is: a link in the content store may point anywhere
		// (kton-review F1 on #413; a source's blob is read the same way, sourceBytes).
		root, err := filepath.Abs(cfg.RepoRoot)
		if err != nil {
			return nil, "", err
		}
		if real, err := filepath.EvalSymlinks(root); err == nil {
			root = real
		}
		if real, err := filepath.EvalSymlinks(path); err == nil {
			path = real
		}
		if rel, err := filepath.Rel(root, path); err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return nil, "", refuse("path.denied", "SPEC §12.6", "%s leads outside this repository", h)
		}
	} else {
		root, err := filepath.Abs(cfg.RepoRoot)
		if err != nil {
			return nil, "", err
		}
		path = filepath.Clean(filepath.Join(root, ref))
		if filepath.IsAbs(ref) {
			path = filepath.Clean(ref)
		}
		// Checked where the path leads, not as written: a symlink inside the repository may point
		// anywhere (kton-review L2 on #192).
		if real, err := filepath.EvalSymlinks(root); err == nil {
			root = real
		}
		if real, err := filepath.EvalSymlinks(path); err == nil {
			path = real
		}
		if rel, err := filepath.Rel(root, path); err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return nil, "", refuse("path.denied", "SPEC §12.6", "%s is outside this repository", ref)
		}
		if strings.HasSuffix(path, ".key") || strings.Contains(filepath.ToSlash(path)+"/", "/.kton/local/") {
			return nil, "", refuse("path.denied", "SPEC §12.6", "%s is not a file a load reads", ref)
		}
	}
	st, err := os.Stat(path)
	if err != nil {
		return nil, "", refuse("derived.missing", "SPEC §12.6", "%s: %v", ref, err)
	}
	if st.Size() > limit {
		return nil, "", refuse("derived.too-large", "SPEC §12.6", "%s is %d bytes, more than index.derived.maxBytes (%d)", ref, st.Size(), limit)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, "", refuse("derived.missing", "SPEC §12.6", "%s: %v", ref, err)
	}
	hex := strings.TrimPrefix(core.HashBytes(b), "sha256:")
	if strings.HasPrefix(ref, "sha256:") && "sha256:"+hex != strings.ToLower(ref) {
		return nil, "", refuse("derived.mismatch", "SPEC §12.6", "the store's bytes for %s hash to sha256:%s", ref, hex)
	}
	return b, hex, nil
}
