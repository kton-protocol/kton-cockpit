//go:build docker

package indexmod

import (
	"context"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit"

	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
	"github.com/kton-protocol/kton-cockpit/internal/index/oxigraph"
)

// stderrOf runs f with stderr read into a string, where a trace goes.
func stderrOf(t *testing.T, f func()) string {
	t.Helper()
	pr, pw, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	was := os.Stderr
	os.Stderr = pw
	got := make(chan string)
	go func() { b, _ := io.ReadAll(pr); got <- string(b) }()
	defer func() { os.Stderr = was }()
	f()
	pw.Close()
	return <-got
}

// An ask through the index traces where its time goes (MH 03.12.): the index opened, the position check,
// the delta projection with a line per source read, the engine's query and the answer assembled. A
// repeat ask with nothing moved checks the kept view and reads no source. Without COCKPIT_TRACE, nothing.
func TestAsk_TheIndexTracesItsPhases(t *testing.T) {
	t.Setenv("COCKPIT_INDEX_DIR", t.TempDir())
	ctx := context.Background()
	r := testrepo.New(t)
	raw := testrepo.DefaultConfig()
	raw.Claims.AllowedTemplates = append(raw.Claims.AllowedTemplates, "describes")
	raw.Query.Image = oxigraphImage
	raw.Index.Kind = "oxigraph"
	r.WriteConfig(t, raw)
	r.Use(t)
	t.Cleanup(func() { oxigraph.Stop(context.Background(), r.Config(t)) })
	step := publishOne(t, r).FotonID
	if res, _, err := Say(ctx, nil, cockpit.SayRequest{Subject: step, Template: "describes",
		Fields: map[string]string{"value": "one"}}); err != nil || res.IsError {
		t.Fatalf("say: %v %s", err, errText(res))
	}
	ask := func() {
		t.Helper()
		sparqlAsk(t, `SELECT ?s WHERE { ?s ?p "one" }`)
	}
	if out := stderrOf(t, ask); strings.Contains(out, "trace ask") {
		t.Errorf("without COCKPIT_TRACE nothing is traced:\n%s", out)
	}
	if res, _, err := Say(ctx, nil, cockpit.SayRequest{Subject: step, Template: "describes",
		Fields: map[string]string{"value": "two"}}); err != nil || res.IsError {
		t.Fatalf("say: %v %s", err, errText(res))
	}
	t.Setenv("COCKPIT_TRACE", "1")
	first := stderrOf(t, ask)
	for _, want := range []string{"open (configuration)", "resolve the query", "open the index (daemon)",
		"position check (index states)", "· nekton", "delta projection (moved sources)", "query (the engine)",
		"assemble the answer", "total"} {
		if !strings.Contains(first, "trace ask: "+want) {
			t.Errorf("an ask after a say traces %q:\n%s", want, first)
		}
	}
	repeat := stderrOf(t, ask)
	for _, want := range []string{"position check (kept view)", "query (the engine)", "total"} {
		if !strings.Contains(repeat, "trace ask: "+want) {
			t.Errorf("a repeat ask traces %q:\n%s", want, repeat)
		}
	}
	if strings.Contains(repeat, "delta projection") {
		t.Errorf("a repeat ask with nothing moved reads no source:\n%s", repeat)
	}
}
