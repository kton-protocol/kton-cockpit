package cockpit

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit/backend"
	"github.com/kton-protocol/kton-cockpit/cockpit/source"
	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
	"github.com/kton-protocol/kton-cockpit/internal/binaries"
)

const fetchMid = "id,mid\n1,63\n"

// publishTwoForFetch publishes two steps on the git backend, the second reading what the first wrote
// (data/mid.csv), and points their permalinks at the fixture's bare remote, offline, as publishForFetch.
func publishTwoForFetch(t *testing.T) (*testrepo.Repo, *Cockpit, *PublishResult, *PublishResult) {
	t.Helper()
	r := testrepo.New(t)
	r.Use(t)
	r.Write(t, "data/in.csv", fetchIn)
	r.Write(t, "data/mid.csv", fetchMid)
	r.Write(t, "data/out.csv", fetchOut)
	c := New(Start{})
	ctx := context.Background()
	first, err := c.Publish(ctx, PublishRequest{Inputs: []string{"data/in.csv"}, Outputs: []string{"data/mid.csv"}, Cmd: "first data/in.csv > data/mid.csv"})
	if err != nil {
		t.Fatal(err)
	}
	second, err := c.Publish(ctx, PublishRequest{Inputs: []string{"data/mid.csv"}, Outputs: []string{"data/out.csv"}, Cmd: "second data/mid.csv > data/out.csv"})
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "url."+r.Origin+".insteadOf")
	t.Setenv("GIT_CONFIG_VALUE_0", "https://github.com/"+testrepo.Owner+"/"+testrepo.Name+".git")
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	return r, c, first, second
}

// Several steps in one act, fetched elsewhere from the git backend: each file is at its record path with the
// record's bytes, and the file both name (the first's output, the second's input) is fetched once and listed
// under each with its own role. In the checkout, what is missing is written and what holds the bytes is left.
func TestFetchFotons_SeveralStepsInOneActAtTheirPathsTheBytesAreTheRecords(t *testing.T) {
	r, c, first, second := publishTwoForFetch(t)
	ctx := context.Background()
	dir := t.TempDir()
	got, err := c.FetchFotons(ctx, FetchFotonsRequest{Dir: dir, Fotons: []FetchFotonRequest{{ID: first.FotonID}, {ID: second.FotonID}}})
	if err != nil {
		t.Fatal(err)
	}
	for p, want := range map[string]string{"data/in.csv": fetchIn, "data/mid.csv": fetchMid, "data/out.csv": fetchOut} {
		if fileText(t, filepath.Join(dir, p)) != want {
			t.Errorf("%s under dir is not the record's bytes", p)
		}
	}
	if len(got.Fotons) != 2 || got.Fotons[0].ID != first.FotonID || got.Fotons[1].ID != second.FotonID {
		t.Fatalf("per foton, in the request's order: %+v", got.Fotons)
	}
	roles := map[string]string{}
	for i, f := range got.Fotons {
		if len(f.Files) != 2 {
			t.Errorf("foton %d: %+v", i, f.Files)
		}
		for _, x := range f.Files {
			// the checkout holds the bytes, and the locator relative to it comes first (SPEC §5.2)
			if x.Action != "written" || x.From != backend.FileURL(filepath.Join(r.Root, filepath.FromSlash(x.Path))) ||
				x.To != filepath.Join(dir, filepath.FromSlash(x.Path)) {
				t.Errorf("foton %d: %+v", i, x)
			}
			roles[f.ID[:12]+" "+x.Path] = x.Role
		}
	}
	if roles[first.FotonID[:12]+" data/mid.csv"] != RoleOut || roles[second.FotonID[:12]+" data/mid.csv"] != RoleIn {
		t.Errorf("the shared file's role per foton: %v", roles)
	}
	if left, _ := filepath.Glob(filepath.Join(dir, "data", ".kton-fetch-*")); len(left) > 0 {
		t.Errorf("temporary files left: %v", left)
	}

	for _, p := range []string{"data/mid.csv", "data/out.csv"} {
		if err := os.Remove(filepath.Join(r.Root, p)); err != nil {
			t.Fatal(err)
		}
	}
	got, err = c.FetchFotons(ctx, FetchFotonsRequest{Fotons: []FetchFotonRequest{{ID: second.FotonID}, {ID: first.FotonID}}})
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range got.Fotons {
		for _, x := range f.Files {
			want := map[string]string{"data/in.csv": "unchanged", "data/mid.csv": "written", "data/out.csv": "written"}[x.Path]
			if x.Action != want || x.To != x.Path {
				t.Errorf("in the checkout: %+v, want %s", x, want)
			}
			// gone from the checkout, so its relative locator yields nothing and the git backend gives the bytes
			if want == "written" && !commitPinned.MatchString(x.From) {
				t.Errorf("in the checkout: %s came from %s, not from the commit", x.Path, x.From)
			}
		}
	}
	if fileText(t, filepath.Join(r.Root, "data/mid.csv")) != fetchMid || fileText(t, filepath.Join(r.Root, "data/out.csv")) != fetchOut {
		t.Error("in the checkout: not the records' bytes")
	}
}

