package recordermod

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
)

// chainWords are the words of the recorded flow's chain (gate recorded-flow B.10, B.13), and of a step beside it.
var chainWords = map[string][2]string{
	"pull":  {"the delivered concentrations", "the study's data as delivered"},
	"qc":    {"drops the rows without a concentration", "NONMEM needs complete records"},
	"run1":  {"one-compartment base model", "start from the simplest model the data supports"},
	"gof":   {"goodness of fit of run1", "check run1 before building on it"},
	"other": {"a note nobody needs here", "not part of gof.png"},
}

// chainRepo publishes pull (-> data/raw.csv), qc (raw.csv -> nm_data.csv), run1 (run1.mod, nm_data.csv -> run1.lst), gof (gof.R,
// run1.lst, nm_data.csv -> gof.png), another step (other.txt) and a report that reads gof.png and other.txt.
// It returns the records by name.
func chainRepo(t *testing.T) (*testrepo.Repo, map[string]string) {
	t.Helper()
	r := testrepo.New(t)
	raw := r.Config(t).Raw
	raw.Claims.AllowedTemplates = append(raw.Claims.AllowedTemplates, "describes", "rationale")
	r.WriteConfig(t, raw)
	r.Use(t)
	t.Chdir(r.Root)
	for p, b := range map[string]string{"data/raw.csv": "ID,DV\n1,5\n1,\n", "qc.R": "qc\n", "nm_data.csv": "ID,DV\n1,5\n",
		"run1.mod": "$PROBLEM run1\n", "run1.lst": "OFV 104\n", "gof.R": "gof\n", "gof.png": "png\n",
		"other.txt": "other\n", "report.html": "<p>report</p>\n"} {
		r.Write(t, p, b)
	}
	ids := map[string]string{
		"pull":  author(t, r, nil, []string{"data/raw.csv"}, "sh pull.sh"),
		"qc":    author(t, r, []string{"data/raw.csv", "qc.R"}, []string{"nm_data.csv"}, "Rscript qc.R"),
		"run1":  author(t, r, []string{"run1.mod", "nm_data.csv"}, []string{"run1.lst"}, "nmfe75 run1.mod run1.lst"),
		"gof":   author(t, r, []string{"gof.R", "run1.lst", "nm_data.csv"}, []string{"gof.png"}, "Rscript gof.R run1"),
		"other": author(t, r, nil, []string{"other.txt"}, "sh other.sh"),
	}
	ids["report"] = author(t, r, []string{"gof.png", "other.txt"}, []string{"report.html"}, "quarto render report.qmd")
	return r, ids
}

func chainStory(t *testing.T, path string) (story, string) {
	t.Helper()
	var s story
	out := capture(t, func() error { return cmdStory(context.Background(), []string{"--json", path}) })
	if err := json.Unmarshal([]byte(out), &s); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	return s, capture(t, func() error { return cmdStory(context.Background(), []string{path}) })
}

// checkChain: the story of gof.png has gof as made, run1, qc and pull (only qc read its output) as upstream (each once), the report as read, and
// every word of the chain in --json and in the text; the step beside it (other, an input of the report) is not
// part of gof.png's story.
func checkChain(t *testing.T, s story, text string, ids map[string]string) {
	t.Helper()
	role := map[string]string{}
	for _, st := range s.Steps {
		if _, twice := role[st.ID]; twice {
			t.Errorf("%s is in the story twice", short(st.ID))
		}
		role[st.ID] = st.Role
	}
	for name, want := range map[string]string{"gof": "made", "run1": "upstream", "qc": "upstream", "pull": "upstream", "report": "read", "other": ""} {
		if role[ids[name]] != want {
			t.Errorf("%s: role %q, want %q (steps %+v)", name, role[ids[name]], want, role)
		}
	}
	js, _ := json.Marshal(s)
	for _, name := range []string{"pull", "qc", "run1", "gof"} {
		for _, w := range chainWords[name] {
			if !strings.Contains(string(js), w) {
				t.Errorf("--json lacks %q of %s", w, name)
			}
			if !strings.Contains(text, w) {
				t.Errorf("the text lacks %q of %s:\n%s", w, name, text)
			}
		}
	}
	for _, w := range chainWords["other"] {
		if strings.Contains(text, w) || strings.Contains(string(js), w) {
			t.Errorf("the story of gof.png has %q of a step beside it", w)
		}
	}
}

