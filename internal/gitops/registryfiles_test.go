package gitops

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// registryRepo is a git repository with a cockpit configuration under .kton/.
func registryRepo(t *testing.T) (string, func(args ...string) string, func(rel, body string)) {
	t.Helper()
	dir := t.TempDir()
	git := func(args ...string) string {
		t.Helper()
		c := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@x"}, args...)...)
		c.Dir = dir
		out, err := c.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	write := func(rel, body string) {
		t.Helper()
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	git("init", "--quiet")
	write(".kton/cockpit.config.json", "{}\n")
	return dir, git, write
}

// The globs name exactly the stores' files: git reads merge=union for plankton's material file and for
// nothing else (nekton is not merged into main, MH 15.12.); it ignores the two .seq files, both peers.json
// and lock files, and no record.
func TestRegistryFiles_TheGlobsMatchTheStoresFiles(t *testing.T) {
	dir, git, _ := registryRepo(t)
	if wrote, err := EnsureRegistryFiles(dir); err != nil || len(wrote) != 2 {
		t.Fatalf("want both files written: %v %v", wrote, err)
	}
	union := []string{".kton/plankton/objects/material.jsonl"}
	not := []string{
		".kton/nekton/objects/unscoped.nekton.jsonl",
		".kton/nekton/objects/scope/ab12.nekton.jsonl",
		".kton/nekton/objects/scope/ab12.material.jsonl",
		".kton/nekton/objects/.root",
		".kton/nekton/.seq",
		".kton/plankton/objects/sha256/ab12.json",
		".kton/kept/ab/ab12.json",
		"material.jsonl",
		"data/x.nekton.jsonl",
	}
	for _, p := range union {
		if got := git("check-attr", "merge", "--", p); !strings.HasSuffix(got, ": merge: union") {
			t.Errorf("%s: %s", p, got)
		}
	}
	for _, p := range not {
		if got := git("check-attr", "merge", "--", p); !strings.HasSuffix(got, ": merge: unspecified") {
			t.Errorf("%s should merge as git does: %s", p, got)
		}
	}
	ignored := []string{".kton/plankton/.seq", ".kton/nekton/.seq", ".kton/plankton/peers.json", ".kton/nekton/peers.json",
		".kton/nekton/objects/scope/.ab12.lock", ".kton/plankton/registry.lock"}
	for _, p := range ignored {
		if c := exec.Command("git", "check-ignore", "-q", "--no-index", "--", p); func() error { c.Dir = dir; return c.Run() }() != nil {
			t.Errorf("%s is not ignored", p)
		}
		if !LocalOnly(p) {
			t.Errorf("LocalOnly(%s) is false", p)
		}
	}
	for _, p := range append(union, ".kton/nekton/objects/.root", ".kton/plankton/objects/sha256/ab12.json", ".kton/nekton/objects/.format") {
		if c := exec.Command("git", "check-ignore", "-q", "--no-index", "--", p); func() error { c.Dir = dir; return c.Run() }() == nil {
			t.Errorf("%s is ignored", p)
		}
		if LocalOnly(p) {
			t.Errorf("LocalOnly(%s) is true", p)
		}
	}
	// Asked again, nothing is missing and nothing is written.
	if wrote, err := EnsureRegistryFiles(dir); err != nil || len(wrote) != 0 {
		t.Errorf("a second call wrote %v %v", wrote, err)
	}
}

// What sync runs before it merges: the local files leave the index and the two files are committed, in a
// commit of their own that takes nothing else staged; the files stay in the working tree. Asked again it
// does nothing. With commits off it does nothing at all.
func TestKeepRegistryMergeable_CommitsTheChangeAlone(t *testing.T) {
	dir, git, write := registryRepo(t)
	write(".kton/nekton/.seq", `{"epoch":"e","next":3}`)
	write(".kton/nekton/objects/scope/ab.nekton.jsonl", "claim\n")
	git("add", "-A")
	git("commit", "--quiet", "-m", "an older cockpit")
	write("mine.txt", "staged by a person\n")
	git("add", "mine.txt")

	if note, err := KeepRegistryMergeable(context.Background(), Git{Root: dir, Commit: false, SessionID: "s"}); err != nil || note != "" {
		t.Fatalf("with commits off: %q %v", note, err)
	}
	if git("ls-files", "--", ".kton/nekton/.seq") == "" {
		t.Fatal("with commits off the index changed")
	}
	note, err := KeepRegistryMergeable(context.Background(), Git{Root: dir, Commit: true, SessionID: "s"})
	if err != nil || !strings.Contains(note, "stopped sharing .kton/nekton/.seq") {
		t.Fatalf("note %q, err %v", note, err)
	}
	got := git("show", "--name-status", "--format=", "HEAD")
	if got != "A\t.kton/.gitattributes\nA\t.kton/.gitignore\nD\t.kton/nekton/.seq" {
		t.Errorf("the commit holds:\n%s", got)
	}
	if staged := git("diff", "--cached", "--name-only"); staged != "mine.txt" {
		t.Errorf("a person's staged file was taken or dropped: %q", staged)
	}
	if b, err := os.ReadFile(filepath.Join(dir, ".kton", "nekton", ".seq")); err != nil || string(b) != `{"epoch":"e","next":3}` {
		t.Errorf("the store's .seq changed here: %q %v", b, err)
	}
	head := git("rev-parse", "HEAD")
	if note, err := KeepRegistryMergeable(context.Background(), Git{Root: dir, Commit: true, SessionID: "s"}); err != nil || note != "" || git("rev-parse", "HEAD") != head {
		t.Errorf("asked again: %q %v", note, err)
	}
}

// A directory that is no cockpit repository (no .kton/cockpit.config.json) is left as it is.
func TestCommitAndPush_LeavesARepositoryWithoutAConfigurationAlone(t *testing.T) {
	dir, git, write := registryRepo(t)
	if err := os.Remove(filepath.Join(dir, ".kton", "cockpit.config.json")); err != nil {
		t.Fatal(err)
	}
	write("a.csv", "a\n")
	if _, err := CommitAndPush(context.Background(), Git{Root: dir, Commit: true, SessionID: "s"}, []string{"a.csv"}, "a"); err != nil {
		t.Fatal(err)
	}
	if got := git("show", "--name-only", "--format=", "HEAD"); got != "a.csv" {
		t.Errorf("the commit holds:\n%s", got)
	}
	if _, err := os.Stat(filepath.Join(dir, ".kton", ".gitattributes")); !os.IsNotExist(err) {
		t.Errorf(".gitattributes was written: %v", err)
	}
}
