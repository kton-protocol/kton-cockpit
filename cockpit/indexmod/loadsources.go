package indexmod

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"kton.dev/plankton/core"

	"github.com/kton-protocol/kton-cockpit/cockpit/source"
	"github.com/kton-protocol/kton-cockpit/internal/binaries"
	"github.com/kton-protocol/kton-cockpit/internal/config"
)

// A federation source's loads come along (ADR-017, section 6): what a source repository loaded, as its load
// list (.kton/loaded.json) names it, is loaded into this repository's index too, in a catalogue of the
// source's, and its queries read it as they read their own loads. Each file is read from the source as it is
// here (a directory in place, a git source's clone as last pulled: never the network), checked against the
// hash the list names and under this repository's limits. Nothing about it is trusted: the graph's name is
// the hash of its bytes, and what produced it is said only by a foton this repository's tiers verify
// (section 3). A source whose entry says "loads": false brings none.

// loadSet is one load list: the repository's own (source ""), or a source's.
type loadSet struct {
	source  string
	entries []sourcedEntry
}

// sourcedEntry is an entry of a load list, with how its bytes are read and its file's mark.
type sourcedEntry struct {
	loadEntry
	source string                         // the federation source whose list names it, "" for the own
	read   func() ([]byte, string, error) // the bytes and the hex of their hash
	mark   func() *fileMark
}

// allLoads are the repository's own load list, then each source's whose loads come along, in the
// configuration's order. A source that has no load list, or no copy here yet, brings an empty one.
func allLoads(ctx context.Context, cfg *config.Config) ([]loadSet, error) {
	own, err := readLoadList(cfg)
	if err != nil {
		return nil, err
	}
	sets := []loadSet{{source: ""}}
	for _, e := range own {
		sets[0].entries = append(sets[0].entries, sourcedEntry{loadEntry: e,
			read: func() ([]byte, string, error) { return loadBytes(cfg, e.From) },
			mark: func() *fileMark { return markOf(cfg, e.From) }})
	}
	var srcs []source.Spec
	for _, s := range cfg.Raw.Federation.Sources {
		if source.LoadsOn(s) {
			srcs = append(srcs, s)
		}
	}
	if len(srcs) == 0 {
		return sets, nil
	}
	// A git source's clone is made on its first read; make it if it is not there yet.
	if trees, err := sourceTrees(cfg, srcs); err != nil {
		return nil, err
	} else if len(trees) < len(srcs) {
		if _, err := binaries.Inputs(ctx, cfg); err != nil {
			return nil, err
		}
	}
	// Read while no pull resets a clone (kton-review, follow-up on #328).
	unlock, err := binaries.ReadSources(cfg)
	if err != nil {
		return nil, err
	}
	defer unlock()
	trees, err := sourceTrees(cfg, srcs)
	if err != nil {
		return nil, err
	}
	for _, s := range srcs {
		set := loadSet{source: s.Name}
		dir := trees[s.Name]
		if dir != "" {
			l, err := readLoadListAt(filepath.Join(dir, config.Dir, loadListName))
			if err != nil && !errors.Is(err, os.ErrNotExist) {
				return nil, fmt.Errorf("source %s: %w", s.Name, err)
			}
			for _, e := range l {
				h, ok := core.NormalizeContentHash(e.Hash)
				if !ok {
					continue // not a hash: nothing to check its bytes against
				}
				e.Hash = h
				set.entries = append(set.entries, sourcedEntry{loadEntry: e, source: s.Name,
					read: func() ([]byte, string, error) { return sourceBytes(cfg, s.Name, dir, e.From) },
					mark: func() *fileMark { return markIn(dir, e.From) }})
			}
		}
		sets = append(sets, set)
	}
	return sets, nil
}

// sourceTrees are the directories the sources are read from as files, by name, for those that have one
// here.
func sourceTrees(cfg *config.Config, srcs []source.Spec) (map[string]string, error) {
	out := map[string]string{}
	for _, s := range srcs {
		k, ok := source.Lookup(s.Kind)
		t, can := k.(source.Treer)
		if !ok || !can {
			out[s.Name] = "" // a kind this build cannot read as files brings no loads
			continue
		}
		cache, err := binaries.SourceCache(cfg, s.Name)
		if err != nil {
			return nil, err
		}
		dir, err := t.Tree(s, cfg.RepoRoot, cache)
		if err != nil {
			return nil, fmt.Errorf("source %s: %w", s.Name, err)
		}
		if dir == "" {
			continue // no copy here yet
		}
		out[s.Name] = dir
	}
	return out, nil
}

