package cli

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
)

// withoutPackages builds the cockpit as the tests' build is (internal/devbuild/cockpit), but without the packages module (cockpit/workflowmod),
// into the repository's own bin, where the test helpers find the binary they run.
func withoutPackages(t *testing.T, r *testrepo.Repo) {
	t.Helper()
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	const mod = "github.com/kton-protocol/kton-cockpit/"
	src := "package main\n\nimport (\n\t\"" + mod + "cockpit/cli\"\n"
	for _, m := range []string{"anchormod", "backend/github", "backend/local", "executor/container", "indexmod", "materialmod", "packagesmod"} {
		src += "\t_ \"" + mod + "cockpit/" + m + "\"\n"
	}
	// not cockpit/tool: it installs through the packages module (workflowmod.Install), so it brings it
	src += ")\n\nfunc main() { cli.Main() }\n"
	dir := t.TempDir()
	main := filepath.Join(dir, "main.go")
	overlay := filepath.Join(dir, "overlay.json")
	if err := os.WriteFile(main, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(overlay, []byte(`{"Replace":{`+`"`+filepath.ToSlash(filepath.Join(root, "internal", "devbuild", "cockpit", "main.go"))+`":"`+filepath.ToSlash(main)+`"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	build := exec.Command("go", "build", "-overlay", overlay, "-o", filepath.Join(r.Bin, "cockpit"), "./internal/devbuild/cockpit")
	build.Dir = root
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("building the cockpit without the packages module: %v\n%s", err, out)
	}
}

// In a binary without the packages module, `cockpit workflow` and serve's three run methods refuse
// module.absent, and serve names the same methods in initialize; what reads and writes records answers
// (SPEC §9.7).
func TestServe_WithoutThePackagesModuleItsMethodsRefuseModuleAbsent(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	withoutPackages(t, r)

	out, code := r.Cockpit(t, "workflow", "list")
	if code != 2 || !strings.Contains(out, "packages module") {
		t.Errorf("workflow list: want exit 2 naming the packages module, got %d: %s", code, out)
	}
	if out, code := r.Cockpit(t, "install", t.TempDir()); code != 2 || !strings.Contains(out, "packages module") {
		t.Errorf("install: want exit 2 naming the packages module, got %d: %s", code, out)
	}
	if out, code := r.Cockpit(t, "show", "--json"); code != 0 || !strings.Contains(out, `"packages": {}`) {
		t.Errorf("show --json: want exit 0 and no package labels, got %d: %s", code, out)
	}
	if _, code := r.Cockpit(t, "ask", `{"query":"ray","refs":["data/x"]}`); code != 2 {
		t.Errorf("ask ray: want exit 2 (module.absent), got %d", code)
	}
	if out, code := r.Cockpit(t, "doctor", "--json"); code != 0 && code != 3 {
		t.Errorf("doctor still answers: exit %d: %s", code, out)
	}

	c := startServeBinary(t, r)
	var init struct {
		Methods []string `json:"methods"`
	}
	must(t, json.Unmarshal(c.ok("initialize", map[string]any{"root": r.Root}), &init))
	have := map[string]bool{}
	for _, m := range init.Methods {
		have[m] = true
	}
	for name, params := range map[string]any{"workflow/run": map[string]any{"name": "x"}, "run/list": map[string]any{}, "run/status": map[string]any{"id": "x"}} {
		if !have[name] {
			t.Errorf("initialize does not name %s", name)
		}
		if got := c.call(name, params).refusalCode(); got != "module.absent" {
			t.Errorf("%s: want module.absent, got %q", name, got)
		}
	}
	if got := c.call("doctor", nil); got.Error != nil {
		t.Errorf("doctor over serve: %v", got.Error)
	}
}
