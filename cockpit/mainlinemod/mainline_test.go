package mainlinemod

import (
	"context"
	"encoding/json"
	"errors"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"kton.dev/plankton/blobstore"
	"kton.dev/plankton/core"
	"kton.dev/plankton/foton"
	"kton.dev/plankton/registry"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/source"
	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
	"github.com/kton-protocol/kton-cockpit/internal/binaries"
	"github.com/kton-protocol/kton-cockpit/internal/config"
)

// world is a bare remote whose main holds the configuration, and checkouts of it on branches of their own.
type world struct {
	origin string
}

func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	c := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@t"}, args...)...)
	c.Dir = dir
	out, err := c.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// newWorld builds the first checkout, moves it onto a plain bare remote, writes edit's configuration on main,
// and puts it on its own branch.
func newWorld(t *testing.T, branch string, edit func(*config.Raw)) (*world, *testrepo.Repo) {
	t.Helper()
	r := testrepo.New(t)
	w := &world{origin: filepath.Join(t.TempDir(), "origin.git")}
	gitIn(t, "", "clone", "--quiet", "--bare", r.Origin, w.origin)
	gitIn(t, r.Root, "remote", "set-url", "origin", w.origin)
	gitIn(t, r.Root, "remote", "set-url", "--push", "origin", w.origin)
	raw := testrepo.DefaultConfig()
	raw.Repo = config.RepoRef{Remote: w.origin}
	raw.Persist.Records = &config.PersistRecords{}
	if edit != nil {
		edit(&raw)
	}
	r.WriteConfig(t, raw)
	gitIn(t, r.Root, "commit", "--quiet", "-m", "persist.records", "--", config.ConfigPath(r.Root))
	gitIn(t, r.Root, "push", "--quiet", "-u", "origin", "HEAD:main")
	if branch != "" {
		gitIn(t, r.Root, "checkout", "--quiet", "-b", branch)
		gitIn(t, r.Root, "push", "--quiet", "-u", "origin", branch)
	}
	return w, r
}

// join builds a second user, with keys of its own, as a checkout of the world's main on a branch of its own.
func (w *world) join(t *testing.T, branch, session string) *testrepo.Repo {
	t.Helper()
	r := testrepo.New(t)
	gitIn(t, r.Root, "remote", "set-url", "origin", w.origin)
	gitIn(t, r.Root, "remote", "set-url", "--push", "origin", w.origin)
	gitIn(t, r.Root, "fetch", "--quiet", "origin")
	gitIn(t, r.Root, "checkout", "--quiet", "-f", "-B", branch, "origin/main")
	pub := filepath.Join(r.Keys, testrepo.SessionID+".pub")
	b, err := os.ReadFile(pub)
	if err != nil {
		t.Fatal(err)
	}
	rel := filepath.Join(config.Dir, "keys", "self", session+".pub")
	r.Write(t, rel, string(b))
	r.WriteIdentity(t, config.Identity{SessionID: session, PlanktonKey: r.Key(testrepo.SessionID), NektonKey: r.Key(testrepo.SessionID + "-claims")})
	gitIn(t, r.Root, "add", "--", rel)
	gitIn(t, r.Root, "commit", "--quiet", "-m", "key of "+session)
	gitIn(t, r.Root, "push", "--quiet", "-u", "origin", branch)
	return r
}

func publish(t *testing.T, r *testrepo.Repo, name, content string) *cockpit.PublishResult {
	t.Helper()
	r.Write(t, "data/"+name+".in", "in "+content+"\n")
	r.Write(t, "data/"+name+".out", "out "+content+"\n")
	res, err := cockpit.New(cockpit.Start{Dir: r.Root}).Publish(context.Background(), cockpit.PublishRequest{
		Inputs: []string{"data/" + name + ".in"}, Outputs: []string{"data/" + name + ".out"}, Cmd: "make " + name})
	if err != nil {
		t.Fatalf("publish %s: %v", name, err)
	}
	return res
}

