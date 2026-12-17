package buildgen

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func repoRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	return root
}

func catalog(t *testing.T) *Catalog {
	t.Helper()
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func wantRefusal(t *testing.T, err error, code string) *Refusal {
	t.Helper()
	r, ok := AsRefusal(err)
	if !ok || r.Code != code {
		t.Fatalf("want refusal %s, got %v", code, err)
	}
	return r
}

// The presets' mains are checked in where the generator writes them and say exactly what it writes from the
// catalog; no other preset main is checked in (ADR-033 section 3). After a catalog change: go generate ./cockpit/buildgen.
func TestCatalog_PresetMainsAreWhatTheGeneratorWrites(t *testing.T) {
	root := repoRoot(t)
	ms, err := catalog(t).Mains()
	if err != nil {
		t.Fatal(err)
	}
	dirs := map[string]bool{}
	for _, m := range ms {
		if !strings.HasSuffix(m.Dir, "/cockpit") {
			t.Errorf("preset %s: %s does not end in cockpit, so go install would not install a program called cockpit", m.Preset, m.Dir)
		}
		dirs[m.Dir] = true
		got, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(m.Dir), "main.go"))
		if err != nil {
			t.Errorf("preset %s: %v (go generate ./cockpit/buildgen)", m.Preset, err)
			continue
		}
		if !bytes.Equal(got, m.Source) {
			t.Errorf("preset %s: %s/main.go is not what the catalog generates (go generate ./cockpit/buildgen):\n%s", m.Preset, m.Dir, m.Source)
		}
	}
	for _, want := range map[string]string{"minimal": "cmd/cockpit", "lanes": "presets/lanes/cockpit", "recorder": "recorder/presets/recorder/cockpit", "full": "recorder/presets/full/cockpit"} {
		if !dirs[want] {
			t.Errorf("no preset main at %s", want)
		}
	}
	found, _ := filepath.Glob(filepath.Join(root, "presets", "*", "cockpit", "main.go"))
	more, _ := filepath.Glob(filepath.Join(root, "recorder", "presets", "*", "cockpit", "main.go"))
	for _, f := range append(found, more...) {
		rel, _ := filepath.Rel(root, filepath.Dir(f))
		if !dirs[filepath.ToSlash(rel)] {
			t.Errorf("%s is a preset main no preset of the catalog generates", rel)
		}
	}
}

// The catalog is true: every unit is a package of the module it names, a unit that registers a module.Module
// registers it under its name, and every unit another unit imports is under its needs (ADR-033 section 2).
func TestCatalog_EveryUnitIsAPackageOfItsModuleAndItsNeedsClose(t *testing.T) {
	root := repoRoot(t)
	c := catalog(t)
	var paths []string
	for _, u := range c.Units {
		if u.Absent != "" {
			continue
		}
		paths = append(paths, u.Path)
	}
	for _, u := range c.Units {
		if u.Absent != "" {
			continue
		}
		modDir := filepath.Join(root, filepath.FromSlash(c.Modules[u.GoModule()]))
		dir := filepath.Join(modDir, filepath.FromSlash(strings.TrimPrefix(strings.TrimPrefix(u.Path, u.GoModule()), "/")))
		files, _ := filepath.Glob(filepath.Join(dir, "*.go"))
		var src strings.Builder
		for _, f := range files {
			if strings.HasSuffix(f, "_test.go") {
				continue
			}
			b, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			src.Write(b)
		}
		if src.Len() == 0 {
			t.Errorf("unit %s: no Go package at %s", u.Name, dir)
			continue
		}
		if u.Port == PortModule && !strings.Contains(src.String(), "module.Register(") {
			t.Errorf("unit %s: %s registers no module.Module", u.Name, u.Path)
		}
		// That it registers under its name is checked on the built binaries (TestBuild_EveryPresetMainHoldsItsPreset):
		// the name may come from a constant elsewhere (mainline's is recordhook.Mainline).
		cmd := exec.Command("go", "list", "-deps", u.Path)
		cmd.Dir, cmd.Env = modDir, append(os.Environ(), "GOWORK=off")
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("go list -deps %s: %v", u.Path, err)
		}
		closed, _ := c.close([]string{u.Name})
		for _, dep := range strings.Fields(string(out)) {
			if dep == u.Path || !slices.Contains(paths, dep) {
				continue
			}
			for _, o := range c.Units {
				if o.Path == dep && !slices.Contains(closed, o.Name) {
					t.Errorf("unit %s imports %s (%s), which its needs do not hold", u.Name, o.Name, dep)
				}
			}
		}
	}
}

