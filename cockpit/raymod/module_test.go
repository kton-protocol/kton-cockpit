package raymod

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/gitmick/ktonpkg"
	"github.com/gitmick/ktonpkg/scope"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/module"
	"github.com/kton-protocol/kton-cockpit/cockpit/source"
	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
	"github.com/kton-protocol/kton-cockpit/internal/binaries"
)

func codeOf(err error) string {
	var r *cockpit.Refusal
	if errors.As(err, &r) {
		return r.Code
	}
	return ""
}

// templatesPackage builds a sealed package in the scope format outside the repository and returns its dir.
func templatesPackage(t *testing.T, name string) string {
	t.Helper()
	src := t.TempDir()
	must(t, os.MkdirAll(filepath.Join(src, "templates"), 0o755))
	must(t, os.WriteFile(filepath.Join(src, "templates", name+"-note.json"), []byte(`{"name": "`+name+`-note", "target": "either",
  "predicate": "https://example.org/ln/`+name+`", "fields": {"lane": {"type": "string"}}}`), 0o644))
	_, key, _ := ed25519.GenerateKey(rand.Reader)
	pkg := filepath.Join(t.TempDir(), name)
	if _, _, err := scope.BuildTemplates(pkg, name, "v1", filepath.Join(src, "templates"), "", key, scope.Options{}); err != nil {
		t.Fatal(err)
	}
	return pkg
}

// Every ray word refuses module.off, naming the line that turns it on, until a ray section or
// claims.allowedModules turns the module on; then propose is on, and each word that signs refuses verb.disabled
// until verbs names it (ADR-036 sections 2 and 4, ADR-033 section 7).
func TestRay_OffUntilConfiguredAndEachSigningWordUnderVerbs(t *testing.T) {
	ctx := context.Background()
	for _, how := range []string{"section", "allowedModules"} {
		t.Run(how, func(t *testing.T) {
			r := testrepo.New(t)
			c := cockpit.New(cockpit.Start{Dir: r.Root})
			words := map[string]func() error{
				"propose": func() error { _, err := Propose(ctx, c, ProposeRequest{Ends: []string{unknownHash}}); return err },
				"extract": func() error {
					_, err := Extract(ctx, c, ExtractRequest{Ends: []string{unknownHash}, Choice: ktonpkg.Choice{Name: "x"}})
					return err
				},
				"install": func() error { _, err := Install(ctx, c, InstallRequest{Path: "nowhere"}); return err },
				"export": func() error {
					_, err := Export(ctx, c, ExportRequest{Ref: "x", Name: "x", To: filepath.Join(t.TempDir(), "x")})
					return err
				},
			}
			for w, call := range words {
				err := call()
				if codeOf(err) != "module.off" || !strings.Contains(err.Error(), onLine) {
					t.Errorf("%s with the module off: want module.off naming %s, got %v", w, onLine, err)
				}
			}
			if how == "section" {
				rayOn(t, r, []string{})
			} else {
				rayOn(t, r, nil)
			}
			if err := words["propose"](); codeOf(err) != "ray.unrecorded" {
				t.Errorf("propose with the module on: want it to read (ray.unrecorded for an end point with no record), got %v", err)
			}
			for _, w := range []string{"extract", "install", "export"} {
				err := words[w]()
				if codeOf(err) != "verb.disabled" || !strings.Contains(err.Error(), `"ray.`+w+`"`) {
					t.Errorf("%s without verbs naming it: want verb.disabled naming ray.%s, got %v", w, w, err)
				}
			}
			rayOn(t, r, nil, "extract", "install", "export")
			for _, w := range []string{"extract", "install", "export"} {
				if code := codeOf(words[w]()); code == "verb.disabled" || code == "module.off" {
					t.Errorf("%s with verbs naming it: still %s", w, code)
				}
			}
		})
	}
}

// probeKind is a federation source kind this build links and no ray source reads.
type probeKind struct{}

func (probeKind) Validate(source.Spec) error { return nil }
func (probeKind) Fetch(context.Context, source.Spec, string, string) ([]source.Registry, error) {
	return nil, nil
}

func init() { source.Register("probe", probeKind{}) }

