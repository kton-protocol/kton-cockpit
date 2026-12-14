package recordermod

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
)

// restoreRepo authors EDA (pk_analysis -> pk_obs), QC (pk_analysis -> figures/qc) and run2 (pk_obs,
// run2.mod -> run2.lst), every file located at a test server that serves it as authored, and returns their
// ids.
func restoreRepo(t *testing.T) (r *testrepo.Repo, eda, qc, run2 string) {
	t.Helper()
	r = testrepo.New(t)
	r.Use(t)
	t.Chdir(r.Root)
	served := map[string]string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		if b, ok := served[q.URL.Path]; ok {
			w.Write([]byte(b))
			return
		}
		http.NotFound(w, q)
	}))
	t.Cleanup(srv.Close)
	files := map[string]string{
		"data/raw/pk_analysis.csv": "id,t,dv\n1,0,0\n1,1,5\n",
		"R/03_eda.R":               "eda\n",
		"data/derived/pk_obs.csv":  "id,dv\n1,5\n",
		"R/02_qc.R":                "qc\n",
		"figures/qc/qc.csv":        "ok\n",
		"models/run2.mod":          "$DATA pk_obs.csv\n",
		"models/run2.lst":          "OFV 104.561\n",
	}
	for p, b := range files {
		r.Write(t, p, b)
	}
	r.Git(t, "add", "-A")
	r.Git(t, "-c", "user.name=test", "-c", "user.email=test@example.invalid", "commit", "-q", "-m", "the project")
	pub := func(cmd string, ins, outs []string) string {
		t.Helper()
		var located []string
		for _, p := range append(append([]string{}, ins...), outs...) {
			served["/"+cmd+"/"+p] = files[p]
			located = append(located, p+"="+srv.URL+"/"+url.PathEscape(cmd)+"/"+p)
		}
		return author(t, r, ins, outs, cmd, located...)
	}
	eda = pub("Rscript R/03_eda.R", []string{"data/raw/pk_analysis.csv", "R/03_eda.R"}, []string{"data/derived/pk_obs.csv"})
	qc = pub("Rscript R/02_qc.R", []string{"data/raw/pk_analysis.csv", "R/02_qc.R"}, []string{"figures/qc/qc.csv"})
	run2 = pub("nmfe75 models/run2.mod models/run2.lst", []string{"data/derived/pk_obs.csv", "models/run2.mod"}, []string{"models/run2.lst"})
	return r, eda, qc, run2
}

func restoreJSON(t *testing.T, args ...string) restoreAnswer {
	t.Helper()
	var a restoreAnswer
	out := capture(t, func() error { return cmdRestore(context.Background(), append(args, "--json")) })
	if err := json.Unmarshal([]byte(out), &a); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	return a
}

// T16: with the dataset gone, restore --json offers it with the step that made it, skips what the step did
// not read, writes nothing; restore then brings it back, noted in the manifest as EDA's.
func TestRestoreBringsBackWhatAStepRead(t *testing.T) {
	r, eda, qc, run2 := restoreRepo(t)
	ctx := context.Background()
	os.Remove(filepath.Join(r.Root, "data/derived/pk_obs.csv"))
	os.Remove(filepath.Join(r.Root, "figures/qc/qc.csv"))

	a := restoreJSON(t, run2)
	if a.Step != run2 || len(a.Bring) != 1 || a.Bring[0].Path != "data/derived/pk_obs.csv" || a.Bring[0].Here != "missing" || a.Bring[0].From != eda {
		t.Fatalf("restore --json: %+v, want pk_obs.csv missing, from EDA %s", a, short(eda))
	}
	if b, _ := json.Marshal(a); strings.Contains(string(b), "figures/qc") || strings.Contains(string(b), qc) {
		t.Errorf("restore offers what run2 did not read: %s", b)
	}
	if len(a.Same) != 1 || a.Same[0] != "models/run2.mod" {
		t.Errorf("same = %v, want models/run2.mod", a.Same)
	}
	if _, err := os.Stat(filepath.Join(r.Root, "data/derived/pk_obs.csv")); err == nil {
		t.Fatal("restore --json wrote the file")
	}

	out := capture(t, func() error { return cmdRestore(ctx, []string{run2}) })
	b, err := os.ReadFile(filepath.Join(r.Root, "data/derived/pk_obs.csv"))
	if err != nil || string(b) != "id,dv\n1,5\n" {
		t.Fatalf("pk_obs.csv not back as run2 read it (%v, %q):\n%s", err, b, out)
	}
	if _, err := os.Stat(filepath.Join(r.Root, "figures/qc/qc.csv")); err == nil {
		t.Error("restore brought QC's output, which run2 did not read")
	}
	es, _ := readManifest(r.Root)
	if len(es) != 1 || es[0].Path != "data/derived/pk_obs.csv" || es[0].Version != eda || es[0].By[0] != run2 {
		t.Errorf("manifest %+v, want pk_obs.csv from EDA, brought for run2", es)
	}
	if len(es) == 1 && !strings.HasPrefix(es[0].FeedAt, "sha256:") { // where the check-out stands in the feed (K3 rule 2)
		t.Errorf("the manifest line records no feed position: %+v", es[0])
	}
	if !strings.Contains(out, "restored the inputs of") {
		t.Errorf("restore says:\n%s", out)
	}
	if !strings.Contains(out, "restored the inputs of "+run2+": 1 file(s), commit ") {
		t.Errorf("restore does not say its commit:\n%s", out)
	}
	if again := capture(t, func() error { return cmdRestore(ctx, []string{run2}) }); !strings.Contains(again, "here as it read it") {
		t.Errorf("a second restore says:\n%s", again)
	}
}

