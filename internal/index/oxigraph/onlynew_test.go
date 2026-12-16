//go:build docker

package oxigraph_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
	"github.com/kton-protocol/kton-cockpit/internal/config"
	"github.com/kton-protocol/kton-cockpit/internal/index/oxigraph"
)

// lines.go: a federation source read through git has no numbering, so every move of it is a read from 0. Such a
// read used to project every record of the source again (and check every signature under every trusted key) to
// write what the pull brought; it now projects only the lines the index has not taken in. Held, after every step,
// against the same registries read whole into an empty store of its own (the store's records and bookkeeping, the
// view, the answers), through single-claim pulls, a claim replacing another, a co-signature by a trusted key and
// one by a key not trusted yet, a claim only that key signed, the key joining trust, and the source going back.
func TestOxigraph_AMovedSourceProjectsOnlyItsNewLines(t *testing.T) {
	ctx := context.Background()
	idx := t.TempDir()
	t.Setenv("COCKPIT_INDEX_DIR", idx)
	base := t.TempDir()
	own := newRefreshSource(t, "own", 1, 2, base)
	cfg := indexed(t, own.r)
	b := newRefreshSource(t, "b", 2, 6, base)
	self := cfg.TierDir("self")
	for kn, key := range map[string]string{"claims": b.r.Key(testrepo.SessionID + "-claims"), "plankton": b.r.Key(testrepo.SessionID)} {
		if err := os.WriteFile(filepath.Join(self, "b"+kn+".pub"), []byte(hexPub(t, key)+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cfg.Raw.Federation.Sources = append(cfg.Raw.Federation.Sources, dirSource(t, "b", b.read))
	bDir := filepath.Join(b.r.Root, config.Dir, "nekton")
	if err := os.WriteFile(filepath.Join(b.r.Root, config.Dir, "templates", "status.json"),
		[]byte(`{"name": "status", "target": "either", "predicate": "https://example.test/v/status", "replace": "previous",
  "fields": {"state": {"type": "string", "required": true}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	nek := func(args ...string) string {
		t.Helper()
		cmd := exec.Command(filepath.Join(b.r.Bin, "nekton"), args...)
		cmd.Dir = b.r.Root
		cmd.Env = append(os.Environ(), "NEKTON_DIR="+bDir, "NEKTON_TEMPLATES="+filepath.Join(b.r.Root, config.Dir, "templates"))
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("nekton %v: %v\n%s", args, err, out)
		}
		return string(out[:len(out)-1])
	}
	k3 := filepath.Join(b.r.Keys, "k3")
	nek("keygen", k3)

	d, err := oxigraph.Ensure(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { oxigraph.Stop(context.Background(), cfg) })

	// step brings the view up to date and holds it against a full build in a store of its own. onlyNew says
	// whether source b's read should have projected only its new lines, and then how many (any, when negative).
	step := func(label string, onlyNew bool, projected int64) {
		t.Helper()
		r0, _, p0 := oxigraph.LineCounts()
		ks := keys(t, cfg)
		got, err := d.Prepare(ctx, cfg, ks)
		if err != nil {
			t.Fatalf("%s: %v", label, err)
		}
		r1, _, p1 := oxigraph.LineCounts()
		if onlyNew && (r1 != r0+1 || (projected >= 0 && p1-p0 != projected)) {
			t.Errorf("%s: %d reads of only the new lines projecting %d lines, want 1 projecting %d", label, r1-r0, p1-p0, projected)
		}
		if !onlyNew && r1 != r0 {
			t.Errorf("%s: %d reads of only the new lines, want every line projected", label, r1-r0)
		}
		mine := snapshotOf(t, d, cfg, ks, got.Slot)
		t.Setenv("COCKPIT_INDEX_DIR", t.TempDir())
		ref, err := oxigraph.Ensure(ctx, cfg)
		if err != nil {
			t.Fatal(err)
		}
		full, err := ref.Prepare(ctx, cfg, ks)
		if err != nil {
			t.Fatalf("%s: the full build: %v", label, err)
		}
		theirs := snapshotOf(t, ref, cfg, ks, full.Slot)
		oxigraph.Stop(ctx, cfg)
		t.Setenv("COCKPIT_INDEX_DIR", idx)
		for _, part := range []string{"store", "view", "answers"} {
			sameSet(t, label+": "+part+", only the new lines against a full build", mine[part], theirs[part])
		}
	}
	step("first build", false, 0)
	snapshot := filepath.Join(base, "b-before")
	if out, err := exec.Command("cp", "-r", b.read, snapshot).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}

	for _, n := range []string{"1", "2", "3"} {
		b.say(t, 1)
		b.pull(t)
		step("one claim pulled ("+n+")", true, 1)
	}

	when := "2026-12-16T00:00:0"
	x := nek("annotate", "urn:example:x", "--template", "status", "--set", "state=open", "--sign", b.r.Key(testrepo.SessionID+"-claims"),
		"--by", "b", "--when", when+"1Z", "--add", "--print-id")
	b.pull(t)
	step("a status claim", true, 1)
	nek("annotate", "urn:example:x", "--template", "status", "--set", "state=done", "--set", "replaces="+x,
		"--sign", b.r.Key(testrepo.SessionID+"-claims"), "--by", "b", "--when", when+"2Z", "--add", "--print-id")
	b.pull(t)
	step("a claim replacing it", true, 1)

	// A second signature is a line of its own: its attribution to the key is new, the record is listed.
	cosign(t, bDir, b.r.Key(testrepo.SessionID))
	b.pull(t)
	step("a listed claim co-signed by another trusted key", true, 1)
	cosign(t, bDir, k3+".key")
	b.pull(t)
	step("a listed claim co-signed by a key not trusted", true, 1)
	nek("annotate", "urn:example:y", "--template", "status", "--set", "state=k3", "--sign", k3+".key", "--by", "k3", "--when", when+"3Z", "--add", "--print-id")
	b.pull(t)
	step("a claim only that key signed", true, 1)

	// The key joins trust: the source did not move, and what the key signed of the lines taken in is attributed to it
	// alone (keyjoin.go); no line is projected again.
	if err := os.WriteFile(filepath.Join(self, "k3.pub"), []byte(hexPub(t, k3+".key")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	step("the key joins trust", true, 0)

	// The source goes back (a reset checkout): lines the index took in are gone, so every line is projected and what
	// left is forgotten.
	_, f0, _ := oxigraph.LineCounts()
	if err := os.RemoveAll(b.read); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("cp", "-r", snapshot, b.read).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	step("the source went back", false, 0)
	if _, f1, _ := oxigraph.LineCounts(); f1 != f0+1 {
		t.Errorf("the source went back: %d reads found a listed line gone, want 1", f1-f0)
	}
	// Pulled again, what it lost comes back as new lines.
	b.say(t, 1)
	b.pull(t)
	step("pulled again after it went back", true, -1)
}
