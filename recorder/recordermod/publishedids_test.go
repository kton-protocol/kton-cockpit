package recordermod

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/module"
	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
)

// rebuiltBackend stands for improve: ids maps each record here to the foton it was published as.
type rebuiltBackend struct {
	ids map[string]string
	err error
}

func (b rebuiltBackend) Record(_ context.Context, _, id string) (string, error) {
	for local, p := range b.ids {
		if p == id {
			return local, nil
		}
	}
	return "", nil
}
func (b rebuiltBackend) Step(context.Context, string, string) (string, string, error) {
	return "", "", nil
}
func (b rebuiltBackend) PublishedIDs(context.Context, string) (map[string]string, error) {
	return b.ids, b.err
}

// useRebuilt sets b as the backend until the test ends.
func useRebuilt(t *testing.T, b Resolver) {
	t.Helper()
	SetResolver(b)
	t.Cleanup(func() { SetResolver(nil); setPublished(nil) })
}

func pubID(two string) string { return "sha256:" + strings.Repeat(two, 32) }

// shownOnly fails when out names the record's own id anywhere but in a record field, or not the published one.
func shownOnly(t *testing.T, what, out, local, pub string) {
	t.Helper()
	if !strings.Contains(out, pub) && !strings.Contains(out, cut(pub)) {
		t.Errorf("%s does not name the published id %s:\n%s", what, cut(pub), out)
	}
	for _, l := range strings.Split(out, "\n") {
		if strings.Contains(l, cut(local)) && !strings.Contains(l, `"record": `) && !strings.Contains(l, "here as    ") {
			t.Errorf("%s shows the folder's own id: %s", what, l)
		}
	}
}

func stderrOf(t *testing.T, f func()) string {
	t.Helper()
	rd, wr, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stderr
	os.Stderr = wr
	f()
	os.Stderr = old
	wr.Close()
	b, _ := io.ReadAll(rd)
	return string(b)
}

// T20: check-in lists the checked-in step by the id its publisher and everybody else use, with this folder's record
// beside it, and takes that id for words about it.
func TestCheckInShowsThePublishedID(t *testing.T) {
	_, qc := checkInRepo(t)
	pub := pubID("ab")
	useRebuilt(t, rebuiltBackend{ids: map[string]string{qc: pub}})
	out := capture(t, func() error {
		return cmdCheckIn(context.Background(), []string{"report.html", "--json", "--describe", pub + "=the QC"})
	})
	shownOnly(t, "check-in --json", out, qc, pub)
	var a struct {
		CheckedIn        []struct{ ID, Record string }
		WordsOnCheckedIn []struct{ Step, Record string }
	}
	if err := json.Unmarshal([]byte(out), &a); err != nil {
		t.Fatal(err)
	}
	if len(a.CheckedIn) != 1 || a.CheckedIn[0].ID != pub || a.CheckedIn[0].Record != qc {
		t.Errorf("checkedIn %+v", a.CheckedIn)
	}
	if len(a.WordsOnCheckedIn) != 1 || a.WordsOnCheckedIn[0].Step != pub || a.WordsOnCheckedIn[0].Record != qc {
		t.Errorf("wordsOnCheckedIn %+v", a.WordsOnCheckedIn)
	}
}

