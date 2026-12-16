package recordermod

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// writeAt writes body at root/rel and gives its hash, as a manifest line records it.
func writeAt(t *testing.T, root, rel, body string) string {
	t.Helper()
	p := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	h, err := fileHash(p)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

// BaseOf names the step a base-on brought an unchanged input from; a plain check-out's line, a changed
// file, or inputs from two base-ons give no answer.
func TestBaseOf_NamesTheBaseOnForUnchangedInputsOnly(t *testing.T) {
	root := t.TempDir()
	hm := writeAt(t, root, "models/run2.mod", "$PROB run2\n")
	hd := writeAt(t, root, "data/derived/pk_obs.csv", "ID,TIME\n")
	hq := writeAt(t, root, "figures/qc/qc.csv", "qc\n")
	if err := writeManifest(root, []entry{
		{Path: "models/run2.mod", Version: "f-run2", Hash: hm, By: []string{"f-run2"}, Base: "f-run2"},
		{Path: "data/derived/pk_obs.csv", Version: "f-eda", Hash: hd, By: []string{"f-run2"}, Base: "f-run2"},
		{Path: "figures/qc/qc.csv", Version: "f-qc", Hash: hq, By: []string{"f-qc"}},
	}); err != nil {
		t.Fatal(err)
	}
	if f, ok := BaseOf(root, []string{"models/b33.mod", filepath.Join(root, "data/derived/pk_obs.csv")}); !ok || f != "f-run2" {
		t.Fatalf("an input base-on brought, unchanged: got %q %v, want f-run2 true", f, ok)
	}
	if f, ok := BaseOf(root, []string{"figures/qc/qc.csv"}); ok {
		t.Fatalf("a plain check-out's file is no base: got %q", f)
	}
	writeAt(t, root, "data/derived/pk_obs.csv", "ID,TIME,DV\n")
	if f, ok := BaseOf(root, []string{"data/derived/pk_obs.csv"}); ok {
		t.Fatalf("a changed input is no longer what base-on brought: got %q", f)
	}
	if f, ok := BaseOf(root, []string{"models/run2.mod"}); !ok || f != "f-run2" {
		t.Fatalf("the unchanged one still counts: got %q %v", f, ok)
	}
	hx := writeAt(t, root, "models/run3.mod", "$PROB run3\n")
	es, _ := readManifest(root)
	es = append(es, entry{Path: "models/run3.mod", Version: "f-run3", Hash: hx, By: []string{"f-run3"}, Base: "f-run3"})
	if err := writeManifest(root, es); err != nil {
		t.Fatal(err)
	}
	if f, ok := BaseOf(root, []string{"models/run2.mod", "models/run3.mod"}); ok {
		t.Fatalf("inputs from two base-ons name neither: got %q", f)
	}
}

// A later check-out of the same version keeps the base mark (writeManifest joins the two lines).
func TestBaseMark_KeptWhenACheckoutBringsTheSameVersion(t *testing.T) {
	root := t.TempDir()
	h := writeAt(t, root, "models/run2.mod", "$PROB run2\n")
	if err := writeManifest(root, []entry{
		{Path: "models/run2.mod", Version: "f-run2", Hash: h, By: []string{"f-run2"}, Base: "f-run2"},
		{Path: "models/run2.mod", Version: "f-run2", Hash: h, By: []string{"f-run4"}},
	}); err != nil {
		t.Fatal(err)
	}
	es, err := readManifest(root)
	if err != nil || len(es) != 1 {
		t.Fatalf("manifest: %v %v", es, err)
	}
	if es[0].Base != "f-run2" || len(es[0].By) != 2 {
		t.Fatalf("want the base kept and both check-outs: %+v", es[0])
	}
}

// A backend's rows come after the recorder's, with the project root; without a hook doctor is as before.
func TestDoctor_AppendsTheBackendsRows(t *testing.T) {
	e := fakeMachine(t, "linux", nil, nil)
	before := doctorWith(context.Background(), e)
	var gotRoot string
	SetDoctorChecks(func(_ context.Context, root string) []DoctorCheck {
		gotRoot = root
		return []DoctorCheck{{Area: "improve", Item: "server", Verdict: "works", Reason: "reachable"}}
	})
	t.Cleanup(func() { SetDoctorChecks(nil) })
	r := doctorWith(context.Background(), e)
	if len(r.Checks) != len(before.Checks)+1 {
		t.Fatalf("want one row more: %d then %d", len(before.Checks), len(r.Checks))
	}
	last := r.Checks[len(r.Checks)-1]
	if last.Area != "improve" || last.Item != "server" {
		t.Fatalf("the backend's row is not last: %+v", last)
	}
	if gotRoot != e.dir {
		t.Fatalf("outside a project the hook gets the folder doctor runs in: got %q want %q", gotRoot, e.dir)
	}
	if r.Answer != before.Answer {
		t.Fatalf("the answer line is the recorder's: %q vs %q", r.Answer, before.Answer)
	}
}
