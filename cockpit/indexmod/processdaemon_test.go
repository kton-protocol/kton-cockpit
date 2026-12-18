package indexmod

// The index daemon as a process from the pinned binary (oxigraph/process.go), through ask, without the binary. With it:
// processdaemon_docker_test.go (-tags docker).

import (
	"context"
	"runtime"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
	"github.com/kton-protocol/kton-cockpit/internal/index/oxibin"
)

func scratchUserCache(t *testing.T) {
	t.Helper()
	c := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", c)
	t.Setenv("LocalAppData", c)
	if runtime.GOOS == "darwin" {
		t.Setenv("HOME", c)
	}
}

// index.kind oxigraph with neither query.image nor index.url is a configuration (it loads, and say and publish work
// under it), and a query on a machine without the binary is refused query.not-configured, naming
// `cockpit index install`.
func TestSparql_TheProcessDaemonWithoutItsBinaryNamesInstall(t *testing.T) {
	if _, err := oxibin.Here(); err != nil {
		t.Skip(err)
	}
	scratchUserCache(t)
	t.Setenv("COCKPIT_INDEX_DIR", t.TempDir())
	r := testrepo.New(t)
	r.Use(t)
	raw := r.Config(t).Raw
	raw.Index.Kind = "oxigraph"
	r.WriteConfig(t, raw)
	publishOne(t, r)
	_, err := cockpit.New(cockpit.Start{}).Ask(context.Background(), cockpit.AskRequest{Query: "sparql", Sparql: `ASK { ?s ?p ?o }`})
	if got := refusalCode(t, err); got != "query.not-configured" || !strings.Contains(err.Error(), "cockpit index install") {
		t.Fatalf("refused as %s (%v), want query.not-configured naming cockpit index install", got, err)
	}
	if notes := notes(context.Background(), r.Root); len(notes) == 0 || !strings.Contains(notes[0], "cockpit index install") {
		t.Fatalf("doctor says nothing of the missing binary: %v", notes)
	}
}
