package recordermod

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
)

func ownRepo(t *testing.T) *testrepo.Repo {
	r := testrepo.New(t)
	r.Use(t)
	t.Chdir(r.Root)
	return r
}

func statusHere(t *testing.T) map[string]statusStep {
	t.Helper()
	var a statusAnswer
	out := capture(t, func() error { return cmdStatus(context.Background(), []string{"--json"}) })
	if err := json.Unmarshal([]byte(out), &a); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	m := map[string]statusStep{}
	for _, s := range a.Steps {
		m[s.Step] = s
	}
	return m
}

func resultsListed(t *testing.T) (files []listed, results map[string]result) {
	t.Helper()
	var a struct {
		Files   []listed
		Results []result
	}
	out := capture(t, func() error { return cmdCheckout(context.Background(), []string{"--list", "--json"}) })
	if err := json.Unmarshal([]byte(out), &a); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	results = map[string]result{}
	for _, r := range a.Results {
		if _, twice := results[r.Path]; twice {
			t.Errorf("%s is listed twice: %s", r.Path, out)
		}
		results[r.Path] = r
	}
	return a.Files, results
}

// P3.1 to P3.3 of the project test: nothing was checked out, everything was run here. New source data: the step that
// read the old is named, not the one after it; once that one is rerun, the step after it is, and no longer the old run.
func TestStatusAndListCoverTheStepsRunHere(t *testing.T) {
	r := ownRepo(t)
	r.Write(t, "raw.csv", "raw 1\n")
	r.Write(t, "pk.csv", "pk 1\n")
	derive := author(t, r, []string{"raw.csv"}, []string{"pk.csv"}, "sh derive.sh")
	r.Write(t, "run.ext", "run 1\n")
	run := author(t, r, []string{"pk.csv"}, []string{"run.ext"}, "sh run.sh")
	r.Write(t, "report.html", "report 1\n")
	report := author(t, r, []string{"run.ext"}, []string{"report.html"}, "sh report.sh")

	states := func(want map[string]string) {
		t.Helper()
		got := statusHere(t)
		if len(got) != len(want) {
			t.Errorf("%d steps, want %d: %s", len(got), len(want), mustJSON(t, got))
		}
		for id, w := range want {
			if got[id].State != w {
				t.Errorf("%s: %q, want %q", got[id].Cmd, got[id].State, w)
			}
		}
	}
	const asRead, changed = "inputs as read", "inputs changed"
	states(map[string]string{derive: asRead, run: asRead, report: asRead})
	files, res := resultsListed(t)
	if len(files) != 0 || len(res) != 3 || res["pk.csv"].Version != derive || res["run.ext"].Version != run || res["report.html"].Version != report {
		t.Errorf("list: %+v %+v", files, res)
	}

	r.Write(t, "raw.csv", "raw 2\n")
	states(map[string]string{derive: changed, run: asRead, report: asRead})
	out := capture(t, func() error { return cmdStatus(context.Background(), nil) })
	if !strings.Contains(out, "inputs changed  "+short(derive)+" (sh derive.sh)\n  changed: raw.csv") || strings.Contains(out, "report.sh") {
		t.Errorf("status says:\n%s", out)
	}

	r.Write(t, "pk.csv", "pk 2\n")
	derive2 := author(t, r, []string{"raw.csv"}, []string{"pk.csv"}, "sh derive.sh")
	states(map[string]string{derive2: asRead, run: changed, report: asRead})
	if _, res = resultsListed(t); res["pk.csv"].Version != derive2 {
		t.Errorf("pk.csv is from %s, want the rerun", short(res["pk.csv"].Version))
	}
	text := capture(t, func() error { return cmdCheckout(context.Background(), []string{"--list"}) })
	if !strings.Contains(text, "result   pk.csv  "+short(derive2)+"\n") {
		t.Errorf("list says:\n%s", text)
	}

	// a file changed by hand is nobody's result
	r.Write(t, "report.html", "by hand\n")
	states(map[string]string{derive2: asRead, run: changed})
	if _, res = resultsListed(t); len(res) != 2 || res["report.html"].Version != "" {
		t.Errorf("a file changed by hand is listed as a step's: %+v", res)
	}
}

// A rerun on new data that gave the same bytes: the file is the rerun's, whichever order the records are read in.
func TestARerunWithTheSameResultReplacesTheEarlierRun(t *testing.T) {
	r := ownRepo(t)
	r.Write(t, "out.txt", "same\n")
	r.Write(t, "in.txt", "2\n")
	second := author(t, r, []string{"in.txt"}, []string{"out.txt"}, "sh a.sh")
	r.Write(t, "in.txt", "1\n")
	first := author(t, r, []string{"in.txt"}, []string{"out.txt"}, "sh a.sh")
	for in, want := range map[string]string{"1\n": first, "2\n": second} {
		r.Write(t, "in.txt", in)
		if got := statusHere(t); len(got) != 1 || got[want].State != "inputs as read" {
			t.Errorf("in.txt %q: %s", in, mustJSON(t, got))
		}
		if _, res := resultsListed(t); res["out.txt"].Version != want {
			t.Errorf("in.txt %q: out.txt is from %s", in, short(res["out.txt"].Version))
		}
	}
}

