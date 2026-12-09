package cli

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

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
	// (d) three packages named same, by three keys (kton-review N1 on #521).
	for i, label := range []string{"v1", "v2", "v3"} {
		_, k, _ := ed25519.GenerateKey(rand.Reader)
		buildPkg(t, filepath.Join(t.TempDir(), "same-"+label), "same", label, k, map[string]string{"notes": tmpl("notes", fmt.Sprintf("https://example.org/same%d", i))})
	}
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

// An admitted install that packages.Usable leaves unused says why, naming the other install, the same
// reason in ui list and in doctor --json (kton-review on #505): (a) an identical copy of the used
// revision, (b) an earlier revision beside a later one, (c) two revisions of one package neither of
// which follows the other, (d) another package of the same name.
func TestPackages_AnUnusedInstallNamesTheOtherInstall(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	_, key, _ := ed25519.GenerateKey(rand.Reader)
	install := func(dir string) {
		t.Helper()
		if _, err := workflowmod.Install(context.Background(), cockpit.New(cockpit.Start{}), workflowmod.InstallRequest{Path: dir, Allow: true}); err != nil {
			t.Fatalf("install %s: %v", dir, err)
		}
	}
	revise := func(dir, label string) {
		t.Helper()
		p, err := scope.Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		rev, err := p.WithSigner(key, scope.Options{}).NewRevision(label)
		if err != nil {
			t.Fatal(err)
		}
		if err := rev.SetProfile(scope.ProfileTemplates); err != nil {
			t.Fatal(err)
		}
		if _, err := rev.AddTemplate("approves", []byte(tmpl("approves", "https://example.org/approves-"+label))); err != nil {
			t.Fatal(err)
		}
		if _, err := rev.Seal(); err != nil {
			t.Fatal(err)
		}
	}

	// (b) qm@v1 and its later revision qm@v2; (a) a copy of qm@v2 under another directory.
	qm := filepath.Join(t.TempDir(), "qm")
	buildPkg(t, qm, "qm", "v1", key, map[string]string{"approves": tmpl("approves", "https://example.org/approves")})
	revise(qm, "v2")
	install(qm)
	if err := os.CopyFS(filepath.Join(r.Root, ".kton", "packages", "qm-copy@v2"), os.DirFS(filepath.Join(r.Root, ".kton", "packages", "qm@v2"))); err != nil {
		t.Fatal(err)
	}
	// (c) one package, fork@v1, revised twice from v1: fork@v2a and fork@v2b do not follow each other.
	fork := filepath.Join(t.TempDir(), "fork")
	buildPkg(t, fork, "fork", "v1", key, map[string]string{"approves": tmpl("approves", "https://example.org/fork")})
	forkB := filepath.Join(t.TempDir(), "fork-b")
	if err := os.CopyFS(forkB, os.DirFS(fork)); err != nil {
		t.Fatal(err)
	}
	revise(fork, "v2a")
	install(fork)
	revise(forkB, "v2b")
	install(forkB)
	// (c) beside an earlier revision only some latest installs follow: branch v1 -> v2 -> v3a and v1 -> v2b
	// (kton-review F1 on #516); branch@v2 is followed by v3a, not by v2b.
	branch := filepath.Join(t.TempDir(), "branch")
	buildPkg(t, branch, "branch", "v1", key, map[string]string{"approves": tmpl("approves", "https://example.org/branch")})
	branchB := filepath.Join(t.TempDir(), "branch-b")
	if err := os.CopyFS(branchB, os.DirFS(branch)); err != nil {
		t.Fatal(err)
	}
	revise(branch, "v2")
	install(branch)
	revise(branch, "v3a")
	install(branch)
	revise(branchB, "v2b")
	install(branchB)
	// (c) three latest installs, two of which follow an earlier revision (kton-review's nit on #516):
	// tri v1 -> v2 -> v3a, v2 -> v3b and v1 -> v2c.
	tri := filepath.Join(t.TempDir(), "tri")
	buildPkg(t, tri, "tri", "v1", key, map[string]string{"approves": tmpl("approves", "https://example.org/tri")})
	triC := filepath.Join(t.TempDir(), "tri-c")
	if err := os.CopyFS(triC, os.DirFS(tri)); err != nil {
		t.Fatal(err)
	}
	revise(tri, "v2")
	install(tri)
	triB := filepath.Join(t.TempDir(), "tri-b")
	if err := os.CopyFS(triB, os.DirFS(tri)); err != nil {
		t.Fatal(err)
	}
	revise(tri, "v3a")
	install(tri)
	revise(triB, "v3b")
	install(triB)
	revise(triC, "v2c")
	install(triC)
	// (d) two packages named other, by two keys.
	_, keyA, _ := ed25519.GenerateKey(rand.Reader)
	_, keyB, _ := ed25519.GenerateKey(rand.Reader)
	buildPkg(t, filepath.Join(t.TempDir(), "other-a"), "other", "v1", keyA, map[string]string{"notes": tmpl("notes", "https://example.org/a")})
	buildPkg(t, filepath.Join(t.TempDir(), "other-b"), "other", "v2", keyB, map[string]string{"notes": tmpl("notes", "https://example.org/b")})
	// (d) three packages named same, by three keys (kton-review N1 on #521).
	for i, label := range []string{"v1", "v2", "v3"} {
		_, k, _ := ed25519.GenerateKey(rand.Reader)
		buildPkg(t, filepath.Join(t.TempDir(), "same-"+label), "same", label, k, map[string]string{"notes": tmpl("notes", fmt.Sprintf("https://example.org/same%d", i))})
	}

	stdout, stderr, code := r.CockpitSplit(t, "ui", "list", "--json")
	var l UIListing
	if code != 0 || json.Unmarshal([]byte(stdout), &l) != nil {
		t.Fatalf("ui list --json (exit %d):\n%s\n%s", code, stdout, stderr)
	}
	by := map[string]UIPackage{}
	for _, p := range l.Packages {
		by[p.Dir] = p
	}
	stdout, stderr, _ = r.CockpitSplit(t, "doctor", "--json")
	var rep struct {
		Steps []struct {
			Text string `json:"text"`
		} `json:"steps"`
	}
	if json.Unmarshal([]byte(stdout), &rep) != nil {
		t.Fatalf("doctor --json:\n%s\n%s", stdout, stderr)
	}
	const pk = ".kton/packages/"
	for _, c := range []struct{ dir, reason string }{
		{pk + "qm-copy@v2", "the same revision is installed at " + pk + "qm@v2"},
		{pk + "qm@v1", "a later revision is installed at " + pk + "qm@v2"},
		{pk + "fork@v2a", "installed more than once, at " + pk + "fork@v2a and " + pk + "fork@v2b, as revisions neither of which follows the other"},
		{pk + "fork@v2b", "installed more than once, at " + pk + "fork@v2a and " + pk + "fork@v2b, as revisions neither of which follows the other"},
		{pk + "fork@v1", "later revisions are installed at " + pk + "fork@v2a and " + pk + "fork@v2b, neither of which follows the other"},
		{pk + "branch@v2", "a later revision is installed at " + pk + "branch@v3a; the latest installs, at " + pk + "branch@v2b and " + pk + "branch@v3a, are revisions neither of which follows the other"},
		{pk + "branch@v1", "later revisions are installed at " + pk + "branch@v2b and " + pk + "branch@v3a, neither of which follows the other"},
		{pk + "branch@v2b", "installed more than once, at " + pk + "branch@v2b and " + pk + "branch@v3a, as revisions neither of which follows the other"},
		{pk + "branch@v3a", "installed more than once, at " + pk + "branch@v2b and " + pk + "branch@v3a, as revisions neither of which follows the other"},
		{pk + "tri@v2", "later revisions are installed at " + pk + "tri@v3a and " + pk + "tri@v3b; the latest installs, at " + pk + "tri@v2c, " + pk + "tri@v3a and " + pk + "tri@v3b" + ", are revisions none of which follows another"},
		{pk + "tri@v1", "later revisions are installed at " + pk + "tri@v2c, " + pk + "tri@v3a and " + pk + "tri@v3b" + ", none of which follows another"},
		{pk + "tri@v3a", "installed more than once, at " + pk + "tri@v2c, " + pk + "tri@v3a and " + pk + "tri@v3b" + ", as revisions none of which follows another"},
		{pk + "same@v1", "other packages named same are installed at " + pk + "same@v2 and " + pk + "same@v3: a name must say which package it is"},
		{pk + "other@v1", "another package named other is installed at " + pk + "other@v2: a name must say which package it is"},
		{pk + "other@v2", "another package named other is installed at " + pk + "other@v1: a name must say which package it is"},
	} {
		p := by[c.dir]
		if p.Usable || len(p.Refused) != 1 || p.Refused[0].Code != "package.unusable" || p.Refused[0].Reason != c.reason {
			t.Errorf("ui list %s: want refused package.unusable %q, got %+v", c.dir, c.reason, p.Refused)
			continue
		}
		// An install beside the one in use is not used; the others contribute nothing.
		want := "the allowed package " + p.Name + " contributes nothing: " + p.Refused[0].Reason
		if (strings.HasPrefix(c.reason, "the same") || strings.HasPrefix(c.reason, "a later")) && !strings.Contains(c.reason, ";") {
			want = "the allowed package " + p.Name + " at " + c.dir + " is not used: " + p.Refused[0].Reason
		}
		said := false
		for _, s := range rep.Steps {
			said = said || s.Text == want
		}
		if !said {
			t.Errorf("doctor --json does not say %q:\n%s", want, stdout)
		}
	}
	if p := by[pk+"qm@v2"]; !p.Usable {
		t.Errorf("qm@v2, the later revision, is not usable: %+v", p)
	}
}

