// Package source is where federated records come from (cockpit.config.json `federation.sources`).
//
// The kernels know nothing about where a registry lives — a folder, a repository, a document
// store are all just places holding signed records. So "which other registries does this cockpit
// read together with its own" is the cockpit's to say, and HOW a kind of place is read is a source
// kind, registered the same way a repo backend is (ADR-008): the core ships `dir`, an extension
// brings its own (cockpit-improve brings `improve`).
//
// A source is read-only. Its records join the union this cockpit reads — ask, show, search — and
// nothing is ever written back. Trust is unchanged by it: every record still verifies against the
// configured tiers, which stay the ceiling; a source adds records, never signers.
package source

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"sync"
)

// Spec is one configured source: a name, a kind, and the kind's own fields.
type Spec struct {
	Name  string
	Kind  string
	Block json.RawMessage
}

// UnmarshalJSON keeps the whole object as the kind's block.
func (s *Spec) UnmarshalJSON(b []byte) error {
	var head struct {
		Name   string `json:"name"`
		Kind   string `json:"kind"`
		Remote string `json:"remote"`
	}
	if err := json.Unmarshal(b, &head); err != nil {
		return err
	}
	// A source naming a remote and no kind is a git source (ADR-027): {name, remote, branch}.
	if head.Kind == "" && head.Remote != "" {
		head.Kind = "git"
	}
	s.Name, s.Kind, s.Block = head.Name, head.Kind, append(json.RawMessage(nil), b...)
	return nil
}

// MarshalJSON writes the block back as it was.
func (s Spec) MarshalJSON() ([]byte, error) { return s.Block, nil }

// Decode reads the kind's fields.
func (s Spec) Decode(v any) error { return json.Unmarshal(s.Block, v) }

// Registry is a source's two registries as local directories, ready to be opened.
type Registry struct {
	PlanktonDir string
	NektonDir   string
}

// Kind reads one kind of place.
type Kind interface {
	// Validate checks the spec alone, at load.
	Validate(s Spec) error
	// Fetch makes the source's registries readable locally — one or more: a place may hold several
	// participants side by side (a site and the packages installed in it), each with its own
	// records, none copied into another. base is the repository root (for relative paths); cache is
	// a directory this source may keep a copy in between calls.
	Fetch(ctx context.Context, s Spec, base, cache string) ([]Registry, error)
}

// A ReadFetcher is a kind that can tell a Fetch that only reads its cache from one that writes it. FetchRead is
// Fetch when the cache already holds what Fetch would make (a clone, its branch, its numbering): it writes nothing
// there, and returns ErrNeedsWrite where Fetch would write. Several readers can then fetch at once under the
// sources' lock held shared, and only a first clone (or a branch not fetched yet) takes it exclusively. Optional:
// a kind without it is always fetched under the exclusive lock.
type ReadFetcher interface {
	FetchRead(ctx context.Context, s Spec, base, cache string) ([]Registry, error)
}

// ErrNeedsWrite is FetchRead's answer where Fetch would write the cache: fetch again under the exclusive lock.
var ErrNeedsWrite = errors.New("the source's cache needs a write")

// Puller is a kind whose local copy can be refreshed from where the source lives. It is optional:
// a kind read in place (dir) has nothing to refresh. was and now name the copy's revision before and
// after, in the kind's own terms; both are "" when it has no notion of one.
type Puller interface {
	Pull(ctx context.Context, s Spec, base, cache string) (was, now string, err error)
}

// Checkouter is a kind that can show the source as files — the participant's repository, not only its
// registries — at the revision it is at. Optional. `trust add` reads a peer's published keys and
// configuration through it. dir is "" when the source names a subdirectory that does not exist.
type Checkouter interface {
	Checkout(ctx context.Context, s Spec, base, cache string) (dir, revision string, err error)
}

var (
	mu    sync.RWMutex
	kinds = map[string]Kind{}
)

// Register makes a kind available. A second registration of the same name is a programming error.
func Register(name string, k Kind) {
	mu.Lock()
	defer mu.Unlock()
	if _, dup := kinds[name]; dup {
		panic("source kind registered twice: " + name)
	}
	kinds[name] = k
}

