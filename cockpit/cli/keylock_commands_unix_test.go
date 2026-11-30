//go:build !windows

package cli

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/gitmick/ktonpkg/scope"

	"github.com/kton-protocol/kton-cockpit/internal/testrepo"
	"kton.dev/plankton/keys"
)

const pinnedImage = "oci://alpine@sha256:d9e853e87e55526f6b2917df91a2115c36dd7c696a35be12163d44e6e2a4b6bc"

func repoSnapshot(t *testing.T, r *testrepo.Repo) string {
	t.Helper()
	var lines []string
	err := filepath.WalkDir(r.Root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && d.Name() == ".git" {
			return fs.SkipDir
		}
		if !d.IsDir() {
			b, rerr := os.ReadFile(p)
			if rerr != nil {
				return rerr
			}
			sum := sha256.Sum256(b)
			lines = append(lines, p+" "+hex.EncodeToString(sum[:]))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(lines)
	return r.HeadSHA(t) + "\n" + strings.Join(lines, "\n")
}

func lockKeys(t *testing.T, r *testrepo.Repo) {
	t.Helper()
	encryptKeyFile(t, r.Key(testrepo.SessionID), cliPass)
	encryptKeyFile(t, r.Key(testrepo.SessionID+"-claims"), cliPass)
}

// refusedLocked runs cockpit with a wrong passphrase and requires the refusal identity.locked.
func refusedLocked(t *testing.T, r *testrepo.Repo, args ...string) {
	t.Helper()
	before := repoSnapshot(t, r)
	out, code := runNoTerminal(t, r, []string{keys.EnvPassphrase + "=wrong-one"}, args...)
	if code != 2 || !strings.Contains(out, "wrong passphrase") || strings.Contains(out, "wrong-one") {
		t.Errorf("cockpit %s with a wrong passphrase: want exit 2 identity.locked (exit %d):\n%s", strings.Join(args, " "), code, out)
	}
	if after := repoSnapshot(t, r); after != before {
		t.Errorf("cockpit %s, refused, changed the repository:\n--- before\n%s\n--- after\n%s", strings.Join(args, " "), before, after)
	}
}

// ADR-021, command by command: with an encrypted key and a wrong KTON_KEY_PASSPHRASE, a command that
// signs refuses (exit 2, identity.locked's reason) and writes nothing: the repository's files, outside
// .git, and its HEAD are what they were.

func TestKeys_WrongPassphraseWorkflowRunWritesNothing(t *testing.T) {
	r := verticleRepo(t, pinnedImage, pinnedImage)
	r.Write(t, "data/ada.txt", "ada")
	lockKeys(t, r)
	refusedLocked(t, r, "workflow", "run", "greet", "--bind", "name=data/ada.txt")
	refusedLocked(t, r, "workflow", "run", "greet", "--check")
}

func TestKeys_WrongPassphraseRunWritesNothing(t *testing.T) {
	r := verticleRepo(t, pinnedImage, pinnedImage)
	r.Write(t, "data/ada.txt", "ada")
	if out, code := r.Cockpit(t, "run", "new", "first", "--in", "data/ada.txt"); code != 0 {
		t.Fatalf("run new (exit %d):\n%s", code, out)
	}
	lockKeys(t, r)
	refusedLocked(t, r, "run", "first")
}

func TestKeys_WrongPassphraseInstallWritesNothing(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	src := t.TempDir()
	must(t, os.MkdirAll(filepath.Join(src, "templates"), 0o755))
	must(t, os.WriteFile(filepath.Join(src, "templates", "approves.json"), []byte(tmpl("approves", "https://example.org/area/approves")), 0o644))
	_, key, _ := ed25519.GenerateKey(rand.Reader)
	dir := filepath.Join(t.TempDir(), "area")
	if _, _, err := scope.BuildTemplates(dir, "area", "v1", filepath.Join(src, "templates"), "", key, scope.Options{}); err != nil {
		t.Fatal(err)
	}
	lockKeys(t, r)
	refusedLocked(t, r, "install", dir, "--allow")
}

func TestKeys_WrongPassphraseScopeSeedAndSealWriteNothing(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	parent := r.SeedScope(t, "parent")
	child := r.SeedScopeUnder(t, "child", parent)
	raw := testrepo.DefaultConfig()
	raw.Claims.Scopes = map[string]string{"parent": parent, "child": child}
	r.WriteConfig(t, raw)
	lockKeys(t, r)
	refusedLocked(t, r, "scope", "seed", "another")
	refusedLocked(t, r, "scope", "seal", "child")
}