// --from reads only the repository and what ray.sources lists (ray.source.off otherwise); a name in sources
// that is neither repo nor a federation source is refused; a source whose kind no linked unit reads is
// ray.source.absent, naming cockpit-improve for improve; --into names only the repository (ADR-036 sections 3, 4).
func TestRay_SourcesAreTheListedOnesAndAKindNobodyReadsIsAbsent(t *testing.T) {
	ctx := context.Background()
	r := testrepo.New(t)
	raw := r.Config(t).Raw
	for _, s := range []map[string]string{
		{"name": "qm", "kind": "probe"},
		{"name": "peer", "kind": "dir", "path": t.TempDir()},
	} {
		b, _ := json.Marshal(s)
		var spec source.Spec
		must(t, json.Unmarshal(b, &spec))
		raw.Federation.Sources = append(raw.Federation.Sources, spec)
	}
	r.WriteConfig(t, raw)
	c := cockpit.New(cockpit.Start{Dir: r.Root})
	propose := func(from string) error {
		_, err := Propose(ctx, c, ProposeRequest{From: from, Ends: []string{unknownHash}})
		return err
	}

	setSection(t, r, "ray", map[string]any{"sources": []string{"nowhere"}})
	if err := propose(""); codeOf(err) != "binding" || !strings.Contains(err.Error(), "nowhere") {
		t.Errorf("a sources name that is neither repo nor a federation source: want binding, got %v", err)
	}
	setSection(t, r, "ray", map[string]any{"sources": []string{"qm"}})
	if err := propose("peer"); codeOf(err) != "ray.source.off" || !strings.Contains(err.Error(), "repo, qm") {
		t.Errorf("--from a source not listed: want ray.source.off naming what is listed, got %v", err)
	}
	if err := propose("qm"); codeOf(err) != "ray.source.absent" || !strings.Contains(err.Error(), "kind probe") {
		t.Errorf("--from a source whose kind no ray source reads: want ray.source.absent, got %v", err)
	}
	if err := absentPlace("source", SourceSpec{Name: "qm", Kind: "improve"}); codeOf(err) != "ray.source.absent" || !strings.Contains(err.Error(), "cockpit-improve") {
		t.Errorf("an improve place: want ray.source.absent naming cockpit-improve, got %v", err)
	}
	for _, from := range []string{"", "repo"} {
		if err := propose(from); codeOf(err) != "ray.unrecorded" {
			t.Errorf("--from %q, the repository, always allowed: want it read, got %v", from, err)
		}
	}
	setSection(t, r, "ray", map[string]any{"sources": []string{"qm", "peer"}})
	if err := propose("peer"); codeOf(err) != "ray.unrecorded" {
		t.Errorf("--from a listed dir source: want it read through records, got %v", err)
	}
	rayOn(t, r, []string{"peer"}, "install")
	if _, err := Install(ctx, c, InstallRequest{Path: "nowhere", Into: "peer"}); codeOf(err) != "argument" {
		t.Errorf("--into a federation source: want refused, got %v", err)
	}
}

// records resolves a foton id, a unique start of one, an output hash or a repository file to the records
// behind it; an end point no record produced is ray.unrecorded.
func TestRecords_ResolveTakesAnIdAPrefixAHashOrAFile(t *testing.T) {
	ctx := context.Background()
	r := testrepo.New(t)
	r.Use(t)
	pub := publishOne(t, r)
	rayOn(t, r, nil)
	s, err := openRecords(cockpit.New(cockpit.Start{}))
	must(t, err)
	for _, end := range []string{pub.FotonID, strings.TrimPrefix(pub.FotonID, "sha256:")[:12], pub.OutputHashes["data/out.csv"], "data/out.csv"} {
		ids, err := s.Resolve(ctx, []string{end})
		if err != nil || !slices.Equal(ids, []string{pub.FotonID}) {
			t.Errorf("Resolve(%s) = %v, %v; want the one record", end, ids, err)
		}
	}
	if _, err := s.Resolve(ctx, []string{unknownHash}); codeOf(err) != "ray.unrecorded" {
		t.Errorf("a hash no record produced: want ray.unrecorded, got %v", err)
	}
	r.Write(t, "data/loose.txt", "never recorded\n")
	if _, err := s.Resolve(ctx, []string{"data/loose.txt"}); codeOf(err) != "ray.unrecorded" {
		t.Errorf("a file no record produced: want ray.unrecorded, got %v", err)
	}
	if _, err := s.Resolve(ctx, []string{"no-such-thing.txt"}); codeOf(err) != "argument" {
		t.Errorf("neither a hash, an id nor a file: want argument, got %v", err)
	}
	b, err := s.Fetch(ctx, pub.OutputHashes["data/out.csv"])
	if err != nil || string(b) != "id,result\n1,84\n" {
		t.Errorf("Fetch of a recorded output: %q %v", b, err)
	}
}

