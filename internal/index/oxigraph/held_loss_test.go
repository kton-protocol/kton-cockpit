//go:build docker

package oxigraph_test

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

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

// cancelLines returns junk lines for a scope file whose keys XOR (as core.HeldWith toggles them) to the
// digest of dropped's key: Gaussian elimination over GF(2) on random candidates, each a line the kernel
// refuses (its payload is no claim statement) but core's generic position counts, because its claimId is
// the hash of its payload and it carries a signature (kton-review security round 11, R-H).
func cancelLines(t *testing.T, dropped string) []string {
	t.Helper()
	vec := func(key string) *big.Int { h := sha256.Sum256([]byte(key)); return new(big.Int).SetBytes(h[:]) }
	target := vec(dropped)
	const n = 400
	type cand struct {
		line  string
		v     *big.Int
		combo *big.Int // which candidates XOR to v
	}
	var basis []*cand
	for i := 0; i < n; i++ {
		payload := fmt.Sprintf(`{"junk":%d}`, i)
		sum := sha256.Sum256([]byte(payload))
		id := "sha256:" + hex.EncodeToString(sum[:])
		line := fmt.Sprintf(`{"claimId":%q,"envelope":{"payloadType":"text/plain","payload":%q,"signatures":[{"keyid":"k","sig":"AAAA"}]}}`,
			id, base64.StdEncoding.EncodeToString([]byte(payload)))
		c := &cand{line: line, v: vec(id), combo: new(big.Int).Lsh(big.NewInt(1), uint(i))}
		for _, b := range basis { // reduce by the basis, highest bit first
			if c.v.BitLen() > 0 && c.v.Bit(b.v.BitLen()-1) == 1 {
				c.v.Xor(c.v, b.v)
				c.combo.Xor(c.combo, b.combo)
			}
		}
		if c.v.BitLen() > 0 {
			basis = append(basis, c)
			sort.Slice(basis, func(a, b int) bool { return basis[a].v.BitLen() > basis[b].v.BitLen() })
		}
	}
	lines := map[int]string{}
	for i := 0; i < n; i++ {
		payload := fmt.Sprintf(`{"junk":%d}`, i)
		sum := sha256.Sum256([]byte(payload))
		id := "sha256:" + hex.EncodeToString(sum[:])
		lines[i] = fmt.Sprintf(`{"claimId":%q,"envelope":{"payloadType":"text/plain","payload":%q,"signatures":[{"keyid":"k","sig":"AAAA"}]}}`,
			id, base64.StdEncoding.EncodeToString([]byte(payload)))
	}
	rem, pick := new(big.Int).Set(target), new(big.Int)
	for _, b := range basis {
		if rem.Bit(b.v.BitLen()-1) == 1 {
			rem.Xor(rem, b.v)
			pick.Xor(pick, b.combo)
		}
	}
	if rem.BitLen() != 0 {
		t.Fatal("the candidates do not span the target: add candidates")
	}
	var out []string
	for i := 0; i < n; i++ {
		if pick.Bit(i) == 1 {
			out = append(out, lines[i])
		}
	}
	return out
}