// mainOf is a fresh clone of the remote's plankton branch.
func (w *world) mainOf(t *testing.T, branch string) string {
	t.Helper()
	d := filepath.Join(t.TempDir(), "main")
	gitIn(t, "", "clone", "--quiet", "--branch", branch, w.origin, d)
	return d
}

// records reads the records of a checkout's plankton store, read only.
func records(t *testing.T, root string) *registry.Registry {
	t.Helper()
	dir := filepath.Join(root, ".kton", "plankton")
	if _, err := os.Stat(dir); err != nil {
		dir = t.TempDir() // no store at all: no record
	}
	reg, err := registry.OpenUnion(dir)
	if err != nil {
		t.Fatal(err)
	}
	return reg
}

func tree(t *testing.T, w *world, ref string) []string {
	t.Helper()
	return strings.Split(gitIn(t, w.origin, "ls-tree", "-r", "--name-only", ref), "\n")
}

// A record a branch checkout publishes is on main without a merge, read by a fresh clone of main; the branch's work
// files, claims, numbering and peers stay on the branch (ADR-034 items 1, 2, 4, 5).
func TestMainline_EveryRecordAWriteMakesGoesToTheMainBranch(t *testing.T) {
	w, a := newWorld(t, "user-a", nil)
	res := publish(t, a, "x", "a")
	if res.Pending != nil || !res.Persisted || !res.Shared {
		t.Fatalf("the branch's answer changed: pending %+v persisted %v shared %v", res.Pending, res.Persisted, res.Shared)
	}
	if _, err := cockpit.New(cockpit.Start{Dir: a.Root}).Say(context.Background(), cockpit.SayRequest{Subject: res.FotonID,
		Template: "working-on", Fields: map[string]string{"step": "x", "by-session": "a"}}); err != nil {
		t.Fatal(err)
	}
	m := w.mainOf(t, "main")
	if _, ok := records(t, m).Envelope(res.FotonID); !ok {
		t.Fatalf("main does not hold %s", res.FotonID)
	}
	files := tree(t, w, "main")
	for _, f := range files {
		switch {
		case strings.HasPrefix(f, ".kton/nekton/") && !strings.HasSuffix(f, ".gitkeep"),
			strings.HasPrefix(f, "data/"), strings.HasSuffix(f, "/.seq"), strings.HasSuffix(f, "peers.json"), strings.HasSuffix(f, ".lock"):
			t.Errorf("%s reached main", f)
		}
	}
	if !slices.Contains(tree(t, w, "user-a"), "data/x.out") {
		t.Error("the work file is not on the branch")
	}
	// main moved only by records: its first parent is the main it was, and only .kton/plankton changed
	changed := gitIn(t, w.origin, "diff", "--name-only", "main~1", "main")
	for _, f := range strings.Split(changed, "\n") {
		if !strings.HasPrefix(f, ".kton/plankton/") {
			t.Errorf("the records commit changed %s", f)
		}
	}
	// A second write sends nothing again: main stays where it is.
	head := gitIn(t, w.origin, "rev-parse", "main")
	if sent, err := cockpit.SendRecords(context.Background(), a.Config(t)); err != nil || sent.Sent != 0 || sent.Lacks() {
		t.Fatalf("a send with nothing new: %+v %v", sent, err)
	}
	if now := gitIn(t, w.origin, "rev-parse", "main"); now != head {
		t.Errorf("main moved with nothing to send: %s -> %s", head, now)
	}
}

// Off until configured: without persist.records a branch's write leaves main as it is (MODEL section 0).
func TestMainline_OffUntilConfigured(t *testing.T) {
	w, a := newWorld(t, "user-a", func(r *config.Raw) { r.Persist.Records = nil })
	head := gitIn(t, w.origin, "rev-parse", "main")
	publish(t, a, "x", "a")
	if now := gitIn(t, w.origin, "rev-parse", "main"); now != head {
		t.Fatalf("main moved without persist.records: %s -> %s", head, now)
	}
}

