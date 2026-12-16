package recordermod

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
)

// twoSteps are two published steps whose files are not here (fetched by locator): A writes fig/out.txt "a"
// and fig/a.txt, B writes fig/out.txt "b" and fig/b.txt. The folder is committed clean.
func twoSteps(t *testing.T) (*testrepo.Repo, string, string) {
	t.Helper()
	r := testrepo.New(t)
	r.Use(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		body := map[string]string{"/a/out": "a\n", "/a/own": "only a\n", "/b/out": "b\n", "/b/own": "only b\n"}[q.URL.Path]
		if body == "" {
			http.NotFound(w, q)
			return
		}
		w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	r.Write(t, "fig/out.txt", "a\n")
	r.Write(t, "fig/a.txt", "only a\n")
	a := author(t, r, nil, []string{"fig/out.txt", "fig/a.txt"}, "sh a.sh", "fig/out.txt="+srv.URL+"/a/out", "fig/a.txt="+srv.URL+"/a/own")
	os.Remove(filepath.Join(r.Root, "fig/a.txt"))
	r.Write(t, "fig/out.txt", "b\n")
	r.Write(t, "fig/b.txt", "only b\n")
	b := author(t, r, nil, []string{"fig/out.txt", "fig/b.txt"}, "sh b.sh", "fig/out.txt="+srv.URL+"/b/out", "fig/b.txt="+srv.URL+"/b/own")
	for _, p := range []string{"fig/out.txt", "fig/b.txt"} {
		os.Remove(filepath.Join(r.Root, p))
	}
	r.Git(t, "add", "-A")
	r.Git(t, "-c", "user.name=user-b", "-c", "user.email=user-b@example.invalid", "commit", "-q", "-m", "clean")
	t.Chdir(r.Root)
	return r, a, b
}

func commits(t *testing.T, r *testrepo.Repo) int {
	t.Helper()
	return len(strings.Split(strings.TrimSpace(r.Git(t, "log", "--format=%H")), "\n"))
}

// T24: two steps in one act. Their clash with each other is said before anything is written; --dry-run --json
// says whose each file becomes; with a choice, each step is its own commit, the later one's file wins.
func TestCheckoutSeveralStepsInOneAct(t *testing.T) {
	r, a, b := twoSteps(t)
	ctx := context.Background()
	n := commits(t, r)
	err := cmdCheckout(ctx, []string{a, b})
	if err == nil || !strings.Contains(err.Error(), "fig/out.txt") || !strings.Contains(err.Error(), "earlier in this act") {
		t.Fatalf("checkout A B with a clash between them: %v; want a refusal naming fig/out.txt", err)
	}
	if _, err := os.Stat(filepath.Join(r.Root, "fig/a.txt")); err == nil || commits(t, r) != n {
		t.Fatalf("a refused act wrote something")
	}
	out := capture(t, func() error { return cmdCheckout(ctx, []string{a, b, "--dry-run", "--json"}) })
	var ans manyAnswer
	if err := json.Unmarshal([]byte(out), &ans); err != nil {
		t.Fatalf("dry run --json: %v: %s", err, out)
	}
	if len(ans.Steps) != 2 || ans.Steps[0].ID != a || ans.Steps[1].ID != b {
		t.Errorf("dry run steps %+v, want A then B", ans.Steps)
	}
	got := map[string]string{}
	for _, f := range ans.Files {
		got[f.Item+" "+f.Path] = f.Action
		if f.By == "" {
			t.Errorf("%s: whose it becomes is not said", f.Path)
		}
	}
	if got[a+" fig/out.txt"] != "new" || got[b+" fig/out.txt"] != "undecided" || got[b+" fig/b.txt"] != "new" {
		t.Errorf("dry run actions %v", got)
	}
	if len(ans.Undecided) != 1 || ans.Undecided[0] != "fig/out.txt" {
		t.Errorf("undecided %v", ans.Undecided)
	}
	if _, err := os.Stat(filepath.Join(r.Root, "fig/a.txt")); err == nil || commits(t, r) != n {
		t.Fatalf("a dry run wrote something")
	}
	capture(t, func() error { return cmdCheckout(ctx, []string{a, b, "--take", "fig/out.txt"}) })
	if commits(t, r) != n+2 {
		t.Errorf("%d commits, want one per step", commits(t, r)-n)
	}
	for p, want := range map[string]string{"fig/out.txt": "b\n", "fig/a.txt": "only a\n", "fig/b.txt": "only b\n"} {
		if got, err := os.ReadFile(filepath.Join(r.Root, p)); err != nil || string(got) != want {
			t.Errorf("%s = %q, %v; want %q", p, got, err, want)
		}
	}
	// --json without --dry-run would mix with what the check-out prints
	if err := cmdCheckout(ctx, []string{a, b, "--json"}); err == nil {
		t.Errorf("checkout A B --json without --dry-run: no error")
	}
}

// T25: the brought step is published again here, by hand, signed by this checkout's key, with my step as its
// based-on; the manifest says the files are here as that record. A step with a based-on is refused.
func TestCheckoutAsVersionOfMine(t *testing.T) {
	r, a, _ := twoSteps(t)
	ctx := context.Background()
	r.Write(t, "R/mine.R", "mine\n")
	r.Write(t, "fig/mine.txt", "mine\n")
	mine := author(t, r, []string{"R/mine.R"}, []string{"fig/mine.txt"}, "sh R/mine.R")
	r.Git(t, "add", "-A")
	r.Git(t, "-c", "user.name=user-b", "-c", "user.email=user-b@example.invalid", "commit", "-q", "-m", "mine")
	capture(t, func() error { return cmdCheckout(ctx, []string{a, "--as-version-of", mine}) })
	es, err := readManifest(r.Root)
	if err != nil {
		t.Fatal(err)
	}
	var rec string
	for _, e := range es {
		if e.Path == "fig/a.txt" {
			rec = e.Version
		}
	}
	if rec == "" || rec == a {
		t.Fatalf("the manifest says fig/a.txt is here as %q, want the new record (not %s)", rec, short(a))
	}
	c, err := cockpit.Open(ctx, cockpit.Start{Dir: r.Root})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	f, err := c.Foton(ctx, rec)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Corpus) != 1 || f.Corpus[0] != mine || f.Cmd != "sh a.sh" || f.SignerKeyID == "" {
		t.Errorf("the new record: corpus %v cmd %q signer %q; want based on %s, sh a.sh, signed here", f.Corpus, f.Cmd, f.SignerKeyID, short(mine))
	}
	// that record has a based-on now: as a version of anything else it is refused, and so is the step itself
	if err := cmdCheckout(ctx, []string{rec, "--as-version-of", a}); err == nil || !strings.Contains(err.Error(), "based on") {
		t.Errorf("--as-version-of for a step with a based-on: %v", err)
	}
	if err := cmdCheckout(ctx, []string{mine, "--as-version-of", mine}); err == nil {
		t.Errorf("--as-version-of the step itself: no error")
	}
	if err := cmdCheckout(ctx, []string{a, rec, "--as-version-of", mine}); err == nil {
		t.Errorf("--as-version-of with two steps: no error")
	}
}