// B.10/B.13 (git): the story of a result tells the chain behind it with its words, not only the last step's:
// the steps that made the versions of its inputs that were used, and theirs.
func TestTheStoryTellsTheChainWithItsWords(t *testing.T) {
	r, ids := chainRepo(t)
	ctx := context.Background()
	c, err := cockpit.Open(ctx, cockpit.Start{Dir: r.Root})
	if err != nil {
		t.Fatal(err)
	}
	for name, w := range chainWords {
		for i, tpl := range []string{"describes", "rationale"} {
			if _, err := c.Say(ctx, cockpit.SayRequest{Subject: ids[name], Template: tpl, Fields: map[string]string{"value": w[i]}}); err != nil {
				t.Fatalf("say %s of %s: %v", tpl, name, err)
			}
		}
	}
	c.Close()
	s, text := chainStory(t, "gof.png")
	checkChain(t, s, text, ids)
	if !strings.Contains(text, "  upstream "+short(ids["qc"])+"  Rscript qc.R\n") {
		t.Errorf("the text does not mark qc as upstream:\n%s", text)
	}
}

// chainWordsBackend keeps every step's words on the step, as the improve steps store does.
type chainWordsBackend struct {
	fakeBackend
	words map[string]StepWords
}

func (b chainWordsBackend) Story(_ context.Context, root, id string) (StepWords, error) {
	return b.words[id], nil
}

// B.10/B.13 (improve): with the words on the backend's steps, the chain's steps get theirs too.
func TestTheStoryTellsTheChainWithTheStepsWords(t *testing.T) {
	_, ids := chainRepo(t)
	words := map[string]StepWords{}
	for name, w := range chainWords {
		words[ids[name]] = StepWords{Description: w[0], Rationale: w[1]}
	}
	SetResolver(chainWordsBackend{words: words})
	defer SetResolver(nil)
	s, text := chainStory(t, "gof.png")
	checkChain(t, s, text, ids)
	for _, st := range s.Steps {
		if st.Role == "upstream" && st.WordsFrom != "step" {
			t.Errorf("upstream %s: words from %q, want the step's", short(st.ID), st.WordsFrom)
		}
	}
}

// kton-review #783: the chain is the past. An input changed in this checkout since its step ran still shows the step
// that made the version that was used upstream: nm_data.csv and data/raw.csv are rewritten after the chain was
// published, and gof.png's story still has qc and pull upstream, and names the change.
func TestTheStoryFollowsTheUsedVersionOfAnInputChangedSince(t *testing.T) {
	r, ids := chainRepo(t)
	r.Write(t, "nm_data.csv", "ID,DV\n1,5\n2,7\n")
	r.Write(t, "data/raw.csv", "ID,DV\n1,5\n2,7\n")
	s, text := chainStory(t, "gof.png")
	role := map[string]string{}
	for _, st := range s.Steps {
		role[st.ID] = st.Role
	}
	for name, want := range map[string]string{"gof": "made", "run1": "upstream", "qc": "upstream", "pull": "upstream"} {
		if role[ids[name]] != want {
			t.Errorf("%s: role %q, want %q (steps %+v)", name, role[ids[name]], want, role)
		}
	}
	changed := false
	for _, st := range s.Steps {
		for _, in := range st.Inputs {
			if in.Path == "nm_data.csv" && in.Used == ids["qc"] && in.HereHash != "" && !sameHash(in.HereHash, in.Hash) {
				changed = true
			}
		}
	}
	if !changed {
		t.Errorf("no step's nm_data.csv input names qc as used and the checkout's version as different:\n%s", text)
	}
}