// On the plankton branch itself nothing more is pushed: the branch's own persist is its records push.
func TestMainline_OnThePlanktonBranchItselfTheOwnPushIsTheRecordsPush(t *testing.T) {
	w, a := newWorld(t, "", nil)
	res := publish(t, a, "x", "a")
	if res.Pending != nil {
		t.Fatalf("pending on main itself: %+v", res.Pending)
	}
	if got, want := gitIn(t, w.origin, "rev-parse", "main"), a.HeadSHA(t); got != want {
		t.Fatalf("main is at %s, the checkout at %s: a second commit was pushed", got, want)
	}
}

// On the plankton branch with persist.share false, its records wait for push.commit as its other files do: the
// records push neither pushes them nor reports them pending.
func TestMainline_OnThePlanktonBranchWithShareOffNothingMoreIsSaid(t *testing.T) {
	w, a := newWorld(t, "", func(r *config.Raw) { r.Persist.Share = testrepo.Bool(false) })
	head := gitIn(t, w.origin, "rev-parse", "main")
	if res := publish(t, a, "x", "a"); res.Pending != nil {
		t.Fatalf("pending on the plankton branch itself: %+v", res.Pending)
	}
	if now := gitIn(t, w.origin, "rev-parse", "main"); now != head {
		t.Fatal("main moved although this checkout shares nothing")
	}
}

// persist.commit false makes nothing durable here, so nothing goes to the plankton branch either.
func TestMainline_WithCommitsOffNothingGoes(t *testing.T) {
	w, a := newWorld(t, "user-a", func(r *config.Raw) { r.Persist.Commit = testrepo.Bool(false) })
	head := gitIn(t, w.origin, "rev-parse", "main")
	if res := publish(t, a, "x", "a"); res.Pending != nil {
		t.Fatalf("pending: %+v", res.Pending)
	}
	if now := gitIn(t, w.origin, "rev-parse", "main"); now != head {
		t.Fatal("main moved although this checkout commits nothing")
	}
}

// Another branch than main can be the plankton branch (a host whose main takes pull requests only).
func TestMainline_TheConfiguredBranchIsThePlanktonBranch(t *testing.T) {
	w, a := newWorld(t, "user-a", func(r *config.Raw) { r.Persist.Records.Branch = "records" })
	main := gitIn(t, w.origin, "rev-parse", "main")
	res := publish(t, a, "x", "a")
	if _, ok := records(t, w.mainOf(t, "records")).Envelope(res.FotonID); !ok {
		t.Fatal("the records branch does not hold the record")
	}
	if now := gitIn(t, w.origin, "rev-parse", "main"); now != main {
		t.Fatal("main moved although records names another branch")
	}
}

// Two writers on two branches: the push is the lock, and a push refused because main moved is redone on the new
// head (ADR-034 item 1.4, D2). Both records end on main, and material.jsonl has no line twice.
func TestMainline_AMovedBranchIsWrittenAgainOnItsNewHead(t *testing.T) {
	w, a := newWorld(t, "user-a", nil)
	b := w.join(t, "user-b", "session-b")
	var bRes *cockpit.PublishResult
	tries := 0
	defer func() { beforeWrite = func() {} }()
	beforeWrite = func() {
		tries++
		if tries == 1 {
			beforeWrite = func() { tries++ }
			bRes = publish(t, b, "y", "b") // b's records reach main between a's base and a's push
		}
	}
	aRes := publish(t, a, "x", "a")
	if aRes.Pending != nil {
		t.Fatalf("a: %+v", aRes.Pending)
	}
	if tries < 3 { // a's first write, b's own, a's redo
		t.Fatalf("%d writes: a's push was not refused and redone", tries)
	}
	reg := records(t, w.mainOf(t, "main"))
	for _, id := range []string{aRes.FotonID, bRes.FotonID} {
		if _, ok := reg.Envelope(id); !ok {
			t.Errorf("main lacks %s", id)
		}
	}
	noDuplicateMaterial(t, w)
}

