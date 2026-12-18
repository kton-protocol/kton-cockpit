//go:build docker

package indexmod

// The index daemon as a process from the pinned binary, through ask, for real. The binary must be on this machine and
// is never downloaded here: KTON_TEST_OXIGRAPH names a copy (CI fetches it with `go run ./cmd/oxipins fetch`, checked
// against the pins), else the one `cockpit index install` placed in this user's cache is taken. Without either the test
// fails rather than skips: you asked for it.

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/internal/index/oxibin"
	"github.com/kton-protocol/kton-cockpit/internal/index/oxigraph"
)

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
		t.Fatal("no Oxigraph binary on this machine: set KTON_TEST_OXIGRAPH (go run ./cmd/oxipins fetch -o DIR), or run cockpit index install")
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
