package cli

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gitmick/ktonpkg/scope"
	nregistry "kton.dev/nekton/registry"
	"kton.dev/plankton/core"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
	"github.com/kton-protocol/kton-cockpit/cockpit/workflowmod"
	"github.com/kton-protocol/kton-cockpit/internal/config"
)

// install --as signs everything the install signs — its scope's seed and the installed claim — with
// that key of the keyring, under say --as's rules: a name say --as refuses is refused with the same
// code before the package is copied, and nothing is written (userinterface 55b05ebe, SPEC §8.7).
func TestInstall_AsSignsTheSeedAndTheClaimWithTheNamedKey(t *testing.T) {
	r := testrepo.New(t)
	ring := t.TempDir()
	ringKey := func(name string) ed25519.PublicKey {
		pub, priv, _ := ed25519.GenerateKey(rand.Reader)
		os.WriteFile(filepath.Join(ring, name+"-claims.key"), []byte(hex.EncodeToString(priv.Seed())+"\n"), 0o600)
		os.WriteFile(filepath.Join(ring, name+"-claims.pub"), []byte(hex.EncodeToString(pub)+"\n"), 0o644)
		return pub
	}
	lane := ringKey("lane-a")
	ringKey("stranger") // in the keyring, in no trust tier
	r.Write(t, ".kton/keys/lanes/lane-a-claims.pub", hex.EncodeToString(lane)+"\n")
	raw := testrepo.DefaultConfig()
	r.SetKeyring(t, ring)
	raw.Trust.Tiers = append(raw.Trust.Tiers, "lanes")
	r.WriteConfig(t, raw)
	r.Use(t)
	ctx := context.Background()
	c := cockpit.New(cockpit.Start{})

	pkg := func(name string, templates map[string]string) string {
		src := t.TempDir()
		os.MkdirAll(filepath.Join(src, "templates"), 0o755)
		for f, body := range templates {
			os.WriteFile(filepath.Join(src, "templates", f+".json"), []byte(body), 0o644)
		}
		_, key, _ := ed25519.GenerateKey(rand.Reader)
		dir := filepath.Join(t.TempDir(), name)
		if _, _, err := scope.BuildTemplates(dir, name, "v1", filepath.Join(src, "templates"), "", key, scope.Options{}); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	// A vocabulary that brings the installed template, so later installs are recorded as claims.
	str := `{"type": "string"}`
	words := pkg("words", map[string]string{"installed": `{"name": "installed", "target": "either",
  "predicate": "https://example.org/words/installed", "fields": {"package": ` + str + `, "seal": ` + str +
		`, "head": ` + str + `, "ray": ` + str + `, "name": ` + str + `, "label": ` + str + `}}`})
	if _, err := workflowmod.Install(ctx, c, workflowmod.InstallRequest{Path: words, Allow: true}); err != nil {
		t.Fatalf("install words: %v", err)
	}

	cfg, err := config.Load(ctx, r.Root)
	if err != nil {
		t.Fatal(err)
	}
	ownHex, err := os.ReadFile(strings.TrimSuffix(cfg.NektonKey, ".key") + ".pub")
	if err != nil {
		t.Fatal(err)
	}
	own, err := core.ParsePublicKeyHex(strings.TrimSpace(string(ownHex)))
	if err != nil {
		t.Fatal(err)
	}
	// signedBy checks the record id's envelope verifies under lane-a's key (by its keyid) and not the checkout's.
	signedBy := func(what, id string) {
		t.Helper()
		reg, err := nregistry.Open(cfg.NektonDir)
		if err != nil {
			t.Fatal(err)
		}
		for _, rec := range reg.Records(0) {
			if rec.ClaimID != id {
				continue
			}
			if got := core.VerifiedSignerKeyID(rec.Envelope, []ed25519.PublicKey{lane}); got != core.KeyIDHex(lane) {
				t.Errorf("%s %s: want signed by lane-a (keyid %s), got %q", what, id, core.KeyIDHex(lane), got)
			}
			if core.VerifiedSignerKeyID(rec.Envelope, []ed25519.PublicKey{own}) != "" {
				t.Errorf("%s %s is signed by the checkout's own key", what, id)
			}
			return
		}
		t.Errorf("%s %s is not in the registry", what, id)
	}

	// Refused: a key say --as refuses (in no tier, not in the keyring), the same code, nothing written.
	other := pkg("other", map[string]string{"note": tmpl("note", "https://example.org/other/note")})
	before, stBefore := gitAt(t, r.Root, "rev-parse", "HEAD"), gitAt(t, r.Root, "status", "--porcelain", "--untracked-files=all")
	for _, as := range []string{"stranger", "nobody"} {
		var ref *cockpit.Refusal
		if _, err := workflowmod.Install(ctx, c, workflowmod.InstallRequest{Path: other, As: as}); !errors.As(err, &ref) || ref.Code != "identity.as" {
			t.Errorf("install --as %s: want identity.as, got %v", as, err)
		}
		stdout, _, code := r.CockpitSplit(t, "install", other, "--as", as, "--json")
		var cli struct{ Code string }
		if code != 2 || json.Unmarshal([]byte(stdout), &cli) != nil || cli.Code != "identity.as" {
			t.Errorf("cockpit install --as %s: want exit 2 and identity.as, got %d\n%s", as, code, stdout)
		}
	}
	if _, err := os.Stat(filepath.Join(r.Root, ".kton", "packages", "other@v1")); err == nil {
		t.Fatal("a refused install --as copied the package")
	}
	if after, st := gitAt(t, r.Root, "rev-parse", "HEAD"), gitAt(t, r.Root, "status", "--porcelain", "--untracked-files=all"); after != before || st != stBefore {
		t.Fatalf("a refused install --as wrote: HEAD %s -> %s, status %q -> %q", before, after, stBefore, st)
	}

	// Go: the seed of other@v1 and the installed claim are lane-a's.
	out, err := workflowmod.Install(ctx, c, workflowmod.InstallRequest{Path: other, As: "lane-a"})
	if err != nil {
		t.Fatalf("install --as lane-a: %v", err)
	}
	if out.ClaimID == "" {
		t.Fatalf("no installed claim was written: %+v", out)
	}
	signedBy("the scope seed", out.Scope)
	signedBy("the installed claim", out.ClaimID)

	// The scope install --as opened is said into as that key, alone and in a batch; the checkout's own
	// installation scope (words@v1) still takes a claim said as lane-a (kton-review F1 on #528).
	f := map[string]string{"package": out.Package, "seal": out.Seal, "head": out.Head, "ray": out.Package, "name": out.Name, "label": out.Label}
	if said, err := c.Say(ctx, cockpit.SayRequest{Subject: out.Revision, Template: "installed", Scope: "other@v1", As: "lane-a", Fields: f}); err != nil {
		t.Errorf("say --as lane-a --scope other@v1: %v", err)
	} else {
		signedBy("a claim said into other@v1", said.ClaimID)
	}
	g := map[string]string{"package": out.Package, "seal": out.Seal, "head": out.Head, "ray": out.Package, "name": out.Name, "label": "again"}
	if b, err := c.SayBatch(ctx, cockpit.SayBatchRequest{Claims: []cockpit.SayRequest{
		{Subject: out.Revision, Template: "installed", Scope: "other@v1", As: "lane-a", Fields: g},
		{Subject: out.Revision, Template: "installed", Scope: "words@v1", As: "lane-a", Fields: g},
	}}); err != nil {
		t.Errorf("say --batch --as lane-a into other@v1 and words@v1: %v", err)
	} else {
		signedBy("a batch claim said into other@v1", b.Claims[0].ClaimID)
	}

	// The command line answers alike.
	third := pkg("third", map[string]string{"note": tmpl("note", "https://example.org/third/note")})
	stdout, _, code := r.CockpitSplit(t, "install", third, "--as", "lane-a", "--json")
	var res workflowmod.InstallResult
	if code != 0 || json.Unmarshal([]byte(stdout), &res) != nil || res.ClaimID == "" {
		t.Fatalf("cockpit install --as lane-a: exit %d\n%s", code, stdout)
	}
	signedBy("the scope seed (cli)", res.Scope)
	signedBy("the installed claim (cli)", res.ClaimID)
}

// An installation's scope is found by the key that signs: install --as lane-a after a plain install of the
// same name@label opens a second scope of that name, seeded by lane-a, and a claim said --as lane-a joins
// that one while a claim said as the checkout joins the plain install's (kton-review note on #528, SPEC §8.7).
func TestInstall_AsAfterAPlainInstallOpensASecondScopeOfThatName(t *testing.T) {
	r := testrepo.New(t)
	ring := t.TempDir()
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	os.WriteFile(filepath.Join(ring, "lane-a-claims.key"), []byte(hex.EncodeToString(priv.Seed())+"\n"), 0o600)
	os.WriteFile(filepath.Join(ring, "lane-a-claims.pub"), []byte(hex.EncodeToString(pub)+"\n"), 0o644)
	r.Write(t, ".kton/keys/lanes/lane-a-claims.pub", hex.EncodeToString(pub)+"\n")
	raw := testrepo.DefaultConfig()
	r.SetKeyring(t, ring)
	raw.Trust.Tiers = append(raw.Trust.Tiers, "lanes")
	r.WriteConfig(t, raw)
	r.Use(t)
	ctx := context.Background()
	c := cockpit.New(cockpit.Start{})

	src := t.TempDir()
	os.MkdirAll(filepath.Join(src, "templates"), 0o755)
	os.WriteFile(filepath.Join(src, "templates", "note.json"), []byte(tmpl("note", "https://example.org/dup/note")), 0o644)
	_, key, _ := ed25519.GenerateKey(rand.Reader)
	dir := filepath.Join(t.TempDir(), "dup")
	if _, _, err := scope.BuildTemplates(dir, "dup", "v1", filepath.Join(src, "templates"), "", key, scope.Options{}); err != nil {
		t.Fatal(err)
	}

	plain, err := workflowmod.Install(ctx, c, workflowmod.InstallRequest{Path: dir, Allow: true})
	if err != nil {
		t.Fatalf("install: %v", err)
	}
	as, err := workflowmod.Install(ctx, c, workflowmod.InstallRequest{Path: dir, As: "lane-a", Allow: true})
	if err != nil {
		t.Fatalf("install --as lane-a after a plain install: %v", err)
	}
	if plain.Scope == "" || as.Scope == "" || plain.Scope == as.Scope {
		t.Fatalf("want two scopes of dup@v1, the plain install's and lane-a's; got %q and %q", plain.Scope, as.Scope)
	}

	joined := func(who, signAs, want string) {
		t.Helper()
		said, err := c.Say(ctx, cockpit.SayRequest{Subject: "sha256:" + strings.Repeat("ab", 32), Template: "note",
			Scope: "dup@v1", As: signAs, Fields: map[string]string{"note": who}})
		if err != nil {
			t.Fatalf("say as %s into dup@v1: %v", who, err)
		}
		if said.Chain == nil || said.Chain.Scope != want {
			t.Errorf("a claim said as %s joined %+v, want scope %s", who, said.Chain, want)
		}
	}
	joined("lane-a", "lane-a", as.Scope)
	joined("the checkout", "", plain.Scope)
}