// A file names the step that read it; a file no published step read offers nothing.
func TestRestoreByFileAndAScriptThatNeverRan(t *testing.T) {
	r, eda, _, run2 := restoreRepo(t)
	os.Remove(filepath.Join(r.Root, "data/derived/pk_obs.csv"))
	if a := restoreJSON(t, "models/run2.mod"); a.Step != run2 || len(a.Bring) != 1 || a.Bring[0].From != eda {
		t.Errorf("restore models/run2.mod: %+v, want run2's inputs", a)
	}
	r.Write(t, "R/never.R", "cat nowhere.csv\n")
	if a := restoreJSON(t, "R/never.R"); a.Step != "" || len(a.Bring) != 0 {
		t.Errorf("a script that never ran: %+v, want nothing offered", a)
	}
}

// An input here that differs is a clash: refused with --take/--keep, nothing written; --take brings it,
// --keep leaves it.
func TestRestoreRefusesADifferingInputUntilDecided(t *testing.T) {
	r, _, _, run2 := restoreRepo(t)
	ctx := context.Background()
	r.Write(t, "data/derived/pk_obs.csv", "id,dv\n1,6\n")
	r.Git(t, "add", "data/derived/pk_obs.csv")
	r.Git(t, "-c", "user.name=test", "-c", "user.email=test@example.invalid", "commit", "-q", "-m", "pk_obs changed")
	c, err := cockpit.Open(ctx, cockpit.Start{Dir: r.Root})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Publish(ctx, cockpit.PublishRequest{Cmd: "Rscript R/03_eda.R", Inputs: []string{"data/raw/pk_analysis.csv", "R/03_eda.R"}, Outputs: []string{"data/derived/pk_obs.csv"}}); err != nil {
		t.Fatal(err)
	}
	c.Close()
	if a := restoreJSON(t, run2); len(a.Bring) != 1 || a.Bring[0].Here != "differs" {
		t.Fatalf("restore --json: %+v, want pk_obs.csv differs", a)
	}
	err = cmdRestore(ctx, []string{run2})
	if err == nil || !strings.Contains(err.Error(), "--take data/derived/pk_obs.csv") || !strings.Contains(err.Error(), "nothing was written") {
		t.Fatalf("an undecided clash: %v", err)
	}
	capture(t, func() error { return cmdRestore(ctx, []string{run2, "--keep", "data/derived/pk_obs.csv"}) })
	if b, _ := os.ReadFile(filepath.Join(r.Root, "data/derived/pk_obs.csv")); string(b) != "id,dv\n1,6\n" {
		t.Errorf("--keep replaced it: %q", b)
	}
	capture(t, func() error { return cmdRestore(ctx, []string{run2, "--take", "data/derived/pk_obs.csv"}) })
	if b, _ := os.ReadFile(filepath.Join(r.Root, "data/derived/pk_obs.csv")); string(b) != "id,dv\n1,5\n" {
		t.Errorf("--take did not bring run2's version: %q", b)
	}
}

// With records rebuilt from the publisher's (improve), restore --json names the publisher's ids of the step and
// of the step each input came from (publishedAs), as the story does.
func TestRestoreNamesThePublishersIDs(t *testing.T) {
	r, eda, _, run2 := restoreRepo(t)
	os.Remove(filepath.Join(r.Root, "data/derived/pk_obs.csv"))
	edaPub, run2Pub := "sha256:"+strings.Repeat("e1", 32), "sha256:"+strings.Repeat("a2", 32)
	SetResolver(storyBackend{published: map[string]string{eda: edaPub, run2: run2Pub}})
	defer SetResolver(nil)
	a := restoreJSON(t, run2)
	if a.PublishedAs[eda] != edaPub || a.PublishedAs[run2] != run2Pub || len(a.PublishedAs) != 2 {
		t.Fatalf("publishedAs = %v, want EDA as %s and run2 as %s", a.PublishedAs, short(edaPub), short(run2Pub))
	}
}