// T7, T22, T24, T32: the story, a check-out's dry run and list, the status and restore name the steps by their
// published ids, in text and --json, and each id shown is one the commands take.
func TestEveryAnswerShowsThePublishedIDAndTakesIt(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	t.Chdir(r.Root)
	ctx := context.Background()
	r.Write(t, "data/in.csv", "in\n")
	eda := author(t, r, nil, []string{"data/in.csv"}, "sh eda.sh")
	r.Write(t, "run.lst", "run\n")
	run := author(t, r, []string{"data/in.csv"}, []string{"run.lst"}, "sh run.sh")
	pubEDA, pubRun := pubID("ab"), pubID("cd")
	useRebuilt(t, rebuiltBackend{ids: map[string]string{eda: pubEDA, run: pubRun}})

	both := func(what string, f func(args ...string) error, args ...string) {
		t.Helper()
		for _, a := range [][]string{args, append([]string{"--json"}, args...)} {
			var out string
			said := stderrOf(t, func() { out = capture(t, func() error { return f(a...) }) })
			shownOnly(t, what+" "+strings.Join(a, " "), out, run, pubRun)
			if strings.Contains(out, cut(eda)) {
				shownOnly(t, what, out, eda, pubEDA)
			}
			if strings.Contains(said, "is here as") {
				t.Errorf("%s: an id it shows itself is said to be here as another: %s", what, said)
			}
		}
	}
	with := func(f func(context.Context, []string) error) func(...string) error {
		return func(a ...string) error { return f(ctx, a) }
	}
	both("story", with(cmdStory), "run.lst")
	both("checkout --dry-run", with(cmdCheckout), "--dry-run", pubRun)
	shownOnly(t, "checkout", capture(t, func() error { return cmdCheckout(ctx, []string{pubRun}) }), run, pubRun)
	both("checkout --list", with(cmdCheckout), "--list")
	if es, err := readManifest(r.Root); err != nil || len(es) == 0 || es[0].Version != run && es[0].Version != eda {
		t.Errorf("the manifest holds the records of this folder: %+v, %v", es, err)
	}
	if err := os.Remove("data/in.csv"); err != nil {
		t.Fatal(err)
	}
	both("status", with(cmdStatus))
	out := capture(t, func() error { return cmdStatus(ctx, nil) })
	if !strings.Contains(out, "made by "+cut(pubEDA)) {
		t.Errorf("status does not name the maker by its published id:\n%s", out)
	}
	both("restore", with(func(ctx context.Context, a []string) error {
		return cmdRestore(ctx, append([]string{"--json"}, a[len(a)-1:]...))
	}), pubRun)
}

