package cockpit

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"kton.dev/plankton/core"

	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
	"github.com/kton-protocol/kton-cockpit/internal/binaries"
)

const (
	fetchIn   = "id,value\n1,42\n"
	fetchCode = "print('deterministic')\n"
	fetchOut  = "id,result\n1,84\n"
)

var fetchBasis = "sha256:" + strings.Repeat("ab", 32)

// publishForFetch publishes one foton with a corpus, and points the fetch of its permalinks at the
// fixture's bare remote, offline: GitHub's https URL is rewritten to it (url.<x>.insteadOf), and the
// backend's clone cache is the test's own.
func publishForFetch(t *testing.T) (*testrepo.Repo, *Cockpit, *PublishResult) {
	t.Helper()
	r := testrepo.New(t)
	r.Use(t)
	r.Write(t, "data/in.csv", fetchIn)
	r.Write(t, "data/analyse.py", fetchCode)
	r.Write(t, "data/out.csv", fetchOut)
	c := New(Start{})
	pub, err := c.Publish(context.Background(), PublishRequest{
		Inputs:  []string{"data/in.csv", "data/analyse.py"},
		Outputs: []string{"data/out.csv"},
		Cmd:     "python data/analyse.py data/in.csv > data/out.csv",
		Corpus:  []string{fetchBasis},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "url."+r.Origin+".insteadOf")
	t.Setenv("GIT_CONFIG_VALUE_0", "https://github.com/"+testrepo.Owner+"/"+testrepo.Name+".git")
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	return r, c, pub
}

// commitPinned is the GitHub permalink a publish signs beside its record: pinned to a commit.
var commitPinned = regexp.MustCompile(`^https://raw\.githubusercontent\.com/` + testrepo.Owner + `/` + testrepo.Name + `/[0-9a-f]{40}/`)

func refusalCode(err error) string {
	var r *Refusal
	if errors.As(err, &r) {
		return r.Code
	}
	return ""
}

func readFile(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// The detail a recorder checks a step out from: id, command, every file with its role, hash and
// commit-pinned locators, and the corpus the publish named (SPEC §12.3).
func TestFoton_FilesRolesLocatorsCommandAndCorpus(t *testing.T) {
	_, c, pub := publishForFetch(t)
	f, err := c.Foton(context.Background(), pub.FotonID)
	if err != nil {
		t.Fatal(err)
	}
	if f.ID != pub.FotonID || f.Cmd != "python data/analyse.py data/in.csv > data/out.csv" || f.SignerKeyID == "" {
		t.Fatalf("id, command, signer: %+v", f)
	}
	want := map[string]string{"data/in.csv": RoleIn, "data/analyse.py": RoleIn, "data/out.csv": RoleOut, f.CorpusFile: RoleIn}
	if len(f.Files) != len(want) {
		t.Fatalf("files: %+v", f.Files)
	}
	for _, file := range f.Files {
		if want[file.Path] != file.Role {
			t.Errorf("%s has role %q", file.Path, file.Role)
		}
		if len(file.Locators) != 1 || !commitPinned.MatchString(file.Locators[0]) || !strings.HasSuffix(file.Locators[0], "/"+file.Path) {
			t.Errorf("%s: not one commit-pinned locator of its path: %v", file.Path, file.Locators)
		}
	}
	for _, file := range f.Files {
		if file.Path == "data/out.csv" && file.Hash != pub.OutputHashes["data/out.csv"] {
			t.Errorf("the output's hash: %s, published %s", file.Hash, pub.OutputHashes["data/out.csv"])
		}
	}
	if !strings.HasPrefix(f.CorpusFile, "corpus/") || !slices.Equal(f.Corpus, []string{fetchBasis}) || f.CorpusProblem != "" {
		t.Errorf("corpus: %q %v %q", f.CorpusFile, f.Corpus, f.CorpusProblem)
	}
	if _, err := c.Foton(context.Background(), "sha256:"+strings.Repeat("0", 64)); refusalCode(err) != "foton.unknown" {
		t.Errorf("an unknown id: %v", err)
	}
}

// Fetched into a directory, every file is the record's bytes; fetched at its paths in the checkout, a
// file that is missing is written and one that already holds the bytes is left as it is.
func TestFetchFoton_IntoADirAndAtItsPathsTheBytesAreTheRecords(t *testing.T) {
	r, c, pub := publishForFetch(t)
	ctx := context.Background()
	dir := t.TempDir()
	got, err := c.FetchFoton(ctx, FetchFotonRequest{ID: pub.FotonID, Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Files) != 4 {
		t.Fatalf("files: %+v", got.Files)
	}
	for p, want := range map[string]string{"data/in.csv": fetchIn, "data/analyse.py": fetchCode, "data/out.csv": fetchOut} {
		if readFile(t, filepath.Join(dir, p)) != want {
			t.Errorf("%s under dir is not the record's bytes", p)
		}
	}
	for _, f := range got.Files {
		if f.Action != "written" || f.From == "" || f.To != filepath.Join(dir, filepath.FromSlash(f.Path)) {
			t.Errorf("into a dir: %+v", f)
		}
	}

	for _, p := range []string{"data/in.csv", "data/out.csv"} {
		if err := os.Remove(filepath.Join(r.Root, p)); err != nil {
			t.Fatal(err)
		}
	}
	got, err = c.FetchFoton(ctx, FetchFotonRequest{ID: pub.FotonID})
	if err != nil {
		t.Fatal(err)
	}
	if readFile(t, filepath.Join(r.Root, "data/in.csv")) != fetchIn || readFile(t, filepath.Join(r.Root, "data/out.csv")) != fetchOut {
		t.Error("at its paths: not the record's bytes")
	}
	for _, f := range got.Files {
		want := "unchanged"
		if f.Path == "data/in.csv" || f.Path == "data/out.csv" {
			want = "written"
		}
		if f.Action != want || f.To != f.Path {
			t.Errorf("at its paths: %+v, want %s", f, want)
		}
	}
	if left, _ := filepath.Glob(filepath.Join(r.Root, "data", ".kton-fetch-*")); len(left) > 0 {
		t.Errorf("temporary files left: %v", left)
	}
}

// A different file at a path is never replaced unasked, and the refusal writes nothing at all; named
// in replace, it is replaced.
func TestFetchFoton_ADifferentFileIsReplacedOnlyWhenNamed(t *testing.T) {
	r, c, pub := publishForFetch(t)
	ctx := context.Background()
	if err := os.Remove(filepath.Join(r.Root, "data/in.csv")); err != nil {
		t.Fatal(err)
	}
	r.Write(t, "data/out.csv", "mine\n")
	_, err := c.FetchFoton(ctx, FetchFotonRequest{ID: pub.FotonID})
	if refusalCode(err) != "fetch.exists" || !strings.Contains(err.Error(), "data/out.csv") {
		t.Fatalf("want fetch.exists naming data/out.csv, got %v", err)
	}
	if readFile(t, filepath.Join(r.Root, "data/out.csv")) != "mine\n" {
		t.Error("the different file was replaced unasked")
	}
	if _, serr := os.Stat(filepath.Join(r.Root, "data/in.csv")); serr == nil {
		t.Error("a refused fetch wrote another file")
	}
	got, err := c.FetchFoton(ctx, FetchFotonRequest{ID: pub.FotonID, Replace: []string{"data/out.csv"}})
	if err != nil {
		t.Fatal(err)
	}
	if readFile(t, filepath.Join(r.Root, "data/out.csv")) != fetchOut || readFile(t, filepath.Join(r.Root, "data/in.csv")) != fetchIn {
		t.Error("named in replace, the record's bytes are not there")
	}
	for _, f := range got.Files {
		if f.Path == "data/out.csv" && f.Action != "replaced" {
			t.Errorf("out: %+v", f)
		}
	}
}

// Roles and paths choose the files; a role or path that is not the record's is refused.
func TestFetchFoton_RolesAndPathsChooseTheFiles(t *testing.T) {
	_, c, pub := publishForFetch(t)
	ctx := context.Background()
	paths := func(req FetchFotonRequest) []string {
		t.Helper()
		req.ID, req.Dir = pub.FotonID, t.TempDir()
		got, err := c.FetchFoton(ctx, req)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, f := range got.Files {
			out = append(out, f.Path)
			if _, err := os.Stat(f.To); err != nil {
				t.Error(err)
			}
		}
		entries, _ := os.ReadDir(filepath.Join(req.Dir, "data"))
		if n := len(entries); n != len(slices.DeleteFunc(slices.Clone(out), func(p string) bool { return !strings.HasPrefix(p, "data/") })) {
			t.Errorf("%d files under data/, the answer names %v", n, out)
		}
		return out
	}
	if got := paths(FetchFotonRequest{Roles: []string{RoleOut}}); !slices.Equal(got, []string{"data/out.csv"}) {
		t.Errorf("role out: %v", got)
	}
	if got := paths(FetchFotonRequest{Paths: []string{"data/in.csv"}}); !slices.Equal(got, []string{"data/in.csv"}) {
		t.Errorf("one path: %v", got)
	}
	if got := paths(FetchFotonRequest{Roles: []string{RoleIn}}); len(got) != 3 || slices.Contains(got, "data/out.csv") {
		t.Errorf("role in: %v", got)
	}
	for _, req := range []FetchFotonRequest{{Roles: []string{"both"}}, {Paths: []string{"data/none.csv"}},
		{Roles: []string{RoleOut}, Paths: []string{"data/in.csv"}}, {Replace: []string{"data/none.csv"}}} {
		req.ID, req.Dir = pub.FotonID, t.TempDir()
		if _, err := c.FetchFoton(ctx, req); refusalCode(err) != "argument" {
			t.Errorf("%+v: want argument, got %v", req, err)
		}
	}
}

// A locator whose bytes are not the record's is passed over for the next; a file no locator yields
// refuses the whole fetch, naming the file, and nothing is written.
func TestFetchFoton_WrongBytesFallToTheNextLocatorAndNoneLeftWritesNothing(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	r.Write(t, "data/in.csv", fetchIn)
	r.Write(t, "data/out.csv", fetchOut)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		switch q.URL.Path {
		case "/a-wrong":
			w.Write([]byte("not the bytes\n"))
		case "/b-in":
			w.Write([]byte(fetchIn))
		case "/c-out":
			w.Write([]byte(fetchOut))
		default:
			http.NotFound(w, q)
		}
	}))
	defer srv.Close()
	author := func(located ...string) string {
		t.Helper()
		cfg := r.Config(t)
		a, err := binaries.New(cfg).Author(context.Background(), binaries.AuthorInput{Inputs: []string{"data/in.csv"},
			Outputs: []string{"data/out.csv"}, Cmd: "double data/in.csv > data/out.csv " + located[len(located)-1],
			SignKey: cfg.PlanktonKey, Located: located})
		if err != nil {
			t.Fatal(err)
		}
		return a.ID
	}
	c := New(Start{})
	ctx := context.Background()

	good := author("data/in.csv="+srv.URL+"/b-in", "data/out.csv="+srv.URL+"/a-wrong", "data/out.csv="+srv.URL+"/c-out")
	dir := t.TempDir()
	got, err := c.FetchFoton(ctx, FetchFotonRequest{ID: good, Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	if readFile(t, filepath.Join(dir, "data/out.csv")) != fetchOut {
		t.Error("the bytes of the wrong locator were taken")
	}
	for _, f := range got.Files {
		if f.Path == "data/out.csv" && f.From != srv.URL+"/c-out" {
			t.Errorf("out came from %s", f.From)
		}
	}

	bad := author("data/in.csv="+srv.URL+"/b-in", "data/out.csv="+srv.URL+"/a-wrong", "data/out.csv="+srv.URL+"/gone")
	dir = t.TempDir()
	_, err = c.FetchFoton(ctx, FetchFotonRequest{ID: bad, Dir: dir})
	if refusalCode(err) != "fetch.unverified" || !strings.Contains(err.Error(), "data/out.csv") {
		t.Fatalf("want fetch.unverified naming data/out.csv, got %v", err)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Errorf("a refused fetch wrote %v", entries)
	}
	if _, _, err := FetchVerified(ctx, core.HashBytes([]byte(fetchOut)), nil); refusalCode(err) != "fetch.unverified" {
		t.Errorf("no locator at all: %v", err)
	}
}

// Status is the backend's per path: untracked, durable, changed; a backend without an Inspector
// (local mode) is refused with a code (SPEC §12.1).
func TestStatus_PerPathAndRefusedWithoutAnInspector(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	r.Write(t, "data/new.csv", "new\n")
	r.Write(t, ".kton/.gitignore", "changed\n")
	c := New(Start{})
	ctx := context.Background()
	paths := []string{"data/new.csv", ".kton/cockpit.config.json", ".kton/.gitignore"}
	got, err := c.Status(ctx, paths)
	if err != nil {
		t.Fatal(err)
	}
	want := []PathStatus{{paths[0], "untracked"}, {paths[1], "durable"}, {paths[2], "changed"}}
	if !slices.Equal(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
	if _, err := c.Status(ctx, []string{"../outside"}); refusalCode(err) != "argument" {
		t.Errorf("a path outside: %v", err)
	}

	l := testrepo.NewLocal(t)
	l.Use(t)
	if _, err := New(Start{}).Status(ctx, []string{".kton/cockpit.config.json"}); refusalCode(err) != "status.unsupported" {
		t.Errorf("local mode: want status.unsupported, got %v", err)
	}
}
