package config

import (
	"fmt"
	"testing"
)

// The SPARQL image is pinned by digest, like the image a run executes in: the index daemon started
// from it is told from another by that digest alone.
func TestConfig_QueryImageIsPinnedByDigest(t *testing.T) {
	for _, img := range []string{"ghcr.io/oxigraph/oxigraph:0.5.11", "oci://ghcr.io/oxigraph/oxigraph:latest", "oci://ghcr.io/oxigraph/oxigraph"} {
		if validateQueryImage(img) == nil {
			t.Errorf("accepted %q", img)
		}
	}
	for _, img := range []string{"", "oci://ghcr.io/oxigraph/oxigraph@sha256:7532c1f9aa5f28c0dc6a4243198f7f6144017fab7429bf6c164a89fec9411767"} {
		if err := validateQueryImage(img); err != nil {
			t.Errorf("refused %q: %v", img, err)
		}
	}
}

// index.kind oxigraph needs neither query.image nor index.url: without them the daemon runs as a process from the
// pinned binary (`cockpit index install`). Whether that binary is on a machine is no matter of the configuration,
// which loads the same everywhere.
func TestConfig_OxigraphNeedsNeitherImageNorURL(t *testing.T) {
	raw := Raw{}
	before := validate(&raw)
	raw.Index.Kind = "oxigraph"
	if after := validate(&raw); fmt.Sprint(after) != fmt.Sprint(before) {
		t.Fatalf("index.kind oxigraph alone changed the verdict: %v (without it: %v)", after, before)
	}
}