// Concurrent writers, for real: several rounds of both publishing at once; every record ends on main.
func TestMainline_ConcurrentWritersAllReachMain(t *testing.T) {
	w, a := newWorld(t, "user-a", nil)
	b := w.join(t, "user-b", "session-b")
	var ids []string
	var mu sync.Mutex
	for round := range 3 {
		var wg sync.WaitGroup
		for i, r := range []*testrepo.Repo{a, b} {
			wg.Add(1)
			go func() {
				defer wg.Done()
				res := publish(t, r, "r"+string(rune('0'+round))+string(rune('a'+i)), "c")
				if res.Pending != nil {
					t.Errorf("round %d: %+v", round, res.Pending)
				}
				mu.Lock()
				ids = append(ids, res.FotonID)
				mu.Unlock()
			}()
		}
		wg.Wait()
	}
	reg := records(t, w.mainOf(t, "main"))
	for _, id := range ids {
		if _, ok := reg.Envelope(id); !ok {
			t.Errorf("main lacks %s", id)
		}
	}
	noDuplicateMaterial(t, w)
}

func noDuplicateMaterial(t *testing.T, w *world) {
	t.Helper()
	lines := strings.Split(gitIn(t, w.origin, "show", "main:.kton/plankton/objects/material.jsonl"), "\n")
	seen := map[string]bool{}
	for _, l := range lines {
		if seen[l] {
			t.Errorf("material.jsonl holds a line twice: %s", l)
		}
		seen[l] = true
	}
}

// Twins: first on main wins (kernel behaviour, kton #361). A twin whose payload differs (a v0 record carries its
// locators in the signed bytes, so the same run recorded on another branch differs there) does not overwrite or
// sign over main's record, and the branch is not left pending for it. The same payload signed by two (today's
// records carry their locators beside the payload) reaches main with both signatures: what a file copy dropped.
func TestMainline_ADifferingTwinLeavesMainsRecordAndACoSignatureIsKept(t *testing.T) {
	w, a := newWorld(t, "user-a", nil)
	b := w.join(t, "user-b", "session-b")
	ctx := context.Background()
	mainEnv := func(id string) core.Envelope {
		env, ok := records(t, w.mainOf(t, "main")).Envelope(id)
		if !ok {
			t.Fatalf("main lacks %s", id)
		}
		return env
	}

	// The differing twin: the same v0 foton, each with its own branch's locator in the signed bytes.
	v0 := func(r *testrepo.Repo, uri string) (string, core.Envelope) {
		cfg := r.Config(t)
		priv, err := binaries.New(cfg).SigningKey(cfg.PlanktonKey)
		if err != nil {
			t.Fatal(err)
		}
		env, id, err := foton.SignWith(foton.Spec{
			Inputs:   []foton.FileSpec{{Path: "in", Hash: core.HashBytes([]byte("twin in")), URI: []string{uri}}},
			Outputs:  []foton.FileSpec{{Path: "out", Hash: core.HashBytes([]byte("twin out"))}},
			Protocol: &foton.ProtocolSpec{Kind: "shell", Descriptor: map[string]any{"cmd": "twin"}},
		}, priv)
		if err != nil {
			t.Fatal(err)
		}
		reg, err := registry.Open(cfg.PlanktonDir)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := reg.Add(env); err != nil {
			t.Fatal(err)
		}
		if _, err := cockpit.Persist(ctx, cfg, []string{config.Rel("plankton")}, "twin"); err != nil {
			t.Fatal(err)
		}
		return id, env
	}
	aID, aEnv := v0(a, "git+file:///a@"+strings.Repeat("a", 40)+"#in")
	bID, bEnv := v0(b, "git+file:///b@"+strings.Repeat("b", 40)+"#in")
	if aID != bID || aEnv.Payload == bEnv.Payload {
		t.Fatal("not twins with differing payloads")
	}
	if got := mainEnv(aID); got.Payload != aEnv.Payload || len(got.Signatures) != 1 || got.Signatures[0].KeyID != aEnv.Signatures[0].KeyID {
		t.Fatalf("main's record was overwritten or signed over: %d signature(s)", len(got.Signatures))
	}
	if sent, err := cockpit.SendRecords(ctx, b.Config(t)); err != nil || sent.Lacks() {
		t.Fatalf("a differing twin left the branch pending: %+v %v", sent, err)
	}

	// The co-signature: both publish the same run; the payloads are the same, and main ends with both signatures.
	aRes := publish(t, a, "same", "run")
	bRes := publish(t, b, "same", "run")
	if aRes.FotonID != bRes.FotonID || bRes.Pending != nil {
		t.Fatalf("b: %s vs %s, pending %+v", bRes.FotonID, aRes.FotonID, bRes.Pending)
	}
	if got := mainEnv(aRes.FotonID); len(got.Signatures) != 2 {
		t.Fatalf("main's record has %d signature(s), want a's and b's", len(got.Signatures))
	}
}

