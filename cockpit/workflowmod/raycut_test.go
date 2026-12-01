package workflowmod

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/internal/binaries"
)

// A step's fixed input can carry the same bytes as an earlier, unrelated output; the lineage links them
// by hash and cannot tell. A cut leaves that producer out, with what reaches the endpoint only through
// it, and keeps the rest (qualification, after #286).
func TestCutLineage_LeavesOutTheCutProducerAndWhatOnlyItLeadsTo(t *testing.T) {
	f := func(id string, in, out []string) *binaries.FotonDetail {
		d := &binaries.FotonDetail{ID: id}
		for _, h := range in {
			d.Inputs = append(d.Inputs, binaries.FotonFile{Hash: h})
		}
		for _, h := range out {
			d.Outputs = append(d.Outputs, binaries.FotonFile{Hash: h})
		}
		return d
	}
	// s00 (config item) produced script; render reads script and data, writes report (the endpoint).
	// prep produced data; before produced s00's own input. So: before -> s00 -> render <- prep.
	recs := map[string]*binaries.FotonDetail{
		"sha256:aaaa01": f("sha256:aaaa01", nil, []string{"h:s00in"}),                             // before
		"sha256:bbbb02": f("sha256:bbbb02", []string{"h:s00in"}, []string{"h:script"}),            // s00
		"sha256:cccc03": f("sha256:cccc03", nil, []string{"h:data"}),                              // prep
		"sha256:dddd04": f("sha256:dddd04", []string{"h:script", "h:data"}, []string{"h:report"}), // render
	}
	ids := []string{"sha256:aaaa01", "sha256:bbbb02", "sha256:cccc03", "sha256:dddd04"}
	ends := map[string]bool{"h:report": true}

	got, err := cutLineage(ids, recs, ends, []string{"bbbb"})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"sha256:cccc03", "sha256:dddd04"}; !slices.Equal(got, want) {
		t.Fatalf("cut s00: want %v (s00 and what only it leads to gone, prep kept), got %v", want, got)
	}
	if _, err := cutLineage(ids, recs, ends, []string{"eeee"}); err == nil || !strings.Contains(err.Error(), "names no execution") {
		t.Fatalf("an unknown cut is refused, got %v", err)
	}
	if _, err := cutLineage(ids, recs, ends, []string{"sha256:"}); err == nil || !strings.Contains(err.Error(), "give more of the id") {
		t.Fatalf("an ambiguous cut is refused, got %v", err)
	}
	if _, err := cutLineage(ids, recs, ends, []string{"dddd04"}); err == nil || !strings.Contains(err.Error(), "leaves nothing") {
		t.Fatalf("cutting the endpoint's producer leaves nothing, got %v", err)
	}
}

// cut is for query ray only: beside another query it is refused, never ignored.
func TestAsk_CutBesideAnotherQueryIsRefused(t *testing.T) {
	_, err := cockpit.New(cockpit.Start{}).Ask(context.Background(), cockpit.AskRequest{Query: "lineage", Ref: "sha256:" + strings.Repeat("a", 64), Cut: []string{"x"}})
	if err == nil || !strings.Contains(err.Error(), "cut applies to query ray only") {
		t.Fatalf("got %v", err)
	}
}