// fetchServer serves fixed bytes by path; any other path is not found (a missing blob).
func fetchServer(t *testing.T, files map[string]string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		if b, ok := files[q.URL.Path]; ok {
			w.Write([]byte(b))
			return
		}
		http.NotFound(w, q)
	}))
	t.Cleanup(srv.Close)
	return srv
}

// authorLocated signs a record of in -> out whose files are located at the given URLs (path=URL each).
func authorLocated(t *testing.T, r *testrepo.Repo, in, out, cmd string, located ...string) string {
	t.Helper()
	cfg := r.Config(t)
	a, err := binaries.New(cfg).Author(context.Background(), binaries.AuthorInput{Inputs: []string{in}, Outputs: []string{out},
		Cmd: cmd, SignKey: cfg.PlanktonKey, Located: located})
	if err != nil {
		t.Fatal(err)
	}
	return a.ID
}

// One step's blob that is tampered with (other bytes than the record's hash) or missing (no locator yields it)
// refuses the whole act as fetch.unverified, naming the file and its step: nothing of any step is placed.
func TestFetchFotons_ATamperedOrMissingBlobRefusesTheWholeAct(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	r.Write(t, "data/in.csv", fetchIn)
	r.Write(t, "data/mid.csv", fetchMid)
	r.Write(t, "data/out.csv", fetchOut)
	srv := fetchServer(t, map[string]string{"/in": fetchIn, "/mid": fetchMid, "/tampered": "id,result\n1,85\n"})
	good := authorLocated(t, r, "data/in.csv", "data/mid.csv", "first", "data/in.csv="+srv.URL+"/in", "data/mid.csv="+srv.URL+"/mid")
	tampered := authorLocated(t, r, "data/mid.csv", "data/out.csv", "second tampered", "data/mid.csv="+srv.URL+"/mid", "data/out.csv="+srv.URL+"/tampered")
	missing := authorLocated(t, r, "data/mid.csv", "data/out.csv", "second missing", "data/mid.csv="+srv.URL+"/mid", "data/out.csv="+srv.URL+"/gone")
	c := New(Start{})
	ctx := context.Background()
	for _, tc := range []struct{ name, id, says string }{
		{"tampered", tampered, "the bytes do not match the recorded hash"},
		{"missing", missing, "HTTP 404"},
	} {
		dir := t.TempDir()
		_, err := c.FetchFotons(ctx, FetchFotonsRequest{Dir: dir, Fotons: []FetchFotonRequest{{ID: good}, {ID: tc.id}}})
		if refusalCode(err) != "fetch.unverified" || !strings.Contains(err.Error(), "data/out.csv (out of "+tc.id+")") || !strings.Contains(err.Error(), tc.says) {
			t.Errorf("%s: want fetch.unverified naming data/out.csv of %s and %q, got %v", tc.name, tc.id, tc.says, err)
		}
		if got := listed(t, dir); len(got) != 0 {
			t.Errorf("%s: a refused act placed %v", tc.name, got)
		}
	}
	dir := t.TempDir()
	if _, err := c.FetchFotons(ctx, FetchFotonsRequest{Dir: dir, Fotons: []FetchFotonRequest{{ID: good}}}); err != nil {
		t.Fatalf("the good step alone: %v", err)
	}
	if fileText(t, filepath.Join(dir, "data/mid.csv")) != fetchMid {
		t.Error("the good step alone: not its bytes")
	}
}