// ui list --json gives each install sealedAt beside seal: its seal claim's when as signed (RFC 3339),
// read fresh from the package's store, for display only. Both revisions of one package carry their own,
// the earlier unusable install too. A chain cache entry written before ktonpkg's ClaimInfo carried When
// (cache version 2, no when) is not taken as is: sealedAt is the same with it in the cache.
func TestUIList_SealedAtIsTheSealClaimsWhen(t *testing.T) {
	cache := t.TempDir()
	t.Setenv("KTONPKG_CHAIN_CACHE", cache)
	r := testrepo.New(t)
	r.Use(t)
	before := time.Now().Add(-time.Second)
	_, key, _ := ed25519.GenerateKey(rand.Reader)
	dir := filepath.Join(t.TempDir(), "qm")
	buildPkg(t, dir, "qm", "v1", key, map[string]string{"approves": tmpl("approves", "https://example.org/approves")})
	p, err := scope.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	rev, err := p.WithSigner(key, scope.Options{}).NewRevision("v2")
	if err != nil {
		t.Fatal(err)
	}
	if err := rev.SetProfile(scope.ProfileTemplates); err != nil {
		t.Fatal(err)
	}
	if _, err := rev.AddTemplate("approves", []byte(tmpl("approves", "https://example.org/approves-v2"))); err != nil {
		t.Fatal(err)
	}
	if _, err := rev.Seal(); err != nil {
		t.Fatal(err)
	}
	if _, err := workflowmod.Install(context.Background(), cockpit.New(cockpit.Start{}), workflowmod.InstallRequest{Path: dir, Allow: true}); err != nil {
		t.Fatalf("install qm@v2: %v", err)
	}
	after := time.Now().Add(time.Second)

	// The seal claims as ktonpkg reads them with no cache at all.
	t.Setenv("KTONPKG_CHAIN_CACHE", "off")
	want := map[string]scope.ClaimInfo{}
	entries, err := packages.ListEach(r.Root)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		want[e.Dir] = e.Seal
	}
	t.Setenv("KTONPKG_CHAIN_CACHE", cache)
	dirs := []string{".kton/packages/qm@v1", ".kton/packages/qm@v2"}

	check := func(what string) {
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
		for _, d := range dirs {
			got, seal := by[d], want[d]
			at, err := time.Parse(time.RFC3339, got.SealedAt)
			if err != nil || got.SealedAt != seal.When || got.Seal != seal.ID || at.Before(before) || at.After(after) {
				t.Errorf("%s: %s: want sealedAt %q (the seal claim %s's when, between %s and %s), got %q seal %s (%v)",
					what, d, seal.When, seal.ID, before.Format(time.RFC3339), after.Format(time.RFC3339), got.SealedAt, got.Seal, err)
			}
		}
	}
	check("fresh")

	// Turn every cache entry into one written before When: version 2, no when.
	files, _ := filepath.Glob(filepath.Join(cache, "*.json"))
	if len(files) == 0 {
		t.Fatal("ui list left no chain cache entry")
	}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		var c map[string]any
		if err := json.Unmarshal(b, &c); err != nil {
			t.Fatal(err)
		}
		c["Version"] = 2
		claims, _ := c["Claims"].([]any)
		for _, ci := range claims {
			delete(ci.(map[string]any), "When")
		}
		if b, err = json.Marshal(c); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	check("with older cache entries")
}
