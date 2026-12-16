//go:build docker

package oxigraph_test

import (
	"context"
	"crypto/ed25519"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	nregistry "kton.dev/nekton/registry"
	"kton.dev/plankton/core"

	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
	"github.com/kton-protocol/kton-cockpit/internal/config"
	"github.com/kton-protocol/kton-cockpit/internal/index/oxigraph"
)

// ADR-025 D2: scope graphs shared by identity between the readers of one daemon. The tests below hold the
// paths an assembly takes (adopt, derive in place, derive on a copy, build), the trust filter, the locks, and the
// union a reader edits inside the store; the property test (patch_property_test.go) holds every reader's view
// against a full build of its own, with several readers.

// sharedWorld is a registry the world's records are delivered to, read by readers that differ by root and keys.
type sharedWorld struct {
	t   *testing.T
	ctx context.Context
	w   *world
	a   *testrepo.Repo
	ac  *config.Config
	d   *oxigraph.Daemon
	pub []ed25519.PublicKey // the world's three keys
}

func newSharedWorld(t *testing.T) *sharedWorld {
	t.Helper()
	ctx := context.Background()
	t.Setenv("COCKPIT_INDEX_DIR", t.TempDir())
	x := testrepo.New(t)
	for _, n := range []string{"status", "status2"} {
		if err := os.WriteFile(filepath.Join(x.Root, config.Dir, "templates", n+".json"), []byte(fmt.Sprintf(statusTemplate, n, n, "string")), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	w := &world{t: t, x: x, byName: map[string]*pitem{}}
	w.keys = []string{x.Key(testrepo.SessionID + "-claims"), filepath.Join(x.Keys, "k2.key"), filepath.Join(x.Keys, "k3.key")}
	w.nek("keygen", filepath.Join(x.Keys, "k2"))
	w.nek("keygen", filepath.Join(x.Keys, "k3"))
	a := testrepo.New(t)
	for _, n := range []string{"status", "status2"} {
		if err := os.WriteFile(filepath.Join(a.Root, config.Dir, "templates", n+".json"), []byte(fmt.Sprintf(statusTemplate, n, n, "string")), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	ac := indexed(t, a)
	d, err := oxigraph.Ensure(ctx, ac)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { oxigraph.Stop(context.Background(), ac) })
	s := &sharedWorld{t: t, ctx: ctx, w: w, a: a, ac: ac, d: d}
	for _, k := range w.keys {
		b, err := hex.DecodeString(hexPub(t, k))
		if err != nil {
			t.Fatal(err)
		}
		s.pub = append(s.pub, ed25519.PublicKey(b))
	}
	return s
}

// keys are the world's keys of the indexes given.
func (s *sharedWorld) keys(which ...int) []ed25519.PublicKey {
	var out []ed25519.PublicKey
	for _, i := range which {
		out = append(out, s.pub[i])
	}
	return out
}

func (s *sharedWorld) deliver(items ...*pitem) {
	s.t.Helper()
	r, err := nregistry.Open(s.ac.NektonDir)
	if err != nil {
		s.t.Fatal(err)
	}
	for _, it := range items {
		if _, _, err := r.Add(it.env); err != nil {
			s.t.Fatalf("delivering %s: %v", it.name, err)
		}
	}
}

// reader is a repository root reading a's registry.
func (s *sharedWorld) reader(name string) *config.Config {
	return sameRoot(s.ac, s.ac.RepoRoot+"-"+name)
}

func (s *sharedWorld) prepare(cfg *config.Config, ks []ed25519.PublicKey) *oxigraph.PreparedView {
	s.t.Helper()
	v, err := s.d.Prepare(s.ctx, cfg, ks)
	if err != nil {
		s.t.Fatal(err)
	}
	return v
}

func (s *sharedWorld) listing(v *oxigraph.PreparedView, seed *pitem) oxigraph.Listing {
	s.t.Helper()
	ls, err := s.d.Listings(s.ctx, v.Slot)
	if err != nil {
		s.t.Fatal(err)
	}
	return ls[strings.TrimPrefix(seed.id, "sha256:")]
}

func (s *sharedWorld) content(g string) []string {
	s.t.Helper()
	qs, err := s.d.GraphQuads(s.ctx, g)
	if err != nil {
		s.t.Fatal(err)
	}
	var out []string
	for _, q := range qs {
		out = append(out, oxigraph.QuadKey(q))
	}
	sort.Strings(out)
	return out
}

// same holds a reader's view against a full build of its own (nothing shared), as the property test does.
func (s *sharedWorld) same(label string, cfg *config.Config, ks []ed25519.PublicKey, v *oxigraph.PreparedView) {
	s.t.Helper()
	ref := sameRoot(cfg, cfg.RepoRoot+"-reference")
	undo := oxigraph.SetShareNothing(true)
	fresh, err := s.d.Prepare(s.ctx, ref, withKey(s.t, ks))
	undo()
	if err != nil {
		s.t.Fatal(err)
	}
	h := &harness{t: s.t, ctx: s.ctx, d: s.d}
	h.same(label, v, fresh)
	h.trustedOnly(label, cfg.RepoRoot, v, ks)
}

func (s *sharedWorld) counts() [5]int64 {
	a, i, c, b, r := oxigraph.SharedCounts()
	return [5]int64{a, i, c, b, r}
}

// ADR-025 D2.3: the first reader of a scope projects it, a second reader with the same effective keys adopts it.
// When a claim arrives, the first derives the new graph on a copy of its own (the second lists the old one), and the
// second, the only reader left listing the old graph, patches that in place: a growing scope is copied once per
// reader, never once per claim (shared.go, patch.go). The second reader never projects what was built; neither ever
// copies the scope again.
func TestShared_TwoReadersAdoptWhatIsBuiltAndOwnWhatGrows(t *testing.T) {
	s := newSharedWorld(t)
	s1 := s.w.seed("s1", "", 0)
	a1 := s.w.claim("a1", claimArgs{tmpl: "status", subject: "urn:example:s1", scope: s1.id, prev: s1.id, state: "1"})
	s.deliver(s1, a1)
	k := s.keys(0)
	// The second reader trusts one more key, which verifies nothing: another slot, the same identities.
	k2 := withKey(t, k)
	r1, r2 := s.reader("r1"), s.reader("r2")

	c0 := s.counts()
	v1 := s.prepare(r1, k)
	c1 := s.counts()
	built := c1[3] - c0[3]
	if built == 0 || c1[0] != c0[0] {
		t.Fatalf("the first reader: %d scope graphs built, %d adopted; want its scopes built", built, c1[0]-c0[0])
	}
	q1 := oxigraph.QuadGraphsRead()
	v2 := s.prepare(r2, k2)
	c2 := s.counts()
	if c2[0]-c1[0] != built || c2[3] != c1[3] || oxigraph.QuadGraphsRead() != q1 {
		t.Fatalf("the second reader: %d adopted, %d built, %d claim graphs read; want the %d graphs adopted and nothing projected",
			c2[0]-c1[0], c2[3]-c1[3], oxigraph.QuadGraphsRead()-q1, built)
	}
	if v1.Slot == v2.Slot {
		t.Fatal("setup: the two readers share a slot")
	}
	g0 := s.listing(v1, s1).Graph
	if g0 == "" || s.listing(v2, s1).Graph != g0 {
		t.Fatalf("the readers list %q and %q for the scope, want one graph", g0, s.listing(v2, s1).Graph)
	}

	prev := a1.id
	var g1 string
	for i := 2; i <= 4; i++ {
		a := s.w.claim("a"+strconv.Itoa(i), claimArgs{tmpl: "status", subject: "urn:example:s1", scope: s1.id, prev: prev, state: strconv.Itoa(i)})
		prev = a.id
		s.deliver(a)
		f0, p0 := oxigraph.Builds()
		grown := oxigraph.GrownPrivate()
		c3 := s.counts()
		v1 = s.prepare(r1, k)
		c4 := s.counts()
		f1, p1 := oxigraph.Builds()
		if f1 != f0 || p1 != p0+1 {
			t.Fatalf("claim %d, the first reader: %d full, %d patch builds, want a patch (%q)", i, f1-f0, p1-p0, oxigraph.LastFallback())
		}
		l1 := s.listing(v1, s1)
		if i == 2 {
			// Its own copy, once: the second reader lists the old graph.
			if c4[2] != c3[2]+1 || c4[1] != c3[1] || oxigraph.GrownPrivate() != grown+1 || l1.Graph == g0 || !l1.Private {
				t.Fatalf("claim %d, the first reader: %d copies, %d in place, %d made its own, lists %s (private %v); want one copy of its own",
					i, c4[2]-c3[2], c4[1]-c3[1], oxigraph.GrownPrivate()-grown, l1.Graph, l1.Private)
			}
			g1 = l1.Graph
		} else if c4[1] != c3[1]+1 || c4[2] != c3[2] || l1.Graph != g1 {
			t.Fatalf("claim %d, the first reader: %d in place, %d copies, lists %s; want %s patched in place", i, c4[1]-c3[1], c4[2]-c3[2], l1.Graph, g1)
		}
		v2 = s.prepare(r2, k2)
		c5 := s.counts()
		if c5[1] != c4[1]+1 || c5[0] != c4[0] || c5[2] != c4[2] || s.listing(v2, s1).Graph != g0 {
			t.Fatalf("claim %d, the second reader: %d in place, %d adopted, %d copies, lists %s; want %s patched in place",
				i, c5[1]-c4[1], c5[0]-c4[0], c5[2]-c4[2], s.listing(v2, s1).Graph, g0)
		}
		s.same("the first reader after claim "+strconv.Itoa(i), r1, k, v1)
		s.same("the second reader after claim "+strconv.Itoa(i), r2, k2, v2)
	}
}

// A growing scope two readers of different trusted keys shared becomes the reader's own that grows first; neither
// ever sees a claim of a key only the other trusts. r2 trusts one more key than r1, which signs nothing at first: both
// list one graph. That key's claim arrives in the scope: r2 derives on a copy of its own, r1 patches the graph it now
// lists alone, without the claim; a claim of the common key after it lands in both.
func TestShared_AGrowingScopeOfReadersOfOtherKeysStaysEachOnesOwn(t *testing.T) {
	s := newSharedWorld(t)
	s1 := s.w.seed("s1", "", 0)
	a1 := s.w.claim("a1", claimArgs{tmpl: "status", subject: "urn:example:s1", scope: s1.id, prev: s1.id, state: "1"})
	// The second key signs in r2's view from the start (a scope of its own), so its claim in s1 is patched in, not
	// a first signer's full build.
	s2 := s.w.seed("s2", "", 1)
	s.deliver(s1, a1, s2)
	k1, k12 := s.keys(0), s.keys(0, 1)
	r1, r2 := s.reader("r1"), s.reader("r2")
	v1, v2 := s.prepare(r1, k1), s.prepare(r2, k12)
	if g := s.listing(v1, s1).Graph; g == "" || s.listing(v2, s1).Graph != g {
		t.Fatalf("setup: the readers list %q and %q, want one graph", g, s.listing(v2, s1).Graph)
	}
	// holds says whether v's scope graph has it as a claim node (another claim's nk:prev names it, as an object).
	holds := func(v *oxigraph.PreparedView, it *pitem) bool {
		t.Helper()
		node := "<https://kton.dev/o/" + strings.TrimPrefix(it.id, "sha256:") + "> "
		for _, q := range s.content(s.listing(v, s1).Graph) {
			if strings.HasPrefix(q, node) {
				return true
			}
		}
		return false
	}
	b1 := s.w.claim("b1", claimArgs{tmpl: "status", subject: "urn:example:s1", scope: s1.id, prev: a1.id, state: "b", key: 1})
	a2 := s.w.claim("a2", claimArgs{tmpl: "status", subject: "urn:example:s1", scope: s1.id, prev: b1.id, state: "2"})
	for _, step := range []struct {
		it    *pitem
		in1   bool // whether r1's view holds it
		order [2]int
	}{{b1, false, [2]int{2, 1}}, {a2, true, [2]int{1, 2}}} {
		s.deliver(step.it)
		for _, r := range step.order {
			f0, _ := oxigraph.Builds()
			if r == 1 {
				v1 = s.prepare(r1, k1)
			} else {
				v2 = s.prepare(r2, k12)
			}
			if f1, _ := oxigraph.Builds(); f1 != f0 {
				t.Fatalf("after %s, reader r%d: a full build (%q), want a patch", step.it.name, r, oxigraph.LastFallback())
			}
		}
		if s.listing(v1, s1).Graph == s.listing(v2, s1).Graph {
			t.Fatalf("after %s the readers list one graph %s, though their keys tell its claims apart", step.it.name, s.listing(v1, s1).Graph)
		}
		if holds(v1, step.it) != step.in1 || !holds(v2, step.it) {
			t.Fatalf("after %s: r1's scope graph holds it %v (want %v), r2's %v (want true)", step.it.name, holds(v1, step.it), step.in1, holds(v2, step.it))
		}
		if holds(v1, b1) {
			t.Fatalf("after %s: r1's scope graph holds b1, which only a key r1 does not trust signed", step.it.name)
		}
		s.same("r1 after "+step.it.name, r1, k1, v1)
		s.same("r2 after "+step.it.name, r2, k12, v2)
	}
}

// What two readers of one growing scope write per claim: before, every claim copied the scope graph for the other to
// adopt and dropped the old one, twice the graph in the store's write-ahead log; now each reader patches its own in
// place once the first claim gave the one that grew first a copy of its own. Measured on one scope of 120 claims, the
// log's growth per claim, the old way and the new.
func TestShared_AGrowingSharedScopeIsNotCopiedPerClaim(t *testing.T) {
	s := newSharedWorld(t)
	defer oxigraph.SetFlushThreshold(1 << 40)()
	defer oxigraph.SetIdle(time.Hour, time.Hour, time.Hour)()
	store := filepath.Join(os.Getenv("COCKPIT_INDEX_DIR"), "store")
	s1 := s.w.seed("s1", "", 0)
	items := []*pitem{s1}
	prev := s1.id
	for i := 0; i < 120; i++ {
		c := s.w.claim("c"+strconv.Itoa(i), claimArgs{tmpl: "status", subject: "urn:example:c" + strconv.Itoa(i), scope: s1.id, prev: prev, state: "1"})
		prev = c.id
		items = append(items, c)
	}
	s.deliver(items...)
	k := s.keys(0)
	k2 := withKey(t, k)
	r1, r2 := s.reader("r1"), s.reader("r2")
	v1, v2 := s.prepare(r1, k), s.prepare(r2, k2)
	if g := s.listing(v1, s1).Graph; g == "" || s.listing(v2, s1).Graph != g {
		t.Fatalf("setup: the readers list %q and %q, want one graph", g, s.listing(v2, s1).Graph)
	}
	n := 0
	perClaim := func(claims int) int64 {
		t.Helper()
		w0 := oxigraph.WALSize(store)
		for i := 0; i < claims; i++ {
			n++
			c := s.w.claim("n"+strconv.Itoa(n), claimArgs{tmpl: "status", subject: "urn:example:n" + strconv.Itoa(n), scope: s1.id, prev: prev, state: "1"})
			prev = c.id
			s.deliver(c)
			v1, v2 = s.prepare(r1, k), s.prepare(r2, k2)
		}
		return (oxigraph.WALSize(store) - w0) / int64(claims)
	}
	undo := oxigraph.SetKeepSharingGrowth(true)
	copied := perClaim(3)
	undo()
	c0 := s.counts()
	perClaim(1) // the reader that grows first copies the graph once
	inPlace := perClaim(3)
	c1 := s.counts()
	t.Logf("write-ahead log per claim, both readers: %d B copied per claim, %d B patched in place (%.0fx less)", copied, inPlace, float64(copied)/float64(max(inPlace, 1)))
	if c1[2] != c0[2]+1 || c1[0] != c0[0] {
		t.Errorf("four claims: %d copies, %d adoptions; want the one copy of the reader that grew first", c1[2]-c0[2], c1[0]-c0[0])
	}
	if inPlace*4 > copied {
		t.Errorf("the log grew %d B per claim patched in place, %d B copied per claim: want at least 4x less", inPlace, copied)
	}
	s.same("r1", r1, k, v1)
	s.same("r2", r2, k2, v2)
}

// ADR-025 D2.3, D2.5: a reader derives a scope graph in place only while no other reader's mark lists it; once
// another lists it, the reader derives on a copy and the other's graph keeps its content.
func TestShared_InPlaceOnlyWhenNoOtherReaderListsIt(t *testing.T) {
	s := newSharedWorld(t)
	s1 := s.w.seed("s1", "", 0)
	a1 := s.w.claim("a1", claimArgs{tmpl: "status", subject: "urn:example:s1", scope: s1.id, prev: s1.id, state: "1"})
	s.deliver(s1, a1)
	k := s.keys(0)
	k2 := withKey(t, k)
	r1, r2 := s.reader("r1"), s.reader("r2")
	v1 := s.prepare(r1, k)
	g0 := s.listing(v1, s1).Graph

	a2 := s.w.claim("a2", claimArgs{tmpl: "status", subject: "urn:example:s1", scope: s1.id, prev: a1.id, state: "2"})
	s.deliver(a2)
	c0 := s.counts()
	v1 = s.prepare(r1, k)
	c1 := s.counts()
	if c1[1] != c0[1]+1 || c1[2] != c0[2] || s.listing(v1, s1).Graph != g0 {
		t.Fatalf("a reader alone: %d in place, %d copies, graph %s (was %s); want the graph derived in place", c1[1]-c0[1], c1[2]-c0[2], s.listing(v1, s1).Graph, g0)
	}
	s.same("alone, in place", r1, k, v1)

	v2 := s.prepare(r2, k2)
	if s.listing(v2, s1).Graph != g0 {
		t.Fatalf("setup: the second reader lists %s, want %s", s.listing(v2, s1).Graph, g0)
	}
	before := s.content(g0)
	a3 := s.w.claim("a3", claimArgs{tmpl: "status", subject: "urn:example:s1", scope: s1.id, prev: a2.id, state: "3"})
	s.deliver(a3)
	v1 = s.prepare(r1, k)
	c2 := s.counts()
	if c2[1] != c1[1] || c2[2] != c1[2]+1 || s.listing(v1, s1).Graph == g0 {
		t.Fatalf("another reader lists it: %d in place, %d copies; want a copy", c2[1]-c1[1], c2[2]-c1[2])
	}
	if after := s.content(g0); strings.Join(after, "\n") != strings.Join(before, "\n") {
		t.Fatalf("the graph the second reader lists changed under it:\nbefore %d triples\nafter  %d triples", len(before), len(after))
	}
	if ls, _ := s.d.Listings(s.ctx, v2.Slot); ls[strings.TrimPrefix(s1.id, "sha256:")].Graph != g0 {
		t.Fatal("the second reader's mark no longer lists its graph")
	}
	s.same("on a copy", r1, k, v1)
	v2 = s.prepare(r2, k2)
	s.same("the second reader, adopting", r2, k2, v2)
}

// ADR-025 D2.4: a reader lists only graphs whose identity it computed from its own trusted keys: a reader that
// does not trust a co-signer of a scope's claim never lists the graph of a reader that does.
func TestShared_AReaderNeverListsAGraphWithAnUntrustedSigner(t *testing.T) {
	s := newSharedWorld(t)
	s1 := s.w.seed("s1", "", 0)
	a1 := s.w.claim("a1", claimArgs{tmpl: "status", subject: "urn:example:s1", scope: s1.id, prev: s1.id, state: "1"})
	a1co := s.w.cosign("a1co", a1, 1)
	s.deliver(s1, a1, a1co)
	both, first := s.keys(0, 1), s.keys(0)
	r1, r2, r3 := s.reader("r1"), s.reader("r2"), s.reader("r3")
	c0 := s.counts()
	v1 := s.prepare(r1, both)
	v2 := s.prepare(r2, first)
	v3 := s.prepare(r3, withKey(t, both))
	// The identity keeps them apart, not the signer check after it (D2.4 checks twice; this is the first).
	if c := s.counts(); c[4] != c0[4] {
		t.Fatalf("a reader had to refuse %d graphs: their identities did not keep the readers apart", c[4]-c0[4])
	}
	g1, g2, g3 := s.listing(v1, s1).Graph, s.listing(v2, s1).Graph, s.listing(v3, s1).Graph
	if g1 == "" || g2 == "" || g1 == g2 {
		t.Fatalf("the readers trusting the co-signer and the one that does not list %q and %q, want two graphs", g1, g2)
	}
	if g3 != g1 {
		t.Fatalf("a reader with the same effective keys lists %s, want %s", g3, g1)
	}
	signers, err := s.d.SignersIn(s.ctx, []string{g1})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(signers[g1], core.KeyIDHex(s.pub[1])) {
		t.Fatalf("setup: the co-signer signs nothing in %s: %v", g1, signers[g1])
	}
	s.same("not trusting the co-signer", r2, first, v2)
	s.same("trusting it", r1, both, v1)
}

// ADR-025 D2.4, D2.7: at assembly a reader asks whether a graph it is about to adopt has a signer outside its
// trusted keys; on yes it does not adopt it, builds its own, and names the graph it refused in the answer.
func TestShared_TheSignerCheckRefusesAGraphWithAnUntrustedSigner(t *testing.T) {
	s := newSharedWorld(t)
	s1 := s.w.seed("s1", "", 0)
	a1 := s.w.claim("a1", claimArgs{tmpl: "status", subject: "urn:example:s1", scope: s1.id, prev: s1.id, state: "1"})
	s.deliver(s1, a1)
	k := s.keys(0)
	v1 := s.prepare(s.reader("r1"), k)
	g := s.listing(v1, s1).Graph
	// A graph written into the daemon by someone else, under an identity a reader computes (D2.7, Risks).
	plant := `INSERT DATA { GRAPH <` + g + `> { <https://kton.dev/o/` + strings.TrimPrefix(a1.id, "sha256:") + `> <https://kton.dev/v/signer> <https://kton.dev/agent/0000000000000000> } }`
	if _, err := s.d.Post(s.ctx, "/update", "", map[string][]string{"update": {plant}}); err != nil {
		t.Fatal(err)
	}
	c0 := s.counts()
	r2 := s.reader("r2")
	k2 := withKey(t, k)
	// The answer names the graph it refused (an ask's index section reads FreeAnswer.Refused).
	a, err := oxigraph.Free(s.ctx, s.d, r2, k2, "ASK { }", oxigraph.DatasetClaims, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	c1 := s.counts()
	if c1[4] != c0[4]+1 || !slices.Contains(a.Refused, g) {
		t.Fatalf("the reader refused %d graphs (%v), want %s", c1[4]-c0[4], a.Refused, g)
	}
	v2 := s.prepare(r2, k2)
	if got := s.listing(v2, s1).Graph; got == "" || got == g {
		t.Fatalf("the reader lists %q, want a graph of its own", got)
	}
	s.same("after refusing", r2, k2, v2)
}

// ADR-025 D2.1, D2.3 (kton-review R1), Q8: a claim of scope T that replaces a claim of scope S, arriving after
// everything of S, touches S for the readers that trust its signer: S's graph gets the replacement, leaves sharing
// for those readers (a graph that receives a replacement from another scope is the reader's own), and equals a
// full build; a reader that does not trust the replacement's signer keeps S as it was.
func TestShared_ALaterCrossScopeReplacementTouchesItsTarget(t *testing.T) {
	s := newSharedWorld(t)
	sS := s.w.seed("S", "", 0)
	sT := s.w.seed("T", "", 0)
	x := s.w.claim("x", claimArgs{tmpl: "status", subject: "urn:example:x", scope: sS.id, prev: sS.id, state: "1", key: 0})
	xco := s.w.cosign("xco", x, 1)
	s.deliver(sS, sT, x, xco)
	k1, k0 := s.keys(1), s.keys(0)
	r1, r1b, r2 := s.reader("r1"), s.reader("r1b"), s.reader("r2")
	k1b := withKey(t, k1)
	v1 := s.prepare(r1, k1)
	v1b := s.prepare(r1b, k1b)
	v2 := s.prepare(r2, k0)
	if s.listing(v1, sS).Graph == "" || s.listing(v1b, sS).Graph != s.listing(v1, sS).Graph {
		t.Fatalf("setup: the twins list %q and %q for S", s.listing(v1, sS).Graph, s.listing(v1b, sS).Graph)
	}
	gS2 := s.listing(v2, sS)

	// In T, signed by the key only r1 and r1b trust, replacing x: same template, same subject.
	r := s.w.claim("r", claimArgs{tmpl: "status", subject: "urn:example:x", scope: sT.id, prev: sT.id, state: "2", key: 1, replaces: x.id})
	s.deliver(r)
	for _, rd := range []struct {
		cfg *config.Config
		ks  []ed25519.PublicKey
	}{{r1, k1}, {r1b, k1b}} {
		f0, p0 := oxigraph.Builds()
		v := s.prepare(rd.cfg, rd.ks)
		if f1, p1 := oxigraph.Builds(); f1 != f0 || p1 != p0+1 {
			t.Fatalf("%s: %d full, %d patch builds, want a patch (%q)", rd.cfg.RepoRoot, f1-f0, p1-p0, oxigraph.LastFallback())
		}
		l := s.listing(v, sS)
		if !l.Private {
			t.Errorf("%s: S's graph %s is shared, want it the reader's own (it receives a replacement from T)", rd.cfg.RepoRoot, l.Graph)
		}
		replaced := false
		for _, q := range s.content(l.Graph) {
			replaced = replaced || strings.Contains(q, "<https://kton.dev/v/replacedBy> <https://kton.dev/o/"+strings.TrimPrefix(r.id, "sha256:")+">")
		}
		if !replaced {
			t.Errorf("%s: S's graph does not say x is replaced by r", rd.cfg.RepoRoot)
		}
		s.same(rd.cfg.RepoRoot, rd.cfg, rd.ks, v)
	}
	v2 = s.prepare(r2, k0)
	if l := s.listing(v2, sS); l != gS2 {
		t.Errorf("a reader that does not trust r's signer: S's graph moved from %+v to %+v", gS2, l)
	}
	s.same("not trusting r", r2, k0, v2)
}

// ADR-025 D2.5 (kton-review R2): a reader that adopts a graph holds its identity lock until its mark lists it, so a
// reader that would derive that graph in place waits, then finds it listed and derives on a copy: the adopted graph
// never changes under the reader that adopted it.
func TestShared_AnAdoptedGraphIsNotPatchedBeforeTheMarkListsIt(t *testing.T) {
	s := newSharedWorld(t)
	s1 := s.w.seed("s1", "", 0)
	a1 := s.w.claim("a1", claimArgs{tmpl: "status", subject: "urn:example:s1", scope: s1.id, prev: s1.id, state: "1"})
	s.deliver(s1, a1)
	k := s.keys(0)
	k2 := withKey(t, k)
	r1, r2 := s.reader("r1"), s.reader("r2")
	v1 := s.prepare(r1, k)
	g0 := s.listing(v1, s1).Graph
	before := s.content(g0)
	slot2, err := oxigraph.SlotFor(s.ctx, r2, k2)
	if err != nil {
		t.Fatal(err)
	}

	a2 := s.w.claim("a2", claimArgs{tmpl: "status", subject: "urn:example:s1", scope: s1.id, prev: a1.id, state: "2"})
	var once sync.Once
	var wg sync.WaitGroup
	var r1Err error
	var r1Done, r2Marked time.Time
	c0 := s.counts()
	defer oxigraph.SetAfterIdentityLocks(func(slot string) {
		if slot != slot2 {
			return
		}
		once.Do(func() {
			// r2 has decided to adopt g0 and holds its lock; its mark does not list it yet. A claim arrives, and r1
			// would derive g0 in place if it found nobody listing it.
			s.deliver(a2)
			wg.Add(1)
			go func() {
				defer wg.Done()
				_, r1Err = s.d.Prepare(s.ctx, r1, k)
				r1Done = time.Now()
			}()
			time.Sleep(3 * time.Second)
			r2Marked = time.Now()
		})
	})()
	v2 := s.prepare(r2, k2)
	wg.Wait()
	if r1Err != nil {
		t.Fatal(r1Err)
	}
	if !r1Done.After(r2Marked) {
		t.Fatal("r1 finished while r2 held the lock of the graph it adopted")
	}
	if s.listing(v2, s1).Graph != g0 {
		t.Fatalf("r2 lists %s, want the graph it adopted, %s", s.listing(v2, s1).Graph, g0)
	}
	if after := s.content(g0); strings.Join(after, "\n") != strings.Join(before, "\n") {
		t.Fatalf("the graph r2 adopted changed under it: %d triples before, %d after", len(before), len(after))
	}
	c1 := s.counts()
	if c1[2] != c0[2]+1 || c1[1] != c0[1] {
		t.Fatalf("r1 derived %d in place and %d on a copy, want one copy", c1[1]-c0[1], c1[2]-c0[2])
	}
	v1, err = s.d.Prepare(s.ctx, r1, k)
	if err != nil {
		t.Fatal(err)
	}
	s.same("r1", r1, k, v1)
	v2 = s.prepare(r2, k2)
	s.same("r2", r2, k2, v2)
}

// ADR-025 D2.2: what claims of two scopes assert about the same other subject is in both scopes' side graphs, and
// stays in a reader's union while one of the graphs it lists holds it, however the other moves.
func TestShared_ARepeatedOtherQuadStaysInTheUnion(t *testing.T) {
	s := newSharedWorld(t)
	// A growing scope derived on a public copy (the copy r2 adopts by its recorded edit), as a copy made because a query reads the
	// graph still is: a growing scope is the reader's own otherwise (TestShared_TwoReadersAdoptWhatIsBuiltAndOwnWhatGrows).
	defer oxigraph.SetKeepSharingGrowth(true)()
	// Two seeds of the same name: each asserts <urn:nekton:scope:same> rdfs:label "same" about the scope's name.
	sa := s.w.seed("same", "", 0)
	sb := s.w.seed("same", "", 1)
	s.deliver(sa, sb)
	both := s.keys(0, 1)
	r1, r2 := s.reader("r1"), s.reader("r2")
	k2 := withKey(t, both)
	ask := `ASK { <urn:nekton:scope:same> <http://www.w3.org/2000/01/rdf-schema#label> "same" }`
	check := func(label string, cfg *config.Config, ks []ed25519.PublicKey) *oxigraph.PreparedView {
		t.Helper()
		v := s.prepare(cfg, ks)
		gs, err := s.d.ViewGraphs(s.ctx, v.Slot)
		if err != nil {
			t.Fatal(err)
		}
		want := map[string]bool{}
		for name, g := range gs {
			if strings.HasPrefix(name, "scope:") || strings.HasPrefix(name, "side:") {
				for _, q := range s.content(g) {
					want[q] = true
				}
			}
		}
		got := s.content(oxigraph.ClaimsIRI(v.Slot))
		if len(got) != len(want) {
			t.Fatalf("%s: the union holds %d triples, the graphs it lists %d", label, len(got), len(want))
		}
		for _, q := range got {
			if !want[q] {
				t.Fatalf("%s: the union holds %s, which no listed graph holds", label, q)
			}
		}
		a, err := oxigraph.Free(s.ctx, s.d, cfg, ks, ask, oxigraph.DatasetClaims, time.Minute)
		if err != nil {
			t.Fatal(err)
		}
		if a.Boolean == nil || !*a.Boolean {
			t.Fatalf("%s: the scope's name is not in the answer", label)
		}
		return v
	}
	check("r1", r1, both)
	check("r2", r2, k2)
	// A claim in the first scope: r1 derives it on a copy, r2 adopts the copy and edits its union by the copy's
	// recorded edit (ADR-025 M2), the name staying through both side graphs.
	c := s.w.claim("c", claimArgs{tmpl: "status", subject: "urn:example:c", scope: sa.id, prev: sa.id, state: "1", key: 0})
	s.deliver(c)
	check("r1 after the claim", r1, both)
	byEdit := oxigraph.AdoptedByEdit()
	v2 := check("r2 after the claim", r2, k2)
	if oxigraph.AdoptedByEdit() != byEdit+1 {
		t.Errorf("r2 adopted the copy %d times by its recorded edit, want once (ADR-025 M2)", oxigraph.AdoptedByEdit()-byEdit)
	}
	s.same("r2 after the claim", r2, k2, v2)
	// r2 stops trusting the first seed's key: the first scope leaves its view, the name stays through the second.
	k1only := withKey(t, s.keys(1))
	v2 = check("r2 without the first scope", r2, k1only)
	s.same("r2 without the first scope", r2, k1only, v2)
}

// ADR-025 D2.7: every daemon of this store schema shares; there is no mode. Two readers of a daemon the cockpit
// started share a graph, and so do two readers of a daemon given by index.url. Graphs are shared only within one
// index directory, whose locks the readers take: the readers by index.url keep theirs in a directory of their own,
// so they share with each other and not with the readers of the daemon's own directory.
func TestShared_EveryDaemonShares(t *testing.T) {
	if oxigraph.Schema != 3 {
		t.Fatalf("the shared layout is store schema 3, this cockpit writes %d", oxigraph.Schema)
	}
	s := newSharedWorld(t)
	s1 := s.w.seed("s1", "", 0)
	a1 := s.w.claim("a1", claimArgs{tmpl: "status", subject: "urn:example:s1", scope: s1.id, prev: s1.id, state: "1"})
	s.deliver(s1, a1)
	k := s.keys(0)
	v1 := s.prepare(s.reader("r1"), k)
	v2 := s.prepare(s.reader("r2"), withKey(t, k))
	g := s.listing(v1, s1).Graph
	if g == "" || s.listing(v2, s1).Graph != g {
		t.Fatalf("readers of the daemon the cockpit started list %q and %q", g, s.listing(v2, s1).Graph)
	}
	byURL := s.reader("byurl")
	byURL.Raw.Index.URL = s.d.URL
	d, err := oxigraph.Ensure(s.ctx, byURL)
	if err != nil {
		t.Fatal(err)
	}
	if d.Dir == s.d.Dir {
		t.Fatalf("setup: the daemon by index.url keeps its bookkeeping in the daemon's own directory %s", d.Dir)
	}
	other := sameRoot(byURL, byURL.RepoRoot+"-2")
	c0 := s.counts()
	v3, err := d.Prepare(s.ctx, byURL, withKey(t, k))
	if err != nil {
		t.Fatal(err)
	}
	c1 := s.counts()
	v4, err := d.Prepare(s.ctx, other, withKey(t, k))
	if err != nil {
		t.Fatal(err)
	}
	c2 := s.counts()
	g3 := s.listing(v3, s1).Graph
	if c1[3] == c0[3] || g3 == "" || g3 == g {
		t.Fatalf("the first reader by index.url: %d built, lists %q; want its own graphs, not those of another index directory (%s)", c1[3]-c0[3], g3, g)
	}
	if c2[3] != c1[3] || c2[0] == c1[0] || s.listing(v4, s1).Graph != g3 {
		t.Fatalf("the second reader by index.url: %d built, %d adopted, lists %q; want the first's %s adopted", c2[3]-c1[3], c2[0]-c1[0], s.listing(v4, s1).Graph, g3)
	}
}

// TestScale_SharedProjection measures ADR-025 D2's gain: N readers with one key set over a federation of M sources,
// each with its own scope of K claims. Their first assembly and the round after one claim per source arrives are
// timed with graphs shared and with every reader projecting for itself, and the projection work (claim graphs read,
// scope graphs built or derived) is counted. It measures, it does not judge: run it with KTON_INDEX_SCALE=1
// (KTON_INDEX_SCALE_READERS default 10, KTON_INDEX_SCALE_SOURCES 10, KTON_INDEX_SCALE_CLAIMS 30).
func TestScale_SharedProjection(t *testing.T) {
	if os.Getenv("KTON_INDEX_SCALE") == "" {
		t.Skip("a timing run: set KTON_INDEX_SCALE=1")
	}
	readers, sources, claims := envInt("KTON_INDEX_SCALE_READERS", 10), envInt("KTON_INDEX_SCALE_SOURCES", 10), envInt("KTON_INDEX_SCALE_CLAIMS", 30)
	for _, shared := range []bool{true, false} {
		t.Run(map[bool]string{true: "shared", false: "per reader"}[shared], func(t *testing.T) {
			defer oxigraph.SetShareNothing(!shared)()
			s := newSharedWorld(t)
			var srcs []*testrepo.Repo
			last := map[int]*pitem{}
			seeds := map[int]*pitem{}
			for i := 0; i < sources; i++ {
				src := testrepo.New(t)
				srcs = append(srcs, src)
				sd := s.w.seed("source-"+strconv.Itoa(i), "", 0)
				seeds[i], last[i] = sd, sd
				items := []*pitem{sd}
				for j := 0; j < claims; j++ {
					c := s.w.claim(fmt.Sprintf("c%d-%d", i, j), claimArgs{tmpl: "status", subject: fmt.Sprintf("urn:example:%d:%d", i, j), scope: sd.id, prev: last[i].id, state: strconv.Itoa(j)})
					last[i] = c
					items = append(items, c)
				}
				reg, err := nregistry.Open(filepath.Join(src.Root, config.Dir, "nekton"))
				if err != nil {
					t.Fatal(err)
				}
				for _, it := range items {
					if _, _, err := reg.Add(it.env); err != nil {
						t.Fatal(err)
					}
				}
			}
			cfgs := make([]*config.Config, readers)
			ks := make([][]ed25519.PublicKey, readers)
			k := s.keys(0)
			for r := range cfgs {
				ks[r] = withKey(t, k) // one key set in effect, a slot per reader (as each lane's checkout has)
				c := s.reader("reader" + strconv.Itoa(r))
				for i, src := range srcs {
					c.Raw.Federation.Sources = append(c.Raw.Federation.Sources, dirSource(t, "s"+strconv.Itoa(i), src.Root))
				}
				cfgs[r] = c
			}
			round := func(label string) {
				q0, c0 := oxigraph.QuadGraphsRead(), s.counts()
				var times []time.Duration
				for r, c := range cfgs {
					began := time.Now()
					s.prepare(c, ks[r])
					times = append(times, time.Since(began))
				}
				c1 := s.counts()
				sorted := slices.Clone(times)
				slices.Sort(sorted)
				var total time.Duration
				for _, d := range times {
					total += d
				}
				t.Logf("%s: %d readers, first %v, median %v, max %v, total %v; claim graphs read %d, scope graphs adopted %d, derived %d, built %d",
					label, readers, times[0].Round(time.Millisecond), sorted[len(sorted)/2].Round(time.Millisecond), sorted[len(sorted)-1].Round(time.Millisecond),
					total.Round(time.Millisecond), oxigraph.QuadGraphsRead()-q0, c1[0]-c0[0], c1[1]+c1[2]-c0[1]-c0[2], c1[3]-c0[3])
			}
			round("first assembly")
			for i, src := range srcs {
				c := s.w.claim(fmt.Sprintf("n%d", i), claimArgs{tmpl: "status", subject: "urn:example:new", scope: seeds[i].id, prev: last[i].id, state: "new"})
				last[i] = c
				reg, err := nregistry.Open(filepath.Join(src.Root, config.Dir, "nekton"))
				if err != nil {
					t.Fatal(err)
				}
				if _, _, err := reg.Add(c.env); err != nil {
					t.Fatal(err)
				}
			}
			round("one claim per source")
		})
	}
}

// kton-review F1 on #342: a query that has prepared its view and not yet asked keeps every graph its dataset names,
// whatever other queries of its reader or of others release meanwhile: a released graph is emptied only once no
// query of a reader that listed it is in flight.
func TestShared_AQueryInFlightKeepsTheGraphsItsViewListed(t *testing.T) {
	s := newSharedWorld(t)
	// A growing scope derived on a public copy (a copy the other reader adopts, releasing the graph its query reads), as a copy made because a query reads the
	// graph still is: a growing scope is the reader's own otherwise (TestShared_TwoReadersAdoptWhatIsBuiltAndOwnWhatGrows).
	defer oxigraph.SetKeepSharingGrowth(true)()
	s1 := s.w.seed("s1", "", 0)
	a1 := s.w.claim("a1", claimArgs{tmpl: "status", subject: "urn:example:s1", scope: s1.id, prev: s1.id, state: "1"})
	s.deliver(s1, a1)
	k := s.keys(0)
	k2 := withKey(t, k)
	r1, r2 := s.reader("r1"), s.reader("r2")
	s.prepare(r1, k)
	s.prepare(r2, k2)
	count := `SELECT (COUNT(*) AS ?n) WHERE { GRAPH ?g { ?s ?p ?o } }`
	ask := func(h *oxigraph.HeldView) string {
		t.Helper()
		r, err := h.Ask(s.ctx, count)
		if err != nil {
			t.Fatal(err)
		}
		return r.Rows[0]["n"]
	}
	// Ask A of r2 prepares and holds, and so does ask C of r1.
	a, err := s.d.HoldPrepared(s.ctx, r2, k2)
	if err != nil {
		t.Fatal(err)
	}
	c, err := s.d.HoldPrepared(s.ctx, r1, k)
	if err != nil {
		t.Fatal(err)
	}
	before, beforeC := ask(a), ask(c)
	if before == "0" {
		t.Fatal("setup: ask A reads no scope graph")
	}
	// a2 arrives: r1 derives on a copy (r2 lists the graph), then r2 adopts the copy and lets the old graph go.
	a2 := s.w.claim("a2", claimArgs{tmpl: "status", subject: "urn:example:s1", scope: s1.id, prev: a1.id, state: "2"})
	s.deliver(a2)
	s.prepare(r1, k)
	s.prepare(r2, k2)
	if got := ask(a); got != before {
		t.Errorf("ask A of r2, in flight: %s triples in its named graphs, %s when it prepared", got, before)
	}
	if got := ask(c); got != beforeC {
		t.Errorf("ask C of r1, in flight: %s triples in its named graphs, %s when it prepared", got, beforeC)
	}
	drops := oxigraph.SharedDrops()
	a.Done(s.ctx)
	c.Done(s.ctx)
	// Once the queries are done, the next release (or a sweep) empties it: nothing it held stays behind.
	a3 := s.w.claim("a3", claimArgs{tmpl: "status", subject: "urn:example:s1", scope: s1.id, prev: a2.id, state: "3"})
	s.deliver(a3)
	s.prepare(r1, k)
	s.prepare(r2, k2)
	if oxigraph.SharedDrops() < drops+2 {
		t.Errorf("after the queries ended, %d graphs were emptied, want the one they held and the one this round released", oxigraph.SharedDrops()-drops)
	}
}

// kton-review F2 on #342: a query in flight that finds its scope's graph by the graph's metadata (ADR-018 section
// 3) still finds it after its reader adopted another graph for the scope: the build that moves a scope writes a new
// generation of the reader graph, and the query reads the one its dataset names.
func TestShared_AQueryInFlightFindsItsGraphsByTheirMetadata(t *testing.T) {
	s := newSharedWorld(t)
	// A growing scope derived on a public copy (a copy the other reader adopts, moving its scope to another graph), as a copy made because a query reads the
	// graph still is: a growing scope is the reader's own otherwise (TestShared_TwoReadersAdoptWhatIsBuiltAndOwnWhatGrows).
	defer oxigraph.SetKeepSharingGrowth(true)()
	s1 := s.w.seed("s1", "", 0)
	a1 := s.w.claim("a1", claimArgs{tmpl: "status", subject: "urn:example:s1", scope: s1.id, prev: s1.id, state: "1"})
	s.deliver(s1, a1)
	k := s.keys(0)
	k2 := withKey(t, k)
	r1, r2 := s.reader("r1"), s.reader("r2")
	s.prepare(r1, k)
	s.prepare(r2, k2)
	byMeta := `PREFIX nk: <https://kton.dev/v/> SELECT (COUNT(*) AS ?n) WHERE { ?g a nk:ClaimGraph ; nk:scope ?s . GRAPH ?g { ?c ?p ?o } }`
	a, err := s.d.HoldPrepared(s.ctx, r2, k2)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Done(s.ctx)
	n := func() string {
		t.Helper()
		r, err := a.Ask(s.ctx, byMeta)
		if err != nil {
			t.Fatal(err)
		}
		return r.Rows[0]["n"]
	}
	before := n()
	if before == "0" {
		t.Fatal("setup: the query finds no graph by its metadata")
	}
	a2 := s.w.claim("a2", claimArgs{tmpl: "status", subject: "urn:example:s1", scope: s1.id, prev: a1.id, state: "2"})
	s.deliver(a2)
	s.prepare(r1, k)
	s.prepare(r2, k2)
	if got := n(); got != before {
		t.Errorf("the query in flight finds %s triples in the graphs its metadata names, %s when it prepared", got, before)
	}
}

// kton-review N1 on #342: a graph a reader let go while one of its queries still reads it is not patched in place
// by the reader that lists it now, though no other mark lists it: that reader derives on a copy.
func TestShared_AGraphAQueryInFlightReadsIsNotPatchedInPlace(t *testing.T) {
	s := newSharedWorld(t)
	s1 := s.w.seed("s1", "", 0)
	a1 := s.w.claim("a1", claimArgs{tmpl: "status", subject: "urn:example:s1", scope: s1.id, prev: s1.id, state: "1"})
	s.deliver(s1, a1)
	k, kk := s.keys(0), s.keys(0, 1)
	r1, r2 := s.reader("r1"), s.reader("r2")
	v1 := s.prepare(r1, k)
	v2 := s.prepare(r2, kk) // the second key signs nothing yet: the same identity, the same graph
	g0 := s.listing(v1, s1).Graph
	if s.listing(v2, s1).Graph != g0 {
		t.Fatalf("setup: r2 lists %s, r1 %s", s.listing(v2, s1).Graph, g0)
	}
	a, err := s.d.HoldPrepared(s.ctx, r2, kk)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Done(s.ctx)
	count := `SELECT (COUNT(*) AS ?n) WHERE { GRAPH ?g { ?s ?p ?o } }`
	ask := func() string {
		t.Helper()
		r, err := a.Ask(s.ctx, count)
		if err != nil {
			t.Fatal(err)
		}
		return r.Rows[0]["n"]
	}
	before := ask()
	// The second key co-signs a1: r2's identity for s1 moves, it derives its own graph and lets g0 go.
	s.deliver(s.w.cosign("a1co", a1, 1))
	if v2 = s.prepare(r2, kk); s.listing(v2, s1).Graph == g0 {
		t.Fatal("setup: r2 still lists g0")
	}
	// A claim for r1, which alone lists g0 now; ask A of r2 still reads it.
	a2 := s.w.claim("a2", claimArgs{tmpl: "status", subject: "urn:example:s1", scope: s1.id, prev: a1.id, state: "2"})
	s.deliver(a2)
	c0 := s.counts()
	v1 = s.prepare(r1, k)
	c1 := s.counts()
	if c1[1] != c0[1] || c1[2] != c0[2]+1 || s.listing(v1, s1).Graph == g0 {
		t.Fatalf("r1: %d in place, %d copies; want a copy, a query of r2 still reads g0", c1[1]-c0[1], c1[2]-c0[2])
	}
	if got := ask(); got != before {
		t.Errorf("ask A of r2 reads %s triples, %s when it prepared", got, before)
	}
	s.same("r1 on a copy", r1, k, v1)
}