// ADR-029's gate (ADR-034, MH's answer A): with persist.share false a record goes to main only once the remote holds
// the commits its locators name. Until then the write answers records.pending, and once push.commit (here: a
// push by hand) shared the branch, the next send carries it.
func TestMainline_WithShareOffARecordWaitsForItsCommitsToBeShared(t *testing.T) {
	w, a := newWorld(t, "user-a", func(r *config.Raw) { r.Persist.Share = testrepo.Bool(false) })
	res := publish(t, a, "x", "a")
	if res.Pending == nil || res.Pending.Code != "records.pending" || !strings.Contains(res.Pending.Reason, "wait for their commits") {
		t.Fatalf("want records.pending held for its commits, got %+v", res.Pending)
	}
	if _, ok := records(t, w.mainOf(t, "main")).Envelope(res.FotonID); ok {
		t.Fatal("main holds a record whose locators name a commit the remote does not hold")
	}
	gitIn(t, a.Root, "push", "--quiet", "origin", "user-a")
	sent, err := cockpit.SendRecords(context.Background(), a.Config(t))
	if err != nil || sent.Lacks() || sent.Sent != 1 {
		t.Fatalf("after the branch is shared: %+v %v", sent, err)
	}
	if _, ok := records(t, w.mainOf(t, "main")).Envelope(res.FotonID); !ok {
		t.Fatal("main lacks the record once its commits are shared")
	}
}