// T25: a rebuilt record names what it is based on by the published id. The version is still seen as newer than the one
// it rests on, the notes on that one are in its story, and its based-on is said once.
func TestABasedOnByThePublishedIDIsTheRecordHere(t *testing.T) {
	r := testrepo.New(t)
	r.Write(t, ".kton/templates/note.json", string(noteTemplate))
	raw := testrepo.DefaultConfig()
	raw.Claims.AllowedTemplates = append(raw.Claims.AllowedTemplates, "note")
	r.WriteConfig(t, raw)
	r.Use(t)
	t.Chdir(r.Root)
	ctx := context.Background()
	r.Write(t, "run.lst", "v1\n")
	v1 := author(t, r, nil, []string{"run.lst"}, "sh run.sh")
	pub := pubID("ab")
	r.Write(t, "run.lst", "v2\n")
	res, err := cockpit.New(cockpit.Start{}).Publish(ctx, cockpit.PublishRequest{Cmd: "sh run.sh", Outputs: []string{"run.lst"}, Corpus: []string{pub}})
	if err != nil {
		t.Fatal(err)
	}
	useRebuilt(t, rebuiltBackend{ids: map[string]string{v1: pub}})
	c, err := open(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	v := findVersions(ctx, c, &fotonsHere{c: c, read: map[string]*cockpit.Foton{}}, r.Root, v1)
	if len(v.newer) != 1 || v.newer[0] != res.FotonID || len(v.other) != 0 {
		t.Errorf("newer %v other %v, want %s newer", v.newer, v.other, res.FotonID)
	}
	v = findVersions(ctx, c, &fotonsHere{c: c, read: map[string]*cockpit.Foton{}}, r.Root, res.FotonID)
	if len(v.newer)+len(v.other) != 0 {
		t.Errorf("the version it is based on is listed: newer %v other %v", v.newer, v.other)
	}
	if err := cmdNote(ctx, []string{pub, "look here"}); err != nil {
		t.Fatal(err)
	}
	st := storyOf(t, "run.lst").Steps[0]
	if len(st.Notes) != 1 || st.Notes[0].Text != "look here" || st.Notes[0].On != pub {
		t.Errorf("notes of the version before: %+v", st.Notes)
	}
	if len(st.BasedOn) != 1 || st.BasedOn[0] != pub || len(st.SaidBasedOn) != 0 {
		t.Errorf("based on %v, said %v", st.BasedOn, st.SaidBasedOn)
	}
}

// A new note is signed about the published id, so everybody sees it; one signed about this folder's record before stays
// in the story, and an edit finds it.
func TestANoteIsAboutThePublishedIDAndEarlierOnesStay(t *testing.T) {
	r := testrepo.New(t)
	r.Write(t, ".kton/templates/note.json", string(noteTemplate))
	raw := testrepo.DefaultConfig()
	raw.Claims.AllowedTemplates = append(raw.Claims.AllowedTemplates, "note")
	r.WriteConfig(t, raw)
	r.Use(t)
	t.Chdir(r.Root)
	ctx := context.Background()
	r.Write(t, "run.lst", "run\n")
	run := author(t, r, nil, []string{"run.lst"}, "sh run.sh")
	if err := cmdNote(ctx, []string{run, "from before"}); err != nil {
		t.Fatal(err)
	}
	pub := pubID("ab")
	useRebuilt(t, rebuiltBackend{ids: map[string]string{run: pub}})
	if err := cmdNote(ctx, []string{pub, "new"}); err != nil {
		t.Fatal(err)
	}
	c, err := open(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	res, err := c.Ask(ctx, cockpit.AskRequest{Query: "about", Ref: pub})
	if err != nil || len(res.Claims) != 1 || value(res.Claims[0].Object) != "new" {
		t.Fatalf("about the published id: %+v, %v", res, err)
	}
	if st := storyOf(t, "run.lst").Steps[0]; len(st.Notes) != 2 || !st.Notes[0].Own || !st.Notes[1].Own {
		t.Errorf("notes %+v, want both, as this checkout's own", st.Notes)
	}
}

// Two records that stand for one published foton are told apart by their own ids; when the backend cannot say the
// published ids, the records' own are shown and stderr says so. In git nothing is replaced and no byte changes.
func TestWhenTheRecordsOwnIDsAreShown(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	t.Chdir(r.Root)
	a, b, pub := pubID("a1"), pubID("b2"), pubID("cd")
	useRebuilt(t, rebuiltBackend{ids: map[string]string{a: pub, b: pub}})
	load := func() string {
		return stderrOf(t, func() {
			c, err := open(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			c.Close()
		})
	}
	if said := load(); said != "" || shownID(a) != a || shownID(b) != b {
		t.Errorf("two records of one foton are shown as %s and %s; said %q", cut(shownID(a)), cut(shownID(b)), said)
	}
	if publisherID(a) != pub {
		t.Error("the published id of a record that is not the only one is lost")
	}
	SetResolver(rebuiltBackend{ids: map[string]string{a: pub}, err: errors.New("no server")})
	if said := load(); !strings.Contains(said, "no server") || !strings.Contains(said, "this folder's own") || shownID(a) != a {
		t.Errorf("said %q, shown %s", said, cut(shownID(a)))
	}
	SetResolver(nil)
	if said := load(); said != "" {
		t.Errorf("git: said %q", said)
	}
	in := []byte("{\n  \"z\": \"" + a + "\",\n  \"id\": \"" + a + "\"\n}\n")
	if out, err := shownJSON(in); err != nil || !bytes.Equal(in, out) {
		t.Errorf("git: %s, %v", out, err)
	}
}

// Ids are replaced wherever they stand, also as keys; a file's hash, a step's own name and the map from the records'
// ids to the published ones are left as they are.
func TestShownJSONReplacesIDsOnly(t *testing.T) {
	a, pub, hash := pubID("a1"), pubID("cd"), pubID("ef")
	setPublished(map[string]string{a: pub})
	t.Cleanup(func() { setPublished(nil) })
	in, _ := json.Marshal(map[string]any{"step": "ST-7", "version": a, "hash": hash, "n": 12345678901234567,
		"newer": []string{a}, "newerBranch": map[string]string{a: "x"}, "publishedAs": map[string]string{a: pub}, "text": "about " + a})
	out, err := shownJSON(in)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatal(err)
	}
	if got["version"] != pub || got["record"] != a || got["step"] != "ST-7" || got["hash"] != hash || got["newer"].([]any)[0] != pub ||
		got["newerBranch"].(map[string]any)[pub] != "x" || got["publishedAs"].(map[string]any)[a] != pub || got["text"] != "about "+a ||
		!bytes.Contains(out, []byte("12345678901234567")) {
		t.Errorf("%s", out)
	}
}

// cockpit publish asks the recorder what a step is based on without any recorder command before it: the words name the
// published id, and that id is signed, so everybody can follow it.
func TestAPublishNamesItsBaseByThePublishedID(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, "in\n") }))
	defer srv.Close()
	r := testrepo.New(t)
	r.Use(t)
	t.Chdir(r.Root)
	ctx := context.Background()
	r.Write(t, "data/in.csv", "in\n")
	r.Write(t, "out.txt", "out\n")
	base := author(t, r, []string{"data/in.csv"}, []string{"out.txt"}, "sh eda.sh", "data/in.csv="+srv.URL+"/in")
	os.Remove("data/in.csv")
	os.Remove("out.txt")
	pub := pubID("ab")
	useRebuilt(t, rebuiltBackend{ids: map[string]string{base: pub}})
	capture(t, func() error { return cmdBaseOn(ctx, []string{pub}) })
	setPublished(nil) // a cockpit publish is a process of its own
	es, err := corpusHook(ctx, module.CorpusAsk{Root: r.Root, Cmd: "sh eda.sh --more", Inputs: []string{"data/in.csv"}, Outputs: []string{"out2.txt"}})
	if err != nil || len(es) != 1 || es[0].ID != pub {
		t.Fatalf("entries %+v, %v; want the published id", es, err)
	}
	if says := es[0].Says; !strings.Contains(says, "based on "+cut(pub)) || !strings.Contains(says, "--remove "+pub) || strings.Contains(says, cut(base)) {
		t.Errorf("says %q", says)
	}
	// two candidates: the id to give by hand is the one that is signed
	if msg := ambiguous("run1", []string{base, pubID("cd")}).Error(); !strings.Contains(msg, "--corpus "+pub+"\n") || strings.Contains(msg, base) {
		t.Errorf("ambiguous: %s", msg)
	}
	// two records here stand for one foton: only their own ids tell which of them the step is based on
	other := pubID("ef")
	SetResolver(rebuiltBackend{ids: map[string]string{base: pub, other: pub}})
	es, err = corpusHook(ctx, module.CorpusAsk{Root: r.Root, Cmd: "sh eda.sh --more", Inputs: []string{"data/in.csv"}, Outputs: []string{"out2.txt"}})
	if err != nil || len(es) != 1 || es[0].ID != base {
		t.Errorf("entries %+v, %v; want the record here", es, err)
	}
	if msg := ambiguous("run1", []string{base, other}).Error(); !strings.Contains(msg, "--corpus "+base+"   published as "+pub+"\n") {
		t.Errorf("ambiguous: %s", msg)
	}
}

