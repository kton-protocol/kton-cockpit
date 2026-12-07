package cli

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gitmick/ktonpkg/scope"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
	"github.com/kton-protocol/kton-cockpit/cockpit/workflowmod"
)

// requiring is ktonpkg's good verticle declaring the given requires.json.
func requiring(t *testing.T, requires string) string {
	return goodVerticle(t, func(dir string) {
		if err := os.WriteFile(filepath.Join(dir, scope.RequiresFile), []byte(requires), 0o644); err != nil {
			t.Fatal(err)
		}
	})
}

// A package's declared requires (ktonpkg v0.10.0) are checked at install: refused with every unmet one
// named while a required package is missing, at another revision or sealed at another head, installed
// once each is met. A refused install writes nothing.
func TestInstall_RefusesAPackageWhoseRequiresAreNotMet(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	ctx := context.Background()
	install := func(dir string) error {
		_, err := workflowmod.Install(ctx, cockpit.New(cockpit.Start{}), workflowmod.InstallRequest{Path: dir, Allow: true})
		return err
	}
	refused := func(dir string, want ...string) {
		t.Helper()
		err := install(dir)
		var ref *cockpit.Refusal
		if !errors.As(err, &ref) || ref.Code != "package.requires" {
			t.Fatalf("want a package.requires refusal, got %v", err)
		}
		for _, w := range want {
			if !strings.Contains(ref.Reason, w) {
				t.Errorf("the refusal does not name %q: %s", w, ref.Reason)
			}
		}
		if _, err := os.Stat(filepath.Join(r.Root, ".kton", "packages", "review@v1")); err == nil {
			t.Fatalf("a refused install wrote the package folder")
		}
	}
	_, key, _ := ed25519.GenerateKey(rand.Reader)
	words, head := buildInto(t, filepath.Join(t.TempDir(), "words"), "words", "v1", goodVerticle(t, func(string) {}), key)
	review := func(requires string) string {
		dir, _ := build(t, "review", "v1", requiring(t, requires))
		return dir
	}

	// Missing, both of them: every unmet requirement is in the one refusal.
	refused(review(`{"packages": [{"package": "words", "at": "v1"}, {"package": "lists"}]}`),
		`requires "words", which is not installed`, `requires "lists", which is not installed`)
	if err := install(words); err != nil {
		t.Fatalf("words: %v", err)
	}
	refused(review(`{"packages": [{"package": "words", "at": "v2"}, {"package": "zeta"}]}`),
		"requires words@v2; the installed revision is v1", `requires "zeta", which is not installed`)
	other := "sha256:" + strings.Repeat("e", 64)
	refused(review(`{"packages": [{"package": "words", "at": "v1", "head": "`+other+`"}]}`), "requires the head "+other)

	// The command line gives the same refusal as {code, clause, reason} on stdout, exit 2.
	stdout, _, code := r.CockpitSplit(t, "install", review(`{"packages": [{"package": "lists"}]}`), "--json")
	var ref struct{ Code, Clause, Reason string }
	if code != 2 || json.Unmarshal([]byte(stdout), &ref) != nil || ref.Code != "package.requires" || ref.Clause == "" {
		t.Errorf("install --json of an unmet require: want exit 2 and the refusal object, got %d\n%s", code, stdout)
	}

	// A later revision installed beside the one it names does not matter: words@v2 beside words@v1, a
	// requirement of words@v1 is met by v1, not refused for v2 being the latest (kton-review T1 on #406).
	if _, head2 := buildInto(t, words, "words", "v2", goodVerticle(t, func(string) {}), key); head2 == head {
		t.Fatal("v2 must seal another head")
	}
	if err := install(words); err != nil {
		t.Fatalf("words v2: %v", err)
	}
	refused(review(`{"packages": [{"package": "words", "at": "v3"}]}`), "requires words@v3; the installed revision is v2")

	// Met: installed at the revision and head it names.
	if err := install(review(`{"packages": [{"package": "words", "at": "v1", "head": "` + head + `", "why": "its templates"}]}`)); err != nil {
		t.Fatalf("a package whose requires are met: %v", err)
	}
	if _, err := os.Stat(filepath.Join(r.Root, ".kton", "packages", "review@v1")); err != nil {
		t.Fatalf("installed, but no package folder: %v", err)
	}
}
