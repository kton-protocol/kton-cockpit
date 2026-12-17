package cockpit

import (
	"context"
	"encoding/json"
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

	"github.com/kton-protocol/kton-cockpit/cockpit/backend"
	"github.com/kton-protocol/kton-cockpit/cockpit/source"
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

func fileText(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// The detail a recorder checks a step out from: id, command, every file with its role, hash and
// locators (relative to the repository, then commit-pinned), and the corpus the publish named (SPEC §12.3).
func TestFoton_FilesRolesLocatorsCommandAndCorpus(t *testing.T) {
	r, c, pub := publishForFetch(t)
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
		// relative to the repository's root, resolved under it (SPEC §5.2), then pinned to the commit
		if len(file.Locators) != 2 || file.Locators[0] != backend.FileURL(filepath.Join(r.Root, filepath.FromSlash(file.Path))) ||
			!commitPinned.MatchString(file.Locators[1]) || !strings.HasSuffix(file.Locators[1], "/"+file.Path) {
			t.Errorf("%s: not its file under the root, then a commit-pinned locator of its path: %v", file.Path, file.Locators)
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
		if fileText(t, filepath.Join(dir, p)) != want {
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
	if fileText(t, filepath.Join(r.Root, "data/in.csv")) != fetchIn || fileText(t, filepath.Join(r.Root, "data/out.csv")) != fetchOut {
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
	if fileText(t, filepath.Join(r.Root, "data/out.csv")) != "mine\n" {
		t.Error("the different file was replaced unasked")
	}
	if _, serr := os.Stat(filepath.Join(r.Root, "data/in.csv")); serr == nil {
		t.Error("a refused fetch wrote another file")
	}
	got, err := c.FetchFoton(ctx, FetchFotonRequest{ID: pub.FotonID, Replace: []string{"data/out.csv"}})
	if err != nil {
		t.Fatal(err)
	}
	if fileText(t, filepath.Join(r.Root, "data/out.csv")) != fetchOut || fileText(t, filepath.Join(r.Root, "data/in.csv")) != fetchIn {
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
	if fileText(t, filepath.Join(dir, "data/out.csv")) != fetchOut {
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

// signedWith signs a record straight through the kernel (binaries.Author, not publish, so no path is
// checked on the way in) whose single input has path p, with a locator that serves its bytes. A
// record's paths are whatever its signer wrote; federated records included.
func signedWith(t *testing.T, r *testrepo.Repo, p string) string {
	t.Helper()
	body := "payload of " + p + "\n"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte(body)) }))
	t.Cleanup(srv.Close)
	stage := filepath.Join(t.TempDir(), "a", "b")
	if err := os.MkdirAll(filepath.Dir(filepath.Join(stage, filepath.FromSlash(p))), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stage, filepath.FromSlash(p)), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := r.Config(t)
	a, err := binaries.New(cfg).Author(context.Background(), binaries.AuthorInput{Dir: stage, Inputs: []string{p},
		Cmd: "make " + p, SignKey: cfg.PlanktonKey, Located: []string{p + "=" + srv.URL + "/x"}})
	if err != nil {
		t.Fatalf("signing a record with path %s: %v", p, err)
	}
	return a.ID
}

// listed lists what is under dir, so a test can say nothing was written there.
func listed(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && p != dir {
			rel, _ := filepath.Rel(dir, p)
			out = append(out, filepath.ToSlash(rel))
		}
		return nil
	})
	return out
}

// A record path that leaves the directory it is written under is refused, and nothing is written,
// neither under the directory nor beside it. The kernel refuses to sign such a path (kton §6.1), so the
// record is built by hand: the guard does not rest on the kernel's.
func TestFetchFoton_ARecordPathThatLeavesTheDirIsRefused(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	body := "outside\n"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte(body)) }))
	defer srv.Close()
	f := &Foton{ID: "sha256:" + strings.Repeat("c", 64), Files: []FotonFile{{Path: "../x", Role: RoleIn,
		Hash: core.HashBytes([]byte(body)), Locators: []string{srv.URL + "/x"}}}}
	outer := t.TempDir()
	dir := filepath.Join(outer, "in")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	_, err := fetchFoton(context.Background(), r.Config(t), f, FetchFotonRequest{ID: f.ID, Dir: dir})
	if refusalCode(err) != "path.denied" {
		t.Fatalf("want path.denied, got %v", err)
	}
	if got := listed(t, outer); !slices.Equal(got, []string{"in"}) {
		t.Errorf("a refused fetch wrote %v", got)
	}
}