// sourceLoadsOn says whether the source named is configured and its loads come along.
func sourceLoadsOn(cfg *config.Config, name string) bool {
	for _, s := range cfg.Raw.Federation.Sources {
		if s.Name == name {
			return source.LoadsOn(s)
		}
	}
	return false
}

// sourceBytes reads a file a source's load list names: a path inside the source's tree, or a hash in its
// shared content store (.kton/blobs). It refuses what leaves the tree, the tree's .kton/local/ and a signing
// key, and a file past this repository's index.derived.maxBytes.
func sourceBytes(cfg *config.Config, name, dir, ref string) ([]byte, string, error) {
	limit := cfg.Raw.Index.Derived.MaxBytesOrDefault()
	root, err := filepath.Abs(dir)
	if err != nil {
		return nil, "", err
	}
	if real, err := filepath.EvalSymlinks(root); err == nil {
		root = real
	}
	var path string
	if h, ok := core.NormalizeContentHash(ref); ok && strings.HasPrefix(ref, "sha256:") {
		hex := strings.TrimPrefix(h, "sha256:")
		path = filepath.Join(root, config.Dir, "blobs", hex[:2], hex)
	} else {
		if filepath.IsAbs(ref) {
			return nil, "", refuse("path.denied", "SPEC §12.6", "source %s: %s is not a path inside the source", name, ref)
		}
		path = filepath.Clean(filepath.Join(root, filepath.FromSlash(ref)))
	}
	// Judged where it leads, a blob as well as a path: a link in the source's tree or content store may point
	// anywhere on this machine (kton-review F1 on #413).
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real
	}
	if rel, err := filepath.Rel(root, path); err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return nil, "", refuse("path.denied", "SPEC §12.6", "source %s: %s is outside the source", name, ref)
	}
	if strings.HasSuffix(path, ".key") || strings.Contains(filepath.ToSlash(path)+"/", "/.kton/local/") {
		return nil, "", refuse("path.denied", "SPEC §12.6", "source %s: %s is not a file a load reads", name, ref)
	}
	st, err := os.Stat(path)
	if err != nil {
		return nil, "", refuse("derived.missing", "SPEC §12.6", "source %s: %s is not there", name, ref)
	}
	if st.Size() > limit {
		return nil, "", refuse("derived.too-large", "SPEC §12.6", "source %s: %s is %d bytes, more than index.derived.maxBytes (%d)", name, ref, st.Size(), limit)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, "", refuse("derived.missing", "SPEC §12.6", "source %s: %s: %v", name, ref, err)
	}
	return b, strings.TrimPrefix(core.HashBytes(b), "sha256:"), nil
}

// markIn is markOf for a file of a source's tree.
func markIn(dir, from string) *fileMark {
	if strings.HasPrefix(from, "sha256:") || filepath.IsAbs(from) {
		return nil
	}
	st, err := os.Stat(filepath.Join(dir, filepath.FromSlash(from)))
	if err != nil {
		return nil
	}
	return &fileMark{st.Size(), st.ModTime().UnixNano()}
}

// loadedEntries are the entries of every load list the repository's queries read, each hash once, its own
// list first (ADR-017, sections 5 and 6).
func loadedEntries(ctx context.Context, cfg *config.Config) ([]sourcedEntry, error) {
	sets, err := allLoads(ctx, cfg)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var out []sourcedEntry
	for _, set := range sets {
		for _, e := range set.entries {
			if !seen[e.Hash] {
				seen[e.Hash] = true
				out = append(out, e)
			}
		}
	}
	return out, nil
}

func entriesOf(l []sourcedEntry) []loadEntry {
	out := make([]loadEntry, len(l))
	for i, e := range l {
		out[i] = e.loadEntry
	}
	return out
}
