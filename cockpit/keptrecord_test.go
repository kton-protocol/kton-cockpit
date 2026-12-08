package cockpit

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kton.dev/plankton/core"

	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
	"github.com/kton-protocol/kton-cockpit/internal/config"
	"github.com/kton-protocol/kton-cockpit/internal/gitops"
)

// keptFixture is a repository whose templates take a file field (evidence.report) beside describes.
func keptFixture(t *testing.T) (*testrepo.Repo, config.Raw, *Cockpit) {
	t.Helper()
	r := testrepo.New(t)
	raw := testrepo.DefaultConfig()
	raw.Claims.AllowedTemplates = append(raw.Claims.AllowedTemplates, "describes", "evidence")
	r.Write(t, filepath.Join(config.Dir, "templates", "evidence.json"),
		`{"name":"evidence","target":"either","predicate":"https://example.org/evidence","fields":{"report":{"type":"file","required":true}}}`)
	r.WriteConfig(t, raw)
	r.Use(t)
	return r, raw, New(Start{})
}

func gitTrack(t *testing.T, r *testrepo.Repo, rel string) {
	t.Helper()
	if out, err := exec.Command("git", "-C", r.Root, "add", "--", rel).CombinedOutput(); err != nil {
		t.Fatalf("git add %s: %v %s", rel, err, out)
	}
}

// readRecord reads a claim's record under dir (.kton/kept or .kton/local/kept); nil when there is none.
func readRecord(t *testing.T, dir, claim string) *KeptRecord {
	t.Helper()
	p, ok := keptRecordPath(dir, claim)
	if !ok {
		t.Fatalf("%s is not a claim id", claim)
	}
	b, err := os.ReadFile(p)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		t.Fatal(err)
	}
	var rec KeptRecord
	if err := json.Unmarshal(b, &rec); err != nil {
		t.Fatalf("%s: %v", p, err)
	}
	return &rec
}

func recordPaths(rec *KeptRecord) []string {
	var out []string
	if rec != nil {
		for _, f := range rec.Files {
			out = append(out, f.Path+":"+f.Where)
		}
	}
	return out
}

func askKeptOf(t *testing.T, c *Cockpit, ref string) *KeptAnswer {
	t.Helper()
	res, err := c.Ask(context.Background(), AskRequest{Query: "kept", Ref: ref})
	if err != nil {
		t.Fatalf("ask kept %s: %v", ref, err)
	}
	if res.Kept == nil {
		t.Fatalf("ask kept %s: no kept answer: %+v", ref, res)
	}
	return res.Kept
}

