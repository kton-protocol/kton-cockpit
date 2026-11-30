//go:build docker

package oxigraph_test

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	nregistry "kton.dev/nekton/registry"

	"github.com/kton-protocol/kton-cockpit/cockpit/source"
	"github.com/kton-protocol/kton-cockpit/internal/binaries"
	"github.com/kton-protocol/kton-cockpit/internal/config"
	"github.com/kton-protocol/kton-cockpit/internal/index/oxigraph"
	"github.com/kton-protocol/kton-cockpit/internal/testrepo"
)

// shWorld is a world of signed records (patch_property_test.go's) and two registries of a federation: A
// the own registry and B a source. Records are delivered to a registry by hand, so each scenario holds
// exactly the arrangement it names.
type shWorld struct {
	t    *testing.T
	w    *world
	a, b *testrepo.Repo
	ac   *config.Config
	d    *oxigraph.Daemon
}

func newSHWorld(t *testing.T) *shWorld {
	t.Helper()
	t.Setenv("COCKPIT_INDEX_DIR", t.TempDir())
	x := testrepo.New(t)
	for _, tm := range []struct{ name, pred string }{{"status", "https://example.test/v/status"}} {
		body := fmt.Sprintf(`{"name": "%s", "target": "either", "predicate": "%s", "replace": "previous",
  "fields": {"state": {"type": "string", "required": true}}}`, tm.name, tm.pred)
		if err := os.WriteFile(filepath.Join(x.Root, config.Dir, "templates", tm.name+".json"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	w := &world{t: t, x: x, byName: map[string]*pitem{}}
	w.keys = []string{x.Key(testrepo.SessionID + "-claims"), filepath.Join(x.Keys, "k2.key"), filepath.Join(x.Keys, "k3.key")}
	w.nek("keygen", filepath.Join(x.Keys, "k2"))
	w.nek("keygen", filepath.Join(x.Keys, "k3"))
	a, b := testrepo.New(t), testrepo.New(t)
	self := filepath.Join(a.Root, config.Dir, "keys", "self")
	for name, key := range map[string]string{"w1": w.keys[0], "w2": w.keys[1]} { // k3 stays untrusted
		if err := os.WriteFile(filepath.Join(self, name+".pub"), []byte(hexPub(t, key)+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	ac := indexed(t, a)
	var spec source.Spec
	sb, _ := json.Marshal(map[string]string{"name": "b", "kind": "dir", "path": b.Root})
	if err := json.Unmarshal(sb, &spec); err != nil {
		t.Fatal(err)
	}
	ac.Raw.Federation.Sources = append(ac.Raw.Federation.Sources, spec)
	d, err := oxigraph.Ensure(context.Background(), ac)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { oxigraph.Stop(context.Background(), ac) })
	return &shWorld{t: t, w: w, a: a, b: b, ac: ac, d: d}
}

func (s *shWorld) claim(name string, scope, prev *pitem, key int, tmpl string) *pitem {
	s.t.Helper()
	a := claimArgs{tmpl: tmpl, subject: "urn:example:sh", state: name, key: key}
	if scope != nil {
		a.scope, a.prev = scope.id, prev.id
	}
	return s.w.claim(name, a)
}

// flatPredicate is the predicate of a flat claim (no template). The kernel since v0.5.3 refuses a predicate that is no IRI as
// written (a raw space), so it carries the escape itself; the projection keeps it as is.
// A template with such a predicate is refused by the kernel (v0.5.1), a flat claim (nekton claim <spec>, no
// template) is signed as written, and a claim like it can arrive from any federation source.
const flatPredicate = "https://example.org/a%20b"

// flatClaim is a scoped claim authored without a template: a spec with the predicate as given, chained
// under scope after prev.
func (s *shWorld) flatClaim(name string, scope, prev *pitem, key int) *pitem {
	s.t.Helper()
	spec, err := json.Marshal(map[string]any{
		"subject": []map[string]string{{"uri": "urn:example:sh"}}, "predicate": flatPredicate,
		"object": map[string]string{"state": name}, "by": "world", "when": s.w.when(),
		"scope": scope.id, "prev": prev.id,
	})
	if err != nil {
		s.t.Fatal(err)
	}
	dir := s.t.TempDir()
	specFile, out := filepath.Join(dir, name+".spec.json"), filepath.Join(dir, name+".dsse.json")
	if err := os.WriteFile(specFile, spec, 0o644); err != nil {
		s.t.Fatal(err)
	}
	f := strings.Fields(s.w.nek("claim", specFile, s.w.keys[key], out)) // "claim sha256:<id>  keyid=… -> out"
	if len(f) < 2 || f[0] != "claim" {
		s.t.Fatalf("nekton claim printed %q", f)
	}
	it := &pitem{id: f[1], name: name}
	it.env = s.w.read(out)
	s.w.add(it)
	return it
}

func (s *shWorld) deliver(reg string, its ...*pitem) {
	s.t.Helper()
	dir := s.ac.NektonDir
	if reg == "B" {
		dir = nd(s.b)
	}
	r, err := nregistry.Open(dir)
	if err != nil {
		s.t.Fatal(err)
	}
	for _, it := range its {
		if _, _, err := r.Add(it.env); err != nil {
			s.t.Fatalf("delivering %s to %s: %v", it.name, reg, err)
		}
	}
}

// union is the kernel's own answer: the union of every nekton directory of the slot.
func (s *shWorld) union() *nregistry.Registry {
	s.t.Helper()
	in, err := binaries.Inputs(context.Background(), s.ac)
	if err != nil {
		s.t.Fatal(err)
	}
	var dirs []string
	for _, i := range in {
		if binaries.Exists(i.NektonDir) {
			dirs = append(dirs, i.NektonDir)
		}
	}
	u, err := nregistry.OpenUnion(dirs...)
	if err != nil {
		s.t.Fatal(err)
	}
	return u
}

// same holds what a say chains onto (binaries.Runner.KernelHead: the kernel's scope files across the own
// registry and the sources) against the union's head of scope.
func (s *shWorld) same(label string, scope *pitem) {
	s.t.Helper()
	u := s.union()
	heads, length, ok := u.Heads(scope.id)
	got, gok := binaries.New(s.ac).KernelHead(context.Background(), scope.id)
	if !ok {
		if gok {
			s.t.Errorf("%s: the union has no such scope, the kernel head answered %+v", label, got)
		}
		return
	}
	if !gok {
		s.t.Fatalf("%s: the kernel head did not answer for a scope the union holds", label)
	}
	if !slices.Equal(got.Heads, heads) || got.ChainLength != length || got.Unresolved != u.Unresolved(scope.id) || got.Branched != (len(heads) > 1) {
		s.t.Errorf("%s: kernel heads %v length %d unresolved %d branched %v; union heads %v length %d unresolved %d",
			label, got.Heads, got.ChainLength, got.Unresolved, got.Branched, heads, length, u.Unresolved(scope.id))
	}
}

// The head a say reads from the kernel's scope files (registry.ScopeHeads) is the head the kernel reads
// from the union of the registries, in each arrangement of a scope's records the two could differ on
// (security round 11, A1/A2: the index no longer decides it).
func TestOxigraph_TheKernelScopeHeadIsTheUnionsHead(t *testing.T) {
	type scenario struct {
		name  string
		build func(s *shWorld) *pitem // delivers the records, returns the scope's seed
	}
	for _, sc := range []scenario{
		{"a linear scope", func(s *shWorld) *pitem {
			seed := s.w.seed("s", "", 0)
			c1 := s.claim("c1", seed, seed, 0, "status")
			c2 := s.claim("c2", seed, c1, 1, "status")
			c3 := s.claim("c3", seed, c2, 0, "status")
			s.deliver("A", seed, c1, c2, c3)
			return seed
		}},
		{"a branched scope", func(s *shWorld) *pitem {
			seed := s.w.seed("s", "", 0)
			c1 := s.claim("c1", seed, seed, 0, "status")
			c2 := s.claim("c2", seed, c1, 0, "status")
			c3 := s.claim("c3", seed, c1, 1, "status") // the same prev as c2
			s.deliver("A", seed, c1, c2, c3)
			return seed
		}},
		{"the seed in a federation source and the claims in the own registry", func(s *shWorld) *pitem {
			seed := s.w.seed("s", "", 0)
			c1 := s.claim("c1", seed, seed, 0, "status")
			c2 := s.claim("c2", seed, c1, 0, "status")
			s.deliver("B", seed)
			s.deliver("A", c1, c2)
			return seed
		}},
		{"a prev in another registry", func(s *shWorld) *pitem {
			seed := s.w.seed("s", "", 0)
			c1 := s.claim("c1", seed, seed, 0, "status")
			c2 := s.claim("c2", seed, c1, 0, "status")
			c3 := s.claim("c3", seed, c2, 1, "status")
			s.deliver("A", seed, c2)
			s.deliver("B", c1, c3)
			return seed
		}},
		{"a claim deferred in every registry in a scope that has resolved claims", func(s *shWorld) *pitem {
			seed := s.w.seed("s", "", 0)
			c1 := s.claim("c1", seed, seed, 0, "status")
			c2 := s.claim("c2", seed, c1, 0, "status") // in no registry
			c3 := s.claim("c3", seed, c2, 0, "status")
			c4 := s.claim("c4", seed, c2, 1, "status")
			s.deliver("A", seed, c1, c3)
			s.deliver("B", c4)
			return seed
		}},
		{"an untrusted key's claim as the last in a scope", func(s *shWorld) *pitem {
			seed := s.w.seed("s", "", 0)
			c1 := s.claim("c1", seed, seed, 0, "status")
			c2 := s.claim("c2", seed, c1, 2, "status")
			s.deliver("A", seed, c1, c2)
			return seed
		}},
		{"a flat claim whose predicate the projection percent-encodes, last in a scope", func(s *shWorld) *pitem {
			seed := s.w.seed("s", "", 0)
			c1 := s.claim("c1", seed, seed, 0, "status")
			c2 := s.flatClaim("c2", seed, c1, 0)
			s.deliver("A", seed, c1, c2)
			return seed
		}},
		{"an empty scope", func(s *shWorld) *pitem {
			seed := s.w.seed("s", "", 0)
			s.deliver("A", seed)
			return seed
		}},
		{"a scope whose seed is in no registry", func(s *shWorld) *pitem {
			seed := s.w.seed("s", "", 0)
			c1 := s.claim("c1", seed, seed, 0, "status")
			s.deliver("A", c1)
			return seed
		}},
	} {
		t.Run(sc.name, func(t *testing.T) {
			s := newSHWorld(t)
			seed := sc.build(s)
			s.same("first read", seed)
			// A claim arriving after the view was built is in the next head.
			s.same("again", seed)
		})
	}
}

// The scenario with a percent-encoded last claim must really be one: the kernel projects the flat claim
// (the space of its predicate becomes %20), the claims dataset holds a node for it and for the valid claim
// before it, and the chain counts both. The query reads the claims dataset: the default view graph holds
// no claim node at all, so a query of it would return nothing for either claim and prove nothing.
func TestOxigraph_ThePercentEncodedClaimIsInTheChainAndInTheProjection(t *testing.T) {
	s := newSHWorld(t)
	seed := s.w.seed("s", "", 0)
	c1 := s.claim("c1", seed, seed, 0, "status")
	c2 := s.flatClaim("c2", seed, c1, 0)
	s.deliver("A", seed, c1, c2)
	got, ok := binaries.New(s.ac).KernelHead(context.Background(), seed.id)
	if !ok {
		t.Fatal("the kernel head does not answer")
	}
	if want := []string{c2.id}; !slices.Equal(got.Heads, want) || got.ChainLength != 2 {
		t.Fatalf("heads %v length %d, want %v and 2", got.Heads, got.ChainLength, want)
	}
	ans, err := oxigraph.Free(context.Background(), s.d, s.ac, keys(t, s.ac),
		`SELECT ?c ?p WHERE { ?c a <`+nkV+`Claim> ; <`+nkV+`predicate> ?p }`, oxigraph.DatasetClaims, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	node := func(id string) string { return "https://kton.dev/o/" + strings.TrimPrefix(id, "sha256:") }
	predicate := map[string]string{}
	for _, row := range ans.Rows {
		predicate[row["c"]] = row["p"]
	}
	// The guard: the query sees the valid claim, so an empty answer for c2 cannot pass for a finding.
	if _, ok := predicate[node(c1.id)]; !ok {
		t.Fatalf("the claims dataset holds no node for the valid claim c1: the query is blind (%d rows)", len(ans.Rows))
	}
	p, ok := predicate[node(c2.id)]
	if !ok {
		t.Fatalf("the claims dataset holds no node for the flat claim c2 (%d rows)", len(ans.Rows))
	}
	if want := "https://example.org/a%20b"; p != want {
		t.Fatalf("c2's predicate is %q, want the percent-encoded %q", p, want)
	}
}

// Random arrangements: the claims of three scopes (branches, untrusted keys, a flat claim with a percent-encoded predicate) reach two
// registries in random order and the view is read at random steps; at each the kernel's scope head of every
// scope is the union's.
func TestOxigraph_TheKernelScopeHeadFollowsTheUnionThroughDeliveries(t *testing.T) {
	for seed := uint64(1); seed <= 3; seed++ {
		t.Run(fmt.Sprint("seed", seed), func(t *testing.T) {
			rnd := rand.New(rand.NewPCG(seed, seed*7+1))
			s := newSHWorld(t)
			var seeds []*pitem
			var all []*pitem
			for i := 0; i < 3; i++ {
				sd := s.w.seed(fmt.Sprint("s", i), "", 0)
				seeds = append(seeds, sd)
				all = append(all, sd)
				members := []*pitem{sd}
				for j := 0; j < 5; j++ {
					prev := members[rnd.IntN(len(members))]
					k := []int{0, 1, 2}[rnd.IntN(3)]
					var c *pitem
					if rnd.IntN(8) == 0 {
						c = s.flatClaim(fmt.Sprint("c", i, j), sd, prev, k)
					} else {
						c = s.claim(fmt.Sprint("c", i, j), sd, prev, k, "status")
					}
					members = append(members, c)
					all = append(all, c)
				}
			}
			rnd.Shuffle(len(all), func(i, j int) { all[i], all[j] = all[j], all[i] })
			for i, it := range all {
				s.deliver([]string{"A", "B"}[rnd.IntN(2)], it)
				if i%4 == 3 || i == len(all)-1 {
					for _, sd := range seeds {
						s.same(fmt.Sprint("after ", i+1, " records, scope ", sd.name), sd)
					}
				}
			}
		})
	}
}
