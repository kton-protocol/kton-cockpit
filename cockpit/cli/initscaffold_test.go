package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
	"github.com/kton-protocol/kton-cockpit/internal/config"
	"github.com/kton-protocol/kton-cockpit/internal/gitops"
)

// The templates init writes are the participant skeleton's, byte for byte. Two copies exist because
// go:embed cannot reach outside this package; this keeps them one.
func TestInitTemplates_MatchTheSkeleton(t *testing.T) {
	ents, err := skeletonTemplates.ReadDir("skeleton/templates")
	if err != nil || len(ents) == 0 {
		t.Fatalf("no embedded templates: %v", err)
	}
	gi, _ := skeletonTemplates.ReadFile("skeleton/gitignore")
	if want, _ := os.ReadFile(filepath.Join("..", "..", "uat", "participant-skeleton", "gitignore")); !bytes.Equal(gi, want) {
		t.Errorf("gitignore differs from uat/participant-skeleton/gitignore")
	}
	ga, _ := skeletonTemplates.ReadFile("skeleton/gitattributes")
	if want, _ := os.ReadFile(filepath.Join("..", "..", "uat", "participant-skeleton", "gitattributes")); len(ga) == 0 || !bytes.Equal(ga, want) {
		t.Errorf("gitattributes differs from uat/participant-skeleton/gitattributes")
	}
	for _, e := range ents {
		got, _ := skeletonTemplates.ReadFile("skeleton/templates/" + e.Name())
		want, err := os.ReadFile(filepath.Join("..", "..", "uat", "participant-skeleton", "templates", e.Name()))
		if err != nil {
			t.Fatalf("%s: %v", e.Name(), err)
		}
		if !bytes.Equal(got, want) {
			t.Errorf("%s differs from uat/participant-skeleton/templates", e.Name())
		}
	}
}

func scaffoldRaw() config.Raw {
	return config.Raw{
		Claims: config.Claims{AllowedTemplates: []string{"reproduces", "working-on", "not-carried"}},
		Trust:  config.Trust{Tiers: []string{"self"}},
	}
}

// After init the .kton/ tree and the allowed templates exist. An existing template is the operator's and stays.
func TestInitScaffold_TheTreeAndTheTemplates(t *testing.T) {
	root := t.TempDir()
	t.Setenv("KTON_KEYS", t.TempDir())
	tdir := filepath.Join(root, ".kton", "templates")
	must(t, os.MkdirAll(tdir, 0o755))
	must(t, os.WriteFile(filepath.Join(tdir, "working-on.json"), []byte("mine"), 0o644))

	raw := scaffoldRaw()
	if _, err := scaffold(root, &raw); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(tdir, "reproduces.json")); err != nil {
		t.Errorf("reproduces.json not written: %v", err)
	}
	if b, _ := os.ReadFile(filepath.Join(tdir, "working-on.json")); string(b) != "mine" {
		t.Errorf("an existing template was overwritten: %q", b)
	}
	if _, err := os.Stat(filepath.Join(tdir, "not-carried.json")); !os.IsNotExist(err) {
		t.Errorf("a template this binary does not carry was invented")
	}
	if _, err := os.Stat(filepath.Join(root, ".kton", ".gitignore")); err != nil {
		t.Errorf(".kton/.gitignore not written: %v", err)
	}
}

// init chooses no identity, however many the machine's key folder holds: one key there may be another party's. It
// names what is there, and trusts nobody.
func TestInitScaffold_ChoosesNoIdentity(t *testing.T) {
	for _, names := range [][]string{nil, {"alice"}, {"alice", "bob"}} {
		root, ring := t.TempDir(), t.TempDir()
		t.Setenv("KTON_KEYS", ring)
		for _, n := range names {
			for _, s := range []string{".key", ".pub", "-claims.key", "-claims.pub"} {
				must(t, os.WriteFile(filepath.Join(ring, n+s), []byte("x"), 0o600))
			}
		}
		raw := scaffoldRaw()
		notes, err := scaffold(root, &raw)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(config.IdentityPath(root)); !os.IsNotExist(err) {
			t.Errorf("%v: an identity was chosen: %v", names, err)
		}
		if m, _ := filepath.Glob(filepath.Join(root, ".kton", "keys", "self", "*.pub")); len(m) != 0 {
			t.Errorf("%v: keys were trusted without an identity: %v", names, m)
		}
		said := strings.Join(notes, "\n")
		for _, n := range append([]string{"no signing identity yet", "cockpit keygen"}, names...) {
			if !strings.Contains(said, n) {
				t.Errorf("%v: the notes do not name %q:\n%s", names, n, said)
			}
		}
	}
}

// A keygen before init makes the keys and says that it must run again after init; that second run keeps them and binds.
func TestKeygen_BeforeInitSaysToRunItAgain(t *testing.T) {
	ring := t.TempDir()
	t.Setenv("KTON_KEYS", ring)
	t.Chdir(t.TempDir())
	said := captureStdout(t, func() { must(t, runKeygen(context.Background(), []string{"alice"})) })
	if !strings.Contains(said, "run `cockpit keygen alice` again") {
		t.Errorf("keygen without a repository does not say what is left to do:\n%s", said)
	}
	made, err := os.ReadFile(filepath.Join(ring, "alice.key"))
	must(t, err)

	r := testrepo.New(t)
	t.Chdir(r.Root)
	must(t, os.Remove(config.IdentityPath(r.Root)))
	raw := scaffoldRaw()
	if _, err := scaffold(r.Root, &raw); err != nil {
		t.Fatal(err)
	}
	said = captureStdout(t, func() { must(t, runKeygen(context.Background(), []string{"alice"})) })
	if strings.Contains(said, "again") || !strings.Contains(said, "this checkout signs as alice") {
		t.Errorf("keygen after init:\n%s", said)
	}
	if kept, _ := os.ReadFile(filepath.Join(ring, "alice.key")); string(kept) != string(made) {
		t.Error("the second keygen replaced the key")
	}
}

