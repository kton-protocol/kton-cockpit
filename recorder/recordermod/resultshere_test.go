package recordermod

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/backend"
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

// Work that ran in a folder below is checked in with paths from that folder. Check-in notes the folder, and status and
// the list find its files there and name them from the checkout.
func TestAStepThatRanInAFolderBelowIsFoundThere(t *testing.T) {
	r := ownRepo(t)
	for p, s := range map[string]string{"models/run.mod": "mod\n", "models/pk.csv": "1\n", "models/run.lst": "lst\n"} {
		r.Write(t, p, s)
	}
	pub := func(cmd string, in, out []string) string {
		t.Helper()
		res, err := cockpit.New(cockpit.Start{}).Publish(context.Background(), cockpit.PublishRequest{Cmd: cmd, Base: "models", Inputs: in, Outputs: out})
		if err != nil {
			t.Fatal(err)
		}
		st := openCheckInState(r.Root)
		st.ranIn(res.FotonID, "models")
		st.ranIn(res.FotonID, "models") // the same again: noted once
		if err := st.save(); err != nil {
			t.Fatal(err)
		}
		return res.FotonID
	}
	data := pub("sh data.sh", nil, []string{"pk.csv"})
	run := pub("nmfe75 run.mod run.lst", []string{"run.mod", "pk.csv"}, []string{"run.lst"})
	if f := openCheckInState(r.Root).Folders[run]; len(f) != 1 || f[0] != "models" {
		t.Errorf("folders noted: %v", f)
	}
	if _, res := resultsListed(t); len(res) != 2 || res["models/run.lst"].Version != run || res["models/pk.csv"].Version != data {
		t.Errorf("results %+v", res)
	}
	if got := statusHere(t); len(got) != 2 || got[run].State != "inputs as read" || got[run].Inputs[0].Path[:7] != "models/" {
		t.Errorf("status %s", mustJSON(t, got))
	}
	if err := os.Remove(filepath.Join(r.Root, "models/pk.csv")); err != nil {
		t.Fatal(err)
	}
	got := statusHere(t)[run]
	for _, in := range got.Inputs {
		// restore would put pk.csv beside models, so it is not offered
		if in.Path == "models/pk.csv" && (in.Here != "missing" || in.MadeBy != data || in.Restore != "") {
			t.Errorf("the missing input: %+v", in)
		}
	}
	out := capture(t, func() error { return cmdStatus(context.Background(), nil) })
	if got.State != "inputs missing" || !strings.Contains(out, "missing: models/pk.csv · made by "+short(data)+" (sh data.sh)\n") {
		t.Errorf("status %s says:\n%s", mustJSON(t, got), out)
	}
}

// Check-in itself notes the folder, and only one below the checkout.
func TestCheckInNotesTheFolderTheWorkRanIn(t *testing.T) {
	s := &checkInState{}
	s.ranIn("a", "")
	s.ranIn("a", ".")
	if s.Folders != nil {
		t.Errorf("the checkout itself is noted: %v", s.Folders)
	}
	r := ownRepo(t)
	raw := r.Config(t).Raw
	raw.Claims.AllowedTemplates = append(raw.Claims.AllowedTemplates, "describes", "rationale")
	r.WriteConfig(t, raw)
	r.Write(t, "models/run.mod", "mod\n")
	r.Write(t, "models/run.lst", "lst\n")
	l := &traceLog{root: r.Root}
	l.add(100, 1, "exec", "q", r.Root+"/models", "sh fit.sh")
	l.read(100, 1, "models/run.mod", "mod\n")
	l.write(100, 1, "models/run.lst", "lst\n")
	l.save(t)
	capture(t, func() error { return cmdCheckIn(context.Background(), []string{"models/run.lst"}) })
	_, res := resultsListed(t)
	id := res["models/run.lst"].Version
	if f := openCheckInState(r.Root).Folders[id]; len(res) != 1 || len(f) != 1 || f[0] != "models" {
		t.Errorf("results %+v, folders %v", res, f)
	}
}

