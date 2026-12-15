package recordermod

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
)

// reproRepo runs and authors a small chain in r: derive (raw -> derived), fit (derived -> fit.txt), and
// returns r, the ids, and a function that authors one more step (run in r first). Every file is located at a
// test server serving the bytes as authored.
func reproRepo(t *testing.T) (r *testrepo.Repo, derive, fit string, step func(cmd string, ins, outs []string) string) {
	t.Helper()
	r = testrepo.New(t)
	r.Use(t)
	t.Chdir(r.Root)
	served := map[string][]byte{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		if b, ok := served[q.URL.Path]; ok {
			w.Write(b)
			return
		}
		http.NotFound(w, q)
	}))
	t.Cleanup(srv.Close)
	n := 0
	step = func(cmd string, ins, outs []string) string {
		t.Helper()
		c := exec.Command("sh", "-c", cmd)
		c.Dir = r.Root
		if out, err := c.CombinedOutput(); err != nil && !strings.HasPrefix(cmd, "nmfe99") {
			t.Fatalf("%s: %v %s", cmd, err, out)
		}
		n++
		var located []string
		for _, p := range append(append([]string{}, ins...), outs...) {
			b, err := os.ReadFile(filepath.Join(r.Root, p))
			if err != nil {
				t.Fatal(err)
			}
			key := "/" + string(rune('a'+n)) + "/" + p
			served[key] = b
			located = append(located, p+"="+srv.URL+"/"+url.PathEscape(string(rune('a'+n)))+"/"+p)
		}
		return author(t, r, ins, outs, cmd, located...)
	}
	r.Write(t, "data/raw.csv", "id,dv\n#dropped\n1,5\n2,7\n")
	r.Write(t, "R/derive.sh", "mkdir -p data/derived && grep -v '^#' data/raw.csv > data/derived/d.csv\n")
	r.Write(t, "R/fit.sh", "mkdir -p out && wc -l < data/derived/d.csv | tr -d ' ' > out/fit.txt\n")
	derive = step("sh R/derive.sh", []string{"data/raw.csv", "R/derive.sh"}, []string{"data/derived/d.csv"})
	fit = step("sh R/fit.sh", []string{"data/derived/d.csv", "R/fit.sh"}, []string{"out/fit.txt"})
	return r, derive, fit, step
}

func reproJSON(t *testing.T, args ...string) reproAnswer {
	t.Helper()
	var a reproAnswer
	out := capture(t, func() error { return cmdReproduce(context.Background(), append(args, "--json")) })
	if err := json.Unmarshal([]byte(out), &a); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	return a
}

// The chain runs bottom up in a folder of its own and every step gives the same bytes; the working folder is
// not touched.
func TestReproduceRerunsTheChainBottomUpElsewhere(t *testing.T) {
	r, derive, fit, _ := reproRepo(t)
	before, _ := os.ReadFile(filepath.Join(r.Root, "out/fit.txt"))
	into := filepath.Join(t.TempDir(), "repro")
	a := reproJSON(t, fit, "--into", into)
	if len(a.Steps) != 2 || a.Steps[0].ID != derive || a.Steps[1].ID != fit {
		t.Fatalf("steps %+v, want derive then fit", a.Steps)
	}
	for _, s := range a.Steps {
		if s.Result != "same" {
			t.Errorf("%s: %s %s %v", short(s.ID), s.Result, s.Reason, s.Differs)
		}
	}
	if a.Answer != "2 of 2 steps reproduced" || a.Into != into {
		t.Errorf("answer %q into %q", a.Answer, a.Into)
	}
	if b, err := os.ReadFile(filepath.Join(into, "out/fit.txt")); err != nil || string(b) != string(before) {
		t.Errorf("the reproduction's fit.txt %q, want %q (%v)", b, before, err)
	}
	if len(a.Steps[1].RestsOn) != 1 || a.Steps[1].RestsOn[0] != derive {
		t.Errorf("fit rests on %v, want derive", a.Steps[1].RestsOn)
	}
}