// A say records what it kept (SPEC §8): the shared record, committed with the claim, names only the files
// git tracks; this checkout's record names every file. An untracked file's name is never in the shared one.
// A tracked file not kept (too large, claims.keep off) is in the shared record with where no and the hash
// it was signed as.
func TestSay_RecordsWhatItKeptSharingOnlyTrackedPaths(t *testing.T) {
	ctx := context.Background()
	r, raw, c := keptFixture(t)
	cfg := r.Config(t)
	localDir := filepath.Join(cfg.LocalDir, "kept")

	r.Write(t, "data/tracked.csv", "a,b\n1,2\n")
	gitTrack(t, r, "data/tracked.csv")
	r.Write(t, "private-notes.env", "TOKEN=secret")
	res, err := c.Say(ctx, SayRequest{Subject: "data/tracked.csv", Template: "evidence", Fields: map[string]string{"report": "private-notes.env"}})
	if err != nil {
		t.Fatal(err)
	}
	local := readRecord(t, localDir, res.ClaimID)
	shared := readRecord(t, cfg.KeptDir, res.ClaimID)
	if got := strings.Join(recordPaths(local), " "); got != "data/tracked.csv:shared private-notes.env:local" {
		t.Errorf("the local record names every file: %q", got)
	}
	if got := strings.Join(recordPaths(shared), " "); got != "data/tracked.csv:shared" {
		t.Errorf("the shared record names the tracked file only: %q", got)
	}
	if shared == nil || shared.Claim != res.ClaimID || shared.Files[0].Hash != core.HashBytes([]byte("a,b\n1,2\n")) || shared.Files[0].Size != 8 {
		t.Errorf("the shared record carries the claim, the hash and the size: %+v", shared)
	}
	p, _ := keptRecordPath(cfg.KeptDir, res.ClaimID)
	if b, _ := os.ReadFile(p); strings.Contains(string(b), "private-notes") {
		t.Errorf("the untracked file's name is in the shared record:\n%s", b)
	}
	rel, _ := filepath.Rel(r.Root, p)
	out, err := exec.Command("git", "-C", r.Root, "show", "--name-only", "--format=", "HEAD").Output()
	if err != nil || !strings.Contains(string(out), filepath.ToSlash(rel)) {
		t.Errorf("the shared record is in the commit say made (%v):\n%s", err, out)
	}
	if strings.Contains(string(out), "local/kept") {
		t.Errorf("this checkout's record was committed:\n%s", out)
	}

	// Write-once: a second record for the same claim is not written over the first.
	if recordKept(ctx, cfg, res.ClaimID, []KeptFile{{Path: "other", Where: "shared"}}, nil) {
		t.Error("a record already there was written again")
	}
	if got := strings.Join(recordPaths(readRecord(t, localDir, res.ClaimID)), " "); got != "data/tracked.csv:shared private-notes.env:local" {
		t.Errorf("the local record was rewritten: %q", got)
	}

	// Only untracked files: no shared record at all, nothing under .kton/kept committed for it.
	r.Write(t, "scratch.txt", "untracked only")
	res, err = c.Say(ctx, SayRequest{Subject: "scratch.txt", Template: "describes", Fields: map[string]string{"value": "v"}})
	if err != nil {
		t.Fatal(err)
	}
	if rec := readRecord(t, cfg.KeptDir, res.ClaimID); rec != nil {
		t.Errorf("a say of an untracked file wrote a shared record: %+v", rec)
	}
	if rec := readRecord(t, localDir, res.ClaimID); len(rec.Files) != 1 || rec.Files[0].Where != "local" {
		t.Errorf("its local record: %+v", rec)
	}

	// Too large, tracked: in the shared record, not kept, with the hash it was signed as.
	raw.Claims.KeepMaxBytes = 4
	r.WriteConfig(t, raw)
	r.Write(t, "data/big.csv", "more than four bytes")
	gitTrack(t, r, "data/big.csv")
	res, err = c.Say(ctx, SayRequest{Subject: "data/big.csv", Template: "describes", Fields: map[string]string{"value": "v"}})
	if err != nil {
		t.Fatal(err)
	}
	shared = readRecord(t, cfg.KeptDir, res.ClaimID)
	if shared == nil || len(shared.Files) != 1 || shared.Files[0].Where != "no" || shared.Files[0].Why != whyTooLarge ||
		shared.Files[0].Hash != core.HashBytes([]byte("more than four bytes")) {
		t.Errorf("a tracked file over the limit: in the shared record, where no, with its signed hash: %+v", shared)
	}

	// Keeping off: the records are still written (where no), the shared one with tracked files only.
	raw.Claims.KeepMaxBytes, raw.Claims.Keep = 0, "off"
	r.WriteConfig(t, raw)
	r.Write(t, "data/off.csv", "keep is off")
	gitTrack(t, r, "data/off.csv")
	r.Write(t, "off-untracked.txt", "untracked, keep off")
	res, err = c.Say(ctx, SayRequest{Subject: "data/off.csv", Template: "evidence", Fields: map[string]string{"report": "off-untracked.txt"}})
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(recordPaths(readRecord(t, cfg.KeptDir, res.ClaimID)), " "); got != "data/off.csv:no" {
		t.Errorf("keep off: the shared record names the tracked file, where no: %q", got)
	}
	if got := strings.Join(recordPaths(readRecord(t, localDir, res.ClaimID)), " "); got != "data/off.csv:no off-untracked.txt:no" {
		t.Errorf("keep off: the local record names both: %q", got)
	}
}

