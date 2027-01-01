package watch

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAddPublished_UpstreamFotonsBeforeRecordedSteps(t *testing.T) {
	recs := map[string]map[string]any{
		"sha256:prep": {"id": "sha256:prep", "cmd": "Rscript script/data-prep.R",
			"inputs":  []map[string]string{{"path": "data/raw.csv", "hash": "sha256:raw"}},
			"outputs": []map[string]string{{"path": "data/nm.csv", "hash": "sha256:nm"}}},
		"sha256:run1": {"id": "sha256:run1", "cmd": "nmfe75 run1.ctl run1.lst",
			"inputs":  []map[string]string{{"path": "data/nm.csv", "hash": "sha256:nm"}, {"path": "run1.ctl", "hash": "sha256:ctl"}},
			"outputs": []map[string]string{{"path": "run1.ext", "hash": "sha256:ext"}}},
		"sha256:gof": {"id": "sha256:gof", "cmd": "Rscript gof.R run1",
			"inputs":  []map[string]string{{"path": "run1.ext", "hash": "sha256:ext"}},
			"outputs": []map[string]string{{"path": "gof.png", "hash": "sha256:png"}}},
	}
	pl := NewPlacer(func(_ context.Context, _ string, q map[string]string) ([]byte, error) {
		switch q["query"] {
		case "lineage": // the target's producer first, as the cockpit answers
			return json.Marshal(map[string]any{"records": []map[string]string{{"id": "sha256:gof", "tier": "self"}, {"id": "sha256:run1", "tier": "self"}, {"id": "sha256:prep", "tier": "self"}}})
		case "record":
			return json.Marshal(map[string]any{"record": recs[q["ref"]]})
		}
		return nil, context.Canceled
	})
	st := &Story{Repo: "/r", Steps: []StoryStep{{Session: "terminal-1", Task: "t", When: 1000, Writes: []string{"gof.png"}, Hashes: []string{"png"}}},
		sources: []*Input{{Path: "/r/run1.ext", SHA256: "ext", Class: ClassProject}}}
	pl.addPublished(context.Background(), st)
	if len(st.Steps) != 3 {
		t.Fatalf("want prep, run1 (published) and the recorded gof; got %d steps: %+v", len(st.Steps), st.Steps)
	}
	if st.Steps[0].Published == nil || st.Steps[0].Published.Cmd != "Rscript script/data-prep.R" || st.Steps[1].Published.Foton != "sha256:run1" {
		t.Fatalf("upstream first: %+v", st.Steps)
	}
	if st.Steps[2].Session != "terminal-1" || st.Steps[1].Session != "kton" || st.Steps[1].Hashes[0] != "ext" || !(st.Steps[0].When < st.Steps[1].When && st.Steps[1].When < 1000) {
		t.Fatalf("the recorded step stays, the gof foton recorded here is not repeated: %+v", st.Steps)
	}
}