// One act, all or nothing: two steps whose files clash and nobody chose are refused by the one fetch
// (fetch.clash, said as the recorder's clash), and nothing of the first step is written, committed or in the
// manifest. bring is called without preflight, which would refuse the clash first.
func TestBringIsAllOrNothingAcrossSteps(t *testing.T) {
	r, a, b := twoSteps(t)
	ctx := context.Background()
	n := commits(t, r)
	c, err := cockpit.Open(ctx, cockpit.Start{Dir: r.Root})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	var plans []*plan
	for _, id := range []string{a, b} {
		p, err := makePlanOf(ctx, c, id, false, true)
		if err != nil {
			t.Fatal(err)
		}
		plans = append(plans, p)
	}
	err = bring(ctx, c, r.Root, plans, []*opts{{}, {}}, "checkout")
	if err == nil || !strings.Contains(err.Error(), "differs between the steps") || !strings.Contains(err.Error(), "fig/out.txt") || !strings.Contains(err.Error(), "--take") {
		t.Fatalf("bring A B with an undecided clash: %v; want the recorder's clash naming fig/out.txt", err)
	}
	for _, p := range []string{"fig/out.txt", "fig/a.txt", "fig/b.txt"} {
		if _, err := os.Stat(filepath.Join(r.Root, p)); err == nil {
			t.Errorf("a refused act wrote %s", p)
		}
	}
	if es, err := readManifest(r.Root); err != nil || len(es) != 0 {
		t.Errorf("a refused act left manifest entries %+v (%v)", es, err)
	}
	if commits(t, r) != n {
		t.Errorf("a refused act committed")
	}
	// B taking the path decides it: one fetch, B's bytes there, A's own file brought, a commit per step
	if err := bring(ctx, c, r.Root, plans, []*opts{{}, {take: []string{"fig/out.txt"}}}, "checkout"); err != nil {
		t.Fatalf("bring A B, B taking fig/out.txt: %v", err)
	}
	for p, want := range map[string]string{"fig/out.txt": "b\n", "fig/a.txt": "only a\n", "fig/b.txt": "only b\n"} {
		if got, err := os.ReadFile(filepath.Join(r.Root, p)); err != nil || string(got) != want {
			t.Errorf("%s = %q, %v; want %q", p, got, err, want)
		}
	}
	es, err := readManifest(r.Root)
	if err != nil {
		t.Fatal(err)
	}
	ver := map[string]string{}
	for _, e := range es {
		ver[e.Path] = e.Version
	}
	if ver["fig/a.txt"] != a || ver["fig/out.txt"] != b || ver["fig/b.txt"] != b {
		t.Errorf("manifest versions %v", ver)
	}
	if commits(t, r) != n+2 {
		t.Errorf("%d commits, want one per step", commits(t, r)-n)
	}
}