// A batch records what each claim kept, as one say does, and commits the shared records.
func TestSayBatch_RecordsWhatEachClaimKept(t *testing.T) {
	ctx := context.Background()
	r, _, c := keptFixture(t)
	cfg := r.Config(t)
	r.Write(t, "data/one.csv", "one")
	gitTrack(t, r, "data/one.csv")
	r.Write(t, "two.txt", "two, untracked")
	batch, err := c.SayBatch(ctx, SayBatchRequest{Claims: []SayRequest{
		{Subject: "data/one.csv", Template: "describes", Fields: map[string]string{"value": "v"}},
		{Subject: "two.txt", Template: "describes", Fields: map[string]string{"value": "v"}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	one, two := batch.Claims[0].ClaimID, batch.Claims[1].ClaimID
	if got := strings.Join(recordPaths(readRecord(t, cfg.KeptDir, one)), " "); got != "data/one.csv:shared" {
		t.Errorf("the first claim's shared record: %q", got)
	}
	if rec := readRecord(t, cfg.KeptDir, two); rec != nil {
		t.Errorf("the untracked file's claim has a shared record: %+v", rec)
	}
	if got := strings.Join(recordPaths(readRecord(t, filepath.Join(cfg.LocalDir, "kept"), two)), " "); got != "two.txt:local" {
		t.Errorf("the second claim's local record: %q", got)
	}
	p, _ := keptRecordPath(cfg.KeptDir, one)
	rel, _ := filepath.Rel(r.Root, p)
	if out, _ := exec.Command("git", "-C", r.Root, "show", "--name-only", "--format=", "HEAD").Output(); !strings.Contains(string(out), filepath.ToSlash(rel)) {
		t.Errorf("the batch's commit has the shared record:\n%s", out)
	}
}

// ask kept (SPEC §9.12) reads this checkout's record, else the shared one, else says none; per file it
// compares the working copy with the hash, says whether the signed bytes are here and whether the claim
// carries the hash.
func TestAskKept_SaysHowEachFileStands(t *testing.T) {
	ctx := context.Background()
	r, _, c := keptFixture(t)
	cfg := r.Config(t)
	r.Write(t, "data/tracked.csv", "signed")
	gitTrack(t, r, "data/tracked.csv")
	r.Write(t, "notes.txt", "untracked")
	res, err := c.Say(ctx, SayRequest{Subject: "data/tracked.csv", Template: "evidence", Fields: map[string]string{"report": "notes.txt"}})
	if err != nil {
		t.Fatal(err)
	}
	id := res.ClaimID
	h := core.HashBytes([]byte("signed"))

	k := askKeptOf(t, c, id)
	if k.Claim != id || k.Record != "local" || len(k.Files) != 2 {
		t.Fatalf("this checkout signed it: its local record, both files: %+v", k)
	}
	f := k.Files[0]
	if f.Path != "data/tracked.csv" || f.Hash != h || f.Where != "shared" || f.Current != "same" || !f.Here || !f.Signed {
		t.Errorf("the tracked subject: same, here, signed: %+v", f)
	}
	if n := k.Files[1]; n.Path != "notes.txt" || n.Where != "local" || n.Current != "same" || !n.Here {
		t.Errorf("the untracked file: kept local, same, here: %+v", n)
	}

	r.Write(t, "data/tracked.csv", "edited since")
	if f := askKeptOf(t, c, id).Files[0]; f.Current != "changed" || !f.Here {
		t.Errorf("an edited file is changed, its signed bytes still here: %+v", f)
	}
	if err := os.Remove(filepath.Join(r.Root, "data", "tracked.csv")); err != nil {
		t.Fatal(err)
	}
	if f := askKeptOf(t, c, id).Files[0]; f.Current != "gone" {
		t.Errorf("a deleted file is gone: %+v", f)
	}
	// A link where the file was is gone too: it is never followed.
	outside := filepath.Join(t.TempDir(), "outside")
	if err := os.WriteFile(outside, []byte("signed"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(r.Root, "data", "tracked.csv")); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
	if f := askKeptOf(t, c, id).Files[0]; f.Current != "gone" {
		t.Errorf("a link out of the repository is gone, not followed: %+v", f)
	}
	// A link inside the repository to the signed bytes is gone as well: say never keeps a link, so a link
	// is never the file it signed.
	r.Write(t, "data/inside.csv", "signed")
	link := filepath.Join(r.Root, "data", "tracked.csv")
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("inside.csv", link); err != nil {
		t.Fatal(err)
	}
	if f := askKeptOf(t, c, id).Files[0]; f.Current != "gone" {
		t.Errorf("a link inside the repository is gone: %+v", f)
	}
	if err := os.Rename(filepath.Join(r.Root, "notes.txt"), filepath.Join(r.Root, "notes.moved")); err != nil {
		t.Fatal(err)
	}
	if f := askKeptOf(t, c, id).Files[1]; f.Current != "gone" {
		t.Errorf("a moved file is gone: %+v", f)
	}

	// The signed bytes leave the shared store: not here.
	hx := strings.TrimPrefix(h, "sha256:")
	if err := os.Remove(filepath.Join(cfg.BlobsDir, hx[:2], hx)); err != nil {
		t.Fatal(err)
	}
	if f := askKeptOf(t, c, id).Files[0]; f.Here {
		t.Errorf("bytes no store holds are not here: %+v", f)
	}

	// Without the local record: the shared one, tracked files only.
	lp, _ := keptRecordPath(filepath.Join(cfg.LocalDir, "kept"), id)
	if err := os.Remove(lp); err != nil {
		t.Fatal(err)
	}
	k = askKeptOf(t, c, id)
	if k.Record != "shared" || len(k.Files) != 1 || k.Files[0].Path != "data/tracked.csv" {
		t.Errorf("another checkout reads the shared record, tracked files only: %+v", k)
	}
	// Without either: none.
	sp, _ := keptRecordPath(cfg.KeptDir, id)
	if err := os.Remove(sp); err != nil {
		t.Fatal(err)
	}
	if k = askKeptOf(t, c, id); k.Record != "none" || len(k.Files) != 0 {
		t.Errorf("no record: none: %+v", k)
	}
}

// A record's hash the claim does not carry is not signed, and a path out of the repository is never read,
// neither as written nor through a linked folder.
func TestAskKept_ARecordIsCheckedAgainstTheClaim(t *testing.T) {
	ctx := context.Background()
	r, _, c := keptFixture(t)
	cfg := r.Config(t)
	r.Write(t, "data/a.csv", "a")
	gitTrack(t, r, "data/a.csv")
	res, err := c.Say(ctx, SayRequest{Subject: "data/a.csv", Template: "describes", Fields: map[string]string{"value": "v"}})
	if err != nil {
		t.Fatal(err)
	}
	lp, _ := keptRecordPath(filepath.Join(cfg.LocalDir, "kept"), res.ClaimID)
	other := core.HashBytes([]byte("not signed"))
	forged, _ := json.Marshal(KeptRecord{Claim: res.ClaimID, Files: []KeptFile{
		{Path: "data/a.csv", Hash: other, Where: "shared"},
		{Path: "../outside.txt", Hash: core.HashBytes([]byte("a")), Where: "shared"},
		{Path: "via/a.csv", Hash: core.HashBytes([]byte("a")), Where: "shared"},
	}})
	// via is a linked folder that leads out of the repository, to a file with the signed bytes.
	out := t.TempDir()
	if err := os.WriteFile(filepath.Join(out, "a.csv"), []byte("a"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(out, filepath.Join(r.Root, "via")); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
	if err := os.WriteFile(lp, forged, 0o644); err != nil {
		t.Fatal(err)
	}
	k := askKeptOf(t, c, res.ClaimID)
	if f := k.Files[0]; f.Signed || f.Current != "changed" {
		t.Errorf("a hash the claim does not carry: not signed: %+v", f)
	}
	if f := k.Files[1]; f.Current != "" {
		t.Errorf("a path out of the repository is not looked at: %+v", f)
	}
	if f := k.Files[2]; f.Current != "gone" {
		t.Errorf("a file through a linked folder out of the repository is not read: %+v", f)
	}
}

// ask kept takes a unique start of a claim id, and refuses one that names none or several.
func TestAskKept_TakesAUniqueShortIDAndRefusesOthers(t *testing.T) {
	ctx := context.Background()
	r, _, c := keptFixture(t)
	cfg := r.Config(t)
	r.Write(t, "data/a.csv", "a")
	gitTrack(t, r, "data/a.csv")
	res, err := c.Say(ctx, SayRequest{Subject: "data/a.csv", Template: "describes", Fields: map[string]string{"value": "v"}})
	if err != nil {
		t.Fatal(err)
	}
	hx := strings.TrimPrefix(res.ClaimID, "sha256:")
	for _, ref := range []string{res.ClaimID[:7+12], hx[:12], strings.ToUpper(res.ClaimID)} {
		if k := askKeptOf(t, c, ref); k.Claim != res.ClaimID || k.Record != "local" {
			t.Errorf("%s: resolves to the claim: %+v", ref, k)
		}
	}
	refused := func(ref, want string) {
		t.Helper()
		_, err := c.Ask(ctx, AskRequest{Query: "kept", Ref: ref})
		var rf *Refusal
		if !errors.As(err, &rf) || rf.Code != "argument" || !strings.Contains(rf.Reason, want) {
			t.Errorf("%q: refused, saying %q: %v", ref, want, err)
		}
	}
	unknown := "sha256:" + strings.Repeat("0", 10)
	if strings.HasPrefix(res.ClaimID, unknown) {
		t.Skip("the claim begins with ten zeros")
	}
	refused(unknown, "no claim")
	refused("sha256:abc", "at least its first six")
	refused("", "requires ref")
	// Two records whose ids begin alike: the start of both is refused, naming them.
	a, b := "sha256:"+strings.Repeat("ab", 31)+"01", "sha256:"+strings.Repeat("ab", 31)+"02"
	for _, id := range []string{a, b} {
		if _, err := writeOnce(must(keptRecordPath(filepath.Join(cfg.LocalDir, "kept"), id)), KeptRecord{Claim: id}); err != nil {
			t.Fatal(err)
		}
	}
	refused("sha256:abababab", "is the start of 2 claims")
	if k := askKeptOf(t, c, a[:len(a)-1]+"1"); k.Claim != a {
		t.Errorf("the whole id of one of them: %+v", k)
	}
	if _, err := c.Ask(ctx, AskRequest{Query: "kept", Ref: res.ClaimID, Filter: &AskFilter{Signer: "me"}}); err == nil {
		t.Error("a filter beside kept is refused")
	}
}

func must(p string, ok bool) string {
	if !ok {
		panic("not a claim id")
	}
	return p
}

// The command line prints one line per file, and --json the answer.
func TestShell_AskKeptPrintsOneLinePerFile(t *testing.T) {
	ctx := context.Background()
	r, _, c := keptFixture(t)
	r.Write(t, "data/a.csv", "a")
	gitTrack(t, r, "data/a.csv")
	res, err := c.Say(ctx, SayRequest{Subject: "data/a.csv", Template: "describes", Fields: map[string]string{"value": "v"}})
	if err != nil {
		t.Fatal(err)
	}
	out, code := r.Cockpit(t, "ask", "kept", res.ClaimID[:19])
	if code != 0 || !strings.Contains(out, "this checkout's record") || !strings.Contains(out, "same") || !strings.Contains(out, "signed bytes here") || !strings.Contains(out, "data/a.csv") {
		t.Errorf("ask kept: %d\n%s", code, out)
	}
	out, code = r.Cockpit(t, "ask", "kept", res.ClaimID, "--json")
	var ans AskResult
	if code != 0 || json.Unmarshal([]byte(out), &ans) != nil || ans.Kept == nil || ans.Kept.Files[0].Current != "same" {
		t.Errorf("ask kept --json: %d\n%s", code, out)
	}
}

// A say whose commit meets git's lock leaves its claim pending, and the next say commits it. Its shared
// record and kept bytes go with that next say too, even when the next say keeps nothing shared itself (an
// untracked subject): a record left untracked made readers answer record none (kton-review F1 on #442).
func TestSay_ARecordLeftByAPendingSayGoesWithTheNext(t *testing.T) {
	ctx := context.Background()
	r, _, c := keptFixture(t)
	r.Write(t, "data/tracked.csv", "a,b\n1,2\n")
	gitTrack(t, r, "data/tracked.csv")
	undo := gitops.SetLockWaitForTest(300 * time.Millisecond)
	lock := filepath.Join(r.Root, ".git", "index.lock")
	if err := os.WriteFile(lock, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := c.Say(ctx, SayRequest{Subject: "data/tracked.csv", Template: "describes", Fields: map[string]string{"value": "v"}})
	if err != nil || res.Pending == nil {
		t.Fatalf("want the first say pending: %+v, %v", res, err)
	}
	if err := os.Remove(lock); err != nil {
		t.Fatal(err)
	}
	undo()
	r.Write(t, "scratch.txt", "untracked")
	if _, err := c.Say(ctx, SayRequest{Subject: "scratch.txt", Template: "describes", Fields: map[string]string{"value": "w"}}); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command("git", "-C", r.Root, "status", "--porcelain", "--", ".kton/kept", ".kton/blobs").CombinedOutput()
	if err != nil {
		t.Fatalf("git status: %v %s", err, out)
	}
	if s := strings.TrimSpace(string(out)); s != "" {
		t.Fatalf("want the pending say's record and bytes committed by the next say, still uncommitted:\n%s", s)
	}
}

// A record is read only when it names the claim asked for, only as a regular file (never through a link),
// and a start of an id shorter than six hex digits is refused (kton-review N5-N7 on #442).
func TestAskKept_ARecordIsReadOnlyAsItself(t *testing.T) {
	ctx := context.Background()
	r, _, c := keptFixture(t)
	cfg := r.Config(t)
	local := filepath.Join(cfg.LocalDir, "kept")
	a, b := "sha256:"+strings.Repeat("cd", 32), "sha256:"+strings.Repeat("ef", 32)
	// N5: a record at a's place that names b is not a's record.
	if _, err := writeOnce(must(keptRecordPath(local, a)), KeptRecord{Claim: b, Files: []KeptFile{{Path: "x", Where: "no"}}}); err != nil {
		t.Fatal(err)
	}
	if k := askKeptOf(t, c, a); k.Record != "none" || len(k.Files) != 0 {
		t.Errorf("a record naming another claim was read: %+v", k)
	}
	// N7: a record that is a link to a good record is not read.
	good := filepath.Join(t.TempDir(), "good.json")
	raw, _ := json.Marshal(KeptRecord{Claim: b, Files: []KeptFile{{Path: "y", Where: "no"}}})
	if err := os.WriteFile(good, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	p := must(keptRecordPath(local, b))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(good, p); err != nil {
		t.Fatal(err)
	}
	if k := askKeptOf(t, c, b); k.Record != "none" {
		t.Errorf("a record read through a link: %+v", k)
	}
	// N6: five hex digits are not enough.
	_, err := c.Ask(ctx, AskRequest{Query: "kept", Ref: "sha256:efefe"})
	var rf *Refusal
	if !errors.As(err, &rf) || rf.Code != "argument" {
		t.Errorf("a five-digit start was not refused: %v", err)
	}
}

// The batch path does as say does: a record and bytes a pending say left behind go with the next batch, even
// one that keeps nothing shared itself (kton-review N8 on #442).
func TestSayBatch_ARecordLeftByAPendingSayGoesWithTheNext(t *testing.T) {
	ctx := context.Background()
	r, _, c := keptFixture(t)
	r.Write(t, "data/tracked.csv", "a,b\n1,2\n")
	gitTrack(t, r, "data/tracked.csv")
	undo := gitops.SetLockWaitForTest(300 * time.Millisecond)
	lock := filepath.Join(r.Root, ".git", "index.lock")
	if err := os.WriteFile(lock, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := c.Say(ctx, SayRequest{Subject: "data/tracked.csv", Template: "describes", Fields: map[string]string{"value": "v"}})
	if err != nil || res.Pending == nil {
		t.Fatalf("want the first say pending: %+v, %v", res, err)
	}
	if err := os.Remove(lock); err != nil {
		t.Fatal(err)
	}
	undo()
	r.Write(t, "scratch.txt", "untracked")
	if _, err := c.SayBatch(ctx, SayBatchRequest{Claims: []SayRequest{
		{Subject: "scratch.txt", Template: "describes", Fields: map[string]string{"value": "w"}},
	}}); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command("git", "-C", r.Root, "status", "--porcelain", "--", ".kton/kept", ".kton/blobs").CombinedOutput()
	if err != nil {
		t.Fatalf("git status: %v %s", err, out)
	}
	if s := strings.TrimSpace(string(out)); s != "" {
		t.Fatalf("want the pending say's record and bytes committed by the next batch, still uncommitted:\n%s", s)
	}
}