// A record in the tool's form is read only by a registered RecordForm; without one it is ray.form, naming the
// record. The person's form is read by the module itself.
func TestReadExecution_ARecordNoReaderTakesIsRayForm(t *testing.T) {
	rec := cockpit.RecordOf(&binaries.FotonDetail{ID: "sha256:tool", Cmd: "Rscript\n<command-file>",
		Inputs: []binaries.FotonFile{{Path: "s.R", Hash: "sha256:1"}}})
	if _, err := readExecution(rec, ""); codeOf(err) != "ray.form" || !strings.Contains(err.Error(), "sha256:tool") {
		t.Fatalf("the tool's form with no reader: want ray.form naming the record, got %v", err)
	}
	took := false
	RegisterForm("test-tool-form", func(r *cockpit.Record) (ktonpkg.Execution, bool, error) {
		took = r.ID == "sha256:tool"
		return ktonpkg.Execution{ID: r.ID}, took, nil
	})
	t.Cleanup(func() { pmu.Lock(); delete(forms, "test-tool-form"); pmu.Unlock() })
	if e, err := readExecution(rec, ""); err != nil || !took || e.ID != "sha256:tool" {
		t.Fatalf("a registered reader: want it to take the record, got %+v %v", e, err)
	}
	person := cockpit.RecordOf(&binaries.FotonDetail{ID: "sha256:p", Cmd: "cd w/s && sh s.sh",
		Inputs: []binaries.FotonFile{{Path: "w/s/s.sh", Hash: "sha256:1"}}})
	took = false
	if _, err := readExecution(person, ""); err != nil || took {
		t.Fatalf("the person's form: want the module's own reader, got %v (reader took it: %v)", err, took)
	}
}

// install reads only the scope format: an old Bundle is package.format; a dry run checks and writes nothing;
// an install is the general one plus the target's place; export copies an installed revision out unchanged,
// its seal verified, never over a directory, and only under its own name (ADR-036 section 2).
func TestRay_InstallTheScopeFormatAndExportItUnchanged(t *testing.T) {
	ctx := context.Background()
	r := testrepo.New(t)
	r.Use(t)
	rayOn(t, r, nil, "install", "export")
	c := cockpit.New(cockpit.Start{})

	old := filepath.Join(t.TempDir(), "old")
	b := ktonpkg.New(old, "ray", "old")
	must(t, b.Write())
	if _, err := Install(ctx, c, InstallRequest{Path: old, Allow: true}); codeOf(err) != "package.format" || !strings.Contains(err.Error(), "scope.FromBundle") {
		t.Fatalf("an old Bundle: want package.format naming the conversion, got %v", err)
	}

	pkg := templatesPackage(t, "inbox")
	before := r.HeadSHA(t)
	dry, err := Install(ctx, c, InstallRequest{Path: pkg, DryRun: true})
	if err != nil || !dry.DryRun || dry.Name != "inbox" || dry.Label != "v1" || !strings.HasPrefix(dry.Seal, "sha256:") {
		t.Fatalf("a dry run: %+v %v", dry, err)
	}
	if _, err := os.Stat(filepath.Join(r.Root, filepath.FromSlash(dry.Dir))); err == nil || r.HeadSHA(t) != before {
		t.Fatal("a dry run wrote something")
	}
	inst, err := Install(ctx, c, InstallRequest{Path: pkg, Allow: true})
	if err != nil {
		t.Fatal(err)
	}
	if inst.Where != inst.Dir || inst.Seal != dry.Seal || inst.Scope == "" {
		t.Fatalf("the install: want it runnable where it was installed, seal %s: %+v", dry.Seal, inst)
	}

	to := filepath.Join(t.TempDir(), "out")
	if _, err := Export(ctx, c, ExportRequest{Ref: "inbox", Name: "other", To: to}); codeOf(err) != "argument" {
		t.Errorf("export under another name: want refused (copied out unchanged), got %v", err)
	}
	out, err := Export(ctx, c, ExportRequest{Ref: "inbox", Name: "inbox", To: to})
	if err != nil {
		t.Fatal(err)
	}
	if out.Seal != inst.Seal || out.Label != "v1" {
		t.Fatalf("export: want the installed revision's seal %s, got %+v", inst.Seal, out)
	}
	cp, err := scope.Open(to)
	must(t, err)
	if probs := cp.Verify(); len(probs) > 0 {
		t.Fatalf("the exported package fails its check: %v", probs)
	}
	if _, err := Export(ctx, c, ExportRequest{Ref: "inbox", Name: "inbox", To: to}); codeOf(err) != "ray.exists" {
		t.Errorf("export over a directory: want ray.exists, got %v", err)
	}
	if _, err := Export(ctx, c, ExportRequest{Ref: "nothing", Name: "nothing", To: filepath.Join(t.TempDir(), "n")}); codeOf(err) != "argument" {
		t.Errorf("export of nothing installed: want argument, got %v", err)
	}
}

