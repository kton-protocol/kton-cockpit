package raymod

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"sync"

	"github.com/gitmick/ktonpkg"
	"github.com/gitmick/ktonpkg/scope"

	"github.com/kton-protocol/kton-cockpit/cockpit"
)

// Where the words come from (ADR-036 section 3): a source maps end points to records and gives bytes by hash;
// a target is where an installed package becomes runnable and where a potential is read back as a package. The
// module walks, verifies and reads every execution itself, the same for every source.

// RaySource is a place that holds runs. It maps and gives bytes; it computes no execution.
type RaySource interface {
	// Resolve maps the caller's end points to record ids (foton ids in the cockpit's union). An end point with
	// no record is refused ray.unrecorded.
	Resolve(ctx context.Context, ends []string) ([]string, error)
	// Fetch gives the bytes of a file by hash; ktonpkg.Extract checks them against the hash.
	Fetch(ctx context.Context, hash string) ([]byte, error)
}

// A RecordForm reads one recorded call form into a backend-neutral execution. Pure: it reads only the verified
// record it is given. ok is false when the record is not in its form.
type RecordForm func(rec *cockpit.Record) (e ktonpkg.Execution, ok bool, err error)

// RayTarget is a place that holds potentials: where an installed package becomes runnable, and where a
// potential someone built there is read back as a package.
type RayTarget interface {
	Install(ctx context.Context, pkg *scope.Package) (where string, err error)
	Export(ctx context.Context, where string) (*scope.Package, error)
}

// SourceSpec is the place a source or target is opened on: "repo" (the repository through its backend, Kind
// its repo.mode) or a name of federation.sources (Kind its kind, Block its configuration).
type SourceSpec struct {
	Name  string
	Kind  string
	Block json.RawMessage
}

var (
	pmu     sync.RWMutex
	sources = map[string]func(c *cockpit.Cockpit, spec SourceSpec) (RaySource, error){}
	targets = map[string]func(c *cockpit.Cockpit, spec SourceSpec) (RayTarget, error){}
	forms   = map[string]RecordForm{}
)

// RegisterSource registers the source of a backend mode (repo.mode: git, local, improve) or of a federation
// source kind (dir, git, improve). It is called from init: a kind registered twice panics.
func RegisterSource(kind string, open func(c *cockpit.Cockpit, spec SourceSpec) (RaySource, error)) {
	pmu.Lock()
	defer pmu.Unlock()
	if _, dup := sources[kind]; dup || kind == "" || open == nil {
		panic(fmt.Sprintf("raymod: the source kind %q is registered twice, or without a name or constructor", kind))
	}
	sources[kind] = open
}

// RegisterTarget registers the target of a backend mode, as RegisterSource does a source.
func RegisterTarget(kind string, open func(c *cockpit.Cockpit, spec SourceSpec) (RayTarget, error)) {
	pmu.Lock()
	defer pmu.Unlock()
	if _, dup := targets[kind]; dup || kind == "" || open == nil {
		panic(fmt.Sprintf("raymod: the target kind %q is registered twice, or without a name or constructor", kind))
	}
	targets[kind] = open
}

// RegisterForm adds a reader for a record form beside the module's own (form (a), the person's call).
func RegisterForm(name string, read RecordForm) {
	pmu.Lock()
	defer pmu.Unlock()
	if _, dup := forms[name]; dup || name == "" || name == ownForm || read == nil {
		panic(fmt.Sprintf("raymod: the record form %q is registered twice, or without a name or reader", name))
	}
	forms[name] = read
}

func sourceOf(kind string) (func(*cockpit.Cockpit, SourceSpec) (RaySource, error), bool) {
	pmu.RLock()
	defer pmu.RUnlock()
	f, ok := sources[kind]
	return f, ok
}

func targetOf(kind string) (func(*cockpit.Cockpit, SourceSpec) (RayTarget, error), bool) {
	pmu.RLock()
	defer pmu.RUnlock()
	f, ok := targets[kind]
	return f, ok
}

// registeredForms are the registered readers, by name.
func registeredForms() []RecordForm {
	pmu.RLock()
	defer pmu.RUnlock()
	names := make([]string, 0, len(forms))
	for n := range forms {
		names = append(names, n)
	}
	sort.Strings(names)
	out := make([]RecordForm, 0, len(names))
	for _, n := range names {
		out = append(out, forms[n])
	}
	return out
}