// Two parties' repositories under one HOME: in the second one the new key signs, and the first party is not in its
// tier self. The first party's key can be taken there too, by its name.
func TestInit_ASecondRepositorySignsAsTheKeyMadeThere(t *testing.T) {
	ring := t.TempDir()
	t.Setenv("KTON_KEYS", ring)
	for _, c := range []struct{ keygen, signs string }{{"alice", "alice"}, {"bob", "bob"}, {"alice", "alice"}} {
		r := testrepo.New(t)
		t.Chdir(r.Root)
		must(t, os.Remove(config.IdentityPath(r.Root)))
		must(t, os.RemoveAll(filepath.Join(r.Root, ".kton", "keys", "self")))
		raw := scaffoldRaw()
		if _, err := scaffold(r.Root, &raw); err != nil {
			t.Fatal(err)
		}
		must(t, runKeygen(context.Background(), []string{c.keygen}))
		b, err := os.ReadFile(config.IdentityPath(r.Root))
		must(t, err)
		var id config.Identity
		must(t, json.Unmarshal(b, &id))
		if id.SessionID != c.signs || id.PlanktonKey != filepath.Join(ring, c.signs+".key") {
			t.Errorf("keygen %s: signs as %+v", c.keygen, id)
		}
		m, _ := filepath.Glob(filepath.Join(r.Root, ".kton", "keys", "self", "*.pub"))
		if len(m) != 2 || filepath.Base(m[0]) != c.signs+"-claims.pub" {
			t.Errorf("keygen %s: tier self holds %v", c.keygen, m)
		}
	}
}

// init writes .kton/.gitignore and .kton/.gitattributes from the skeleton, which holds every line the
// registry needs (gitops.RegistryIgnores, RegistryUnions); a .gitignore an earlier init wrote is kept and
// gets the lines it lacks, and a .gitattributes of the operator's is kept with ours added.
func TestInitScaffold_WritesTheRegistrysGitFiles(t *testing.T) {
	t.Setenv("KTON_KEYS", t.TempDir())
	root := t.TempDir()
	raw := scaffoldRaw()
	notes, err := scaffold(root, &raw)
	if err != nil {
		t.Fatal(err)
	}
	gi, _ := skeletonTemplates.ReadFile("skeleton/gitignore")
	ga, _ := skeletonTemplates.ReadFile("skeleton/gitattributes")
	for f, want := range map[string][]byte{".gitignore": gi, ".gitattributes": ga} {
		if got, err := os.ReadFile(filepath.Join(root, ".kton", f)); err != nil || !bytes.Equal(got, want) {
			t.Errorf(".kton/%s is not the skeleton's: %v\n%s", f, err, got)
		}
	}
	for _, n := range notes {
		if strings.Contains(n, "added the registry's merge lines") {
			t.Errorf("the skeleton lacks a line the registry needs: %s", n)
		}
	}
	for _, l := range gitops.RegistryIgnores {
		if !strings.Contains(string(gi), "\n"+l+"\n") {
			t.Errorf("skeleton gitignore lacks %q", l)
		}
	}
	for _, l := range gitops.RegistryUnions {
		if !strings.Contains(string(ga), "\n"+l+"\n") {
			t.Errorf("skeleton gitattributes lacks %q", l)
		}
	}

	older := t.TempDir()
	must(t, os.MkdirAll(filepath.Join(older, ".kton"), 0o755))
	must(t, os.WriteFile(filepath.Join(older, ".kton", ".gitignore"), []byte("/local/\n"), 0o644))
	must(t, os.WriteFile(filepath.Join(older, ".kton", ".gitattributes"), []byte("*.csv text\n"), 0o644))
	if _, err := scaffold(older, &raw); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(older, ".kton", ".gitignore"))
	if !strings.HasPrefix(string(b), "/local/\n") || !strings.Contains(string(b), "\n/nekton/.seq\n") {
		t.Errorf("an earlier .gitignore was not extended in place:\n%s", b)
	}
	b, _ = os.ReadFile(filepath.Join(older, ".kton", ".gitattributes"))
	if !strings.HasPrefix(string(b), "*.csv text\n") || !strings.Contains(string(b), "\nplankton/objects/material.jsonl merge=union\n") {
		t.Errorf("the operator's .gitattributes was not extended in place:\n%s", b)
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// captureStdout is what f prints; for short text only, since the pipe is read after f.
func captureStdout(t *testing.T, f func()) string {
	t.Helper()
	rd, wr, err := os.Pipe()
	must(t, err)
	orig := os.Stdout
	os.Stdout = wr
	defer func() { os.Stdout = orig }()
	f()
	must(t, wr.Close())
	b, err := io.ReadAll(rd)
	must(t, err)
	return string(b)
}
