package binaries_test

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
	"github.com/kton-protocol/kton-cockpit/internal/binaries"
	"github.com/kton-protocol/kton-cockpit/internal/config"
)

// sameAsNone fails when the memory index answers other records than "none" reads for cfg.
func sameAsNone(t *testing.T, cfg *config.Config, when string) []string {
	t.Helper()
	got, want := ids(t, binaries.OpenReader(cfg)), ids(t, binaries.OpenReader(withKind(cfg, "none")))
	if !slices.Equal(got, want) {
		t.Fatalf("%s: memory read %v, none %v", when, got, want)
	}
	return got
}

// scopeFile is the store file of scope in r's nekton registry.
func scopeFile(t *testing.T, r *testrepo.Repo, scope string) string {
	t.Helper()
	var found string
	_ = filepath.WalkDir(r.Config(t).NektonDir, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && filepath.Base(p) == strings.TrimPrefix(scope, "sha256:")+".nekton.jsonl" {
			found = p
		}
		return nil
	})
	if found == "" {
		t.Fatalf("no store file for scope %s", scope)
	}
	return found
}

var subject = "sha256:" + strings.Repeat("a", 64)

// A claim appended to a source is in the next answer, read by the kernel's Refresh of the held union:
// nothing is opened again (kton v0.5.4).
func TestMemory_AnAppendIsReadByRefreshNotByAnOpen(t *testing.T) {
	_, ours, theirs, _ := pair(t, "memory")
	scope := theirs.SeedScope(t, "s")
	tip := theirs.ChainClaimDirectly(t, subject, scope, scope, "a")
	sameAsNone(t, ours, "at first")
	sameAsNone(t, ours, "settled")
	opens, refreshes := binaries.HeldCounts()

	next := theirs.ChainClaimDirectly(t, subject, scope, tip, "b")
	refreshed := binaries.OpenReader(ours)
	ids(t, refreshed)
	if a := binaries.AnsweredBy(refreshed); a == nil || a.Kind != "memory" || a.Kept {
		t.Fatalf("a refreshed union is not kept: %+v", a)
	}
	got := sameAsNone(t, ours, "after the append")
	if !slices.Contains(got, next) {
		t.Fatalf("the appended claim %s is not in the answer %v", next, got)
	}
	o, r := binaries.HeldCounts()
	if o != opens || r != refreshes+1 {
		t.Fatalf("an append: %d open(s), %d refresh(es); want 0 and 1", o-opens, r-refreshes)
	}
	again := binaries.OpenReader(ours)
	ids(t, again)
	if a := binaries.AnsweredBy(again); a == nil || !a.Kept {
		t.Fatalf("nothing changed since the refresh, so the union is kept: %+v", a)
	}
	if o2, r2 := binaries.HeldCounts(); o2 != o || r2 != r {
		t.Fatalf("nothing changed, yet %d open(s), %d refresh(es)", o2-o, r2-r)
	}
}

// A source whose store was rewritten before the point the held union read it to (a reset clone, a
// repair) is opened again: Refresh refuses it (registry.ErrNeedsReopen), and the answer is "none"'s.
func TestMemory_ARewrittenSourceIsOpenedAgain(t *testing.T) {
	_, ours, theirs, _ := pair(t, "memory")
	scope := theirs.SeedScope(t, "s")
	tip := theirs.ChainClaimDirectly(t, subject, scope, scope, "a")
	last := theirs.ChainClaimDirectly(t, subject, scope, tip, "b")
	if !slices.Contains(sameAsNone(t, ours, "at first"), last) {
		t.Fatal("the last claim is not read")
	}
	sameAsNone(t, ours, "settled")
	opens, refreshes := binaries.HeldCounts()

	f := scopeFile(t, theirs, scope)
	b, err := os.ReadFile(f)
	if err != nil {
		t.Fatal(err)
	}
	lines := bytes.SplitAfter(bytes.TrimRight(b, "\n"), []byte("\n"))
	if len(lines) < 2 {
		t.Fatalf("the scope file holds %d line(s)", len(lines))
	}
	if err := os.WriteFile(f, bytes.Join(lines[:len(lines)-1], nil), 0o644); err != nil {
		t.Fatal(err)
	}
	if slices.Contains(sameAsNone(t, ours, "after the rewrite"), last) {
		t.Fatal("a claim the source no longer holds is still answered")
	}
	if o, r := binaries.HeldCounts(); o != opens+1 || r != refreshes {
		t.Fatalf("a rewrite: %d open(s), %d refresh(es); want 1 and 0", o-opens, r-refreshes)
	}
}