// Two steps that name one path with different bytes are a clash: refused before anything is fetched,
// naming the path and both steps; leaving the path out of one step's paths chooses the other's bytes.
func TestFetchFotons_AClashBetweenStepsIsRefusedAndPathsChoose(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	r.Write(t, "data/in.csv", fetchIn)
	r.Write(t, "data/mid.csv", fetchMid)
	r.Write(t, "data/out.csv", fetchOut)
	const midV2 = "id,mid\n1,64\n"
	srv := fetchServer(t, map[string]string{"/in": fetchIn, "/mid": fetchMid, "/mid2": midV2, "/out": fetchOut})
	v1 := authorLocated(t, r, "data/mid.csv", "data/out.csv", "second", "data/mid.csv="+srv.URL+"/mid", "data/out.csv="+srv.URL+"/out")
	r.Write(t, "data/mid.csv", midV2)
	v2 := authorLocated(t, r, "data/in.csv", "data/mid.csv", "first v2", "data/in.csv="+srv.URL+"/in", "data/mid.csv="+srv.URL+"/mid2")
	c := New(Start{})
	ctx := context.Background()
	dir := t.TempDir()
	_, err := c.FetchFotons(ctx, FetchFotonsRequest{Dir: dir, Fotons: []FetchFotonRequest{{ID: v2}, {ID: v1}}})
	if refusalCode(err) != "fetch.clash" || !strings.Contains(err.Error(), "data/mid.csv") || !strings.Contains(err.Error(), v1) || !strings.Contains(err.Error(), v2) {
		t.Fatalf("want fetch.clash naming data/mid.csv and both steps, got %v", err)
	}
	if got := listed(t, dir); len(got) != 0 {
		t.Errorf("a clash placed %v", got)
	}
	got, err := c.FetchFotons(ctx, FetchFotonsRequest{Dir: dir, Fotons: []FetchFotonRequest{{ID: v2}, {ID: v1, Paths: []string{"data/out.csv"}}}})
	if err != nil {
		t.Fatalf("the clash chosen by paths: %v", err)
	}
	if fileText(t, filepath.Join(dir, "data/mid.csv")) != midV2 || fileText(t, filepath.Join(dir, "data/out.csv")) != fetchOut {
		t.Error("the clash chosen by paths: not v2's mid and v1's out")
	}
	if len(got.Fotons[1].Files) != 1 || got.Fotons[1].Files[0].Path != "data/out.csv" {
		t.Errorf("the second step's files: %+v", got.Fotons[1].Files)
	}
}

// What is not one act is an argument: no foton, the same foton twice, a foton's own dir or base.
func TestFetchFotons_RefusesWhatIsNotOneAct(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	c := New(Start{})
	ctx := context.Background()
	id := "sha256:" + strings.Repeat("1", 64)
	for name, req := range map[string]FetchFotonsRequest{
		"none":  {},
		"twice": {Fotons: []FetchFotonRequest{{ID: id}, {ID: id}}},
		"dir":   {Fotons: []FetchFotonRequest{{ID: id, Dir: t.TempDir()}}},
		"base":  {Fotons: []FetchFotonRequest{{ID: id, Base: "data"}}},
	} {
		if _, err := c.FetchFotons(ctx, req); refusalCode(err) != "argument" {
			t.Errorf("%s: want argument, got %v", name, err)
		}
	}
	if _, err := c.FetchFotons(ctx, FetchFotonsRequest{Fotons: []FetchFotonRequest{{ID: id}}}); refusalCode(err) != "foton.unknown" {
		t.Errorf("an unknown foton: %v", err)
	}
}

// A step no key of the trust tiers verified refuses the act before anything of any step is fetched, as
// FetchFoton refuses it alone (trust.untrusted, with the trust command).
func TestFetchFotons_AnUntrustedStepRefusesTheWholeActFirst(t *testing.T) {
	theirs := testrepo.New(t)
	theirs.Write(t, "data/in.csv", fetchIn)
	theirs.Write(t, "data/mid.csv", fetchMid)
	srv := fetchServer(t, map[string]string{"/in": fetchIn, "/mid": fetchMid})
	their := authorLocated(t, theirs, "data/in.csv", "data/mid.csv", "theirs", "data/in.csv="+srv.URL+"/in", "data/mid.csv="+srv.URL+"/mid")

	ours := testrepo.New(t)
	raw := testrepo.DefaultConfig()
	raw.Federation.Sources = []source.Spec{dirSource(t, "theirs", theirs.Root)}
	ours.WriteConfig(t, raw)
	ours.Use(t)
	ours.Write(t, "data/in.csv", fetchIn)
	own := authorLocated(t, ours, "data/in.csv", "data/in.csv", "ours", "data/in.csv="+srv.URL+"/in")
	c := New(Start{})
	dir := t.TempDir()
	_, err := c.FetchFotons(context.Background(), FetchFotonsRequest{Dir: dir, Fotons: []FetchFotonRequest{{ID: own}, {ID: their}}})
	if refusalCode(err) != "trust.untrusted" || !strings.Contains(err.Error(), "cockpit trust add <tier> theirs") {
		t.Fatalf("want trust.untrusted with the trust command, got %v", err)
	}
	if got := listed(t, dir); len(got) != 0 {
		t.Errorf("a refused act placed %v", got)
	}
}
