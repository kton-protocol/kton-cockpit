package workflowmod

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/gitmick/ktonpkg/scope"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/internal/binaries"
	"github.com/kton-protocol/kton-cockpit/internal/config"
	"github.com/kton-protocol/kton-cockpit/internal/testrepo"
)

// The set the core offers when it merges the repository's templates with the packages module's must
// not change when the merge moves behind vocab.TemplateProvider: the template hash a say signs under,
// the order, the <package>/<name> rename, the predicate-clash and no-IRI sentences. The goldens below
// were computed from origin/main (7ac6558, before the provider existed) for the
// same fixture, and are the bytes this build must reproduce.
const parityGolden = `{
 "clashes": [
  "the template bad's predicate nope:x is no IRI: its prefix is declared by no alias file",
  "the template dup of the package alpha declares the predicate https://example.org/ex/claimed, which the repository's template claimed declares already: not offered"
 ],
 "templates": {
  "alpha/ok": {
   "Hash": "sha256:3ea1e00622185c64df50e6bd19e90b2f58d431c085b271744743514bb0703084",
   "PackageName": "alpha",
   "Problem": "",
   "Rows": false,
   "FromPackage": true
  },
  "alpha/shared": {
   "Hash": "sha256:aa78a6ba19c8ef90c8e35594a74f584858ee44da600628b4b572e526d6b72a33",
   "PackageName": "alpha",
   "Problem": "",
   "Rows": false,
   "FromPackage": true
  },
  "bad": {
   "Hash": "sha256:0d54b4dd3547d293e8074336ae576b9d79884efbe2722295f9e57b95615b702e",
   "PackageName": "beta",
   "Problem": "the template bad's predicate nope:x is no IRI: its prefix is declared by no alias file",
   "Rows": false,
   "FromPackage": true
  },
  "beta/ok": {
   "Hash": "sha256:4a985e2c033407ae5a25f58c26fd52cbc83c79d7dd2071746a56c005070abcd6",
   "PackageName": "beta",
   "Problem": "",
   "Rows": false,
   "FromPackage": true
  },
  "claimed": {
   "Hash": "sha256:07c78ccf43bd63b21bd89337e13957eb7a0870a9c665adf27b4987ff60439c00",
   "PackageName": "",
   "Problem": "",
   "Rows": false,
   "FromPackage": false
  },
  "other": {
   "Hash": "sha256:9a3961bcabf9e9fe8478a22dc2f0284b83e97fd315257934cc4eee8b4f1c2077",
   "PackageName": "beta",
   "Problem": "",
   "Rows": false,
   "FromPackage": true
  },
  "rows": {
   "Hash": "sha256:16da08273e3606874610d5218a84cf5b567c34dd5bc83d23f7fa224c32282b81",
   "PackageName": "alpha",
   "Problem": "",
   "Rows": true,
   "FromPackage": true
  },
  "shared": {
   "Hash": "sha256:94421a55708fbab2aecdd86e67e0c5824e5ed28f338fe721318b94b8930898f6",
   "PackageName": "",
   "Problem": "",
   "Rows": false,
   "FromPackage": false
  }
 }
}`

func TestTemplateSet_MatchesWhatTheCoreOfferedBeforeTheProvider(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	r.Write(t, ".kton/aliases.json", `{"prefixes":{"ex":"https://example.org/ex/"}}`)
	r.Write(t, ".kton/templates/shared.json", `{"name":"shared","target":"either","predicate":"https://example.org/p/shared","fields":{"note":{"type":"string"}}}`)
	r.Write(t, ".kton/templates/claimed.json", `{"name":"claimed","target":"either","predicate":"ex:claimed","fields":{"note":{"type":"string"}}}`)
	build := func(name, aliases string, templates map[string]string) string {
		src := filepath.Join(t.TempDir(), "templates")
		if err := os.MkdirAll(src, 0o755); err != nil {
			t.Fatal(err)
		}
		if aliases != "" {
			templates["aliases"] = aliases
		}
		for n, b := range templates {
			if err := os.WriteFile(filepath.Join(src, n+".json"), []byte(b), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		_, key, _ := ed25519.GenerateKey(rand.Reader)
		dir := filepath.Join(t.TempDir(), name)
		if _, _, err := scope.BuildTemplates(dir, name, "v1", src, "", key, scope.Options{}); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	alpha := build("alpha", `{"prefixes":{"a":"https://alpha.test/"}}`, map[string]string{
		"shared": `{"name":"shared","target":"either","predicate":"a:shared","fields":{"note":{"type":"string"}}}`,
		"ok":     `{"name":"ok","target":"either","predicate":"a:ok","context":"a:ctx","signerRoles":["a:role"],"fields":{"note":{"type":"string"}}}`,
		"dup":    `{"name":"dup","target":"either","predicate":"https://example.org/ex/claimed","fields":{"note":{"type":"string"}}}`,
		"rows":   `{"name":"rows","target":"either","claims":"rows","predicate":"a:rows","fields":{"note":{"type":"string"}}}`,
	})
	beta := build("beta", "", map[string]string{
		"ok":    `{"name":"ok","target":"either","predicate":"https://beta.test/ok","fields":{"note":{"type":"string"}}}`,
		"other": `{"name":"other","target":"either","predicate":"https://beta.test/other","fields":{"note":{"type":"string"}}}`,
		"bad":   `{"name":"bad","target":"either","predicate":"nope:x","fields":{"note":{"type":"string"}}}`,
	})
	c := cockpit.New(cockpit.Start{})
	for _, p := range []string{alpha, beta} {
		if _, err := Install(context.Background(), c, InstallRequest{Path: p, Allow: true}); err != nil {
			t.Fatal(err)
		}
	}
	cfg, err := config.Load(context.Background(), ".")
	if err != nil {
		t.Fatal(err)
	}
	run := binaries.New(cfg)
	set, origins, err := run.TemplatesWithOrigins()
	if err != nil {
		t.Fatal(err)
	}
	type row struct {
		Hash, PackageName, Problem string
		Rows, FromPackage          bool
	}
	got := struct {
		Clashes   []string       `json:"clashes"`
		Templates map[string]row `json:"templates"`
	}{Clashes: run.TemplateClashes(), Templates: map[string]row{}}
	// The fixture's own words; the fixture repository brings others of its own.
	mine := map[string]bool{"shared": true, "claimed": true, "alpha/shared": true, "alpha/ok": true, "beta/ok": true,
		"other": true, "bad": true, "rows": true, "dup": true}
	for _, n := range set.Names() {
		if !mine[n] {
			continue
		}
		o := origins[n]
		if o.Package != "" && (o.Revision == "" || o.PackageName == "") {
			t.Errorf("%s: a package template without its package name and revision: %+v", n, o)
		}
		got.Templates[n] = row{o.Hash, o.PackageName, o.Problem, o.Rows, o.Package != ""}
	}
	sort.Strings(got.Clashes)
	out, _ := json.MarshalIndent(got, "", " ")
	if strings.TrimSpace(string(out)) != strings.TrimSpace(parityGolden) {
		t.Errorf("the template set differs from origin/main's:\n%s", out)
	}
}