// B.11 (gate recorded-flow): the steps recorded here that were checked in (or published by the tool that ran them)
// name their records, so the extension does not offer them again; the target's lineage finds them even when every
// step of the chain was recorded here. A recorded step whose bytes no record holds names none, and no record is
// told a second time as a step of its own.
func TestAddPublished_NamesTheRecordsOfCheckedInSteps(t *testing.T) {
	recs := map[string]map[string]any{
		"sha256:qc": {"id": "sha256:qc", "cmd": "Rscript qc.R",
			"inputs":  []map[string]string{{"path": "data/raw.csv", "hash": "sha256:raw"}},
			"outputs": []map[string]string{{"path": "nm_data.csv", "hash": "sha256:nm"}}},
		"sha256:run1": {"id": "sha256:run1", "cmd": "nmfe75 run1.mod run1.lst",
			"inputs":  []map[string]string{{"path": "nm_data.csv", "hash": "sha256:nm"}, {"path": "run1.mod", "hash": "sha256:mod"}},
			"outputs": []map[string]string{{"path": "run1.ext", "hash": "sha256:ext"}, {"path": "run1.lst", "hash": "sha256:lst"}}},
		"sha256:gof": {"id": "sha256:gof", "cmd": "Rscript gof.R run1",
			"inputs":  []map[string]string{{"path": "run1.lst", "hash": "sha256:lst"}, {"path": "nm_data.csv", "hash": "sha256:nm"}},
			"outputs": []map[string]string{{"path": "gof.png", "hash": "sha256:png"}}},
	}
	pl := NewPlacer(func(_ context.Context, _ string, q map[string]string) ([]byte, error) {
		switch q["query"] {
		case "lineage": // the chain behind gof.png's bytes; the delivered data has none
			if q["ref"] != "sha256:png" {
				return json.Marshal(map[string]any{"records": []map[string]string{}})
			}
			return json.Marshal(map[string]any{"records": []map[string]string{{"id": "sha256:gof", "tier": "self"}, {"id": "sha256:run1", "tier": "self"}, {"id": "sha256:qc", "tier": "self"}}})
		case "record":
			return json.Marshal(map[string]any{"record": recs[q["ref"]]})
		}
		return nil, context.Canceled
	})
	st := &Story{Repo: "/r", Target: FileVersion{SHA256: "png"}, Steps: []StoryStep{
		{Session: "shell-1", Task: "3", Writes: []string{"nm_data.csv"}, Hashes: []string{"nm"}},
		{Session: "shell-2", Task: "tail", Writes: []string{"run1.ext", "run1.lst"}, Hashes: []string{"ext", "lst"}},
		{Session: "shell-3", Task: "1", Writes: []string{"tmp.csv"}, Hashes: []string{"tmp"}},
		{Session: "shell-3", Task: "4", Writes: []string{"gof.png"}, Hashes: []string{"png"}},
	}, sources: []*Input{{Path: "/r/data/raw.csv", SHA256: "raw", Class: ClassProject}}}
	pl.addPublished(context.Background(), st)
	if len(st.Steps) != 4 {
		t.Fatalf("a record of a step recorded here was told again: %+v", st.Steps)
	}
	for i, want := range []string{"sha256:qc", "sha256:run1", "", "sha256:gof"} {
		got := strings.Join(st.Steps[i].CheckedIn, ",")
		if got != want {
			t.Errorf("step %s/%s: checked in %q, want %q", st.Steps[i].Session, st.Steps[i].Task, got, want)
		}
	}
}

// kton-review #784 (1): only what a recorded step wrote names a record. A step that read a record's output (a copy
// of published data) is not checked in by that record; the step that wrote those bytes is.
// (2): one record holding two files a step wrote names that step once.
func TestAddPublished_OnlyAStepsWritesNameARecordAndEachOnce(t *testing.T) {
	recs := map[string]map[string]any{
		"sha256:qc": {"id": "sha256:qc", "cmd": "Rscript qc.R",
			"inputs":  []map[string]string{{"path": "data/raw.csv", "hash": "sha256:raw"}},
			"outputs": []map[string]string{{"path": "nm_data.csv", "hash": "sha256:nm"}, {"path": "qc.html", "hash": "sha256:html"}}},
	}
	pl := NewPlacer(func(_ context.Context, _ string, q map[string]string) ([]byte, error) {
		switch q["query"] {
		case "lineage":
			return json.Marshal(map[string]any{"records": []map[string]string{{"id": "sha256:qc", "tier": "self"}}})
		case "record":
			return json.Marshal(map[string]any{"record": recs[q["ref"]]})
		}
		return nil, context.Canceled
	})
	st := &Story{Repo: "/r", Target: FileVersion{SHA256: "cp"}, Steps: []StoryStep{
		{Session: "shell-1", Task: "qc", Writes: []string{"nm_data.csv", "qc.html"}, Hashes: []string{"nm", "html"}},
		{Session: "shell-2", Task: "copy", Reads: []string{"nm_data.csv"}, InHashes: []string{"nm"},
			Writes: []string{"copy.csv"}, Hashes: []string{"cp"}},
	}}
	pl.addPublished(context.Background(), st)
	if len(st.Steps) != 2 {
		t.Fatalf("the record of a step recorded here was told again: %+v", st.Steps)
	}
	for i, want := range []string{"sha256:qc", ""} {
		if got := strings.Join(st.Steps[i].CheckedIn, ","); got != want {
			t.Errorf("step %s/%s: checked in %q, want %q", st.Steps[i].Session, st.Steps[i].Task, got, want)
		}
	}
}

