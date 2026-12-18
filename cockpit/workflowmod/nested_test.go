package workflowmod

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/gitmick/ktonpkg/scope"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
	"github.com/kton-protocol/kton-cockpit/internal/packages"
)

// ktonpkg names a package <publisher>/<tool>, so install puts it one folder deeper than a name without
// a publisher: .kton/packages/<publisher>/<tool>@<label>/. workflow show finds it there, and the query
// workflow list asks comes from it once it is admitted (SPEC §5.6).
func TestWorkflow_APackageUnderItsPublisherFolderIsFound(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	ctx := context.Background()
	c := cockpit.New(cockpit.Start{})
	_, key, err := ed25519.GenerateKey(rand.Reader)
	mustNil(t, err)

	// A workflow: a verticle carrying a one-step ray.
	src := t.TempDir()
	ray, _ := json.Marshal(map[string]any{"name": "probe", "steps": []any{map[string]any{
		"id": "probe", "protocol": map[string]any{"command": map[string]string{"args": "sh\n<command-file>"}},
		"inputs":  []any{map[string]string{"slot": "probe.sh", "path": "steps/probe.sh", "variable": "command-file"}},
		"outputs": []string{"probe.txt"},
	}}})
	mustNil(t, os.MkdirAll(filepath.Join(src, "steps"), 0o755))
	mustNil(t, os.WriteFile(filepath.Join(src, "ray.json"), ray, 0o644))
	mustNil(t, os.WriteFile(filepath.Join(src, "steps", "probe.sh"), []byte("echo probed > probe.txt\n"), 0o644))
	wf := filepath.Join(t.TempDir(), "probe")
	if _, _, err := scope.BuildVerticle(wf, "org.example/probe", "1", src, key, scope.Options{}); err != nil {
		t.Fatal(err)
	}
	in, err := Install(ctx, c, InstallRequest{Path: wf})
	if err != nil {
		t.Fatal(err)
	}
	if want := ".kton/packages/org.example/probe@1"; in.Dir != want {
		t.Fatalf("installed at %s, want %s", in.Dir, want)
	}
	show, err := WorkflowShow(ctx, c, "org.example/probe")
	if err != nil {
		t.Fatalf("workflow show of a package under its publisher's folder: %v", err)
	}
	if show.Name != "org.example/probe" || len(show.Steps) != 1 || show.Steps[0].ID != "probe" {
		t.Fatalf("want the one step probe of org.example/probe: %+v", show)
	}

	// The query workflow list asks, from a package under its publisher's folder.
	queries := filepath.Join(t.TempDir(), "queries")
	mustNil(t, os.MkdirAll(queries, 0o755))
	mustNil(t, os.WriteFile(filepath.Join(queries, "workflows.rq"), []byte("SELECT ?s WHERE { ?s ?p ?o }"), 0o644))
	words := filepath.Join(t.TempDir(), "words")
	if _, _, err := scope.BuildTemplates(words, "org.example/words", "1", "", queries, key, scope.Options{}); err != nil {
		t.Fatal(err)
	}
	if _, err := Install(ctx, c, InstallRequest{Path: words, Allow: true}); err != nil {
		t.Fatal(err)
	}
	cfg := r.Config(t)
	v, err := packages.Allowed(cfg.RepoRoot, cfg.Raw.Claims.AllowedPackages, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := v.Queries["workflows"]; !ok {
		t.Fatalf("want the query workflows from org.example/words; refused %+v", v.Refused)
	}
	if got := v.From["query:workflows"].Display(); got != "org.example/words@1" {
		t.Errorf("the query's source reads %q, want org.example/words@1", got)
	}
}
