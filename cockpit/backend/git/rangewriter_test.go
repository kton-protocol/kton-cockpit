package git_test

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit/backend"
	"github.com/kton-protocol/kton-cockpit/cockpit/backend/git"
)

// hgit runs git in dir with a fixed identity and fixed dates and without the machine's configuration, so a
// history built with it has the same commit hashes on every machine.
func hgit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	c := exec.Command("git", args...)
	c.Dir = dir
	c.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t",
		"GIT_AUTHOR_DATE=2026-12-09T10:00:00Z", "GIT_COMMITTER_DATE=2026-12-09T10:00:00Z")
	out, err := c.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// history is ADR-030's history: base -> two -> three (= since), a branch side from base merged after since,
// then four. The range since..four is side, the merge and four; its boundary is three and base.
type history struct {
	Dir                                 string
	Base, Two, Three, Side, Merge, Four string
	Range                               []string
}

func newHistory(t *testing.T, format string) history {
	t.Helper()
	h := history{Dir: filepath.Join(t.TempDir(), "work")}
	hgit(t, filepath.Dir(h.Dir), "init", "--quiet", "-b", "main", "--object-format="+format, h.Dir)
	write := func(p string, b []byte) {
		t.Helper()
		p = filepath.Join(h.Dir, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	commit := func(msg string) string {
		hgit(t, h.Dir, "add", "-A")
		hgit(t, h.Dir, "commit", "--quiet", "-m", msg)
		return hgit(t, h.Dir, "rev-parse", "HEAD")
	}
	big := make([]byte, 400<<10) // several stored blocks
	rand.New(rand.NewSource(30)).Read(big)
	write("README", []byte("base\n"))
	write("data/big.bin", big)
	write("data/empty", nil)
	h.Base = commit("base")
	write("src/a.txt", []byte("two\n"))
	h.Two = commit("two")
	write("src/a.txt", []byte("three\n"))
	h.Three = commit("three")
	hgit(t, h.Dir, "checkout", "--quiet", "-b", "side", h.Base)
	write("side/s.txt", []byte("side\n"))
	h.Side = commit("side")
	hgit(t, h.Dir, "checkout", "--quiet", "main")
	hgit(t, h.Dir, "merge", "--quiet", "--no-ff", "-m", "merge side", "side")
	h.Merge = hgit(t, h.Dir, "rev-parse", "HEAD")
	write("src/a.txt", []byte("four\n"))
	write("data/empty2", nil)
	h.Four = commit("four")
	h.Range = []string{h.Side, h.Merge, h.Four}
	slices.Sort(h.Range)
	return h
}

func writeRange(t *testing.T, dir, since, commit string) string {
	t.Helper()
	out := filepath.Join(t.TempDir(), "range")
	if err := (git.Backend{}).WriteRange(context.Background(), backend.Repo{Dir: dir}, since, commit, out); err != nil {
		t.Fatal(err)
	}
	return out
}

// sorted is git's output as a sorted list of lines.
func sorted(s string) []string {
	l := strings.Fields(s)
	slices.Sort(l)
	return l
}

// The slot is a repository git reads with nothing else: the range is exactly what log lists without the
// boundary commits, since..range also lists the fork point of a branch merged after since, fsck --full
// finds every object, and a diff from since to the range is the checkout's (ADR-030 items 2 and 4).
func TestWriteRange_TheSlotIsTheRangeAndGitReadsIt(t *testing.T) {
	for _, format := range []string{"sha1", "sha256"} {
		t.Run(format, func(t *testing.T) {
			h := newHistory(t, format)
			slot := writeRange(t, h.Dir, h.Three, h.Four)
			gd := "--git-dir=" + slot

			got := sorted(hgit(t, h.Dir, gd, "log", "--format=%H", "range", "--not", "--glob=refs/range/boundary/*"))
			if !slices.Equal(got, h.Range) {
				t.Errorf("log range --not boundary: want %v, got %v", h.Range, got)
			}
			if got := sorted(hgit(t, h.Dir, gd, "log", "--format=%H", "range", "--not", h.Three)); !slices.Contains(got, h.Base) || len(got) != 4 {
				t.Errorf("since..range: want the range and base, got %v", got)
			}
			want := []string{h.Base, h.Three}
			slices.Sort(want)
			shallow, _ := os.ReadFile(filepath.Join(slot, "shallow"))
			if got := sorted(string(shallow)); !slices.Equal(got, want) {
				t.Errorf("shallow: want %v, got %v", want, got)
			}
			hgit(t, h.Dir, gd, "fsck", "--full", "--strict")
			hgit(t, h.Dir, gd, "verify-pack", "-v", firstPack(t, slot))
			if got, want := hgit(t, h.Dir, gd, "diff", h.Three, "range"), hgit(t, h.Dir, "diff", h.Three, h.Four); got != want {
				t.Errorf("diff since range: want the checkout's\n%s\ngot\n%s", want, got)
			}
			if got := hgit(t, h.Dir, gd, "cat-file", "-p", "range:src/a.txt"); got != "four" {
				t.Errorf("cat-file range:src/a.txt = %q", got)
			}
			if got := hgit(t, h.Dir, gd, "rev-parse", "HEAD", "refs/range/since"); got != h.Four+"\n"+h.Three {
				t.Errorf("HEAD and since: %q", got)
			}
			if got, want := hgit(t, h.Dir, gd, "diff", "refs/range/since", "range"), hgit(t, h.Dir, "diff", h.Three, h.Four); got != want {
				t.Errorf("diff refs/range/since range: want the checkout's diff")
			}
			// Every range has the same paths but the pack's name: a range written where another was replaces it.
			var paths []string
			for p := range slotFiles(t, slot) {
				if !strings.HasPrefix(p, "objects/pack/pack-") {
					paths = append(paths, p)
				}
			}
			slices.Sort(paths)
			if want := []string{"HEAD", "config", "packed-refs", "refs/heads/range", "shallow"}; !slices.Equal(paths, want) {
				t.Errorf("the slot's paths: want %v, got %v", want, paths)
			}
			// Every part is a regular file and no directory is empty, so it survives staging file by file.
			filepath.WalkDir(slot, func(p string, d fs.DirEntry, err error) error {
				if err != nil {
					t.Fatal(err)
				}
				if d.IsDir() {
					if e, _ := os.ReadDir(p); len(e) == 0 {
						t.Errorf("empty directory %s", p)
					}
				} else if !d.Type().IsRegular() {
					t.Errorf("not a regular file: %s", p)
				}
				return nil
			})
		})
	}
}

func firstPack(t *testing.T, slot string) string {
	t.Helper()
	m, _ := filepath.Glob(filepath.Join(slot, "objects", "pack", "*.pack"))
	if len(m) != 1 {
		t.Fatalf("want one pack: %v", m)
	}
	return m[0]
}

// slotFiles is every file of a slot with its bytes.
func slotFiles(t *testing.T, slot string) map[string]string {
	t.Helper()
	out := map[string]string{}
	filepath.WalkDir(slot, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			t.Fatal(err)
		}
		if !d.IsDir() {
			b, _ := os.ReadFile(p)
			rel, _ := filepath.Rel(slot, p)
			out[filepath.ToSlash(rel)] = string(b)
		}
		return nil
	})
	return out
}

