package recordermod

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
)

// normaliseStep publishes a normalise step (data/plates.csv, scripts/normalise.R -> out/viability.csv) whose
// files are served by locator, and leaves a clean folder without them, the recorder admitted (allowedModules).
func normaliseStep(t *testing.T) (*testrepo.Repo, string) {
	t.Helper()
	r := testrepo.New(t)
	r.Use(t)
	raw := r.Config(t).Raw
	raw.Claims.AllowedModules = []string{"recorder"}
	r.WriteConfig(t, raw)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		switch q.URL.Path {
		case "/plates":
			w.Write([]byte("plate,col,v\n1,1,5\n"))
		case "/script":
			w.Write([]byte("normalise\n"))
		case "/out":
			w.Write([]byte("v,100\n"))
		default:
			http.NotFound(w, q)
		}
	}))
	t.Cleanup(srv.Close)
	r.Write(t, "data/plates.csv", "plate,col,v\n1,1,5\n")
	r.Write(t, "scripts/normalise.R", "normalise\n")
	r.Write(t, "out/viability.csv", "v,100\n")
	id := author(t, r, []string{"data/plates.csv", "scripts/normalise.R"}, []string{"out/viability.csv"},
		"Rscript scripts/normalise.R data/plates.csv out/viability.csv",
		"data/plates.csv="+srv.URL+"/plates", "scripts/normalise.R="+srv.URL+"/script", "out/viability.csv="+srv.URL+"/out")
	for _, p := range []string{"data/plates.csv", "scripts/normalise.R", "out/viability.csv"} {
		os.Remove(filepath.Join(r.Root, p))
	}
	r.Git(t, "add", "-A")
	r.Git(t, "-c", "user.name=user-b", "-c", "user.email=user-b@example.invalid", "commit", "-q", "-m", "a clean base")
	t.Chdir(r.Root)
	return r, id
}

