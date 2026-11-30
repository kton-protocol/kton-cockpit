//go:build docker

package oxigraph_test

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/internal/binaries"
	"github.com/kton-protocol/kton-cockpit/internal/index/oxigraph"
)

// dropLine removes the record line of claim from the scope file of a registry directory, as a git
// checkout or merge (or an attacker with write access) can, without the kernel's help.
func dropLine(t *testing.T, regDir string, seed, claim *pitem) {
	t.Helper()
	p := filepath.Join(regDir, "objects", "scope", strings.TrimPrefix(seed.id, "sha256:")+".nekton.jsonl")
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	var keep []string
	dropped := false
	for _, l := range strings.Split(strings.TrimRight(string(b), "\n"), "\n") {
		if strings.Contains(l, claim.id) {
			dropped = true
			continue
		}
		keep = append(keep, l)
	}
	if !dropped {
		t.Fatalf("no line of %s in %s", claim.name, p)
	}
	if err := os.WriteFile(p, []byte(strings.Join(keep, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func (s *shWorld) inView(slot string, c *pitem) bool {
	s.t.Helper()
	pv, err := s.d.Prepare(context.Background(), s.ac, keys(s.t, s.ac))
	if err != nil {
		s.t.Fatal(err)
	}
	hex := strings.TrimPrefix(c.id, "sha256:")
	return slices.ContainsFunc(pv.Named, func(g string) bool { return strings.Contains(g, hex) })
}

// A record line removed from a source registry while its numbering grows (kton-review security round 11,
// B / P1): the registry must be read from 0 so what it lost is forgotten and the generation moves, and
// the patched view must not keep the claim.
func TestOxigraph_ARecordRemovedWhileTheNumberingGrowsIsForgotten(t *testing.T) {
	for _, head := range []bool{false, true} {
		name := "a claim in the middle of the scope"
		if head {
			name = "the head of the scope"
		}
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			s := newSHWorld(t)
			seed := s.w.seed("s", "", 0)
			c1 := s.claim("c1", seed, seed, 0, "status")
			c2 := s.claim("c2", seed, c1, 0, "status")
			dropped := c2
			var c3 *pitem
			if head {
				s.deliver("B", seed, c1, c2)
			} else {
				c3 = s.claim("c3", seed, c2, 0, "status")
				s.deliver("B", seed, c1, c2, c3)
				dropped = c1
			}
			other := s.w.seed("other", "", 0)
			ks := keys(t, s.ac)
			pv, err := s.d.Prepare(ctx, s.ac, ks)
			if err != nil {
				t.Fatal(err)
			}
			if !s.inView(pv.Slot, dropped) {
				t.Fatalf("setup: %s is not in the view", dropped.name)
			}
			s.same("before", seed)

			dropLine(t, nd(s.b), seed, dropped)
			s.deliver("B", other) // the numbering grows: maxSeq moves while a record has gone
			f0, _ := oxigraph.Builds()
			if s.inView(pv.Slot, dropped) {
				t.Errorf("the view still holds %s, which its registry no longer holds", dropped.name)
			}
			if f1, _ := oxigraph.Builds(); f1 != f0+1 {
				t.Errorf("%d full builds after a registry lost a record, want 1 (fell back: %q)", f1-f0, oxigraph.LastFallback())
			}
			s.same("after", seed)
			if head {
				h, ok := binaries.New(s.ac).KernelHead(ctx, seed.id)
				if !ok {
					t.Fatal("the kernel head does not answer")
				}
				if !slices.Equal(h.Heads, []string{c1.id}) {
					t.Errorf("the scope's head is %v, want %s (the dropped claim is gone)", h.Heads, c1.id)
				}
			}
		})
	}
}

// Control: a normal append, the numbering growing with a record that came, stays a patch.
func TestOxigraph_ANormalAppendStaysIncremental(t *testing.T) {
	ctx := context.Background()
	s := newSHWorld(t)
	seed := s.w.seed("s", "", 0)
	c1 := s.claim("c1", seed, seed, 0, "status")
	c2 := s.claim("c2", seed, c1, 0, "status")
	s.deliver("B", seed, c1)
	if _, err := s.d.Prepare(ctx, s.ac, keys(t, s.ac)); err != nil {
		t.Fatal(err)
	}
	s.deliver("B", c2)
	f0, p0 := oxigraph.Builds()
	if _, err := s.d.Prepare(ctx, s.ac, keys(t, s.ac)); err != nil {
		t.Fatal(err)
	}
	if f1, p1 := oxigraph.Builds(); f1 != f0 || p1 != p0+1 {
		t.Errorf("after an append: %d full and %d patch builds, want one patch (fell back: %q)", f1-f0, p1-p0, oxigraph.LastFallback())
	}
	s.same("after the append", seed)
}