// The slot's bytes follow from the range alone: written twice, and written from a clone whose objects git
// stores another way (packed, with deltas), it is byte for byte the same; and for this history it is the
// pack it was the first time this test ran, so a change of encoding (compression, deltas, order) shows
// (ADR-030 item 4).
func TestWriteRange_TheBytesFollowFromTheRange(t *testing.T) {
	h := newHistory(t, "sha1")
	one := slotFiles(t, writeRange(t, h.Dir, h.Three, h.Four))
	if two := slotFiles(t, writeRange(t, h.Dir, h.Three, h.Four)); !mapsEqual(one, two) {
		t.Fatal("written twice: the slots differ")
	}
	clone := filepath.Join(t.TempDir(), "clone")
	hgit(t, h.Dir, "clone", "--quiet", "--no-local", h.Dir, clone)
	hgit(t, clone, "gc", "--quiet", "--aggressive")
	if other := slotFiles(t, writeRange(t, clone, h.Three, h.Four)); !mapsEqual(one, other) {
		t.Fatal("written from a packed clone: the slots differ")
	}
	const pack = "objects/pack/pack-" + wantPack + ".pack"
	if _, ok := one[pack]; !ok {
		var names []string
		for n := range one {
			names = append(names, n)
		}
		slices.Sort(names)
		t.Errorf("want %s, got %v", pack, names)
	}
}

// wantPack is the checksum of this history's slot pack: stored blocks, no deltas, hash order.
const wantPack = "e2a0bd288e330060a41e3dd8258ff64f668b979d"

func mapsEqual(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if w, ok := b[k]; !ok || !bytes.Equal([]byte(v), []byte(w)) {
			return false
		}
	}
	return true
}

// A range that is not one of this checkout's is refused before anything is written: a short hash or a ref
// name, a commit the checkout lacks, since not an ancestor of the commit, and since equal to it.
func TestWriteRange_RefusesWhatIsNotARangeOfThisCheckout(t *testing.T) {
	h := newHistory(t, "sha1")
	missing := strings.Repeat("ab", 20)
	for name, c := range map[string][2]string{
		"short":        {h.Three[:12], h.Four},
		"ref":          {"main", h.Four},
		"missing":      {h.Three, missing},
		"blob":         {h.Three, hgit(t, h.Dir, "rev-parse", "HEAD:README")},
		"not ancestor": {h.Side, h.Three},
		"empty":        {h.Four, h.Four},
		"backwards":    {h.Four, h.Three},
		"sha256 here":  {strings.Repeat("a", 64), strings.Repeat("b", 64)},
	} {
		out := filepath.Join(t.TempDir(), "range")
		err := (git.Backend{}).WriteRange(context.Background(), backend.Repo{Dir: h.Dir}, c[0], c[1], out)
		var rr *backend.RangeRefused
		if !errors.As(err, &rr) {
			t.Errorf("%s: want RangeRefused, got %v", name, err)
		}
		if _, err := os.Stat(out); !os.IsNotExist(err) {
			t.Errorf("%s: a refused range wrote %s", name, out)
		}
	}
}