// rerunNormalise records the person's rerun of normalise with other arguments, writing bytes to out at trace
// time at (so two runs of one call differ), and checks it in; it answers the corpus of the record the check-in
// published for out.
func rerunNormalise(t *testing.T, r *testrepo.Repo, out, bytes string, at int) []string {
	t.Helper()
	plates, script := "plate,col,v\n1,1,5\n", "normalise\n"
	r.Write(t, "data/plates.csv", plates)
	r.Write(t, "scripts/normalise.R", script)
	r.Write(t, out, bytes)
	l := &traceLog{root: r.Root}
	l.add(at, 1, "exec", "q", r.Root, "sh -c 'Rscript scripts/normalise.R data/plates.csv "+out+" --exclude-columns 1,12'")
	l.read(at, 1, "scripts/normalise.R", script)
	l.read(at, 1, "data/plates.csv", plates)
	l.write(at, 1, out, bytes)
	l.save(t)
	capture(t, func() error {
		return cmdCheckIn(context.Background(), []string{out})
	})
	var id string
	for _, s := range checkInJSON(t, out).CheckedIn {
		if s.Path == out {
			id = s.ID
		}
	}
	if id == "" {
		t.Fatalf("%s was not checked in", out)
	}
	c, err := cockpit.Open(context.Background(), cockpit.Start{Dir: r.Root})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	f, err := c.Foton(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return f.Corpus
}

// A rerun after base-on with other arguments is a new version of the step base-on brought the inputs of: the
// check-in signs that step as its based-on, whether the rerun writes the step's output path or another one.
func TestARerunAfterBaseOnWithOtherArgumentsIsBasedOnTheStep(t *testing.T) {
	for _, out := range []string{"out/viability.csv", "out/viability-no-edges.csv"} {
		t.Run(filepath.Base(out), func(t *testing.T) {
			r, id := normaliseStep(t)
			capture(t, func() error { return cmdBaseOn(context.Background(), []string{id}) })
			if corpus := rerunNormalise(t, r, out, "v,97\n", 100); len(corpus) != 1 || corpus[0] != id {
				t.Errorf("the rerun writing %s is based on %v, want the normalise step %s", out, corpus, short(id))
			}
		})
	}
}

// The same run not after a base-on is linked to nothing: with nothing brought, and after a check-out of the
// step (which brings it to use, not to change and rerun; a rerun of the same call would rest on it, this one is
// another call).
func TestTheSameRunNotAfterBaseOnIsBasedOnNothing(t *testing.T) {
	for _, before := range []string{"nothing", "checkout"} {
		t.Run(before, func(t *testing.T) {
			r, id := normaliseStep(t)
			if before == "checkout" {
				capture(t, func() error { return cmdCheckout(context.Background(), []string{id}) })
			}
			if corpus := rerunNormalise(t, r, "out/viability-no-edges.csv", "v,97\n", 100); len(corpus) != 0 {
				t.Errorf("a run after %s is based on %v, want nothing", before, corpus)
			}
		})
	}
}

// A run of the call checked in before the base-on is older than what base-on brought: the rerun after the
// base-on rests on the base-on's step, not on that older local version (the base-on's place in the feed).
func TestARerunAfterBaseOnIsNotBasedOnALocalVersionOlderThanTheBaseOn(t *testing.T) {
	r, id := normaliseStep(t)
	out := "out/viability-no-edges.csv"
	if c := rerunNormalise(t, r, out, "v,90\n", 100); len(c) != 0 {
		t.Fatalf("the first local run is based on %v, want nothing", c)
	}
	capture(t, func() error { return cmdBaseOn(context.Background(), []string{id}) })
	if c := rerunNormalise(t, r, out, "v,97\n", 200); len(c) != 1 || c[0] != id {
		t.Errorf("the rerun after base-on is based on %v, want the base-on's step %s", c, short(id))
	}
}

// After the base-on, a second rerun of the call rests on the first rerun (the newer local version), not again
// on the base-on's step.
func TestASecondRerunAfterBaseOnIsBasedOnTheFirst(t *testing.T) {
	r, id := normaliseStep(t)
	out := "out/viability-no-edges.csv"
	capture(t, func() error { return cmdBaseOn(context.Background(), []string{id}) })
	if first := rerunNormalise(t, r, out, "v,97\n", 100); len(first) != 1 || first[0] != id {
		t.Fatalf("the first rerun is based on %v, want %s", first, short(id))
	}
	var v1 string
	for _, s := range checkInJSON(t, out).CheckedIn {
		if s.Path == out {
			v1 = s.ID
		}
	}
	if c := rerunNormalise(t, r, out, "v,98\n", 200); len(c) != 1 || c[0] != v1 {
		t.Errorf("the second rerun is based on %v, want the first rerun %s", c, short(v1))
	}
}

// The base-on's place in the feed is its own lines', not a later base-on's of another step: after a base-on of
// normalise, a rerun, then a base-on of an unrelated step, a second rerun still rests on the first.
func TestARerunAfterBaseOnIsPlacedByItsOwnBaseOn(t *testing.T) {
	r, id := normaliseStep(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		switch q.URL.Path {
		case "/wells":
			w.Write([]byte("well,v\nA1,3\n"))
		case "/qc":
			w.Write([]byte("qc\n"))
		case "/out":
			w.Write([]byte("ok\n"))
		default:
			http.NotFound(w, q)
		}
	}))
	defer srv.Close()
	r.Write(t, "wells/w.csv", "well,v\nA1,3\n")
	r.Write(t, "scripts/qc.R", "qc\n")
	r.Write(t, "out/qc.txt", "ok\n")
	other := author(t, r, []string{"wells/w.csv", "scripts/qc.R"}, []string{"out/qc.txt"}, "Rscript scripts/qc.R wells/w.csv out/qc.txt",
		"wells/w.csv="+srv.URL+"/wells", "scripts/qc.R="+srv.URL+"/qc", "out/qc.txt="+srv.URL+"/out")
	for _, p := range []string{"wells/w.csv", "scripts/qc.R", "out/qc.txt"} {
		os.Remove(filepath.Join(r.Root, p))
	}
	r.Git(t, "add", "-A")
	r.Git(t, "-c", "user.name=user-b", "-c", "user.email=user-b@example.invalid", "commit", "-q", "-m", "another step")
	out := "out/viability-no-edges.csv"
	capture(t, func() error { return cmdBaseOn(context.Background(), []string{id}) })
	if first := rerunNormalise(t, r, out, "v,97\n", 100); len(first) != 1 || first[0] != id {
		t.Fatalf("the first rerun is based on %v, want %s", first, short(id))
	}
	var v1 string
	for _, s := range checkInJSON(t, out).CheckedIn {
		if s.Path == out {
			v1 = s.ID
		}
	}
	capture(t, func() error { return cmdBaseOn(context.Background(), []string{other}) })
	if c := rerunNormalise(t, r, out, "v,98\n", 200); len(c) != 1 || c[0] != v1 {
		t.Errorf("the second rerun is based on %v, want the first rerun %s", c, short(v1))
	}
}