// kton-review's residual R-H against #274: a malicious source removes a record line, bumps .seq, and
// appends junk lines whose keys cancel the removed record's contribution to core's generic Held. The
// kernel never delivers those lines, so the index's own copy of Held (from what Records delivers) cannot
// cancel them: the loss must still be seen, the registry read from 0 and the claim forgotten. The Held
// the index compares is the one the store's own kernel reads (kton #322).
func TestOxigraph_JunkLinesCancellingARemovedRecordsKeyDoNotHideTheLoss(t *testing.T) {
	ctx := context.Background()
	s := newSHWorld(t)
	seed := s.w.seed("s", "", 0)
	c1 := s.claim("c1", seed, seed, 0, "status")
	c2 := s.claim("c2", seed, c1, 0, "status")
	c3 := s.claim("c3", seed, c2, 0, "status")
	s.deliver("B", seed, c1, c2, c3)
	other := s.w.seed("other", "", 0)
	pv, err := s.d.Prepare(ctx, s.ac, keys(t, s.ac))
	if err != nil {
		t.Fatal(err)
	}
	if !s.inView(pv.Slot, c1) {
		t.Fatal("setup: c1 is not in the view")
	}

	dropLine(t, nd(s.b), seed, c1)
	junk := cancelLines(t, c1.id)
	f, err := os.OpenFile(filepath.Join(nd(s.b), "objects", "scope", strings.TrimPrefix(seed.id, "sha256:")+".nekton.jsonl"), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(strings.Join(junk, "\n") + "\n"); err != nil {
		t.Fatal(err)
	}
	f.Close()
	s.deliver("B", other) // the numbering grows
	t.Logf("%d junk lines cancel %s in core's generic Held", len(junk), c1.name)

	f0, _ := oxigraph.Builds()
	if s.inView(pv.Slot, c1) {
		t.Errorf("the view still holds %s, which its registry no longer holds", c1.name)
	}
	if f1, _ := oxigraph.Builds(); f1 != f0+1 {
		t.Errorf("%d full builds after a registry lost a record under cancelling junk, want 1 (fell back: %q)", f1-f0, oxigraph.LastFallback())
	}

	// Cost: a warm read (nothing changed) parses no registry through its kernel.
	k0 := oxigraph.KernelPositionReads()
	for i := 0; i < 3; i++ {
		if _, err := s.d.Prepare(ctx, s.ac, keys(t, s.ac)); err != nil {
			t.Fatal(err)
		}
	}
	if k1 := oxigraph.KernelPositionReads(); k1 != k0 {
		t.Errorf("a warm read took %d per-kernel position reads, want 0", k1-k0)
	}
}

// kton-review F1 on #322 (their reproduction, adapted): a claim's line overwritten in place with bytes of
// the same length and its modification time set back (touch -d, no privilege needed) leaves the path,
// size and modification time of every object file as they were, which is all the kernel's Objects
// compares. The index's stat still moves (the overwrite and the utimes both move the file's ctime), so
// the registry is read, the kernel's Held finds the loss, and the view no longer holds the claim.
func TestOxigraph_ALineOverwrittenWithItsSizeAndTimeKeptIsStillALoss(t *testing.T) {
	ctx := context.Background()
	s := newSHWorld(t)
	seed := s.w.seed("s", "", 0)
	c1 := s.claim("c1", seed, seed, 0, "status")
	c2 := s.claim("c2", seed, c1, 0, "status")
	s.deliver("B", seed, c1, c2)
	// A short racy window, waited out before each ask, so the index keeps a Stat and compares by it: the
	// ctime, not the window, has to find the overwrite.
	was := binaries.RacyWindow
	binaries.RacyWindow = 100 * time.Millisecond
	t.Cleanup(func() { binaries.RacyWindow = was })
	settle := func() { time.Sleep(200 * time.Millisecond) }
	settle()
	pv, err := s.d.Prepare(ctx, s.ac, keys(t, s.ac))
	if err != nil {
		t.Fatal(err)
	}
	if !s.inView(pv.Slot, c1) {
		t.Fatal("setup: c1 is not in the view")
	}
	reads := oxigraph.KernelPositionReads()
	if s.inView(pv.Slot, c1); oxigraph.KernelPositionReads() != reads {
		t.Fatal("setup: nothing moved, yet a registry was read: the index does not compare by its Stat")
	}

	p := filepath.Join(nd(s.b), "objects", "scope", strings.TrimPrefix(seed.id, "sha256:")+".nekton.jsonl")
	before, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(string(b), "\n")
	hit := false
	for i, l := range lines {
		if strings.Contains(l, c1.id) {
			lines[i], hit = strings.Repeat(" ", len(l)), true
		}
	}
	if !hit {
		t.Fatalf("no line of c1 in %s", p)
	}
	if err := os.WriteFile(p, []byte(strings.Join(lines, "\n")), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(p, before.ModTime(), before.ModTime()); err != nil {
		t.Fatal(err)
	}
	if after, _ := os.Stat(p); after.Size() != before.Size() || !after.ModTime().Equal(before.ModTime()) {
		t.Fatalf("setup: size or modification time moved: %v %v -> %v %v", before.Size(), before.ModTime(), after.Size(), after.ModTime())
	}
	settle()

	if s.inView(pv.Slot, c1) {
		t.Error("the view still holds c1, whose line its registry no longer holds")
	}
}
