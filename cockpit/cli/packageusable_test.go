package cli

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gitmick/ktonpkg/scope"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
	"github.com/kton-protocol/kton-cockpit/cockpit/workflowmod"
	"github.com/kton-protocol/kton-cockpit/internal/packages"
)

// Two installed revisions of one package (ui-shell's D8): ui list marks only the later one usable, with
// its seal, and packages.Find (workflow run and result) picks that same one, though its directory sorts
// first: qm@v10 follows qm@v2 in the chain, and sorts before it. Two installations whose chains do not
// meet are both unusable, and Find refuses the name rather than pick one by directory.
func TestPackages_OneUsableInstallPerPackage(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	_, key, _ := ed25519.GenerateKey(rand.Reader)
	dir := filepath.Join(t.TempDir(), "qm")
	buildPkg(t, dir, "qm", "v2", key, map[string]string{"approves": tmpl("approves", "https://example.org/approves")})
	p, err := scope.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	rev, err := p.WithSigner(key, scope.Options{}).NewRevision("v10")
	if err != nil {
		t.Fatal(err)
	}
	if err := rev.SetProfile(scope.ProfileTemplates); err != nil {
		t.Fatal(err)
	}
	if _, err := rev.AddTemplate("approves", []byte(tmpl("approves", "https://example.org/approves-v10"))); err != nil {
		t.Fatal(err)
	}
	if _, err := rev.Seal(); err != nil {
		t.Fatal(err)
	}
	if _, err := workflowmod.Install(context.Background(), cockpit.New(cockpit.Start{}), workflowmod.InstallRequest{Path: dir, Allow: true}); err != nil {
		t.Fatalf("install qm@v10: %v", err)
	}
	const older, newer = ".kton/packages/qm@v2", ".kton/packages/qm@v10"
	if !(newer < older) {
		t.Fatal("the test needs the later revision's directory to sort first")
	}
	seals := map[string]string{}
	entries, err := packages.ListEach(r.Root)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		seals[e.Dir] = e.Seal.ID
	}
	if seals[newer] == "" || seals[newer] == seals[older] {
		t.Fatalf("the two revisions' seals: %v", seals)
	}

	listing := func() map[string]UIPackage {
		t.Helper()
		stdout, stderr, code := r.CockpitSplit(t, "ui", "list", "--json")
		var l UIListing
		if code != 0 || json.Unmarshal([]byte(stdout), &l) != nil {
			t.Fatalf("ui list --json (exit %d):\n%s\n%s", code, stdout, stderr)
		}
		by := map[string]UIPackage{}
		for _, p := range l.Packages {
			by[p.Dir] = p
		}
		return by
	}
	by := listing()
	if p := by[newer]; !p.Usable || p.Seal != seals[newer] || len(p.Refused) != 0 {
		t.Errorf("qm@v10, the later revision: want usable with its seal %s: %+v", seals[newer], p)
	}
	if p := by[older]; p.Usable || p.Seal != seals[older] || len(p.Refused) == 0 || p.Refused[0].Code != "package.unusable" {
		t.Errorf("qm@v2, the earlier revision: want usable false, refused package.unusable: %+v", p)
	}
	in, err := packages.Find(r.Root, "qm")
	if err != nil || in.Dir != newer || in.Seal.ID != seals[newer] {
		t.Errorf("Find qm: want %s, got %+v (%v)", newer, in, err)
	}

	// Two packages named other, by two keys: their chains do not meet.
	_, keyA, _ := ed25519.GenerateKey(rand.Reader)
	_, keyB, _ := ed25519.GenerateKey(rand.Reader)
	buildPkg(t, filepath.Join(t.TempDir(), "other-a"), "other", "v1", keyA, map[string]string{"notes": tmpl("notes", "https://example.org/a")})
	buildPkg(t, filepath.Join(t.TempDir(), "other-b"), "other", "v2", keyB, map[string]string{"notes": tmpl("notes", "https://example.org/b")})
	by = listing()
	for _, d := range []string{".kton/packages/other@v1", ".kton/packages/other@v2"} {
		if p, ok := by[d]; !ok || p.Usable || p.Seal == "" {
			t.Errorf("%s, whose chain does not meet the other's: want listed, usable false, with its seal: %+v", d, p)
		}
	}
	if in, err := packages.Find(r.Root, "other"); err == nil || !strings.Contains(err.Error(), "neither of which follows the other") {
		t.Errorf("Find other with two unrelated installations: want refused, got %+v (%v)", in, err)
	}
	if p := by[newer]; !p.Usable {
		t.Errorf("qm@v10 is no longer usable beside the two others: %+v", p)
	}
}
