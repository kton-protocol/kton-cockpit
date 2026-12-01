//go:build docker

package workflowmod

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gitmick/ktonpkg/scope"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	_ "github.com/kton-protocol/kton-cockpit/cockpit/indexmod"
	"github.com/kton-protocol/kton-cockpit/internal/index/oxigraph"
	"github.com/kton-protocol/kton-cockpit/internal/testrepo"
)

const oxigraphImage = "oci://ghcr.io/oxigraph/oxigraph@sha256:7532c1f9aa5f28c0dc6a4243198f7f6144017fab7429bf6c164a89fec9411767"

// workflow list asks the allowed vocabulary's query "workflows" through ask sparql, over the kernel's
// projection (the nanopub dataset), on the daemon: the row names the published record by its id.
func TestWorkflowList_AnswersFromTheAllowedPackageOnTheDaemon(t *testing.T) {
	ctx := context.Background()
	t.Setenv("COCKPIT_INDEX_DIR", t.TempDir())
	r := testrepo.New(t)
	raw := testrepo.DefaultConfig()
	raw.Query.Image = oxigraphImage
	raw.Index.Kind = "oxigraph"
	r.WriteConfig(t, raw)
	r.Use(t)
	t.Cleanup(func() { oxigraph.Stop(context.Background(), r.Config(t)) })

	// Only the kernel's projection has these named graphs: in the claims dataset the query finds nothing.
	queries := filepath.Join(t.TempDir(), "queries")
	must(t, os.MkdirAll(queries, 0o755))
	must(t, os.WriteFile(filepath.Join(queries, "workflows.rq"), []byte(`PREFIX prov: <http://www.w3.org/ns/prov#>
SELECT ?run ?by WHERE { GRAPH ?g { ?run prov:wasAttributedTo ?by } }`), 0o644))
	_, key, err := ed25519.GenerateKey(rand.Reader)
	must(t, err)
	pkg := filepath.Join(t.TempDir(), "wf")
	if _, _, err := scope.BuildTemplates(pkg, "wf", "v1", "", queries, key, scope.Options{}); err != nil {
		t.Fatal(err)
	}
	c := cockpit.New(cockpit.Start{})
	if _, err := c.Install(ctx, cockpit.InstallRequest{Path: pkg, Allow: true}); err != nil {
		t.Fatal(err)
	}
	pub := publishOne(t, r)

	out, err := WorkflowList(ctx, c)
	if err != nil {
		t.Fatalf("workflow list: %v", err)
	}
	if !strings.Contains(out.Index, "index oxigraph") || out.Query == "" {
		t.Errorf("want the answer read on the daemon, from the package: %+v", out)
	}
	if len(out.Workflows) != 1 || !strings.HasPrefix(out.Workflows[0]["run"], "https://kton.dev/np/") || !strings.HasPrefix(out.Workflows[0]["by"], "https://kton.dev/agent/") {
		t.Fatalf("want the one nanopublication of the published record %s, attributed to its signer, got %v", pub.FotonID, out.Workflows)
	}
}