// In the checkout, a record path inside .git/ or .kton/ (what publish never touches) is refused, and
// nothing is written there.
func TestFetchFoton_GitAndKtonPathsAreRefusedInTheCheckout(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	for _, p := range []string{".git/hooks/post-checkout", ".kton/keys/self/stranger.pub"} {
		id := signedWith(t, r, p)
		_, err := New(Start{}).FetchFoton(context.Background(), FetchFotonRequest{ID: id})
		if refusalCode(err) != "path.denied" {
			t.Errorf("%s: want path.denied, got %v", p, err)
		}
		if _, serr := os.Lstat(filepath.Join(r.Root, filepath.FromSlash(p))); !errors.Is(serr, os.ErrNotExist) {
			t.Errorf("%s was written: %v", p, serr)
		}
	}
	if left, _ := filepath.Glob(filepath.Join(r.Root, ".git", "hooks", ".kton-fetch-*")); len(left) > 0 {
		t.Errorf("temporary files in .git/hooks: %v", left)
	}
}

// A symbolic link on the way to a target is never written through: the fetch is refused and the
// folder it points at stays empty.
func TestFetchFoton_NothingIsWrittenThroughALinkedFolder(t *testing.T) {
	_, c, pub := publishForFetch(t)
	dir, elsewhere := t.TempDir(), t.TempDir()
	if err := os.Symlink(elsewhere, filepath.Join(dir, "data")); err != nil {
		t.Fatal(err)
	}
	_, err := c.FetchFoton(context.Background(), FetchFotonRequest{ID: pub.FotonID, Dir: dir})
	if refusalCode(err) != "path.denied" || !strings.Contains(err.Error(), "symbolic link") {
		t.Fatalf("want path.denied for the link, got %v", err)
	}
	if got := listed(t, elsewhere); len(got) != 0 {
		t.Errorf("written through the link: %v", got)
	}
	if got := listed(t, dir); !slices.Equal(got, []string{"data"}) {
		t.Errorf("a refused fetch wrote %v", got)
	}
}

// A directory where a file goes is not a file to replace: the fetch is refused and nothing is written.
func TestFetchFoton_ADirectoryWhereAFileGoesIsRefused(t *testing.T) {
	_, c, pub := publishForFetch(t)
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "data", "out.csv"), 0o755); err != nil {
		t.Fatal(err)
	}
	_, err := c.FetchFoton(context.Background(), FetchFotonRequest{ID: pub.FotonID, Dir: dir, Replace: []string{"data/out.csv"}})
	if refusalCode(err) != "fetch.exists" || !strings.Contains(err.Error(), "not a file") {
		t.Fatalf("want fetch.exists for the directory, got %v", err)
	}
	if got := listed(t, dir); !slices.Equal(got, []string{"data", "data/out.csv"}) {
		t.Errorf("a refused fetch wrote %v", got)
	}
}

// A record signed by a key no tier holds is refused before anything is written, naming who signed it,
// the federation source it came from and the command that trusts that source (MH 09.12.); after
// `trust add` of that source the same fetch writes. Nothing is trusted silently.
func TestFetchFoton_AnUntrustedRecordIsRefusedWithWhoSignedItAndTheTrustCommand(t *testing.T) {
	theirs := testrepo.New(t)
	theirs.Write(t, "data/in.csv", fetchIn)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte(fetchIn)) }))
	defer srv.Close()
	tc := theirs.Config(t)
	a, err := binaries.New(tc).Author(context.Background(), binaries.AuthorInput{Inputs: []string{"data/in.csv"},
		Cmd: "theirs", SignKey: tc.PlanktonKey, Located: []string{"data/in.csv=" + srv.URL + "/in"}})
	if err != nil {
		t.Fatal(err)
	}
	theirKey, err := binaries.New(tc).KeyID(context.Background(), filepath.Join(tc.RepoRoot, ".kton", "keys", "self", testrepo.SessionID+".pub"))
	if err != nil {
		t.Fatal(err)
	}

	ours := testrepo.New(t)
	raw := testrepo.DefaultConfig()
	var spec source.Spec
	b, _ := json.Marshal(map[string]string{"name": "theirs", "kind": "dir", "path": tc.RepoRoot})
	if err := json.Unmarshal(b, &spec); err != nil {
		t.Fatal(err)
	}
	raw.Federation.Sources = []source.Spec{spec}
	ours.WriteConfig(t, raw)
	ours.Use(t)
	c := New(Start{})
	ctx := context.Background()

	f, err := c.Foton(ctx, a.ID)
	if err != nil {
		t.Fatal(err)
	}
	if f.SignerKeyID != "" || f.Source != "theirs" || !slices.Equal(f.Signers, []string{theirKey}) {
		t.Errorf("an untrusted record's detail: signer %q source %q signers %v", f.SignerKeyID, f.Source, f.Signers)
	}
	dir := t.TempDir()
	_, err = c.FetchFoton(ctx, FetchFotonRequest{ID: a.ID, Dir: dir})
	if refusalCode(err) != "trust.untrusted" || !strings.Contains(err.Error(), theirKey) ||
		!strings.Contains(err.Error(), "cockpit trust add <tier> theirs") {
		t.Fatalf("want trust.untrusted naming %s and the trust command, got %v", theirKey, err)
	}
	if got := listed(t, dir); len(got) != 0 {
		t.Errorf("a refused fetch wrote %v", got)
	}

	if _, err := c.TrustAdd(ctx, TrustAddRequest{Tier: "peer", Source: "theirs", Yes: true}); err != nil {
		t.Fatal(err)
	}
	got, err := c.FetchFoton(ctx, FetchFotonRequest{ID: a.ID, Dir: dir})
	if err != nil {
		t.Fatalf("after trust add: %v", err)
	}
	if len(got.Files) != 1 || fileText(t, filepath.Join(dir, "data", "in.csv")) != fetchIn {
		t.Errorf("after trust add: %+v", got.Files)
	}
}

