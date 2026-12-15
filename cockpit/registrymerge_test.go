package cockpit

// What a repository's registries look like to git (P4 finding G1, kton 15.12.): the stores' numbering,
// peers.json and locks are this checkout's own and never committed; plankton's material file merges as a
// union, so two branches' publishes merge into main.

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit/backend"
	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
	"github.com/kton-protocol/kton-cockpit/internal/gitops"
)

// publishNamed publishes one result whose bytes carry name, so two branches publish two records.
func publishNamed(t *testing.T, r *testrepo.Repo, name string) PublishResult {
	t.Helper()
	in := r.Write(t, "data/"+name+"-in.csv", "id,value\n1,"+name+"\n")
	out := r.Write(t, "data/"+name+"-out.csv", "id,result\n1,"+name+name+"\n")
	result, res, err := Publish(context.Background(), nil, PublishRequest{
		Inputs: []string{in}, Outputs: []string{out}, Cmd: "double " + in,
	})
	if err != nil || result.IsError {
		t.Fatalf("publish %s: %v %+v", name, err, errText(result))
	}
	return res
}

// headFiles is what HEAD's commit changed, as git show --name-status prints it.
func headFiles(t *testing.T, r *testrepo.Repo) string {
	t.Helper()
	return gitIn(t, r.Root, "show", "--name-status", "--format=", "HEAD")
}

// A fresh repository's writes never commit the stores' numbering or bookkeeping: after a publish and a say
// neither .seq nor peers.json is tracked, though the stores keep their .seq here.
func TestRegistryFiles_AFreshRepositoryNeverCommitsTheLocalFiles(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	pub := publishNamed(t, r, "fresh")
	sayWorkingOn(t, pub.FotonID)
	for _, f := range r.TrackedFiles(t) {
		if gitops.LocalOnly(f) {
			t.Errorf("%s is committed", f)
		}
	}
	for _, f := range []string{".kton/plankton/.seq", ".kton/nekton/.seq"} {
		if _, err := os.Stat(filepath.Join(r.Root, f)); err != nil {
			t.Errorf("the store's own %s is gone: %v", f, err)
		}
	}
	if st := gitIn(t, r.Root, "status", "--porcelain", "--", ".kton"); st != "" {
		t.Errorf("the writes left .kton/ changed or untracked:\n%s", st)
	}
}

// A repository an older cockpit wrote (its .gitignore without the new lines, no .gitattributes, .seq and
// peers.json committed) is brought up to date by its next write: the commit of that write removes them
// from the index and carries both files, the files stay here, and one line says so, once.
func TestRegistryFiles_AnExistingRepositoryIsBroughtUpToDateWithItsNextWrite(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	sayWorkingOn(t, "urn:example:first")
	// The state an older cockpit left: the old .gitignore, no .gitattributes, the local files committed.
	old := "# .kton/.gitignore\n/local/\n.*.lock\n"
	r.Write(t, ".kton/.gitignore", old)
	if err := os.Remove(filepath.Join(r.Root, ".kton", ".gitattributes")); err != nil {
		t.Fatal(err)
	}
	r.Write(t, ".kton/nekton/peers.json", "{}\n")
	gitIn(t, r.Root, "add", "-A", "--", ".kton/.gitignore", ".kton/.gitattributes")
	gitIn(t, r.Root, "add", "-f", "--", ".kton/nekton/.seq", ".kton/nekton/peers.json")
	gitIn(t, r.Root, "commit", "--quiet", "-m", "an older cockpit's commit")
	seq, err := os.ReadFile(filepath.Join(r.Root, ".kton", "nekton", ".seq"))
	if err != nil {
		t.Fatal(err)
	}

	var buf bytes.Buffer
	was := warnOut
	warnOut = &buf
	defer func() { warnOut = was }()
	id := sayWorkingOn(t, "urn:example:second")

	files := headFiles(t, r)
	for _, want := range []string{"D\t.kton/nekton/.seq", "D\t.kton/nekton/peers.json", "M\t.kton/.gitignore", "A\t.kton/.gitattributes"} {
		if !strings.Contains(files, want) {
			t.Errorf("the write's commit lacks %q:\n%s", want, files)
		}
	}
	if !strings.Contains(files, ".nekton.jsonl") {
		t.Errorf("the claim is not in the same commit:\n%s", files)
	}
	if tracked := gitIn(t, r.Root, "ls-files", "--", ".kton/nekton/.seq", ".kton/nekton/peers.json"); tracked != "" {
		t.Errorf("still tracked: %s", tracked)
	}
	if now, err := os.ReadFile(filepath.Join(r.Root, ".kton", "nekton", ".seq")); err != nil || len(now) == 0 {
		t.Errorf("the store's .seq is gone from this checkout: %v (it was %q)", err, seq)
	}
	if _, err := os.Stat(filepath.Join(r.Root, ".kton", "nekton", "peers.json")); err != nil {
		t.Errorf("peers.json is gone from this checkout: %v", err)
	}
	gi, _ := os.ReadFile(filepath.Join(r.Root, ".kton", ".gitignore"))
	if !strings.HasPrefix(string(gi), old) || !strings.Contains(string(gi), "/nekton/.seq\n") {
		t.Errorf("the .gitignore was not extended in place:\n%s", gi)
	}
	if !strings.Contains(buf.String(), "stopped sharing .kton/nekton/.seq, .kton/nekton/peers.json") {
		t.Errorf("the write did not say what it changed: %q", buf.String())
	}
	if st := gitIn(t, r.Root, "status", "--porcelain", "--", ".kton"); st != "" {
		t.Errorf(".kton/ left changed:\n%s", st)
	}
	if b, err := exec.Command("git", "-C", r.Root, "grep", "-l", id, "HEAD", "--", ".kton/nekton").Output(); err != nil || len(b) == 0 {
		t.Errorf("the claim %s is not in the write's commit: %v", id, err)
	}
	buf.Reset()
	sayWorkingOn(t, "urn:example:third")
	if buf.Len() != 0 {
		t.Errorf("a second write said it again: %q", buf.String())
	}
}