// A step whose bytes come out other differs, naming the outputs; a step whose tool is not here could not run,
// naming it; a step resting on it is skipped. The answer line says it all first.
func TestReproduceSaysDiffersCouldNotRunAndSkipped(t *testing.T) {
	r, _, _, step := reproRepo(t)
	r.Write(t, "R/stamp.sh", "mkdir -p out && date +%s%N > out/stamp.txt\n")
	stamp := step("sh R/stamp.sh", []string{"data/derived/d.csv", "R/stamp.sh"}, []string{"out/stamp.txt"})
	a := reproJSON(t, stamp)
	if last := a.Steps[len(a.Steps)-1]; last.Result != "differs" || len(last.Differs) != 1 || last.Differs[0] != "out/stamp.txt" {
		t.Fatalf("stamp: %+v, want differs in out/stamp.txt", last)
	}
	if h := a.Steps[len(a.Steps)-1].Recorded["out/stamp.txt"]; !strings.HasPrefix(h, "sha256:") {
		t.Errorf("the recorded hash of the output that differs: %q (kton-review #644: Compare needs it)", h)
	}
	r.Write(t, "models/run1.mod", "$PROBLEM run1\n")
	r.Write(t, "models/run1.lst", "ofv 1\n")
	nm := step("nmfe99 models/run1.mod models/run1.lst", []string{"models/run1.mod", "data/derived/d.csv"}, []string{"models/run1.lst"})
	r.Write(t, "R/table.sh", "mkdir -p out && cat models/run1.lst > out/table.txt\n")
	table := step("sh R/table.sh", []string{"models/run1.lst", "R/table.sh"}, []string{"out/table.txt"})
	a = reproJSON(t, table)
	got := map[string]reproStep{}
	for _, s := range a.Steps {
		got[s.ID] = s
	}
	if s := got[nm]; s.Result != "could-not-run" || s.Tool != "nmfe99" {
		t.Errorf("nmfe99 step: %+v, want could-not-run, tool nmfe99", s)
	}
	if s := got[table]; s.Result != "skipped" || !strings.Contains(s.Reason, short(nm)) {
		t.Errorf("table step: %+v, want skipped, resting on the nmfe99 step", s)
	}
	if a.Answer != "1 of 3 steps reproduced · 1 couldn't run (nmfe99 not here) · 1 skipped" {
		t.Errorf("answer %q", a.Answer)
	}
	text := capture(t, func() error { return cmdReproduce(context.Background(), []string{table}) })
	lines := strings.Split(text, "\n")
	if len(lines) < 2 || !strings.HasPrefix(lines[0], "reproducing ") || lines[1] != a.Answer {
		t.Errorf("text: the folder, then the answer line first:\n%s", text)
	}
	if strings.Contains(text, "could-not-run") || !strings.Contains(text, "  couldn't run ") {
		t.Errorf("text: the rows say couldn't run in words, not the JSON code:\n%s", text)
	}
}

// Never in the working folder; --sign refuses before anything runs.
func TestReproduceRefusesTheWorkingFolderAndSign(t *testing.T) {
	r, _, fit, _ := reproRepo(t)
	err := cmdReproduce(context.Background(), []string{fit, "--into", filepath.Join(r.Root, "repro")})
	if err == nil || !strings.Contains(err.Error(), "inside the working folder") {
		t.Errorf("--into the working folder: %v", err)
	}
	if err := cmdReproduce(context.Background(), []string{fit, "--sign"}); err == nil || !strings.Contains(err.Error(), "nothing was run") {
		t.Errorf("--sign: %v", err)
	}
}

// A step whose output has its input's bytes (a copy) still gets that input fetched: only another step of the
// run makes it.
func TestReproduceFetchesTheInputOfACopyStep(t *testing.T) {
	r, _, _, step := reproRepo(t)
	r.Write(t, "R/copy.sh", "mkdir -p out && cp data/raw.csv out/raw-copy.csv\n")
	cp := step("sh R/copy.sh", []string{"data/raw.csv", "R/copy.sh"}, []string{"out/raw-copy.csv"})
	if a := reproJSON(t, cp); len(a.Steps) != 1 || a.Steps[0].Result != "same" {
		t.Fatalf("a copy step: %+v", a.Steps)
	}
}
