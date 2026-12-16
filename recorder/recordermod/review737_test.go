package recordermod

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
)

func TestKR737_RemovingTheBaseOnDropsItsMark(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	r.Write(t, "data/in.csv", "in\n")
	r.Write(t, "models/x.mod", "x\n")
	h := func(p string) string { s, _ := fileHash(filepath.Join(r.Root, p)); return s }
	if err := writeManifest(r.Root, []entry{
		{Path: "data/in.csv", Version: "sha256:eda", Hash: h("data/in.csv"), By: []string{"sha256:baseon", "sha256:other"}, Base: "sha256:baseon"},
		{Path: "models/x.mod", Version: "sha256:baseon", Hash: h("models/x.mod"), By: []string{"sha256:baseon"}, Base: "sha256:baseon"},
	}); err != nil {
		t.Fatal(err)
	}
	c, err := cockpit.Open(context.Background(), cockpit.Start{Dir: r.Root})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err := remove(context.Background(), c, []string{"sha256:baseon"}); err != nil {
		t.Fatal(err)
	}
	es, _ := readManifest(r.Root)
	if len(es) != 1 || es[0].Path != "data/in.csv" || es[0].Base != "" {
		t.Fatalf("want data/in.csv kept without the base mark: %+v", es)
	}
	if f, ok := BaseOf(r.Root, []string{"data/in.csv"}); ok {
		t.Fatalf("after --remove of the base-on: %q", f)
	}
}

func TestKR737_APlainCheckoutWritesNoBaseMark(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		switch q.URL.Path {
		case "/in":
			w.Write([]byte("in\n"))
		case "/script":
			w.Write([]byte("theirs\n"))
		case "/out":
			w.Write([]byte("out\n"))
		default:
			http.NotFound(w, q)
		}
	}))
	defer srv.Close()
	r.Write(t, "data/in.csv", "in\n")
	r.Write(t, "R/eda.R", "theirs\n")
	r.Write(t, "fig/out.txt", "out\n")
	id := author(t, r, []string{"data/in.csv", "R/eda.R"}, []string{"fig/out.txt"}, "Rscript R/eda.R",
		"data/in.csv="+srv.URL+"/in", "R/eda.R="+srv.URL+"/script", "fig/out.txt="+srv.URL+"/out")
	for _, p := range []string{"data/in.csv", "R/eda.R", "fig/out.txt"} {
		os.Remove(filepath.Join(r.Root, p))
	}
	r.Git(t, "add", "-A")
	r.Git(t, "-c", "user.name=user-b", "-c", "user.email=user-b@example.invalid", "commit", "-q", "-m", "a clean base")
	t.Chdir(r.Root)
	out := capture(t, func() error { return cmdCheckout(context.Background(), []string{id}) })
	es, err := readManifest(r.Root)
	if err != nil || len(es) == 0 {
		t.Fatalf("checkout wrote no lines: %v %s", err, out)
	}
	for _, e := range es {
		if e.Base != "" {
			t.Errorf("a plain check-out marked %s with base %s", e.Path, e.Base)
		}
	}
}

func TestKR737_TheDoctorCommandShowsTheBackendsRows(t *testing.T) {
	proj := t.TempDir()
	if err := os.MkdirAll(filepath.Join(proj, ".kton"), 0o755); err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(proj, "models")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	var gotRoot string
	SetDoctorChecks(func(_ context.Context, root string) []DoctorCheck {
		gotRoot = root
		return []DoctorCheck{{Area: "improve", Item: "server", Verdict: "works", Reason: "reachable"}}
	})
	t.Cleanup(func() { SetDoctorChecks(nil) })
	t.Chdir(sub)
	out := capture(t, func() error { return cmdDoctor(context.Background(), []string{"--json"}) })
	var r doctorReport
	if err := json.Unmarshal([]byte(out), &r); err != nil {
		t.Fatalf("doctor --json: %v\n%s", err, out)
	}
	if len(r.Checks) == 0 || r.Checks[len(r.Checks)-1].Area != "improve" {
		t.Fatalf("the backend row is not in doctor output: %s", out)
	}
	want, _ := filepath.EvalSymlinks(proj)
	got, _ := filepath.EvalSymlinks(gotRoot)
	if got != want {
		t.Fatalf("the hook got %q, want the project root %q", gotRoot, proj)
	}
}