// Which step made a missing input is read from the feed too, not asked for file by file.
func TestTheMakersOfMissingInputsComeFromTheFeed(t *testing.T) {
	r := ownRepo(t)
	ins := []string{"a", "b", "c"}
	for _, n := range ins {
		r.Write(t, n, n+"\n")
	}
	r.Write(t, "sum", "abc\n")
	sum := author(t, r, ins, []string{"sum"}, "sh sum.sh") // listed first: a step that read a file did not make it
	for _, n := range ins {
		author(t, r, nil, []string{n}, "sh "+n+".sh")
	}
	for _, n := range ins {
		if err := os.Remove(filepath.Join(r.Root, n)); err != nil {
			t.Fatal(err)
		}
	}
	c := openHere(t, r)
	n := fotonReads.Load()
	a, err := status(context.Background(), c, r.Root)
	if err != nil || len(a.Steps) != 1 || a.Steps[0].Step != sum || len(a.Missing) != 3 {
		t.Fatalf("%v %s", err, mustJSON(t, a))
	}
	for _, m := range a.Missing {
		if m.MadeByCmd != "sh "+m.Path+".sh" || m.Restore != "cockpit recorder restore "+m.Path {
			t.Errorf("missing %+v", m)
		}
	}
	if n = fotonReads.Load() - n; n != 0 {
		t.Errorf("status read %d record(s) by id", n)
	}
}

// Only git's own folders are asked of git: a store's folder inside some other git repository is not that repository's.
func TestAFolderOfAnotherStoreIsNotAskedOfGit(t *testing.T) {
	ctx := context.Background()
	g := ownRepo(t)
	if c := openHere(t, g); !keptInGit(ctx, c) || currentBranch(ctx, c, g.Root) == "" {
		t.Error("a git checkout is not taken as one")
	}
	r := checkInHeldFolder(t)
	useHeld(t, r, `"mode": "local"`, `"mode": "test-held"`, func(string) (backend.State, error) { return backend.Durable, nil })
	c := openHere(t, r)
	if b := currentBranch(ctx, c, r.Root); b != "" {
		t.Errorf("the branch %q of the repository around is taken as the folder's", b)
	}
	r.Write(t, "got.txt", "x\n")
	h, err := fileHash(filepath.Join(r.Root, "got.txt"))
	if err != nil {
		t.Fatal(err)
	}
	id := pubID("ab")
	if err := writeManifest(r.Root, []entry{{Path: "got.txt", Step: id, Version: id, Hash: h, By: []string{id}}}); err != nil {
		t.Fatal(err)
	}
	out := capture(t, func() error { return remove(ctx, c, []string{id}) })
	if !strings.Contains(out, "1 file(s)") || strings.Contains(out, "nothing to commit") {
		t.Errorf("the store is not told of the removed file:\n%s", out)
	}
}

// The same work in two folders is one record: status looks at both folders.
func TestTheSameWorkInTwoFoldersIsLookedAtInBoth(t *testing.T) {
	r := ownRepo(t)
	for _, d := range []string{"a", "b"} {
		for p, s := range map[string]string{"run.mod": "mod\n", "pk.csv": "1\n", "run.lst": "lst\n"} {
			r.Write(t, d+"/"+p, s)
		}
		res, err := cockpit.New(cockpit.Start{}).Publish(context.Background(), cockpit.PublishRequest{Cmd: "nmfe75 run.mod run.lst", Base: d,
			Inputs: []string{"run.mod", "pk.csv"}, Outputs: []string{"run.lst"}})
		if err != nil {
			t.Fatal(err)
		}
		st := openCheckInState(r.Root)
		st.ranIn(res.FotonID, d)
		if err := st.save(); err != nil {
			t.Fatal(err)
		}
	}
	for _, d := range []string{"a", "b"} {
		r.Write(t, d+"/pk.csv", "2\n")
		out := capture(t, func() error { return cmdStatus(context.Background(), nil) })
		if !strings.Contains(out, "inputs changed") || !strings.Contains(out, "  changed: "+d+"/pk.csv") {
			t.Errorf("new data in %s, status says:\n%s", d, out)
		}
		r.Write(t, d+"/pk.csv", "1\n")
	}
}