// Every unit cockpit/defaults links is a unit of the catalog, so a module added there (as mainline was) cannot
// be left out of every preset by being left out of the catalog.
func TestCatalog_HoldsEveryUnitTheDefaultsLink(t *testing.T) {
	c := catalog(t)
	out, err := exec.Command("go", "list", "-f", `{{join .Imports "\n"}}`, Root+"/cockpit/defaults").Output()
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range strings.Fields(string(out)) {
		if !slices.ContainsFunc(c.Units, func(u Unit) bool { return u.Path == p }) {
			t.Errorf("cockpit/defaults links %s, which is no unit of the catalog", p)
		}
	}
}

// A unit or a preset is listed once; a needs, preset entry or module the catalog does not have is an error,
// and so is a preset that names itself.
func TestCatalog_RefusesANameTwiceAndWhatItDoesNotKnow(t *testing.T) {
	ok := `{"go":"1.25.0","modules":{"github.com/kton-protocol/kton-cockpit":""},
	  "units":{"git":{"path":"github.com/kton-protocol/kton-cockpit/cockpit/backend/git","port":"backend"}},
	  "presets":{"minimal":["git"]}}`
	if _, err := Parse([]byte(ok)); err != nil {
		t.Fatalf("a good catalog: %v", err)
	}
	for name, bad := range map[string]string{
		"unit twice":    strings.Replace(ok, `"units":{`, `"units":{"git":{"path":"github.com/kton-protocol/kton-cockpit/cockpit/backend/git","port":"backend"},`, 1),
		"preset twice":  strings.Replace(ok, `"presets":{`, `"presets":{"minimal":["git"],`, 1),
		"unknown need":  strings.Replace(ok, `"port":"backend"}`, `"port":"backend","needs":["nope"]}`, 1),
		"unknown entry": strings.Replace(ok, `["git"]`, `["git","nope"]`, 1),
		"self":          strings.Replace(ok, `"minimal":["git"]`, `"minimal":["git","loop"],"loop":["minimal"]`, 1),
		"unknown port":  strings.Replace(ok, `"port":"backend"`, `"port":"plugin"`, 1),
		"other module":  strings.Replace(ok, `kton-cockpit/cockpit/backend/git"`, `kton-cockpit/recorder/x","module":"github.com/kton-protocol/kton-cockpit/recorder"`, 1),
		"unknown field": strings.Replace(ok, `"port":"backend"`, `"port":"backend","tag":"x"`, 1),
	} {
		if _, err := Parse([]byte(bad)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// A build is its preset (minimal when none) plus changes; the units a held unit needs are added and said;
// the preset's name stays while the changes leave it as it is, and is custom otherwise (ADR-033 sections 2, 6).
func TestResolve_APresetPlusChanges(t *testing.T) {
	c := catalog(t)
	r, err := c.Resolve(Spec{})
	if err != nil {
		t.Fatal(err)
	}
	if r.Preset != "minimal" || !slices.Equal(r.Names(), []string{"container", "git", "local"}) {
		t.Errorf("no preset: %s %v", r.Preset, r.Names())
	}
	r, err = c.Resolve(Spec{With: []string{"listen"}})
	if err != nil {
		t.Fatal(err)
	}
	if r.Preset != "custom" || !slices.Equal(r.Names(), []string{"container", "git", "listen", "local", "packages", "vocab"}) {
		t.Errorf("--with listen: %s %v", r.Preset, r.Names())
	}
	if !slices.Equal(r.Added, []string{"adding vocab: listen needs it", "adding packages: listen needs it"}) {
		t.Errorf("--with listen said %q", r.Added)
	}
	r, err = c.Resolve(Spec{Preset: "lanes", With: []string{"index"}})
	if err != nil {
		t.Fatal(err)
	}
	if r.Preset != "lanes" || len(r.Added) != 0 {
		t.Errorf("--with a unit lanes holds made it %s, adding %q", r.Preset, r.Added)
	}
	r, err = c.Resolve(Spec{Preset: "lanes", Without: []string{"index"}, With: []string{"recorder"}})
	if err != nil {
		t.Fatal(err)
	}
	if r.Preset != "custom" || slices.Contains(r.Names(), "index") || !slices.Contains(r.Names(), "recorder") {
		t.Errorf("lanes without index with recorder: %s %v", r.Preset, r.Names())
	}
	r, err = c.Resolve(Spec{Preset: "recorder"})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(r.Names(), []string{"asif", "container", "git", "github", "host", "ktonwatch", "local", "mainline", "packages", "ray", "recorder", "vocab"}) || slices.Contains(r.Names(), "session") {
		t.Errorf("recorder: %v", r.Names())
	}
	r, err = c.Resolve(Spec{Preset: "lanes"})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(r.Names(), []string{"container", "git", "index", "listen", "local", "mainline", "packages", "session", "vocab"}) {
		t.Errorf("lanes: %v", r.Names())
	}
	r, err = c.Resolve(Spec{Preset: "full"})
	if err != nil {
		t.Fatal(err)
	}
	for _, u := range c.Units {
		if held := slices.Contains(r.Names(), u.Name); held == (u.Absent != "") {
			t.Errorf("full holds %s: %v (absent: %q)", u.Name, held, u.Absent)
		}
	}
	r, err = c.Resolve(Spec{With: []string{"qm=example.org/qm/cockpitmod@v1.2.0"}})
	if err != nil {
		t.Fatal(err)
	}
	if last := r.Units[len(r.Units)-1]; r.Preset != "custom" || last.Name != "qm" || last.Path != "example.org/qm/cockpitmod" || last.Version != "v1.2.0" || !last.Extra {
		t.Errorf("a unit from elsewhere: %s %+v", r.Preset, last)
	}
}

// An unknown name is refused build.unknown before anything is written, naming what the catalog has; a unit no
// build can hold yet (ray) is refused the same, saying why; leaving out a unit another needs is build.needs.
func TestResolve_RefusesAnUnknownNameAndAMissingNeed(t *testing.T) {
	c := catalog(t)
	r := wantRefusal(t, func() error { _, err := c.Resolve(Spec{With: []string{"nope"}}); return err }(), "build.unknown")
	if !strings.Contains(r.Reason, "listen") || !strings.Contains(r.Reason, "lanes") {
		t.Errorf("the refusal does not name the catalog's names: %s", r.Reason)
	}
	wantRefusal(t, func() error { _, err := c.Resolve(Spec{Preset: "standard"}); return err }(), "build.unknown")
	wantRefusal(t, func() error { _, err := c.Resolve(Spec{Without: []string{"nope"}}); return err }(), "build.unknown")
	absent, err := Parse([]byte(`{"go":"1.25.0","modules":{"github.com/kton-protocol/kton-cockpit":""},
	  "units":{"git":{"path":"github.com/kton-protocol/kton-cockpit/cockpit/backend/git","port":"backend"},
	           "later":{"absent":"decided, not built yet"}},
	  "presets":{"minimal":["git"]}}`))
	if err != nil {
		t.Fatal(err)
	}
	r = wantRefusal(t, func() error { _, err := absent.Resolve(Spec{With: []string{"later"}}); return err }(), "build.unknown")
	if !strings.Contains(r.Reason, "decided, not built yet") {
		t.Errorf("an absent unit: %s", r.Reason)
	}
	if u, err := c.Resolve(Spec{With: []string{"ray"}}); err != nil ||
		!slices.ContainsFunc(u.Units, func(x Unit) bool { return x.Name == "packages" }) ||
		!slices.ContainsFunc(u.Units, func(x Unit) bool { return x.Name == "vocab" }) {
		t.Errorf("ray brings what it needs (packages, vocab): %+v %v", u, err)
	}
	r = wantRefusal(t, func() error { _, err := c.Resolve(Spec{Preset: "lanes", Without: []string{"vocab"}}); return err }(), "build.needs")
	if !strings.Contains(r.Reason, "listen needs vocab") {
		t.Errorf("build.needs: %s", r.Reason)
	}
	wantRefusal(t, func() error { _, err := c.Resolve(Spec{With: []string{"git=example.org/x@v1.0.0"}}); return err }(), "build.unknown")
	_, err = ParseArgs([]string{"--preset"})
	wantRefusal(t, err, "build.unknown")
	_, err = ParseArgs([]string{"--frob", "x"})
	wantRefusal(t, err, "build.unknown")
}

// The flags and a build file say the same; flags given with --file apply after it.
func TestParseArgs_AFileThenTheFlags(t *testing.T) {
	f := filepath.Join(t.TempDir(), "team.build.json")
	if err := os.WriteFile(f, []byte(`{"preset":"lanes","with":["push"],"without":["index"],"extra":[{"name":"qm","path":"example.org/qm/cockpitmod","version":"v1.2.0"}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	o, err := ParseArgs([]string{"--file", f, "--with", "anchor,material", "--preset=full", "-o", "x", "--keep", "--json"})
	if err != nil {
		t.Fatal(err)
	}
	if o.Preset != "full" || !slices.Equal(o.With, []string{"push", "anchor", "material"}) || !slices.Equal(o.Without, []string{"index"}) ||
		len(o.Extra) != 1 || o.Output != "x" || !o.Keep {
		t.Errorf("parsed %+v", o)
	}
}

// What a built binary says is compared with what was asked: the preset, the modules, and the modules it
// registers, both ways (ADR-033 section 3 step 5).
func TestCheck_RefusesABinaryThatDoesNotHoldWhatWasAsked(t *testing.T) {
	c := catalog(t)
	r, err := c.Resolve(Spec{Preset: "lanes"})
	if err != nil {
		t.Fatal(err)
	}
	usage := func(names ...string) string {
		var b strings.Builder
		for _, n := range names {
			b.WriteString("  cockpit " + n + "  x — module (cockpit " + n + " help)\n")
		}
		return b.String()
	}
	good := `{"preset":"lanes","modules":["container","git","index","listen","local","mainline","packages","session","vocab"]}`
	all := usage("index", "listen", "mainline", "packages", "session")
	if err := Check(r, []byte(good), all); err != nil {
		t.Fatalf("a binary that holds the build: %v", err)
	}
	for name, c := range map[string]struct{ v, usage, says string }{
		"another preset":        {strings.Replace(good, `"lanes"`, `"custom"`, 1), all, `preset "custom"`},
		"no preset":             {`{"modules":["container","git","index","listen","local","mainline","packages","session","vocab"]}`, all, `preset ""`},
		"a module fewer":        {strings.Replace(good, `"index",`, ``, 1), all, "it lists modules"},
		"unsorted":              {strings.Replace(good, `"container","git"`, `"git","container"`, 1), all, "it lists modules"},
		"not registered":        {good, usage("listen", "mainline", "packages", "session"), "no module registers as index"},
		"registered, not asked": {good, usage("index", "listen", "mainline", "packages", "session", "recorder"), "module recorder is registered but not in the build"},
		"no JSON":               {`cockpit v1`, all, "no JSON"},
	} {
		r := wantRefusal(t, Check(r, []byte(c.v), c.usage), "build.check")
		if !strings.Contains(r.Reason, c.says) {
			t.Errorf("%s: %s", name, r.Reason)
		}
	}
}

// The generated go.mod requires the cockpit (and the recorder's module when a unit is in it) at the version;
// --from replaces each with its folder in the checkout; outside a checkout the recorder's placeholder requirement
// of the cockpit is replaced with the version, so the go command never looks for it.
func TestGoMod_RequiresTheModulesAndReplacesThemFromACheckout(t *testing.T) {
	c := catalog(t)
	min, _ := c.Resolve(Spec{})
	rec, _ := c.Resolve(Spec{Preset: "recorder"})
	gm := c.GoMod(min, "v0.6.0", "")
	if !strings.Contains(gm, "\tgithub.com/kton-protocol/kton-cockpit v0.6.0\n") || strings.Contains(gm, "recorder") || strings.Contains(gm, "replace") {
		t.Errorf("minimal:\n%s", gm)
	}
	gm = c.GoMod(rec, "v0.6.0", "")
	if !strings.Contains(gm, "\tgithub.com/kton-protocol/kton-cockpit/recorder v0.6.0\n") ||
		!strings.Contains(gm, "replace github.com/kton-protocol/kton-cockpit "+placeholder+" => github.com/kton-protocol/kton-cockpit v0.6.0\n") {
		t.Errorf("recorder:\n%s", gm)
	}
	gm = c.GoMod(rec, placeholder, "/src/kc")
	if !strings.Contains(gm, "\tgithub.com/kton-protocol/kton-cockpit => /src/kc\n") || !strings.Contains(gm, "\tgithub.com/kton-protocol/kton-cockpit/recorder => /src/kc/recorder\n") {
		t.Errorf("recorder --from:\n%s", gm)
	}
	if !strings.Contains(gm, "go "+c.Go+"\n") {
		t.Errorf("no go directive:\n%s", gm)
	}
	b, err := os.ReadFile(filepath.Join(repoRoot(t), "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "\ngo "+c.Go+"\n") {
		t.Errorf("the catalog's go %s is not the root go.mod's", c.Go)
	}
}

// versionOf is a binary's version --json.
func versionOf(t *testing.T, bin string) (v struct {
	Cockpit, Preset, Revision string
	Modules                   []string
}) {
	t.Helper()
	out, err := exec.Command(bin, "version", "--json").Output()
	if err != nil {
		t.Fatalf("%s version --json: %v", bin, err)
	}
	if err := json.Unmarshal(out, &v); err != nil {
		t.Fatal(err)
	}
	return v
}

// Every checked-in preset main builds, and the binary holds exactly its preset: each unit that registers a
// module is registered under its catalog name, and nothing else is (ADR-033 sections 2 and 4).
func TestBuild_EveryPresetMainHoldsItsPreset(t *testing.T) {
	root := repoRoot(t)
	c := catalog(t)
	ms, err := c.Mains()
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	for _, m := range ms {
		r, _ := c.Resolve(Spec{Preset: m.Preset})
		modDir, pkg := root, "./"+m.Dir
		if dir, rest, ok := strings.Cut(m.Dir, "/presets/"); ok { // a main in another module builds there
			modDir, pkg = filepath.Join(root, dir), "./presets/"+rest
		}
		out := filepath.Join(bin, m.Preset)
		cmd := exec.Command("go", "build", "-o", out, pkg)
		cmd.Dir, cmd.Env = modDir, append(os.Environ(), "GOWORK=off", "CGO_ENABLED=0")
		if b, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("building %s: %v\n%s", m.Dir, err, b)
		}
		if err := checkBinary(context.Background(), out, r); err != nil {
			t.Errorf("preset %s: %v", m.Preset, err)
		}
	}
}

// cockpit build makes a binary in a temporary directory from a checkout (--from) and checks it: the minimal
// preset, and a custom build, each saying its preset, its modules, the version given and the checkout's commit
// (ADR-033 section 3).
func TestBuild_AGeneratedBuildSaysWhatItHolds(t *testing.T) {
	root := repoRoot(t)
	dir := t.TempDir()
	var log bytes.Buffer
	res, err := Build(context.Background(), Options{Output: filepath.Join(dir, "minimal"), Version: "v9.8.7", From: root, Log: &log})
	if err != nil {
		t.Fatalf("%v\n%s", err, log.String())
	}
	v := versionOf(t, res.Output)
	if v.Cockpit != "v9.8.7" || v.Preset != "minimal" || !slices.Equal(v.Modules, []string{"container", "git", "local"}) {
		t.Errorf("minimal says %+v", v)
	}
	if exec.Command("git", "-C", root, "rev-parse", "HEAD").Run() == nil && v.Revision == "" {
		t.Errorf("a build from a checkout says no revision")
	}
	if fi, err := os.Stat(res.Output); err != nil || fi.Mode().Perm()&0o100 == 0 {
		t.Errorf("the binary at -o is not executable: %v", err)
	}
	if !strings.Contains(log.String(), "preset minimal: container git local") {
		t.Errorf("the build did not say what it holds:\n%s", log.String())
	}
	// The build information names the checkout's modules by a relative path, never the machine's: -trimpath does
	// not cover replace targets, and a release must not carry the builder's folder (account name, home).
	if info, err := exec.Command("go", "version", "-m", res.Output).Output(); err != nil {
		t.Errorf("go version -m: %v", err)
	} else if strings.Contains(string(info), root) || !strings.Contains(string(info), "=>\t..\t") {
		t.Errorf("the build information names the checkout's path, or not by \"..\":\n%s", info)
	}
	if left, _ := filepath.Glob(filepath.Join(root, ".cockpit-build-*")); len(left) > 0 {
		t.Errorf("the build left its directory in the checkout: %v", left)
	}

	log.Reset()
	res, err = Build(context.Background(), Options{Spec: Spec{With: []string{"listen"}}, Output: filepath.Join(dir, "custom"), From: root, Log: &log})
	if err != nil {
		t.Fatalf("%v\n%s", err, log.String())
	}
	v = versionOf(t, res.Output)
	if v.Cockpit != "(devel)" || v.Preset != "custom" || !slices.Equal(v.Modules, []string{"container", "git", "listen", "local", "packages", "vocab"}) {
		t.Errorf("--with listen says %+v", v)
	}
	if !strings.Contains(log.String(), "adding vocab: listen needs it") {
		t.Errorf("the build did not say what it added:\n%s", log.String())
	}
}

// A binary that does not hold what was asked is refused build.check and never reaches -o: a cockpit already
// there stays as it was (here a catalog whose unit "pushy" is the push module's package, which registers as push;
// ADR-033 section 3 step 5).
func TestBuild_RefusesABinaryThatDoesNotHoldWhatWasAskedAndKeepsWhatWasThere(t *testing.T) {
	cat := `{"go":"` + catalog(t).Go + `","modules":{"github.com/kton-protocol/kton-cockpit":""},
	  "units":{"git":{"path":"github.com/kton-protocol/kton-cockpit/cockpit/backend/git","port":"backend"},
	           "pushy":{"path":"github.com/kton-protocol/kton-cockpit/cockpit/pushmod","port":"module"}},
	  "presets":{"minimal":["git"]}}`
	c, err := Parse([]byte(cat))
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "cockpit")
	old := []byte("#!/bin/sh\necho the cockpit that was here\n")
	if err := os.WriteFile(out, old, 0o755); err != nil {
		t.Fatal(err)
	}
	var log bytes.Buffer
	_, err = Build(context.Background(), Options{Spec: Spec{With: []string{"pushy"}}, Output: out, From: repoRoot(t), Log: &log, Catalog: c})
	r := wantRefusal(t, err, "build.check")
	if !strings.Contains(r.Reason, "no module registers as pushy") || !strings.Contains(r.Reason, "module push is registered but not in the build") {
		t.Errorf("build.check: %s", r.Reason)
	}
	if got, err := os.ReadFile(out); err != nil || !bytes.Equal(got, old) {
		t.Errorf("the file at -o was not left as it was: %v %q", err, got)
	}
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(out), ".cockpit.new-*")); len(left) > 0 {
		t.Errorf("left beside it: %v", left)
	}
}

// Without a Go toolchain on PATH the build is refused build.nogo, naming the Go version and the released
// presets, before anything is written.
func TestBuild_RefusesWithoutAGoToolchain(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	out := filepath.Join(t.TempDir(), "cockpit")
	_, err := Build(context.Background(), Options{Output: out, Version: "v1.0.0", Log: &bytes.Buffer{}})
	r := wantRefusal(t, err, "build.nogo")
	if !strings.Contains(r.Reason, "go "+catalog(t).Go) || !strings.Contains(r.Reason, "cockpit-<preset>-<os>-<arch>") {
		t.Errorf("build.nogo: %s", r.Reason)
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Errorf("something was written: %v", err)
	}
}