// A checkout whose own registries are absent (git keeps no empty folder, so a clone that never stored a
// record has no .kton/plankton or .kton/nekton) reads a record from a federation source it has not
// trusted: Foton and the refused FetchFoton leave the working tree as it was. A read creates no store
// (MH 09.12., Q7: an untrusted check-out writes nothing).
func TestFetchFoton_ARefusedReadLeavesACheckoutWithoutRegistriesAsItWas(t *testing.T) {
	theirs := testrepo.New(t)
	theirs.Write(t, "data/in.csv", fetchIn)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte(fetchIn)) }))
	defer srv.Close()
	tc := theirs.Config(t)
	a, err := binaries.New(tc).Author(context.Background(), binaries.AuthorInput{Inputs: []string{"data/in.csv"},
		Cmd: "theirs", SignKey: tc.PlanktonKey, Located: []string{"data/in.csv=" + srv.URL + "/in"}})
	if err != nil {
		t.Fatal(err)
	}

	ours := testrepo.New(t)
	raw := testrepo.DefaultConfig()
	var spec source.Spec
	b, _ := json.Marshal(map[string]string{"name": "theirs", "kind": "dir", "path": tc.RepoRoot})
	if err := json.Unmarshal(b, &spec); err != nil {
		t.Fatal(err)
	}
	raw.Federation.Sources = []source.Spec{spec}
	ours.WriteConfig(t, raw)
	for _, d := range []string{"plankton", "nekton"} {
		if err := os.RemoveAll(filepath.Join(ours.Root, ".kton", d)); err != nil {
			t.Fatal(err)
		}
	}
	ours.Use(t)
	c := New(Start{})
	ctx := context.Background()

	before := listed(t, ours.Root)
	f, err := c.Foton(ctx, a.ID)
	if err != nil {
		t.Fatal(err)
	}
	if f.SignerKeyID != "" || f.Source != "theirs" {
		t.Errorf("an untrusted record's detail: signer %q source %q", f.SignerKeyID, f.Source)
	}
	if _, err := c.FetchFoton(ctx, FetchFotonRequest{ID: a.ID}); refusalCode(err) != "trust.untrusted" {
		t.Fatalf("want trust.untrusted, got %v", err)
	}
	if added := addedUnder(t, ours.Root, before); len(added) != 0 {
		t.Errorf("a refused read changed the checkout: added %v", added)
	}
}

// addedUnder is what is under dir now that before did not list.
func addedUnder(t *testing.T, dir string, before []string) []string {
	t.Helper()
	var added []string
	for _, p := range listed(t, dir) {
		if !slices.Contains(before, p) {
			added = append(added, p)
		}
	}
	return added
}

