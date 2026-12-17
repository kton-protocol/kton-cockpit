package binaries

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gitmick/ktonpkg/scope"

	"github.com/kton-protocol/kton-cockpit/internal/config"
	"github.com/kton-protocol/kton-cockpit/internal/vocab"
)

// The core reads the repository's own templates alone, and asks the registered provider for the rest only
// when the configuration admits something (PRINCIPLES.md, principles 1 and 4).

type fakeProvider struct {
	got vocab.Selection
	out vocab.Provided
	err error
}

func (f *fakeProvider) Name() string { return "packages" }
func (f *fakeProvider) Templates(_ context.Context, sel vocab.Selection) (vocab.Provided, error) {
	f.got = sel
	return f.out, f.err
}

func link(t *testing.T, p vocab.TemplateProvider) {
	t.Helper()
	was := lookupProvider
	t.Cleanup(func() { lookupProvider = was })
	lookupProvider = func(string) (vocab.TemplateProvider, bool) { return p, p != nil }
}

func repo(t *testing.T, packages, modules []string, templates map[string]string) *config.Config {
	t.Helper()
	root := t.TempDir()
	cfg := &config.Config{RepoRoot: root, KtonDir: filepath.Join(root, ".kton"), TemplatesDir: filepath.Join(root, ".kton", "templates")}
	cfg.Raw.Claims.AllowedPackages, cfg.Raw.Claims.AllowedModules = packages, modules
	if err := os.MkdirAll(cfg.TemplatesDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for n, b := range templates {
		if err := os.WriteFile(filepath.Join(cfg.TemplatesDir, n+".json"), []byte(b), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return cfg
}

const own = `{"name":"own","target":"either","predicate":"https://example.org/own","fields":{"note":{"type":"string"}}}`

func TestTemplates_NothingAdmittedNeedsNoProvider(t *testing.T) {
	link(t, nil)
	set, err := New(repo(t, nil, nil, map[string]string{"own": own})).Templates()
	if err != nil {
		t.Fatalf("a repository that admits nothing needs no provider: %v", err)
	}
	if _, ok := set.Get("own"); !ok {
		t.Errorf("the repository's own template is not offered: %v", set.Names())
	}
}

func TestTemplates_AdmittedPackagesWithNoProviderIsModuleAbsent(t *testing.T) {
	link(t, nil)
	for name, cfg := range map[string]*config.Config{
		"packages": repo(t, []string{"sha256:aa"}, nil, map[string]string{"own": own}),
		"modules":  repo(t, nil, []string{"tool"}, map[string]string{"own": own}),
	} {
		_, err := New(cfg).Templates()
		var absent *ModuleAbsentError
		if !errors.As(err, &absent) || absent.Module != "packages" {
			t.Fatalf("%s: want ModuleAbsentError naming the packages module, got %v", name, err)
		}
		for _, want := range []string{"packages module", "module vocab is not in this build", "cockpit build --with vocab"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("%s: the message does not say %q: %v", name, want, err)
			}
		}
		if _, err := New(cfg).TemplateAllowed("nothing"); !errors.As(err, &absent) {
			t.Errorf("%s: the ceiling cannot judge a name without the module: %v", name, err)
		}
	}
}

// The merge is the core's: the repository first, a provided name the repository holds offered under the
// qualified name, a predicate declared before not offered again, and the selection handed over as
// configured.
func TestTemplates_TheCoreMergesWhatTheProviderOffers(t *testing.T) {
	fp := &fakeProvider{out: vocab.Provided{Templates: []vocab.Template{
		{Name: "own", Origin: vocab.Origin{Package: "sha256:p1", Name: "p1", Revision: "r1"},
			Body: []byte(`{"name":"own","target":"either","predicate":"https://p1.test/own","fields":{"note":{"type":"string"}}}`)},
		{Name: "dup", Origin: vocab.Origin{Package: "sha256:p1", Name: "p1", Revision: "r1"},
			Body: []byte(`{"name":"dup","target":"either","predicate":"https://example.org/own","fields":{"note":{"type":"string"}}}`)},
		{Name: "rows", Origin: vocab.Origin{Package: "sha256:p2", Name: "p2", Revision: "r2"},
			Body: []byte(`{"name":"rows","target":"either","claims":"rows","predicate":"https://p2.test/rows","fields":{"note":{"type":"string"}}}`)},
	}}}
	link(t, fp)
	cfg := repo(t, []string{"sha256:p1", "sha256:p2"}, []string{"m"}, map[string]string{"own": own})
	run := New(cfg)
	set, origins, err := run.TemplatesWithOrigins()
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(set.Names(), " "); got != "own p1/own rows" {
		t.Errorf("offered: %q, want the repository's own, the renamed one and rows (dup left out)", got)
	}
	if o := origins["p1/own"]; o.Package != "sha256:p1" || o.PackageName != "p1" || o.Revision != "r1" {
		t.Errorf("origin of p1/own: %+v", o)
	}
	if o := origins["own"]; o.Package != "" {
		t.Errorf("the repository's own template names a package: %+v", o)
	}
	if !origins["rows"].Rows || origins["own"].Rows {
		t.Errorf("rows: %+v / %+v", origins["rows"], origins["own"])
	}
	cl := run.TemplateClashes()
	if len(cl) != 1 || cl[0] != "the template dup of the package p1 declares the predicate https://example.org/own, which the repository's template own declares already: not offered" {
		t.Errorf("clashes: %q", cl)
	}
	if want := (vocab.Selection{RepoRoot: cfg.RepoRoot, Packages: []string{"sha256:p1", "sha256:p2"}, Modules: []string{"m"}}); strings.Join(fp.got.Packages, ",") != strings.Join(want.Packages, ",") || fp.got.RepoRoot != want.RepoRoot || strings.Join(fp.got.Modules, ",") != "m" {
		t.Errorf("selection handed to the provider: %+v", fp.got)
	}
	// The ceiling: a provided template is allowed because the configuration admitted its source.
	if ok, err := run.TemplateAllowed("rows"); err != nil || !ok {
		t.Errorf("a provided template is allowed: %v %v", ok, err)
	}
	if ok, _ := run.TemplateAllowed("own"); ok {
		t.Errorf("the repository's template is allowed only when claims.allowedTemplates names it")
	}
}

func TestTemplates_AProviderFailureIsTheSetsFailure(t *testing.T) {
	link(t, &fakeProvider{err: errors.New("a package fails")})
	_, err := New(repo(t, []string{"sha256:p1"}, nil, nil)).Templates()
	if err == nil || !strings.Contains(err.Error(), "a package fails") {
		t.Errorf("got %v", err)
	}
}

// rowsOf answers as ktonpkg's scope.TemplateClaims does for the same template (the one place the core
// used to ask it), without importing it.
func TestRowsOf_AnswersAsKtonpkgDoes(t *testing.T) {
	for _, body := range []string{
		`{"name":"x"}`, `{"claims":""}`, `{"claims":"rows"}`, `{"claims":"versions"}`, `{"claims":"bogus"}`,
		`{"claims":"ROWS"}`, `{"claims":7}`, `{"claims":null}`, `[]`, `not json`, ``, `{"claims":"rows"`,
		`{"Claims":"rows"}`, `{"CLAIMS":"rows"}`, `{"claims":"versions","Claims":"rows"}`,
	} {
		c, err := scope.TemplateClaims([]byte(body))
		want := err == nil && c == scope.ClaimsRows
		if got := rowsOf([]byte(body)); got != want {
			t.Errorf("rowsOf(%s) = %v; ktonpkg says (%q, %v)", body, got, c, err)
		}
	}
}