// A version that is checked out here and also ran in a folder below: the check-out does not hide the folder.
func TestACheckedOutStepIsAlsoLookedAtInAFolderBelow(t *testing.T) {
	r, _, _, run := selectRepo(t)
	c := openHere(t, r)
	if err := checkout(context.Background(), c, run, &opts{}); err != nil {
		t.Fatal(err)
	}
	f, err := fotonOf(context.Background(), c, run)
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range f.Files {
		b, err := os.ReadFile(filepath.Join(r.Root, x.Path))
		if err != nil {
			t.Fatal(err)
		}
		r.Write(t, "b/"+x.Path, string(b))
	}
	st := openCheckInState(r.Root)
	st.ranIn(run, "b")
	if err := st.save(); err != nil {
		t.Fatal(err)
	}
	r.Write(t, "b/models/run.mod", "other\n")
	out := capture(t, func() error { return cmdStatus(context.Background(), nil) })
	if strings.Count(out, "inputs changed") != 1 || !strings.Contains(out, "  changed: b/models/run.mod") {
		t.Errorf("status says:\n%s", out)
	}
	r.Write(t, "models/run.mod", "other\n")
	out = capture(t, func() error { return cmdStatus(context.Background(), nil) })
	if strings.Count(out, "inputs changed") != 2 || !strings.Contains(out, "  changed: models/run.mod") {
		t.Errorf("both changed, status says:\n%s", out)
	}
	// a mark of select names the file of the check-out, not the one below
	if err := writeMarks(r.Root, []mark{{affected: affected{Path: "models/run.mod", Step: run, Here: "sha256:1", Brings: "sha256:2"}, Cause: run}}); err != nil {
		t.Fatal(err)
	}
	out = capture(t, func() error { return cmdStatus(context.Background(), nil) })
	if strings.Count(out, "kept as is by") != 1 {
		t.Errorf("with a mark, status says:\n%s", out)
	}
}

// A step stands once for each folder, whatever its number of results and however status came to know of it.
func TestAStepStandsOnceForEachFolder(t *testing.T) {
	r := ownRepo(t)
	for p, s := range map[string]string{"run.mod": "mod\n", "run.lst": "lst\n", "run.ext": "ext\n"} {
		r.Write(t, p, s)
	}
	run := author(t, r, []string{"run.mod"}, []string{"run.lst", "run.ext"}, "nmfe75 run.mod run.lst")
	steps := func() []statusStep {
		t.Helper()
		ans, err := status(context.Background(), openHere(t, r), r.Root)
		if err != nil {
			t.Fatal(err)
		}
		return ans.Steps
	}
	if got := steps(); len(got) != 1 {
		t.Errorf("two results, status %s", mustJSON(t, got))
	}
	if err := writeMarks(r.Root, []mark{{affected: affected{Path: "run.mod", Step: run}, Cause: run}}); err != nil {
		t.Fatal(err)
	}
	if got := steps(); len(got) != 1 {
		t.Errorf("with a mark, status %s", mustJSON(t, got))
	}
}

// Work in a folder below read a file that a step of the whole project writes there: restore can bring that one back.
func TestRestoreIsOfferedForAFileItsStepWritesInTheFolder(t *testing.T) {
	r := ownRepo(t)
	for p, s := range map[string]string{"raw.csv": "0\n", "models/pk.csv": "1\n", "models/run.lst": "lst\n"} {
		r.Write(t, p, s)
	}
	author(t, r, []string{"raw.csv"}, []string{"models/pk.csv"}, "sh data.sh")
	res, err := cockpit.New(cockpit.Start{}).Publish(context.Background(), cockpit.PublishRequest{Cmd: "nmfe75 run.mod run.lst", Base: "models",
		Inputs: []string{"pk.csv"}, Outputs: []string{"run.lst"}})
	if err != nil {
		t.Fatal(err)
	}
	st := openCheckInState(r.Root)
	st.ranIn(res.FotonID, "models")
	if err := st.save(); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(r.Root, "models/pk.csv")); err != nil {
		t.Fatal(err)
	}
	got := statusHere(t)[res.FotonID]
	if len(got.Inputs) != 1 || got.Inputs[0].Restore != "cockpit recorder restore models/pk.csv" {
		t.Errorf("status %s", mustJSON(t, got))
	}
}
