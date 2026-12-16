//go:build docker

package oxigraph_test

import (
	"context"
	"crypto/ed25519"
	crand "crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	nregistry "kton.dev/nekton/registry"
	"kton.dev/plankton/core"

	"github.com/kton-protocol/kton-cockpit/cockpit/source"
	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
	"github.com/kton-protocol/kton-cockpit/internal/config"
	"github.com/kton-protocol/kton-cockpit/internal/index/oxigraph"
)

// ADR-022 D1.5, the guard: a view patched by what arrived equals, as sets of triples, a full build of the
// same registries. A world of signed records is made once (seeds with a parent, chained claims of three
// signers, replacements of every kind, co-signatures, unscoped claims); then random sequences deliver
// them to three registries (the own one and two federation sources) in random order and at random steps,
// and after every step the view the patch made is held against a fresh full build.

const (
	statusTemplate = `{"name": "%s", "target": "either", "predicate": "https://example.test/v/%s", "replace": "previous",
  "fields": {"state": {"type": "%s", "required": true}}}`
)

type pitem struct {
	id     string // sha256:<hex>
	env    core.Envelope
	name   string
	twinOf string // the claim a co-signature repeats, by name
	isSeed bool
	args   claimArgs
}

type claimArgs struct {
	tmpl, subject, scope, prev, state, replaces, when string
	key                                               int
}

type world struct {
	t      *testing.T
	x      *testrepo.Repo
	keys   []string // key files: trusted, trusted, untrusted
	items  []*pitem
	byName map[string]*pitem
	n      int
}

