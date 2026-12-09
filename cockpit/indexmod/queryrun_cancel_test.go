package indexmod

import (
	"strings"
	"testing"

	"kton.dev/plankton/blobstore"

	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
)

// A query run cancelled while git commits its record is committed all the same: once the foton is in
// the registry, the commit runs without the caller's cancel (SPEC §6). Recorded directly, so no engine
// is needed: what is under test is the write after the record.
func TestQueryRun_ACancelAfterTheRecordStillCommitsAndAnswers(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	cfg := r.Config(t)
	store, err := blobstore.Open(cfg.BlobsDir)
	if err != nil {
		t.Fatal(err)
	}
	before := r.HeadSHA(t)
	ctx := r.CancelInCommit(t, ".kton/plankton")
	run, err := recordQueryRun(ctx, cfg, store, []byte("ASK { ?s ?p ?o }"), []byte(`{"manifest": 1}`), []byte(`{"boolean": true}`),
		map[string]any{"dataset": "", "engine": "test"}, "query run")
	if err != nil {
		t.Fatalf("a query run cancelled after its record: want the normal answer, got %v", err)
	}
	if ctx.Err() == nil {
		t.Fatal("the commit never waited in its hook: the test cancelled nothing")
	}
	if !strings.HasPrefix(run.FotonID, "sha256:") || run.Revision != r.HeadSHA(t) {
		t.Errorf("want the record committed as the answer's revision: %+v", run)
	}
	r.CommittedWhole(t, before)
}