// Two branches that each publish merge into main without a conflict: the records are one file each,
// plankton's material file merges as a union (both sides' lines are kept), and neither .seq is committed.
func TestRegistryFiles_TwoBranchesPublishesMergeCleanly(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	publishNamed(t, r, "base")
	gitIn(t, r.Root, "checkout", "--quiet", "-b", "x")
	px := publishNamed(t, r, "x")
	gitIn(t, r.Root, "checkout", "--quiet", "main")
	pm := publishNamed(t, r, "main")

	merge := exec.Command("git", "-c", "user.name=t", "-c", "user.email=t@t", "merge", "--quiet", "--no-edit", "x")
	merge.Dir = r.Root
	if out, err := merge.CombinedOutput(); err != nil {
		t.Fatalf("git merge: %v (conflicts: %s)\n%s", err, gitIn(t, r.Root, "diff", "--name-only", "--diff-filter=U"), out)
	}
	material, _ := os.ReadFile(filepath.Join(r.Root, ".kton", "plankton", "objects", "material.jsonl"))
	for _, side := range []string{"x", "main~1"} {
		for _, line := range strings.Split(gitIn(t, r.Root, "show", side+":.kton/plankton/objects/material.jsonl"), "\n") {
			if !bytes.Contains(material, []byte(line)) {
				t.Errorf("the merged material file lacks %s's line %.60s", side, line)
			}
		}
	}
	for _, id := range []string{px.FotonID, pm.FotonID} {
		if _, out, err := Ask(context.Background(), nil, AskRequest{Query: "record", Ref: id}); err != nil || out.Record == nil {
			t.Errorf("record %s does not read after the merge: %v", id, err)
		}
	}
	if tracked := gitIn(t, r.Root, "ls-files", "--", ".kton/plankton/.seq", ".kton/nekton/.seq"); tracked != "" {
		t.Errorf("the stores' numbering is committed: %s", tracked)
	}
}

// A registry without .seq (a clone: the numbering is not committed) is in the feed, numbered in the order of
// its files; asked again from the cursor with nothing changed, nothing comes twice.
func TestRegistryFiles_TheFeedReadsAStoreWithoutItsNumbering(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	pub := publishNamed(t, r, "feed")
	if err := os.Remove(filepath.Join(r.Root, ".kton", "plankton", ".seq")); err != nil {
		t.Fatal(err)
	}
	_, out, err := Ask(context.Background(), nil, AskRequest{Query: "feed"})
	if err != nil || out.Feed == nil {
		t.Fatalf("ask feed: %v %+v", err, out)
	}
	found := false
	for _, rec := range out.Feed.Records {
		found = found || rec.ID == pub.FotonID
	}
	if !found {
		t.Fatalf("the record is not in the feed: %+v", out.Feed.Records)
	}
	_, again, err := Ask(context.Background(), nil, AskRequest{Query: "feed", Cursor: out.Feed.Cursor})
	if err != nil || again.Feed == nil || len(again.Feed.Records) != 0 {
		t.Errorf("from the cursor, unchanged: want nothing, got %v %+v", err, again.Feed)
	}
}

// cockpit sync brings an older repository up to date before it merges, in a commit it then shares: the
// merge takes the union lines and no local file is tracked.
func TestRegistryFiles_SyncBringsAnOlderRepositoryUpToDateFirst(t *testing.T) {
	ctx := context.Background()
	r := testrepo.New(t)
	r.Use(t)
	sayWorkingOn(t, "urn:example:first")
	cfg := r.Config(t)
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "url."+r.Origin+".insteadOf")
	t.Setenv("GIT_CONFIG_VALUE_0", "git@github.com:"+testrepo.Owner+"/"+testrepo.Name+".git")
	if err := os.Remove(filepath.Join(r.Root, ".kton", ".gitattributes")); err != nil {
		t.Fatal(err)
	}
	gitIn(t, r.Root, "add", "-A", "--", ".kton/.gitattributes")
	gitIn(t, r.Root, "add", "-f", "--", ".kton/nekton/.seq")
	gitIn(t, r.Root, "commit", "--quiet", "-m", "an older cockpit's commit")

	got, err := cfg.Backend.(backend.Syncer).Sync(ctx, cfg.Repo)
	if err != nil || got.Rejected {
		t.Fatalf("sync: %v %s", err, got.Reason)
	}
	if len(got.Notes) != 1 || !strings.Contains(got.Notes[0], "stopped sharing .kton/nekton/.seq") {
		t.Errorf("sync did not say what it changed: %q", got.Notes)
	}
	if files := headFiles(t, r); files != "A\t.kton/.gitattributes\nD\t.kton/nekton/.seq" {
		t.Errorf("the commit holds:\n%s", files)
	}
	if !r.OriginContains(t, r.HeadSHA(t)) {
		t.Error("the commit was not shared")
	}
}