// Without federation sources the reads go to the own registries alone; one that is not there (here the
// nekton registry of a checkout that published but never said anything) is read as empty and not made:
// Foton (its locators included), ask and status leave the checkout as it was.
func TestReads_AnAbsentOwnRegistryIsNotCreated(t *testing.T) {
	r, c, pub := publishForFetch(t)
	if err := os.RemoveAll(filepath.Join(r.Root, ".kton", "nekton")); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	before := listed(t, r.Root)
	f, err := c.Foton(ctx, pub.FotonID)
	if err != nil {
		t.Fatal(err)
	}
	if f.SignerKeyID == "" || len(f.Files) != 4 || len(f.Corpus) != 1 {
		t.Errorf("the foton read without a nekton registry: %+v", f)
	}
	if _, err := c.Ask(ctx, AskRequest{Query: "record", Ref: pub.FotonID}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Status(ctx, []string{"data/out.csv"}); err != nil {
		t.Fatal(err)
	}
	if added := addedUnder(t, r.Root, before); len(added) != 0 {
		t.Errorf("a read made %v", added)
	}
}

// addGoneSource gives r a federation source of kind dir, named gone, whose path does not exist: every read
// of the union goes past it (SPEC §9.8).
func addGoneSource(t *testing.T, r *testrepo.Repo) {
	t.Helper()
	raw := r.Config(t).Raw
	b, _ := json.Marshal(map[string]string{"name": "gone", "kind": "dir", "path": filepath.Join(t.TempDir(), "not-there")})
	var spec source.Spec
	if err := json.Unmarshal(b, &spec); err != nil {
		t.Fatal(err)
	}
	raw.Federation.Sources = append(raw.Federation.Sources, spec)
	r.WriteConfig(t, raw)
}

// A federation source that cannot be read does not stop a foton of the own registry: Foton answers it and
// names the source in unreadSources, as ask does, and FetchFoton writes its files and names the source too
// (SPEC §12.3, SPEC §9.8).
func TestFoton_ReadsPastASourceItCannotReadAndNamesIt(t *testing.T) {
	r, c, pub := publishForFetch(t)
	addGoneSource(t, r)
	ctx := context.Background()
	f, err := c.Foton(ctx, pub.FotonID)
	if err != nil {
		t.Fatalf("an own foton with a source gone: %v", err)
	}
	if f.ID != pub.FotonID || f.SignerKeyID == "" || len(f.Files) != 4 || len(f.Corpus) != 1 {
		t.Errorf("the foton read past the source: %+v", f)
	}
	if len(f.UnreadSources) != 1 || f.UnreadSources[0].Name != "gone" || f.UnreadSources[0].Code != binaries.SourceUnreadable || f.UnreadSources[0].Reason == "" {
		t.Errorf("unreadSources: %+v, want the source gone", f.UnreadSources)
	}
	if b, _ := json.Marshal(f); !strings.Contains(string(b), `"unreadSources":[{"name":"gone","code":"source.unreadable","reason":`) {
		t.Errorf("not in the JSON as ask's unreadSources: %s", b)
	}

	if err := os.Remove(filepath.Join(r.Root, "data/out.csv")); err != nil {
		t.Fatal(err)
	}
	got, err := c.FetchFoton(ctx, FetchFotonRequest{ID: pub.FotonID})
	if err != nil {
		t.Fatalf("fetching an own foton with a source gone: %v", err)
	}
	if fileText(t, filepath.Join(r.Root, "data/out.csv")) != fetchOut || len(got.Files) != 4 {
		t.Errorf("the files fetched past the source: %+v", got.Files)
	}
	if len(got.UnreadSources) != 1 || got.UnreadSources[0].Name != "gone" {
		t.Errorf("FetchFoton's unreadSources: %+v, want the source gone", got.UnreadSources)
	}
}

// A foton found in none of what could be read, with a source unread, is foton.unknown, and the refusal names
// the unread source (the foton may be in it): "not there" is told apart from "maybe there". Every other
// refusal of FetchFoton keeps its code.
func TestFoton_NotFoundPastAnUnreadSourceNamesIt(t *testing.T) {
	r, c, pub := publishForFetch(t)
	ctx := context.Background()
	unknown := "sha256:" + strings.Repeat("0", 64)
	_, err := c.Foton(ctx, unknown)
	if refusalCode(err) != "foton.unknown" || strings.Contains(err.Error(), "can't be read") {
		t.Fatalf("with every source read: %v", err)
	}
	addGoneSource(t, r)
	_, err = c.Foton(ctx, unknown)
	if refusalCode(err) != "foton.unknown" || !strings.Contains(err.Error(), "\nsource gone can't be read: ") {
		t.Errorf("Foton, with a source unread: %v", err)
	}
	_, err = c.FetchFoton(ctx, FetchFotonRequest{ID: unknown, Dir: t.TempDir()})
	if refusalCode(err) != "foton.unknown" || !strings.Contains(err.Error(), "\nsource gone can't be read: ") {
		t.Errorf("FetchFoton, with a source unread: %v", err)
	}
	r.Write(t, "data/out.csv", "other\n")
	if _, err := c.FetchFoton(ctx, FetchFotonRequest{ID: pub.FotonID}); refusalCode(err) != "fetch.exists" {
		t.Errorf("a different file with a source unread: %v, want fetch.exists", err)
	}
}