func (w *world) nek(args ...string) string {
	w.t.Helper()
	cmd := exec.Command(filepath.Join(w.x.Bin, "nekton"), args...)
	cmd.Dir = w.x.Root
	cmd.Env = append(os.Environ(), "NEKTON_DIR="+filepath.Join(w.x.Root, config.Dir, "nekton"),
		"NEKTON_TEMPLATES="+filepath.Join(w.x.Root, config.Dir, "templates"))
	out, err := cmd.Output()
	if err != nil {
		w.t.Fatalf("nekton %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

func (w *world) when() string {
	w.n++
	return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC).Add(time.Duration(w.n) * time.Second).Format(time.RFC3339)
}

func (w *world) read(file string) core.Envelope {
	w.t.Helper()
	b, err := os.ReadFile(file)
	if err != nil {
		w.t.Fatal(err)
	}
	var env core.Envelope
	if err := json.Unmarshal(b, &env); err != nil {
		w.t.Fatal(err)
	}
	return env
}

func (w *world) seed(name, parent string, key int) *pitem {
	w.t.Helper()
	out := filepath.Join(w.t.TempDir(), name+".dsse.json")
	args := []string{"seed", name, "--sign", w.keys[key], "--print-id", "--when", w.when(), "-o", out}
	if parent != "" {
		args = append(args, "--parent", parent)
	}
	it := &pitem{id: w.nek(args...), name: name, isSeed: true}
	it.env = w.read(out)
	w.add(it)
	return it
}

func (w *world) claim(name string, a claimArgs) *pitem {
	w.t.Helper()
	if a.when == "" {
		a.when = w.when()
	}
	out := filepath.Join(w.t.TempDir(), name+".dsse.json")
	args := []string{"annotate", a.subject, "--template", a.tmpl, "--set", "state=" + a.state,
		"--sign", w.keys[a.key], "--by", "world", "--print-id", "--when", a.when, "-o", out}
	if a.scope != "" {
		args = append(args, "--scope", a.scope, "--prev", a.prev)
	}
	if a.replaces != "" {
		args = append(args, "--set", "replaces="+a.replaces)
	}
	it := &pitem{id: w.nek(args...), name: name, args: a}
	it.env = w.read(out)
	w.add(it)
	return it
}

// cosign signs the same statement again with another key: the same claim id, one more signature.
func (w *world) cosign(name string, of *pitem, key int) *pitem {
	a := of.args
	a.key = key
	it := w.claim(name, a)
	it.twinOf = of.name
	if it.id != of.id {
		w.t.Fatalf("a co-signature of %s has another id: %s vs %s", of.name, it.id, of.id)
	}
	return it
}

func (w *world) add(it *pitem) {
	w.items = append(w.items, it)
	if it.twinOf == "" {
		w.byName[it.name] = it
	}
}

// build makes the world: a prologue that has every case the patch must get right, and a random tail.
func buildWorld(t *testing.T, rnd *rand.Rand) *world {
	x := testrepo.New(t)
	for _, tm := range []struct{ name, typ string }{{"status", "string"}, {"status2", "string"}, {"unknown", "string"}} {
		path := filepath.Join(x.Root, config.Dir, "templates", tm.name+".json")
		if err := os.WriteFile(path, []byte(fmt.Sprintf(statusTemplate, tm.name, tm.name, tm.typ)), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	w := &world{t: t, x: x, byName: map[string]*pitem{}}
	w.keys = []string{x.Key(testrepo.SessionID + "-claims"), filepath.Join(x.Keys, "k2.key"), filepath.Join(x.Keys, "k3.key")}
	w.nek("keygen", filepath.Join(x.Keys, "k2"))
	w.nek("keygen", filepath.Join(x.Keys, "k3"))

	s1 := w.seed("s1", "", 0)
	s2 := w.seed("s2", s1.id, 1)
	s3 := w.seed("s3", "", 2) // its seed no trusted key signed
	last := map[string]string{s1.id: s1.id, s2.id: s2.id, s3.id: s3.id}
	n := 0
	say := func(name, scope string, key int, tmpl, subject string, replaces string) *pitem {
		n++
		a := claimArgs{tmpl: tmpl, subject: subject, scope: scope, state: strconv.Itoa(n), key: key, replaces: replaces}
		if scope != "" {
			a.prev = last[scope]
		}
		it := w.claim(name, a)
		if scope != "" {
			last[scope] = it.id
		}
		return it
	}
	a1 := say("a1", s1.id, 0, "status", "urn:example:s1", "")
	a2 := say("a2", s1.id, 1, "status", "urn:example:s1", "")
	say("r1", s1.id, 0, "status", "urn:example:s1", a1.id)  // same signer replaces
	say("r2", s1.id, 0, "status", "urn:example:s1", a2.id)  // another signer: no retirement
	say("r3", s1.id, 0, "status2", "urn:example:s1", a1.id) // another template
	say("b1", s2.id, 0, "status", "urn:example:s2", "")
	say("b2", s2.id, 1, "unknown", "urn:example:s2", "")
	say("c1", s3.id, 0, "status", "urn:example:s3", "")
	u1 := say("u1", "", 0, "status", "urn:example:u", "")
	u2 := say("u2", "", 2, "status", "urn:example:u", "") // an untrusted claim ...
	w.cosign("u2co", u2, 0)                               // ... that a trusted key signs too: it becomes visible
	w.cosign("a1co", a1, 1)
	say("u3", "", 0, "status", "urn:example:u", u1.id)
	// For a key that joins trust (ADR-025 D3): the third key's claims, a trusted claim replacing one of them,
	// one of them replacing a trusted claim, and its co-signature of a trusted claim another replaces.
	v1 := say("v1", "", 2, "status", "urn:example:v", "")
	say("v2", "", 0, "status", "urn:example:v", v1.id)
	say("v3", "", 2, "status", "urn:example:u", u1.id)
	w.cosign("a2k3", a2, 2)

	// A random tail: more claims in random scopes (a branch when it chains to an earlier one), replacements,
	// co-signatures, another seed under a scope.
	scopes := []*pitem{s1, s2, s3}
	if rnd.IntN(2) == 0 {
		s4 := w.seed("s4", s2.id, 0)
		last[s4.id] = s4.id
		scopes = append(scopes, s4)
	}
	status := []*pitem{a1, a2}
	for i := 0; i < 6+rnd.IntN(5); i++ {
		name := "t" + strconv.Itoa(i)
		switch rnd.IntN(5) {
		case 0:
			old := status[rnd.IntN(len(status))]
			tm := []string{"status", "status2"}[rnd.IntN(2)]
			sc := scopes[rnd.IntN(len(scopes))]
			status = append(status, say(name, sc.id, rnd.IntN(3), tm, old.args.subject, old.id))
		case 1:
			var cands []*pitem
			for _, it := range w.items {
				if it.twinOf == "" && it.args.tmpl != "" && it.args.key != 0 {
					cands = append(cands, it)
				}
			}
			if len(cands) > 0 {
				w.cosign(name+"co", cands[rnd.IntN(len(cands))], 0)
			}
		case 2:
			say(name, "", rnd.IntN(3), "status", "urn:example:u", "")
		default:
			sc := scopes[rnd.IntN(len(scopes))]
			if rnd.IntN(4) == 0 { // chained to an earlier claim of the scope: a branch
				var in []string
				for _, it := range w.items {
					if it.args.scope == sc.id {
						in = append(in, it.id)
					}
				}
				if len(in) > 0 {
					last[sc.id] = in[rnd.IntN(len(in))]
				}
			}
			status = append(status, say(name, sc.id, rnd.IntN(3), "status", "urn:example:"+strconv.Itoa(rnd.IntN(3)), ""))
		}
	}
	return w
}

type delivery struct {
	item *pitem
	reg  int
}

func hexPub(t *testing.T, keyFile string) string {
	t.Helper()
	b, err := os.ReadFile(strings.TrimSuffix(keyFile, ".key") + ".pub")
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(b))
}

type harness struct {
	t   *testing.T
	ctx context.Context
	d   *oxigraph.Daemon
	cfg *config.Config
	ks  []ed25519.PublicKey
	log []string
	// readers, when set, are the repositories whose views each step holds against a full build; without,
	// the one reader is cfg under ks.
	readers []*reader
	// contents is, per public identity of a scope graph any reader or reference listed, the content it had
	// (ADR-025 D2.1, soundness: equal identities, equal graphs).
	contents map[string]string
}

// reader is one repository root reading the store: its configuration (federation and trust folder) and the
// keys it trusts, read again at every step so that a key file added to its trust folder shows. cfgf, when set,
// gives the configuration at each step instead of cfg; twin names a reader with the same inputs that reads just
// before it: its path is the twin's, and every scope graph it lists that is not its own (ADR-025 D2.1) is the
// twin's.
type reader struct {
	name string
	cfg  *config.Config
	cfgf func() *config.Config
	ks   func() []ed25519.PublicKey
	twin *reader
	// slot is the view the reader read at the last step.
	slot string
}

func (r *reader) config() *config.Config {
	if r.cfgf != nil {
		return r.cfgf()
	}
	return r.cfg
}

func (h *harness) note(s string) { h.log = append(h.log, s) }

func (h *harness) fail(format string, a ...any) {
	h.t.Helper()
	h.t.Fatalf("%s\nsteps so far:\n  %s", fmt.Sprintf(format, a...), strings.Join(h.log, "\n  "))
}

// step brings each reader's view up to date and holds it against a full build of the same registries, built
// into a fresh slot (a trusted key nobody signed with makes another slot, and reads every registry whole).
// wants says which path each reader's view should take, the last one for the readers after it: "patch" (no
// full build), "join" (seeded from the root's predecessor and patched, ADR-025 D3), "full" (one, no patch).
func (h *harness) step(label string, wants ...string) {
	h.t.Helper()
	h.note(label + " -> " + strings.Join(wants, "/"))
	readers := h.readers
	if len(readers) == 0 {
		readers = []*reader{{name: "A", cfg: h.cfg, ks: func() []ed25519.PublicKey { return h.ks }}}
	}
	for i, r := range readers {
		at := i
		if r.twin != nil {
			at = slices.Index(readers, r.twin) // a twin's path is its twin's
		}
		want := wants[min(at, len(wants)-1)]
		f0, p0 := oxigraph.Builds()
		s0 := oxigraph.JoinSeeds()
		ks := r.ks()
		cfg := r.config()
		got, err := h.d.Prepare(h.ctx, cfg, ks)
		if err != nil {
			h.fail("%s: reader %s: %v", label, r.name, err)
		}
		r.slot = got.Slot
		f1, p1 := oxigraph.Builds()
		s1 := oxigraph.JoinSeeds()
		if os.Getenv("COCKPIT_PROP_DEBUG") != "" {
			ad, ip, cp, bu, _ := oxigraph.SharedCounts()
			h.t.Logf("%s: reader %s: slot %s full %d patch %d seeds %d fallback %q (adopted %d in place %d copies %d built %d so far)", label, r.name, got.Slot[:6], f1-f0, p1-p0, s1-s0, oxigraph.LastFallback(), ad, ip, cp, bu)
		}
		switch want {
		case "patch":
			if f1 != f0 || s1 != s0 {
				h.fail("%s: reader %s: %d full builds and %d seeds (%q), want the patch path", label, r.name, f1-f0, s1-s0, oxigraph.LastFallback())
			}
		case "join":
			if f1 != f0 || p1 != p0+1 || s1 != s0+1 {
				h.fail("%s: reader %s: %d full builds, %d patches, %d seeds (%q), want one patch seeded from the predecessor", label, r.name, f1-f0, p1-p0, s1-s0, oxigraph.LastFallback())
			}
		case "full":
			if f1 != f0+1 || p1 != p0 {
				h.fail("%s: reader %s: %d full and %d patch builds, want one full", label, r.name, f1-f0, p1-p0)
			}
		}
		h.trustedOnly(label, r.name, got, ks)
		mine := h.listings(label, got.Slot)
		if r.twin != nil {
			// Readers whose inputs are equal share every graph that is not one of their own (ADR-025 D2.1). A scope
			// that grew while both listed its graph is the own of the one that derived it first (patch.go), and the
			// other patches the graph it lists alone; neither lists the other's own.
			theirs := h.listings(label, r.twin.slot)
			for sc, l := range mine {
				if theirs[sc].Private {
					if theirs[sc].Graph == l.Graph {
						h.fail("%s: reader %s lists %s for scope %s, its twin %s's own", label, r.name, l.Graph, sc, r.twin.name)
					}
					continue
				}
				if !l.Private && theirs[sc].Graph != l.Graph {
					h.fail("%s: reader %s lists %s for scope %s, its twin %s lists %s: equal inputs share their graphs", label, r.name, l.Graph, sc, r.twin.name, theirs[sc].Graph)
				}
			}
		}
		pub, _, _ := ed25519.GenerateKey(crand.Reader)
		// Under another root: a fresh slot read by this repository's root would supersede the view under test,
		// which would then be dropped (superseded.go). The reference root's own predecessor trusted another
		// fresh key, which is a swap: a full build (ADR-025 D3.2). The reference shares nothing: every scope
		// graph of it is projected for it alone, so a graph the reader adopted is held against its own build.
		ref := *cfg
		ref.RepoRoot += "-reference"
		undo := oxigraph.SetShareNothing(true)
		fresh, err := h.d.Prepare(h.ctx, &ref, append(append([]ed25519.PublicKey{}, ks...), pub))
		undo()
		if err != nil {
			h.fail("%s: reader %s: the full build: %v", label, r.name, err)
		}
		if f2, _ := oxigraph.Builds(); f2 != f1+1 {
			h.fail("%s: reader %s: the reference was not built whole", label, r.name)
		}
		if fresh.Slot == got.Slot {
			h.fail("%s: reader %s: the full build is in the same slot", label, r.name)
		}
		h.same(label+" (reader "+r.name+")", got, fresh)
		// The reference's identities are the reader's (a key that verifies nothing changes none), graph by graph.
		theirs := h.listings(label, fresh.Slot)
		for sc, l := range mine {
			if theirs[sc].Public != l.Public {
				h.fail("%s: reader %s: scope %s has identity %s, the reference %s", label, r.name, sc, l.Public, theirs[sc].Public)
			}
		}
		h.sound(label+" (reader "+r.name+")", got.Slot, mine)
		h.sound(label+" (reference of "+r.name+")", fresh.Slot, theirs)
	}
}

// listings are the scope graphs slot's view lists.
func (h *harness) listings(label, slot string) map[string]oxigraph.Listing {
	h.t.Helper()
	ls, err := h.d.Listings(h.ctx, slot)
	if err != nil {
		h.fail("%s: %v", label, err)
	}
	return ls
}

// trustedOnly holds ADR-025 D2.4 against a view: every nk:signer in every graph it lists is a key it trusts.
func (h *harness) trustedOnly(label, name string, v *oxigraph.PreparedView, ks []ed25519.PublicKey) {
	h.t.Helper()
	trusted := map[string]bool{}
	for _, k := range ks {
		trusted[core.KeyIDHex(k)] = true
	}
	var gs []string
	for _, g := range v.Scopes {
		gs = append(gs, g, oxigraph.SideIRI(g))
	}
	signers, err := h.d.SignersIn(h.ctx, gs)
	if err != nil {
		h.fail("%s: %v", label, err)
	}
	for g, kids := range signers {
		for _, k := range kids {
			if !trusted[k] {
				h.fail("%s: reader %s lists %s, signed by %s, a key it does not trust", label, name, g, k)
			}
		}
	}
}

// sound holds the soundness of ADR-025 D2.1 across every view and step: each identity a view lists has the one
// content every other listing of it had.
func (h *harness) sound(label, slot string, ls map[string]oxigraph.Listing) {
	h.t.Helper()
	if h.contents == nil {
		h.contents = map[string]string{}
	}
	for sc, l := range ls {
		var lines []string
		for _, g := range []string{l.Graph, oxigraph.SideIRI(l.Graph)} {
			qs, err := h.d.GraphQuads(h.ctx, g)
			if err != nil {
				h.fail("%s: %v", label, err)
			}
			for _, q := range qs {
				lines = append(lines, g[len(l.Graph):]+" "+oxigraph.QuadKey(q))
			}
		}
		sort.Strings(lines)
		c := strings.Join(lines, "\n")
		// A graph of the reader's own (a replacement from another scope, Q8) has the slot in its identity, and the
		// heads and attestations of the scopes it is replaced into from: its content also depends on those
		// replacements and their signers, which the public identity does not name.
		if was, ok := h.contents[l.Identity]; ok && was != c {
			h.fail("%s: scope %s's identity %s was listed with other content before (unsound)", label, sc, l.Identity)
		}
		h.contents[l.Identity] = c
	}
}

func (h *harness) same(label string, a, b *oxigraph.PreparedView) {
	h.t.Helper()
	canon := map[string]func(string) string{}
	norm := func(slot, s string) string {
		if canon[slot] == nil {
			c, err := h.d.Canonical(h.ctx, slot)
			if err != nil {
				h.fail("%s: %v", label, err)
			}
			canon[slot] = c
		}
		return canon[slot](s)
	}
	graphs := func(v *oxigraph.PreparedView) map[string]map[string]bool {
		names, err := h.d.ViewGraphs(h.ctx, v.Slot)
		if err != nil {
			h.fail("%s: %v", label, err)
		}
		out := map[string]map[string]bool{}
		for name, g := range names {
			qs, err := h.d.GraphQuads(h.ctx, g)
			if err != nil {
				h.fail("%s: %v", label, err)
			}
			set := map[string]bool{}
			for _, q := range qs {
				set[norm(v.Slot, oxigraph.QuadKey(q))] = true
			}
			out[name] = set
		}
		return out
	}
	ga, gb := graphs(a), graphs(b)
	for g, sa := range ga {
		sb := gb[g]
		if sb == nil {
			h.fail("%s: graph %s is in the patched view and not in the full build", label, g)
		}
		diff(h, label, g, "patched", "full", sa, sb)
		diff(h, label, g, "full", "patched", sb, sa)
	}
	for g := range gb {
		if ga[g] == nil {
			h.fail("%s: graph %s is in the full build and not in the patched view", label, g)
		}
	}
	lines := func(v *oxigraph.PreparedView) map[string]bool {
		out := map[string]bool{}
		for _, n := range v.Named {
			out[norm(v.Slot, "named "+n)] = true
		}
		for _, n := range v.Scopes {
			out[norm(v.Slot, "scope "+n)] = true
		}
		for _, g := range v.Graphs {
			b, _ := json.Marshal(g)
			out[norm(v.Slot, "graph "+string(b))] = true
		}
		return out
	}
	diff(h, label, "the kept dataset", "patched", "full", lines(a), lines(b))
	diff(h, label, "the kept dataset", "full", "patched", lines(b), lines(a))
	if len(a.Graphs) != len(b.Graphs) || len(a.Named) != len(b.Named) {
		h.fail("%s: the kept dataset has %d/%d graphs and %d/%d named graphs (patched/full)", label, len(a.Graphs), len(b.Graphs), len(a.Named), len(b.Named))
	}
	for i := range a.Graphs {
		x, _ := json.Marshal(a.Graphs[i])
		y, _ := json.Marshal(b.Graphs[i])
		if norm(a.Slot, string(x)) != norm(b.Slot, string(y)) {
			h.fail("%s: the kept graphs differ in order or content at %d: %s vs %s", label, i, x, y)
		}
	}
}

func diff(h *harness, label, g, an, bn string, a, b map[string]bool) {
	h.t.Helper()
	var only []string
	for k := range a {
		if !b[k] {
			only = append(only, k)
		}
	}
	if len(only) > 0 {
		sort.Strings(only)
		only = only[:min(len(only), 4)]
		var other []string
		for k := range b {
			if !a[k] {
				other = append(other, k)
			}
		}
		sort.Strings(other)
		if len(other) > 0 {
			only = append(only, "AGAINST the "+bn+" view's:")
			only = append(only, other[:min(len(other), 4)]...)
		}
		h.fail("%s: graph %s: %d triples in the %s view and not in the %s one (first: %s)", label, g, len(only), an, bn, strings.Join(only, "\n   "))
	}
}

func TestOxigraph_APatchedViewIsAFullBuild(t *testing.T) {
	seeds := []uint64{1}
	if s := os.Getenv("COCKPIT_PROP_SEED"); s != "" {
		n, _ := strconv.ParseUint(s, 10, 64)
		seeds = []uint64{n}
	} else {
		now := uint64(time.Now().UnixNano())
		seeds = append(seeds, now%1000003, (now/7)%1000003)
	}
	for _, seed := range seeds {
		t.Run("seed"+strconv.FormatUint(seed, 10), func(t *testing.T) { propertyRun(t, seed, nil, false) })
	}
}

// A source leaves the federation and comes back, at random steps, while records keep arriving in every
// registry, its own included: the view of each federation is then patched or rebuilt over the view it had when
// it last read through that set of sources, and still equals a full build (cockpit-runtime, 02.12.: a view
// rebuilt after a source left held a fifth of its claims).
func TestOxigraph_AViewAfterASourceLeftIsAFullBuild(t *testing.T) {
	seeds := []uint64{1, 2}
	if s := os.Getenv("COCKPIT_PROP_SEED"); s != "" {
		n, _ := strconv.ParseUint(s, 10, 64)
		seeds = []uint64{n}
	} else {
		seeds = append(seeds, uint64(time.Now().UnixNano())%1000003)
	}
	for _, seed := range seeds {
		t.Run("seed"+strconv.FormatUint(seed, 10), func(t *testing.T) { propertyRun(t, seed, nil, true) })
		// As before a superseded view was dropped right away (v0.5.16, where the report came from): the view the
		// federation had before the source joined is still there when it leaves, and is brought up to date.
		t.Run("kept/seed"+strconv.FormatUint(seed, 10), func(t *testing.T) {
			defer oxigraph.SetDropSuperseded(false)()
			propertyRun(t, seed, nil, true)
		})
	}
}

// The cases the patch has a rule for, each in the one order that needs it (the random sequences find them
// by chance; these do not leave it to chance). A step is the deliveries made before the view is read again,
// written record@registry (A the own registry, B and C the federation's sources).
func TestOxigraph_APatchedViewNeedsEachNeighbourAndEachArrival(t *testing.T) {
	for _, tc := range []struct {
		name  string
		steps [][]string
	}{
		{"a co-signature of a replaced claim ends the replacement's effect",
			[][]string{{"s1@A", "a1@A", "a2@A"}, {"r1@A", "r3@A"}, {"a1co@A"}, {"r2@A"}}},
		{"a replacement held before the claim it replaces, which arrives in another registry",
			[][]string{{"u3@A"}, {"u1@B"}, {"u2@C"}, {"u2co@A"}}},
		{"a seed arriving in a second registry names it among its scope's sources",
			[][]string{{"s1@A", "a1@A"}, {"s1@B"}, {"s1@C", "s2@A"}, {"s2@B", "b1@C"}}},
		{"a claim every registry holds waiting is admitted by its seed arriving in another, with its successors",
			[][]string{{"a1@A", "a2@B", "r1@C"}, {"s1@A"}, {"r2@B", "r3@B"}}},
		{"a claim of an untrusted key that a trusted key signs too becomes visible, old as its record is",
			[][]string{{"s3@A", "c1@A"}, {"u2@B", "u1@A"}, {"u2co@C"}, {"u3@A"}}},
		// ADR-025 D3: a registry or a key that joins is a patch from the root's predecessor view.
		{"a registry that joins brings its own scope and the seed a held claim waits for",
			[][]string{{"a1@A", "a2@A", "s1@D", "s2@D", "b1@D"}, {"+D"}, {"r1@D", "r2@A"}}},
		{"a registry that joins co-signs a held claim and replaces claims of another registry",
			[][]string{{"s1@A", "a1@A", "a2@A", "u1@B"}, {"a1co@D", "r1@D", "r2@D", "u3@D"}, {"+D"}}},
		{"a key that joins brings its claims, its co-signature and replacements both ways",
			[][]string{{"s1@A", "a1@A", "a2@A", "r2@A", "u1@A", "u3@B", "v1@A", "v2@B", "v3@C", "s3@A", "c1@A", "u2@B"},
				{"a2k3@C"}, {"trust:k3"}, {"untrust:k3", "trust:fresh"}}},
		{"a key another reader trusted first: its attestations arrived before the view was built",
			[][]string{{"s1@B", "a1@B", "a2@B", "v1@B", "u1@B", "v3@B", "s3@B", "c1@B"}, {"trust:k3@A2"}, {"a2k3@B", "r2@A"}, {"trust:k3"}}},
		{"a second reader joins two registries at once, the first one",
			[][]string{{"s1@C", "a1@C", "s2@D", "b1@B", "a2@D"}, {"+C@A2", "+D@A2", "+D"}, {"r1@C", "r2@D"}}},
		{"a swap of a registry is a full build",
			[][]string{{"s1@B", "a1@C", "s2@D"}, {"-C", "+D"}, {"b1@D"}}},
	} {
		t.Run(tc.name, func(t *testing.T) { propertyRun(t, 1, tc.steps, false) })
	}
	// In another world: seed 211594's.
	t.Run("a co-signature by the replaced claim's signer of a claim replacing into another scope", func(t *testing.T) {
		propertyRun(t, 211594, crossCoSign, false)
	})
}

// crossCoSign is the order of seed 211594's world (COCKPIT_PROP_SEED=211594 failed on 5348b06) in which t1, a
// claim of scope s3 by the second key, replaces t0, a claim of scope s2 by the first, and the first key then
// co-signs t1 (t4co): t0 gains nk:replacedBy t1 in s2's graph, the reader's own (ADR-025 Q8). s2's identity named
// only its own heads and attestations and stayed: the patch refused the view, and the full build it fell back to
// kept the graph listed under that identity, without the nk:replacedBy.
var crossCoSign = [][]string{{"s2@A", "b1@A", "b2@A", "t0@A", "s3@A", "c1@A", "t1@A"}, {"t4co@A"}, {"t3@A"}}

// A full build over the view its slot lists already (as when the kept view is gone) keeps a graph listed under the
// identity it computes, so a co-signature of a claim replacing into the graph from another scope must move that
// identity: crossCoSign, every step built whole.
func TestOxigraph_AWholeBuildKeepsNoGraphAReplacersCoSignatureChanged(t *testing.T) {
	defer oxigraph.SetNoPatch(true)()
	allFull = true
	defer func() { allFull = false }()
	propertyRun(t, 211594, crossCoSign, false)
}

// allFull makes every step of a run want a full build.
var allFull bool

// dirSource is a federation source of kind dir at root.
func dirSource(t *testing.T, name, root string) source.Spec {
	t.Helper()
	var spec source.Spec
	sb, _ := json.Marshal(map[string]string{"name": name, "kind": "dir", "path": root})
	if err := json.Unmarshal(sb, &spec); err != nil {
		t.Fatal(err)
	}
	return spec
}

func withoutSource(cfg *config.Config, name string) {
	var keep []source.Spec
	for _, s := range cfg.Raw.Federation.Sources {
		if s.Name != name {
			keep = append(keep, s)
		}
	}
	cfg.Raw.Federation.Sources = keep
}

// The paths a step's view may take, in the order a step's changes can only raise them.
var pathRank = map[string]int{"patch": 0, "join": 1, "full": 2}

// propertyRun delivers a random world step by step; with toggle, source C leaves and rejoins A's federation at
// random steps.
func propertyRun(t *testing.T, seed uint64, script [][]string, toggle bool) {
	ctx := context.Background()
	t.Setenv("COCKPIT_INDEX_DIR", t.TempDir())
	rnd := rand.New(rand.NewPCG(seed, seed*7+1))
	w := buildWorld(t, rnd)
	// The sweeps between steps draw from their own source, so a seed's world and steps stay what they were.
	sweeps := rand.New(rand.NewPCG(seed, seed*13+5))

	// A, B and C as before; D is a registry that joins A's federation later (ADR-025 D3), E one that a swap
	// brings.
	a, b, c, dd, e := testrepo.New(t), testrepo.New(t), testrepo.New(t), testrepo.New(t), testrepo.New(t)
	// A trusts the world's two keys and the plankton keys of B, C and D.
	self := filepath.Join(a.Root, config.Dir, "keys", "self")
	trust := func(name, hexKey string) {
		if err := os.WriteFile(filepath.Join(self, name+".pub"), []byte(hexKey+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	untrust := func(name string) {
		if err := os.Remove(filepath.Join(self, name+".pub")); err != nil {
			t.Fatal(err)
		}
	}
	trust("w1", hexPub(t, w.keys[0]))
	trust("w2", hexPub(t, w.keys[1]))
	for name, r := range map[string]*testrepo.Repo{"pb": b, "pc": c, "pd": dd} {
		trust(name, hexPub(t, r.Key(testrepo.SessionID)))
	}
	tmplA := filepath.Join(a.Root, config.Dir, "templates")
	writeStatus := func(typ string) {
		for _, n := range []string{"status", "status2"} {
			if err := os.WriteFile(filepath.Join(tmplA, n+".json"), []byte(fmt.Sprintf(statusTemplate, n, n, typ)), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	writeStatus("string")
	ac, bc, cc, dc := indexed(t, a), indexed(t, b), indexed(t, c), indexed(t, dd)
	ac.Raw.Federation.Sources = append(ac.Raw.Federation.Sources, dirSource(t, "b", b.Root), dirSource(t, "c", c.Root))
	d, err := oxigraph.Ensure(ctx, ac)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { oxigraph.Stop(context.Background(), ac) })
	// A second reader of the same store (ADR-025 D3.3): another root, with A's trust folder less the world's
	// second key, reading only B at first.
	a2 := sameRoot(ac, ac.RepoRoot+"-r2")
	a2.Raw.Federation.Sources = []source.Spec{dirSource(t, "b", b.Root)}
	w2 := hexPub(t, w.keys[1])
	var a2extra []ed25519.PublicKey // keys A2 trusts besides its folder's
	a2k3 := false
	// A third reader with A's inputs under another root (ADR-025 D3.3 "a second and a third reader"): it reads after
	// A at every step, so whatever A derived it adopts. It trusts one more key, which verifies nothing: another
	// slot, the same identities.
	readerA := &reader{name: "A", cfg: ac, ks: func() []ed25519.PublicKey { return keys(t, ac) }}
	a3extra, _, _ := ed25519.GenerateKey(crand.Reader)
	h := &harness{t: t, ctx: ctx, d: d, readers: []*reader{
		readerA,
		{name: "A2", cfg: a2, ks: func() []ed25519.PublicKey {
			var out []ed25519.PublicKey
			for _, k := range keys(t, a2) {
				if hex.EncodeToString(k) != w2 {
					out = append(out, k)
				}
			}
			return append(out, a2extra...)
		}},
		{name: "A3", cfgf: func() *config.Config { return sameRoot(ac, ac.RepoRoot+"-r3") }, ks: func() []ed25519.PublicKey { return append(keys(t, ac), a3extra) },
			twin: readerA},
	}}
	dirs := []string{ac.NektonDir, bc.NektonDir, cc.NektonDir, dc.NektonDir}
	names := []string{"A", "B", "C", "D"}
	repos := []*testrepo.Repo{a, b, c, dd}
	cfgs := []*config.Config{ac, bc, cc, dc}
	t.Logf("seed %d: %d records in the world", seed, len(w.items))

	// change applies one change of the readers' inputs and raises want, each reader's expected path:
	//   +D, -C, +E       a source joins or leaves A's federation
	//   +C@A2, +D@A2     a source joins A2's
	//   trust:k3         the world's third key joins the shared trust folder (both readers)
	//   trust:k3@A2      it joins A2's trust alone: the registries A2 reads are attributed under it, so a
	//                    later join of the key to A finds attestations that arrived before A's view was built
	//   untrust:k3, untrust:w2, trust:fresh
	want := []string{"patch", "patch"}
	raise := func(i int, p string) {
		if pathRank[p] > pathRank[want[i]] {
			want[i] = p
		}
	}
	change := func(op string) bool {
		switch op {
		case "+D":
			ac.Raw.Federation.Sources = append(ac.Raw.Federation.Sources, dirSource(t, "d", dd.Root))
			raise(0, "join")
		case "+E":
			ac.Raw.Federation.Sources = append(ac.Raw.Federation.Sources, dirSource(t, "e", e.Root))
			raise(0, "join")
		case "-C":
			withoutSource(ac, "c")
			raise(0, "full")
		case "+C@A2":
			a2.Raw.Federation.Sources = append(a2.Raw.Federation.Sources, dirSource(t, "c", c.Root))
			raise(1, "join")
		case "+D@A2":
			a2.Raw.Federation.Sources = append(a2.Raw.Federation.Sources, dirSource(t, "d", dd.Root))
			raise(1, "join")
		case "trust:k3":
			trust("w3", hexPub(t, w.keys[2]))
			raise(0, "join")
			if !a2k3 {
				raise(1, "join")
			}
			a2k3 = true
		case "trust:k3@A2":
			b, err := hex.DecodeString(hexPub(t, w.keys[2]))
			if err != nil {
				t.Fatal(err)
			}
			a2extra = append(a2extra, ed25519.PublicKey(b))
			a2k3 = true
			raise(1, "join")
		case "untrust:k3":
			untrust("w3")
			a2extra, a2k3 = nil, false
			raise(0, "full")
			raise(1, "full")
		case "untrust:w2":
			untrust("w2")
			raise(0, "full") // A2 never trusted it: only a name less for its labels
		case "trust:fresh":
			pub, _, _ := ed25519.GenerateKey(crand.Reader)
			trust("fresh", hex.EncodeToString(pub))
			raise(0, "join")
			raise(1, "join")
		default:
			return false
		}
		return true
	}
	stepAll := func(label string) {
		t.Helper()
		// A sweep between steps (ADR-025 D2.6) empties only what no view lists: the answers stay those of a full
		// build. It drops no view a reader reads through (none is unread for a century, none superseded).
		if sweeps.IntN(2) == 0 {
			rep, err := d.Sweep(ctx, nil, nil, 100*365*24*time.Hour)
			if err != nil {
				h.fail("a sweep before %s: %v", label, err)
			}
			h.note(fmt.Sprintf("swept: %d views, %d shared graphs", len(rep.Views), rep.Shared))
		}
		if toggle && label != "the empty federation" {
			want[0] = "" // a federation that changed is built or patched over the view it had before
		}
		if allFull {
			want = []string{"full", "full"}
		}
		h.step(label, want...)
		want = []string{"patch", "patch"}
	}

	want = []string{"full", "full"}
	stepAll("the empty federation")
	if script != nil {
		at := map[string]int{"A": 0, "B": 1, "C": 2, "D": 3}
		for _, group := range script {
			for _, dv := range group {
				if change(dv) {
					continue
				}
				name, reg, _ := strings.Cut(dv, "@")
				it := w.byName[name]
				if it == nil {
					for _, x := range w.items {
						if x.name == name {
							it = x
						}
					}
				}
				r, err := nregistry.Open(dirs[at[reg]])
				if err != nil {
					t.Fatal(err)
				}
				if _, _, err := r.Add(it.env); err != nil {
					t.Fatalf("delivering %s: %v", dv, err)
				}
			}
			stepAll(strings.Join(group, " "))
		}
		return
	}

	// Every record reaches at least one registry, some reach two (a record reaching a second registry is
	// nothing new to the view); the order is random.
	var queue []delivery
	for _, it := range w.items {
		first := rnd.IntN(4)
		queue = append(queue, delivery{it, first})
		// A seed reaches two registries always (a scope's source names every registry that holds its seed).
		if rnd.IntN(3) == 0 || it.isSeed {
			queue = append(queue, delivery{it, (first + 1 + rnd.IntN(3)) % 4})
		}
	}
	rnd.Shuffle(len(queue), func(i, j int) { queue[i], queue[j] = queue[j], queue[i] })
	// A registry that holds a record twice (a co-signature before its claim reaches the same registry) is the
	// kernel's to merge; delivering a record to a registry twice is not done.
	seen := map[string]bool{}
	var plan []delivery
	for _, dv := range queue {
		k := dv.item.name + "@" + strconv.Itoa(dv.reg)
		if !seen[k] {
			seen[k] = true
			plan = append(plan, dv)
		}
	}

	templateAt := rnd.IntN(len(plan)/2) + len(plan)/4
	joinAt := rnd.IntN(len(plan)/2) + len(plan)/4
	trustAt := rnd.IntN(len(plan)/2) + len(plan)/4
	trustA2At := rnd.IntN(len(plan)/2) + len(plan)/4
	joined, trusted, trustedA2 := false, false, false
	plankton := map[int]bool{rnd.IntN(len(plan)): true, rnd.IntN(len(plan)): true}
	typ := "string"
	for i := 0; i < len(plan); {
		n := 1 + rnd.IntN(3)
		var label []string
		for j := 0; j < n && i < len(plan); j, i = j+1, i+1 {
			dv := plan[i]
			reg, err := nregistry.Open(dirs[dv.reg])
			if err != nil {
				t.Fatal(err)
			}
			if _, _, err := reg.Add(dv.item.env); err != nil {
				t.Fatalf("delivering %s to %s: %v", dv.item.name, names[dv.reg], err)
			}
			label = append(label, dv.item.name+"->"+names[dv.reg])
			if plankton[i] {
				author(t, repos[dv.reg], cfgs[dv.reg], "p"+strconv.Itoa(i))
				label = append(label, "plankton@"+names[dv.reg])
			}
		}
		if toggle && rnd.IntN(3) == 0 {
			has := false
			for _, s := range ac.Raw.Federation.Sources {
				has = has || s.Name == "c"
			}
			if has {
				withoutSource(ac, "c")
				label = append(label, "C leaves")
			} else {
				ac.Raw.Federation.Sources = append(ac.Raw.Federation.Sources, dirSource(t, "c", c.Root))
				label = append(label, "C rejoins")
			}
		}
		// A registry joins each reader's federation, with what it holds by now (ADR-025 D3).
		if !joined && i >= joinAt {
			joined = true
			for _, op := range []string{"+D", "+C@A2", "+D@A2"} {
				change(op)
				label = append(label, op)
			}
		}
		// The world's third key joins trust, with its claims already held: A2's first, or the shared folder.
		if !trustedA2 && !trusted && i >= trustA2At {
			trustedA2 = true
			change("trust:k3@A2")
			label = append(label, "trust:k3@A2")
		}
		if !trusted && i >= trustAt {
			trusted = true
			change("trust:k3")
			label = append(label, "trust:k3")
		}
		stepAll(strings.Join(label, " "))
		if i >= templateAt && typ == "string" {
			// A change the view's fingerprint covers (a template field's type: the values read as integers):
			// the view is built whole. (The alias-only change is #265's fingerprint fix, not on this branch.)
			typ = "integer"
			writeStatus(typ)
			raise(0, "full")
			raise(1, "full")
			stepAll("a template field type changes")
		}
	}
	// A change in the alias file alone (a prefix no field name shows): the fingerprint covers the alias tables
	// since #265, so the view is built whole.
	if err := os.WriteFile(filepath.Join(a.Root, config.Dir, "aliases.json"), []byte(`{"prefixes":{"q":"https://example.org/q/"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	raise(0, "full")
	raise(1, "full")
	stepAll("an alias-only change")
	stepAll("the last step again")
	// A swap (one source added and another removed in one change) and a key swap are full builds (D3.2); a
	// source that joins alone after them is a patch again.
	change("-C")
	change("+E")
	stepAll("a swap of a source: -C +E")
	change("untrust:k3")
	change("trust:fresh")
	stepAll("a swap of a key: untrust:k3 trust:fresh")
	change("untrust:w2")
	stepAll("a key leaves A's trust")
}