// A run based on another reads kton's own note of it. The story takes that as what it says, no input; puts the run it is
// based on first, though neither made a file of the other; and names both in what computes the result again.
func TestAddPublished_ABasedOnRunComesAfterTheOtherAndItsNoteIsNoInput(t *testing.T) {
	repo := t.TempDir()
	note := `{"corpus": ["sha256:run1"]}`
	if err := os.Mkdir(filepath.Join(repo, "corpus"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(repo, "corpus", "a-12.json"), note)
	writeFile(t, filepath.Join(repo, "corpus", "b-13.json"), note)
	writeFile(t, filepath.Join(repo, "corpus", "list-1.json"), `{"words": 3}`)
	in := func(path, hash string) map[string]string {
		return map[string]string{"path": path, "hash": "sha256:" + hash}
	}
	recs := map[string]map[string]any{
		"sha256:run1": {"id": "sha256:run1", "cmd": "nmfe75 run1.mod run1.lst", "inputs": []map[string]string{in("run1.mod", "m1")}, "outputs": []map[string]string{in("run1.lst", "l1")}},
		"sha256:run2": {"id": "sha256:run2", "cmd": "nmfe75 run2.mod run2.lst", "inputs": []map[string]string{in("corpus/a-12.json", sha(note)),
			in("corpus/b-13.json", "other"), in("corpus/list-1.json", sha(`{"words": 3}`)), in("run2.mod", "m2")}, "outputs": []map[string]string{in("run2.lst", "l2")}},
	}
	for _, order := range [][]string{{"sha256:run1", "sha256:run2"}, {"sha256:run2", "sha256:run1"}} {
		pl := NewPlacer(func(_ context.Context, _ string, q map[string]string) ([]byte, error) {
			if q["query"] == "record" {
				return json.Marshal(map[string]any{"record": recs[q["ref"]]})
			}
			return json.Marshal(map[string]any{"records": []map[string]string{{"id": order[0]}, {"id": order[1]}}})
		})
		st := &Story{Repo: repo, Target: FileVersion{SHA256: "cmp"}, Verdict: Verdict{Kind: "scripts", Command: "Rscript compare.R run1 run2"},
			Steps: []StoryStep{{Session: "s", Task: "1", When: 1000, Hashes: []string{"cmp"}}}}
		pl.addPublished(context.Background(), st)
		if len(st.Steps) != 3 || st.Steps[0].Published.Foton != "sha256:run1" || st.Steps[1].Published.Foton != "sha256:run2" {
			t.Fatalf("%v: run1 first: %+v", order, st.Steps)
		}
		run2 := st.Steps[1]
		if got := strings.Join(run2.Reads, " "); got != "corpus/b-13.json corpus/list-1.json run2.mod" || strings.Join(run2.Published.BasedOn, " ") != "sha256:run1" {
			t.Errorf("run2 reads %q, based on %q", got, run2.Published.BasedOn)
		}
		if want := "nmfe75 run1.mod run1.lst && nmfe75 run2.mod run2.lst && Rscript compare.R run1 run2"; st.Verdict.Command != want {
			t.Errorf("recomputable with %q, want %q", st.Verdict.Command, want)
		}
	}
}