// Answers read the held union while another call refreshes it: each answer is one the registries held
// at some point, and nothing races (go test -race).
func TestMemory_ConcurrentAnswersDuringRefreshes(t *testing.T) {
	_, ours, theirs, _ := pair(t, "memory")
	scope := theirs.SeedScope(t, "s")
	tip := theirs.ChainClaimDirectly(t, subject, scope, scope, "a")
	sameAsNone(t, ours, "at first")
	sameAsNone(t, ours, "settled")
	_, refreshes := binaries.HeldCounts()

	ctx := context.Background()
	stop := make(chan struct{})
	var wg sync.WaitGroup
	errs := make(chan error, 64)
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
				}
				// Each answer is the first of its call (it opens through the index) and the next one
				// reads the union the call already holds: both read under the entry's read lock.
				r := binaries.OpenReader(ours)
				if _, err := r.Records(ctx); err != nil {
					errs <- err
					return
				}
				if _, err := r.ScopeChain(ctx, scope); err != nil {
					errs <- err
					return
				}
				if _, err := binaries.OpenReader(ours).ScopeChain(ctx, scope); err != nil {
					errs <- err
					return
				}
				if _, err := binaries.OpenReader(ours).Head(ctx, scope); err != nil {
					errs <- err
					return
				}
			}
		}()
	}
	var written []string
	for _, step := range []string{"b", "c", "d", "e", "f", "g", "h", "i"} {
		tip = theirs.ChainClaimDirectly(t, subject, scope, tip, step)
		written = append(written, tip)
	}
	close(stop)
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	got := sameAsNone(t, ours, "after the appends")
	for _, id := range written {
		if !slices.Contains(got, id) {
			t.Fatalf("claim %s is not in the answer", id)
		}
	}
	if _, r := binaries.HeldCounts(); r == refreshes {
		t.Fatal("no answer refreshed the held union")
	}
}

// A source of fotons only whose first claims arrive (a pull), with its plankton unchanged: the held union
// was opened over other nekton registries, so it is opened again, not refreshed (kton-review T1 on #393).
func TestMemory_ASourcesFirstClaimIsAnswered(t *testing.T) {
	_, ours, theirs, _ := pair(t, "memory")
	if err := os.RemoveAll(theirs.Config(t).NektonDir); err != nil {
		t.Fatal(err)
	}
	sameAsNone(t, ours, "before any claim")
	sameAsNone(t, ours, "held")
	opens, _ := binaries.HeldCounts()
	scope := theirs.SeedScope(t, "s")
	c := theirs.ChainClaimDirectly(t, subject, scope, scope, "a")
	if !slices.Contains(sameAsNone(t, ours, "after the source's first claim"), c) {
		t.Fatalf("the source's first claim %s is not answered", c)
	}
	if o, _ := binaries.HeldCounts(); o == opens {
		t.Fatal("a nekton registry that appeared did not open the union again")
	}
}

// A line appended to a source that does not parse: a refreshed union is refused as an opened one is
// (OpenUnion's completeness check after Refresh), never answered as if whole (kton-review T2 on #393).
func TestMemory_ARefreshedUnionIsRefusedAsAnOpenedOne(t *testing.T) {
	_, ours, theirs, _ := pair(t, "memory")
	scope := theirs.SeedScope(t, "s")
	theirs.ChainClaimDirectly(t, subject, scope, scope, "a")
	sameAsNone(t, ours, "at first")
	sameAsNone(t, ours, "settled")
	f, err := os.OpenFile(scopeFile(t, theirs, scope), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString("{\"not\": \"a record\"\n"); err != nil {
		t.Fatal(err)
	}
	f.Close()
	ctx := context.Background()
	if _, err := binaries.OpenReader(withKind(ours, "none")).Records(ctx); err == nil {
		t.Fatal(`"none" reads a source with a line that does not parse`)
	}
	if _, err := binaries.OpenReader(ours).Records(ctx); err == nil {
		t.Fatal("the memory index answers from a source with a line that does not parse")
	}
}
