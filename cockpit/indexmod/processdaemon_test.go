package indexmod

// The index daemon as a process from the pinned binary (oxigraph/process.go), through ask. The test that runs the
// binary needs it on this machine and never downloads it: KTON_TEST_OXIGRAPH names a copy, else the one `cockpit index
// install` placed in this user's cache is taken; without either it skips, so the default run needs no network.

import (
	"context"
	"os"
	"runtime"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
	"github.com/kton-protocol/kton-cockpit/internal/index/oxibin"
	"github.com/kton-protocol/kton-cockpit/internal/index/oxigraph"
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

// With the binary installed, a package's named query is answered by the daemon run as a process, with no container
// engine named, and the answer says it came from the index.
func TestSparql_TheProcessDaemonAnswersAPackageQuery(t *testing.T) {
	src := os.Getenv("KTON_TEST_OXIGRAPH")
	if src == "" {
		if bin, _, err := oxibin.Installed(); err == nil {
			src = bin
		}
	}
	if src == "" {
		t.Skip("no Oxigraph binary on this machine: set KTON_TEST_OXIGRAPH, or run cockpit index install")
	}
	scratchUserCache(t)
	if _, err := oxibin.Install(context.Background(), oxibin.Options{From: src}); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COCKPIT_INDEX_DIR", t.TempDir())
	t.Setenv(oxigraph.TestDaemonEnv, "1")
	n := newNeutralRepoWith(t, "", []string{builtNeutral(t, "threads"), builtNeutral(t, "decisions")})
	cfg := n.r.Config(t)
	raw := cfg.Raw
	raw.Index.Kind = "oxigraph"
	raw.Execution.Engine = "kton-no-such-engine"
	n.r.WriteConfig(t, raw)
	t.Cleanup(func() { _ = oxigraph.Stop(context.Background(), n.r.Config(t)) })
	subject := publishOne(t, n.r).FotonID
	a := n.say(t, "", "opens", subject, map[string]string{"title": "a", "area": "build", "text": "why"})
	out, err := n.c.Ask(context.Background(), cockpit.AskRequest{Query: "sparql", Name: "threads/open"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(out.Sparql.Via, "index oxigraph") {
		t.Fatalf("answered via %q, not the index", out.Sparql.Via)
	}
	if got := colOf(out.Sparql.Rows, "msg"); len(got) != 1 || got[0] != "https://kton.dev/o/"+strings.TrimPrefix(a, "sha256:") {
		t.Fatalf("threads/open: %v", out.Sparql.Rows)
	}
	st, err := indexStatus(context.Background(), n.r.Config(t))
	if err != nil || st.Daemon == nil || st.Daemon.PID <= 0 || st.Daemon.Container != "" || !st.Daemon.Answering {
		t.Fatalf("index status: %+v %v", st.Daemon, err)
	}
}