// What a check-out brought is said as that, not again as a result here.
func TestACheckedOutFileIsNotListedAsAResult(t *testing.T) {
	r, eda1, _, run := selectRepo(t)
	c := openHere(t, r)
	if err := checkout(context.Background(), c, run, &opts{}); err != nil {
		t.Fatal(err)
	}
	files, res := resultsListed(t)
	if len(files) == 0 || len(res) != 0 {
		t.Errorf("files %+v results %+v", files, res)
	}
	// a step here that gives the very file the check-out brought: the file stays the check-out's
	author(t, r, []string{"models/run.mod"}, []string{"models/run.lst"}, "sh again.sh")
	r.Write(t, "note.txt", "mine\n")
	mine := author(t, r, []string{"models/run.lst"}, []string{"note.txt"}, "sh note.sh")
	if _, res = resultsListed(t); len(res) != 1 || res["note.txt"].Version != mine {
		t.Errorf("results %+v", res)
	}
	if got := statusHere(t); len(got) != 3 || got[eda1].Step == "" || got[run].Step == "" || got[mine].Step == "" {
		t.Errorf("status %s", mustJSON(t, got))
	}
}

// More records than one answer of the feed holds: the next ones are read too.
func TestTheFeedIsReadToItsEnd(t *testing.T) {
	feedPage = 2
	defer func() { feedPage = 0 }()
	r := ownRepo(t)
	for _, n := range []string{"a", "b", "c", "d", "e"} {
		r.Write(t, n, n+"\n")
		author(t, r, nil, []string{n}, "sh "+n+".sh")
	}
	if _, res := resultsListed(t); len(res) != 5 {
		t.Errorf("%d of 5 results", len(res))
	}
	if out := capture(t, func() error { return cmdStatus(context.Background(), nil) }); !strings.Contains(out, "(5 step(s))") || strings.Contains(out, "not read") {
		t.Errorf("status says:\n%s", out)
	}
}

// On a steps store the record rebuilt from a step stands beside the one signed here: one step, by its published id,
// with the step's name.
func TestARebuiltTwinIsNotASecondStep(t *testing.T) {
	r := ownRepo(t)
	r.Write(t, "in.txt", "1\n")
	r.Write(t, "out.txt", "1\n")
	own := author(t, r, []string{"in.txt"}, []string{"out.txt"}, "sh a.sh")
	twin := author(t, r, []string{"in.txt"}, []string{"out.txt"}, "sh a.sh # rebuilt")
	// both ways round, so the order the records are read in does not decide
	for rebuilt, signed := range map[string]string{twin: own, own: twin} {
		useRebuilt(t, rebuiltBackend{ids: map[string]string{rebuilt: signed}})
		st, err := open(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		res := resultsHere(context.Background(), &fotonsHere{c: st, read: map[string]*cockpit.Foton{}}, r.Root, nil)
		st.Close()
		if len(res) != 1 || res[0].Version != signed {
			t.Errorf("results %+v, want the signed %s", res, cut(signed))
		}
		if got := statusHere(t); len(got) != 1 {
			t.Errorf("status %s", mustJSON(t, got))
		}
	}
}

// The based-on file is no input the work read: a rerun signed with one is the step here also where that file is not.
func TestABasedOnFileThatIsNotHereDoesNotMakeAnInputNewer(t *testing.T) {
	r := ownRepo(t)
	r.Write(t, "out.txt", "same\n")
	r.Write(t, "in.txt", "2\n")
	const basis = "work/corpus/s-1.json"
	r.Write(t, basis, `{"corpus":[]}`)
	rerun := author(t, r, []string{"in.txt", basis}, []string{"out.txt"}, "sh a.sh")
	r.Write(t, "in.txt", "1\n")
	author(t, r, []string{"in.txt"}, []string{"out.txt"}, "sh a.sh") // read last, so it is taken unless the other is as read
	r.Write(t, "in.txt", "2\n")
	if err := os.Remove(basis); err != nil {
		t.Fatal(err)
	}
	if got := statusHere(t); len(got) != 1 || got[rerun].State != "inputs as read" || len(got[rerun].Inputs) != 1 {
		t.Errorf("status %s", mustJSON(t, got))
	}
}

// Status takes the steps run here from the feed's answer: read one by one, some hundred steps take half a minute.
func TestStatusTakesTheStepsHereFromTheFeed(t *testing.T) {
	r := ownRepo(t)
	r.Write(t, "in.txt", "1\n")
	r.Write(t, "out.txt", "1\n")
	id := author(t, r, []string{"in.txt"}, []string{"out.txt"}, "sh a.sh")
	c := openHere(t, r)
	res := resultsHere(context.Background(), &fotonsHere{c: c, read: map[string]*cockpit.Foton{}}, r.Root, nil)
	want, err := fotonOf(context.Background(), c, id)
	if err != nil || len(res) != 1 || res[0].foton == nil {
		t.Fatalf("%v %+v", err, res)
	}
	got := res[0].foton
	if got.ID != want.ID || got.Cmd != want.Cmd || got.Kind != want.Kind || mustJSON(t, got.Files) != mustJSON(t, want.Files) {
		t.Errorf("from the feed %s, by its id %s", mustJSON(t, got), mustJSON(t, want))
	}
	n := fotonReads.Load()
	if _, err := status(context.Background(), c, r.Root); err != nil {
		t.Fatal(err)
	}
	if n = fotonReads.Load() - n; n != 0 {
		t.Errorf("status read %d record(s) by id", n)
	}
}