// A description said about a checked-in step is signed about the published id, so everybody sees it, and it counts as
// said here too.
func TestWordsOnACheckedInStepAreAboutThePublishedID(t *testing.T) {
	_, qc := checkInRepo(t)
	pub := pubID("ab")
	useRebuilt(t, rebuiltBackend{ids: map[string]string{qc: pub}})
	ctx := context.Background()
	c, err := open(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	a := &checkInAnswer{WordsOnCheckedIn: []checkedInWord{{Step: qc, Command: "sh R/02_qc.R", Template: "describes", Text: "the QC", Status: wordToSay}}}
	if out := capture(t, func() error { return sayOnCheckedIn(ctx, c, a) }); !strings.Contains(out, cut(pub)) {
		t.Errorf("said: %s", out)
	}
	res, err := c.Ask(ctx, cockpit.AskRequest{Query: "about", Ref: pub})
	if err != nil || len(res.Claims) != 1 || value(res.Claims[0].Object) != "the QC" {
		t.Fatalf("about the published id: %+v, %v", res, err)
	}
	var again checkInAnswer
	out := capture(t, func() error {
		return cmdCheckIn(ctx, []string{"report.html", "--json", "--describe", pub + "=the QC"})
	})
	if err := json.Unmarshal([]byte(out), &again); err != nil || len(again.WordsOnCheckedIn) != 1 || again.WordsOnCheckedIn[0].Status != wordAlready {
		t.Errorf("said once more: %+v, %v", again.WordsOnCheckedIn, err)
	}
}

// --as-version-of signs my step as the based-on by its published id.
func TestAVersionOfMineNamesItByThePublishedID(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	t.Chdir(r.Root)
	ctx := context.Background()
	r.Write(t, "a.txt", "a\n")
	a := author(t, r, nil, []string{"a.txt"}, "sh a.sh")
	r.Write(t, "mine.txt", "m\n")
	mine := author(t, r, nil, []string{"mine.txt"}, "sh mine.sh")
	pub := pubID("ab")
	useRebuilt(t, rebuiltBackend{ids: map[string]string{mine: pub}})
	capture(t, func() error { return cmdCheckout(ctx, []string{a, "--as-version-of", pub}) })
	es, err := readManifest(r.Root)
	if err != nil || len(es) == 0 {
		t.Fatalf("manifest %+v, %v", es, err)
	}
	c, err := open(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	// the record itself, not the story: that shows the published id either way
	f, err := resolveFoton(ctx, c, es[0].Version)
	if err != nil || len(f.Corpus) != 1 || f.Corpus[0] != pub {
		t.Errorf("signed as based on %+v, %v; want %s", f, err, pub)
	}
}