// A record whose bytes exist only as blobs (an index query run: query, manifest, result, and the pinned lists the
// manifest names) goes to main with those blobs; a blob no record names (what say keeps) stays on the branch
// (ADR-034 items 3 and 5).
func TestMainline_TheBlobsOfABlobOnlyRecordGoWithIt(t *testing.T) {
	w, a := newWorld(t, "user-a", nil)
	cfg := a.Config(t)
	store, err := blobstore.Open(cfg.BlobsDir)
	if err != nil {
		t.Fatal(err)
	}
	pinned, _ := store.Put([]byte("sha256:" + strings.Repeat("ab", 32) + "\n"))
	kept, _ := store.Put([]byte("what a say kept\n"))
	manifest, _ := json.Marshal(map[string]any{"registries": []map[string]string{{"records": pinned}}})
	stage := t.TempDir()
	var named []string
	for name, b := range map[string][]byte{"query.rq": []byte("SELECT * {}"), "manifest.json": manifest, "result.json": []byte("[]")} {
		h, err := store.Put(b)
		if err != nil {
			t.Fatal(err)
		}
		named = append(named, h)
		if err := os.WriteFile(filepath.Join(stage, name), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	au, err := binaries.New(cfg).Author(context.Background(), binaries.AuthorInput{Dir: stage, Inputs: []string{"query.rq", "manifest.json"},
		Outputs: []string{"result.json"}, SignKey: cfg.PlanktonKey, Kind: "query/sparql", Descriptor: map[string]any{"dataset": "claims"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cockpit.Persist(context.Background(), cfg, []string{config.Rel("plankton"), config.Rel("blobs")}, "query run"); err != nil {
		t.Fatal(err)
	}
	if _, ok := records(t, w.mainOf(t, "main")).Envelope(au.ID); !ok {
		t.Fatal("main lacks the query run")
	}
	files := tree(t, w, "main")
	blobPath := func(h string) string {
		x := strings.TrimPrefix(h, "sha256:")
		return ".kton/blobs/" + x[:2] + "/" + x
	}
	for _, h := range append(named, pinned) {
		if !slices.Contains(files, blobPath(h)) {
			t.Errorf("main lacks the blob %s", h)
		}
	}
	if slices.Contains(files, blobPath(kept)) {
		t.Error("a blob no record names reached main")
	}
	// A publish's work files are located, not blobs: they stay on the branch even when their bytes are kept.
	res := publish(t, a, "y", "a")
	b, _ := os.ReadFile(filepath.Join(a.Root, "data", "y.out"))
	h, _ := store.Put(b)
	if _, err := cockpit.SendRecords(context.Background(), a.Config(t)); err != nil {
		t.Fatal(err)
	}
	if slices.Contains(tree(t, w, "main"), blobPath(h)) {
		t.Errorf("the bytes of %s's located output reached main", res.FotonID)
	}
}

// An installed package's records are records like any other (MH 15.12.: D3 dropped, "we just talk hashes"): its
// foton reaches main, while the package's own folder and its nekton (the seal) stay on the branch.
func TestMainline_AnInstalledPackagesFotonGoesItsNektonStays(t *testing.T) {
	w, a := newWorld(t, "user-a", nil)
	other := testrepo.New(t)
	oc := other.Config(t)
	other.Write(t, "data/ref.in", "reference in\n")
	other.Write(t, "data/ref.out", "reference out\n")
	au, err := binaries.New(oc).Author(context.Background(), binaries.AuthorInput{Inputs: []string{"data/ref.in"},
		Outputs: []string{"data/ref.out"}, Cmd: "reference run", SignKey: oc.PlanktonKey})
	if err != nil {
		t.Fatal(err)
	}
	env, _ := records(t, other.Root).Envelope(au.ID)
	// The package as install leaves it: its folder with its registries, and its records in this checkout's own.
	pkg := filepath.Join(a.Root, ".kton", "packages", "pkg@1")
	for _, dir := range []string{filepath.Join(pkg, "plankton"), filepath.Join(a.Root, ".kton", "plankton")} {
		reg, err := registry.Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := reg.Add(env); err != nil {
			t.Fatal(err)
		}
	}
	a.Write(t, ".kton/packages/pkg@1/nekton/seal.jsonl", "{}\n")
	if _, err := cockpit.Persist(context.Background(), a.Config(t), []string{".kton/packages/pkg@1", config.Rel("plankton")}, "install: pkg@1"); err != nil {
		t.Fatal(err)
	}
	if _, ok := records(t, w.mainOf(t, "main")).Envelope(au.ID); !ok {
		t.Fatal("main lacks the installed package's foton")
	}
	for _, f := range tree(t, w, "main") {
		if strings.HasPrefix(f, ".kton/packages/") {
			t.Errorf("%s reached main", f)
		}
	}
}

// Offline: the write succeeds on its branch and answers records.pending; doctor says what main lacks; the next
// write, or sync, sends it, with no state kept about what was sent (ADR-034 item 7).
func TestMainline_OfflineLeavesRecordsPendingAndSyncSendsThem(t *testing.T) {
	w, a := newWorld(t, "user-a", nil)
	away := w.origin + ".away"
	if err := os.Rename(w.origin, away); err != nil {
		t.Fatal(err)
	}
	res := publish(t, a, "x", "a")
	if res.Pending == nil || res.Pending.Code != "records.pending" || !res.ShareRejected {
		t.Fatalf("offline: want records.pending beside the rejected share, got %+v", res.Pending)
	}
	if err := os.Rename(away, w.origin); err != nil {
		t.Fatal(err)
	}
	if n := notes(context.Background(), a.Root); len(n) != 1 || !strings.Contains(n[0], "lacks 1 record") {
		t.Fatalf("doctor's note: %q", n)
	}
	before, _ := os.ReadDir(filepath.Join(a.Root, ".kton", "local"))
	out, code := a.Cockpit(t, "sync")
	if code != 0 || !strings.Contains(out, "1 record(s) sent to main") {
		t.Fatalf("sync (exit %d):\n%s", code, out)
	}
	if _, ok := records(t, w.mainOf(t, "main")).Envelope(res.FotonID); !ok {
		t.Fatal("sync did not send the pending record")
	}
	if n := notes(context.Background(), a.Root); len(n) != 0 {
		t.Fatalf("doctor still says: %q", n)
	}
	after, _ := os.ReadDir(filepath.Join(a.Root, ".kton", "local"))
	if len(after) != len(before) {
		t.Errorf("sending kept state in .kton/local: %d entries, were %d", len(after), len(before))
	}
	out, _ = a.Cockpit(t, "doctor")
	if strings.Contains(out, "records.pending") {
		t.Errorf("doctor reports pending after sync:\n%s", out)
	}
}

// doctor through the binary: a record main lacks is named.
func TestMainline_DoctorSaysWhatMainLacks(t *testing.T) {
	w, a := newWorld(t, "user-a", nil)
	away := w.origin + ".away"
	if err := os.Rename(w.origin, away); err != nil {
		t.Fatal(err)
	}
	publish(t, a, "x", "a")
	out, _ := a.Cockpit(t, "doctor")
	if !strings.Contains(out, "records.pending") || !strings.Contains(out, "fetching the plankton branch main failed") {
		t.Fatalf("doctor offline:\n%s", out)
	}
	if err := os.Rename(away, w.origin); err != nil {
		t.Fatal(err)
	}
	out, _ = a.Cockpit(t, "doctor")
	if !strings.Contains(out, "lacks 1 record") {
		t.Fatalf("doctor online:\n%s", out)
	}
}

// A store's local files never travel, even when a writer committed them on its branch (ADR-034 item 2).
func TestMainline_AStoresLocalFilesNeverTravel(t *testing.T) {
	w, a := newWorld(t, "user-a", nil)
	publish(t, a, "x", "a")
	for _, f := range []string{".kton/plankton/.seq", ".kton/plankton/peers.json", ".kton/plankton/.objects.lock", ".kton/plankton/objects/.tmp-x-1"} {
		a.Write(t, f, "local\n")
	}
	publish(t, a, "y", "a")
	for _, f := range tree(t, w, "main") {
		b := filepath.Base(f)
		if b == ".seq" || b == "peers.json" || strings.HasSuffix(b, ".lock") || strings.HasPrefix(b, ".tmp-") {
			t.Errorf("%s reached main", f)
		}
	}
}

// local mode has no second ref: persist.records is refused records.unsupported before anything is written.
func TestMainline_LocalModeRefusesRecordsUnsupported(t *testing.T) {
	r := testrepo.NewLocal(t)
	raw := testrepo.DefaultConfig()
	raw.Repo = config.RepoRef{Mode: config.ModeLocal, Root: r.Root}
	raw.Persist.Records = &config.PersistRecords{}
	r.WriteConfig(t, raw)
	r.Write(t, "data/x.in", "in\n")
	r.Write(t, "data/x.out", "out\n")
	_, err := cockpit.New(cockpit.Start{Dir: r.Root}).Publish(context.Background(), cockpit.PublishRequest{
		Inputs: []string{"data/x.in"}, Outputs: []string{"data/x.out"}, Cmd: "x"})
	var ref *cockpit.Refusal
	if !errors.As(err, &ref) || ref.Code != "records.unsupported" {
		t.Fatalf("want records.unsupported, got %v", err)
	}
	if n := len(records(t, r.Root).FotonIDs()); n != 0 {
		t.Fatalf("%d record(s) written before the refusal", n)
	}
}

// persist.records.branch is a plain branch name, as repo.branch is: nothing git reads as an option or a revision.
func TestMainline_TheBranchMustBeABranchName(t *testing.T) {
	r := testrepo.New(t)
	for _, b := range []string{"-f", "a..b", "x/", "main.lock", "a b", "HEAD~1"} {
		raw := testrepo.DefaultConfig()
		raw.Persist.Records = &config.PersistRecords{Branch: b}
		r.WriteConfig(t, raw)
		if _, err := config.Load(context.Background(), r.Root); err == nil || !strings.Contains(err.Error(), "persist.records.branch") {
			t.Errorf("%q: want refused, got %v", b, err)
		}
	}
}

// Readers are unchanged (ADR-034 item 6): a branch reads its own records from its own store, and another
// branch's through a git source naming the plankton branch, with no merge and no copy.
func TestMainline_ABranchReadsOthersRecordsThroughASourceNamingMain(t *testing.T) {
	w, a := newWorld(t, "user-a", nil)
	b := w.join(t, "user-b", "session-b")
	res := publish(t, a, "x", "a")
	bc := b.Config(t)
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	var spec source.Spec
	if err := json.Unmarshal([]byte(`{"name": "main", "remote": "`+w.origin+`", "branch": "main"}`), &spec); err != nil {
		t.Fatal(err)
	}
	bc.Raw.Federation.Sources = []source.Spec{spec}
	if _, err := binaries.New(bc).FotonByID(context.Background(), res.FotonID); err != nil {
		t.Fatalf("b does not read a's record through main: %v", err)
	}
	if _, ok := records(t, b.Root).Envelope(res.FotonID); ok {
		t.Fatal("a's record was copied into b's own store")
	}
}

// A query run whose result names a work file's hash does not carry that work file to main, even where say kept
// its bytes in the shared blob store (cockpit/keep.go): only what the run's manifest.json pins is followed, and a
// work file reaches main only when published (ADR-034 items 3 and 4; kton-review F1 on #672).
func TestMainline_AResultNamingAWorkFilesHashDoesNotCarryItToMain(t *testing.T) {
	w, a := newWorld(t, "user-a", nil)
	res := publish(t, a, "y", "work")
	cfg := a.Config(t)
	store, err := blobstore.Open(cfg.BlobsDir)
	if err != nil {
		t.Fatal(err)
	}
	work, err := os.ReadFile(filepath.Join(a.Root, "data", "y.out"))
	if err != nil {
		t.Fatal(err)
	}
	workHash, _ := store.Put(work) // as keep.go keeps a tracked file
	result, _ := json.Marshal([]map[string]string{{"step": res.FotonID, "output": workHash}})
	// The manifest names it too, as a loaded file the run read (loaded[].hash): a work file, not a pin.
	manifest := []byte(`{"registries":[],"loaded":[{"hash":"` + workHash + `","mediaType":"text/plain"}]}`)
	stage := t.TempDir()
	for name, b := range map[string][]byte{"query.rq": []byte("SELECT ?step ?output {}"), "manifest.json": manifest, "result.json": result} {
		if _, err := store.Put(b); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(stage, name), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := binaries.New(cfg).Author(context.Background(), binaries.AuthorInput{Dir: stage, Inputs: []string{"query.rq", "manifest.json"},
		Outputs: []string{"result.json"}, SignKey: cfg.PlanktonKey, Kind: "query/sparql", Descriptor: map[string]any{"dataset": "claims"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := cockpit.Persist(context.Background(), cfg, []string{config.Rel("plankton"), config.Rel("blobs")}, "query run"); err != nil {
		t.Fatal(err)
	}
	x := strings.TrimPrefix(workHash, "sha256:")
	files := tree(t, w, "main")
	if slices.Contains(files, ".kton/blobs/"+x[:2]+"/"+x) {
		t.Fatal("the work file a result names reached main")
	}
	r := strings.TrimPrefix(core.HashBytes(result), "sha256:")
	if !slices.Contains(files, ".kton/blobs/"+r[:2]+"/"+r) {
		t.Fatal("the run's own result did not reach main")
	}
}

// Only the core touches kernel stores (MH 15.12., ADR-033 section 1.4): the module imports no store package of
// the kernels, and reaches the records through the cockpit's API (cockpit.CopyRecords).
func TestMainline_ImportsNoKernelStorePackage(t *testing.T) {
	forbidden := []string{"kton.dev/plankton/registry", "kton.dev/plankton/blobstore", "kton.dev/nekton/registry", "kton.dev/nekton/scope"}
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		af, err := parser.ParseFile(fset, f, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, imp := range af.Imports {
			p := strings.Trim(imp.Path.Value, `"`)
			if slices.Contains(forbidden, p) {
				t.Errorf("%s imports %s: only the core opens a kernel store", f, p)
			}
		}
	}
}
