package oxigraph

import (
	"slices"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit/source"
	"github.com/kton-protocol/kton-cockpit/internal/binaries"
)

// ADR-025 D3.2: a view is patched into its successor only when the successor's inputs grew from it. A key or a
// registry that joined is a delta; one that left (alone or in a swap), an input renamed or moved in the order,
// another fingerprint, and a registry whose generation moved or that went back are full builds.
func TestJoin_OnlyAGrowthIsAPatch(t *testing.T) {
	input := func(name, dir string) binaries.Input {
		return binaries.Input{Name: name, Registry: source.Registry{PlanktonDir: "/r/" + dir + "/p", NektonDir: "/r/" + dir + "/n"}}
	}
	own, b, c := input(binaries.Own, "a"), input("b", "b"), input("c", "c")
	regsOf := func(ins ...binaries.Input) []string {
		var out []string
		for _, in := range ins {
			out = append(out, regIRI(in.PlanktonDir), regIRI(in.NektonDir))
		}
		return out
	}
	mark := func(keys []string, ins ...binaries.Input) viewMark {
		m := viewMark{key: "k", fingerprint: "f", trusts: trustsLine(set(keys)), inputs: inputsLine(ins), builtAt: map[string]int{}, builtGen: map[string]int{}}
		for _, r := range regsOf(ins...) {
			m.builtAt[r], m.builtGen[r] = 3, 0
		}
		return m
	}
	now := func(keys []string, ins ...binaries.Input) patchIn {
		in := patchIn{regs: regsOf(ins...), inputs: ins, built: builtInfo{fingerprint: "f", trusts: trustsLine(set(keys)), inputs: inputsLine(ins),
			arrivals: map[string]int{}, generation: map[string]int{}}}
		for _, r := range in.regs {
			in.built.arrivals[r] = 5
		}
		return in
	}
	for _, tc := range []struct {
		name    string
		m       viewMark
		in      patchIn
		ok      bool
		newKeys []string
	}{
		{"nothing changed", mark([]string{"k1"}, own, b), now([]string{"k1"}, own, b), true, nil},
		{"a registry joins", mark([]string{"k1"}, own, b), now([]string{"k1"}, own, b, c), true, nil},
		{"a registry joins between two", mark([]string{"k1"}, own, c), now([]string{"k1"}, own, b, c), true, nil},
		{"a key joins", mark([]string{"k1"}, own, b), now([]string{"k1", "k2"}, own, b), true, []string{"k2"}},
		{"both join", mark([]string{"k1"}, own), now([]string{"k1", "k2"}, own, b), true, []string{"k2"}},
		{"a registry leaves", mark([]string{"k1"}, own, b, c), now([]string{"k1"}, own, b), false, nil},
		{"a registry swap", mark([]string{"k1"}, own, b), now([]string{"k1"}, own, c), false, nil},
		{"a key leaves", mark([]string{"k1", "k2"}, own), now([]string{"k1"}, own), false, nil},
		{"a key swap", mark([]string{"k1"}, own), now([]string{"k2"}, own), false, nil},
		{"a source renamed", mark([]string{"k1"}, own, b), now([]string{"k1"}, own, input("b2", "b")), false, nil},
		{"two sources reordered", mark([]string{"k1"}, own, b, c), now([]string{"k1"}, own, c, b), false, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := joinDelta(tc.m, tc.in)
			if ok != tc.ok || !slices.Equal(got, tc.newKeys) {
				t.Errorf("joinDelta = %v, %v; want %v, %v", got, ok, tc.newKeys, tc.ok)
			}
		})
	}

	m, in := mark([]string{"k1"}, own, b), now([]string{"k1"}, own, b, c)
	in.built.fingerprint = "g"
	if _, ok := joinDelta(m, in); ok {
		t.Error("another template fingerprint is patched")
	}
	m, in = mark([]string{"k1"}, own, b), now([]string{"k1"}, own, b, c)
	in.built.generation[regIRI(b.NektonDir)] = 1
	if _, ok := joinDelta(m, in); ok {
		t.Error("a registry that lost records is patched")
	}
	m, in = mark([]string{"k1"}, own, b), now([]string{"k1"}, own, b)
	in.built.arrivals[regIRI(b.NektonDir)] = 1
	if _, ok := joinDelta(m, in); ok {
		t.Error("a registry that went back is patched")
	}
	m, in = mark([]string{"k1"}, own, b), now([]string{"k1"}, own, b)
	m.key = ""
	if _, ok := joinDelta(m, in); ok {
		t.Error("a slot with no view is patched")
	}
	// A view marked before ADR-025 D3 names no inputs: patched from its own slot only, every registry marked.
	m, in = mark([]string{"k1"}, own, b), now([]string{"k1"}, own, b)
	m.trusts, m.inputs = "", ""
	if _, ok := joinDelta(m, in); !ok {
		t.Error("a view marked before D3 is no longer patched in its own slot")
	}
	in = now([]string{"k1"}, own, b, c)
	if _, ok := joinDelta(m, in); ok {
		t.Error("a view marked before D3 is patched into another set of registries")
	}
}

func set(xs []string) map[string]bool {
	out := map[string]bool{}
	for _, x := range xs {
		out[x] = true
	}
	return out
}