// The four words are on the MCP door as module tools; the three that sign say so, so the door serves them
// only where verbs names them (SPEC §6.4).
func TestRay_TheToolsAndWhichSign(t *testing.T) {
	m, ok := module.Lookup("ray")
	if !ok {
		t.Fatal("the ray module is not registered")
	}
	signs := map[string]bool{}
	for _, tl := range m.Tools {
		signs[tl.Name] = tl.Signs
	}
	want := map[string]bool{"propose": false, "extract": true, "install": true, "export": true}
	if len(signs) != len(want) {
		t.Fatalf("tools: %v", signs)
	}
	for n, s := range want {
		if got, ok := signs[n]; !ok || got != s {
			t.Errorf("tool %s: signs %v (present %v), want %v", n, got, ok, s)
		}
	}
	if !slices.Equal(m.Config.Verbs, []string{"ray.extract", "ray.install", "ray.export"}) || len(m.Config.Sections) != 1 || m.Config.Sections[0].Name != "ray" {
		t.Errorf("config: %+v", m.Config)
	}
}

// For one release, ask {query: "ray"}, publish {kind: "ray"} and workflow propose|extract are aliases of the
// ray words, each saying so on stderr (ADR-036 section 6).
func TestRay_TheOldSurfacesAreAliasesThatSaySo(t *testing.T) {
	_, c, ends := rayRepo(t)
	ctx := context.Background()
	_, errOut, err := captured(t, func() error { _, err := c.Ask(ctx, cockpit.AskRequest{Query: "ray", Refs: ends}); return err })
	if err != nil || !strings.Contains(errOut, "alias of cockpit ray propose") {
		t.Errorf("ask ray: %v\n%s", err, errOut)
	}
	_, errOut, err = captured(t, func() error {
		_, err := c.Publish(ctx, cockpit.PublishRequest{Kind: "ray", Ray: &cockpit.RayPublish{Refs: ends, Dir: "packages/x"}})
		return err
	})
	if !strings.Contains(errOut, "alias of cockpit ray extract") {
		t.Errorf("publish ray: %v\n%s", err, errOut)
	}
	pk, ok := module.Lookup("packages")
	if !ok {
		t.Fatal("the packages module is not linked")
	}
	wf, _ := pk.Command("workflow")
	t.Chdir(c.Dir())
	out, errOut, err := captured(t, func() error { return wf.Run(ctx, append([]string{"propose"}, ends...)) })
	if err != nil || !strings.Contains(errOut, "workflow propose is an alias of cockpit ray propose") || !strings.Contains(out, "2 run(s) behind") {
		t.Errorf("workflow propose: %v\n%s\n%s", err, out, errOut)
	}
}