// Lookup finds a kind.
func Lookup(name string) (Kind, bool) {
	mu.RLock()
	defer mu.RUnlock()
	k, ok := kinds[name]
	return k, ok
}

// Kinds lists the registered kinds.
func Kinds() []string {
	mu.RLock()
	defer mu.RUnlock()
	return slices.Sorted(maps.Keys(kinds))
}

// Treer is a kind whose source can be read as files where it is now, with no fetch: a directory in place,
// a git source's clone at the revision it was last pulled to (dir is "" while there is no clone yet).
// Optional. A source's loaded files and its load list are read through it (ADR-017, section 6): a query
// never goes to the network.
type Treer interface {
	Tree(s Spec, base, cache string) (dir string, err error)
}

// LoadsOn says whether a source's loaded files come along with its records (ADR-017, section 6): on
// unless its entry says "loads": false.
func LoadsOn(s Spec) bool {
	var b struct {
		Loads *bool `json:"loads"`
	}
	if err := s.Decode(&b); err != nil || b.Loads == nil {
		return true
	}
	return *b.Loads
}

// Validate checks a list of specs: names present and unique, kinds known, each kind content.
func Validate(specs []Spec) error {
	seen := map[string]bool{}
	for i, s := range specs {
		if s.Name == "" {
			return fmt.Errorf("federation.sources[%d] has no name", i)
		}
		if seen[s.Name] {
			return fmt.Errorf("federation.sources: %q is named twice", s.Name)
		}
		seen[s.Name] = true
		k, ok := Lookup(s.Kind)
		if !ok {
			return fmt.Errorf("federation.sources %q: kind %q is not available in this build (available: %v)", s.Name, s.Kind, Kinds())
		}
		if err := k.Validate(s); err != nil {
			return fmt.Errorf("federation.sources %q: %w", s.Name, err)
		}
		var loads struct {
			Loads *bool `json:"loads"`
		}
		if err := s.Decode(&loads); err != nil {
			return fmt.Errorf("federation.sources %q: \"loads\" is true or false: %w", s.Name, err)
		}
	}
	return nil
}

// dir is a registry in a directory: `path` holding .kton/plankton and .kton/nekton, the layout every
// cockpit repository has (ADR-016).
type dir struct{}

type dirBlock struct {
	Path string `json:"path"`
}

func (dir) Validate(s Spec) error {
	var b dirBlock
	if err := s.Decode(&b); err != nil {
		return err
	}
	if b.Path == "" {
		return fmt.Errorf("kind dir needs \"path\" (a directory holding .kton/plankton and .kton/nekton)")
	}
	return nil
}

func (dir) Fetch(_ context.Context, s Spec, base, _ string) ([]Registry, error) {
	var b dirBlock
	if err := s.Decode(&b); err != nil {
		return nil, err
	}
	p := b.Path
	if !filepath.IsAbs(p) {
		p = filepath.Join(base, p)
	}
	return []Registry{{PlanktonDir: filepath.Join(p, ".kton", "plankton"), NektonDir: filepath.Join(p, ".kton", "nekton")}}, nil
}

// FetchRead is Fetch: a directory is read in place, and nothing is written for it.
func (d dir) FetchRead(ctx context.Context, s Spec, base, cache string) ([]Registry, error) {
	return d.Fetch(ctx, s, base, cache)
}

// Checkout is the directory itself; a plain directory has no revision.
func (dir) Checkout(_ context.Context, s Spec, base, _ string) (string, string, error) {
	var b dirBlock
	if err := s.Decode(&b); err != nil {
		return "", "", err
	}
	if filepath.IsAbs(b.Path) {
		return b.Path, "", nil
	}
	return filepath.Join(base, b.Path), "", nil
}

// Tree is the directory itself.
func (k dir) Tree(s Spec, base, cache string) (string, error) {
	d, _, err := k.Checkout(context.Background(), s, base, cache)
	return d, err
}

func init() { Register("dir", dir{}) }
