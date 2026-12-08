package cockpit

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	nregistry "kton.dev/nekton/registry"
	"kton.dev/plankton/core"

	"github.com/kton-protocol/kton-cockpit/internal/binaries"
	"github.com/kton-protocol/kton-cockpit/internal/config"
	"github.com/kton-protocol/kton-cockpit/internal/repofile"
)

// A say records what it kept, per claim, so a reader who did not make the say learns the files a claim is
// about, where their signed bytes are, and whether the working copy still holds them (ui-shell 45490f23,
// B11, W8). The record is not signed: it is the cockpit's note beside the claim, and its hashes are
// checked against the claim when it is read (ask kept).
//
// Two records per claim, each written once and never rewritten:
//   - .kton/kept/<hh>/<hex>.json, shared, committed and pushed with the claim: only the files git tracks
//     (kept shared, or not kept although git tracks them, e.g. too large). The name of a file git does not
//     track is never in it: an untracked .env's name stays in this checkout, as its bytes do.
//   - .kton/local/kept/<hh>/<hex>.json, this checkout's: every file the say listed.

// KeptRecord is what a say kept for one claim.
type KeptRecord struct {
	Claim string     `json:"claim"`
	Files []KeptFile `json:"files"`
}

// keptRecordPath is the record of claim under dir, false when claim is not a sha256 id.
func keptRecordPath(dir, claim string) (string, bool) {
	norm, ok := core.NormalizeContentHash(claim)
	if !ok {
		return "", false
	}
	hx := strings.TrimPrefix(norm, "sha256:")
	return filepath.Join(dir, hx[:2], hx+".json"), true
}

// recordKept writes the records of claim from what keepSigned returned; want is the hash each file was
// signed as where the say knows it (the subject's). It reports whether a shared record was written, which
// the caller persists with the claim. A record that cannot be written is left out: the claim is signed and
// stored already, and the say's answer says what was kept.
func recordKept(ctx context.Context, cfg *config.Config, claim string, kept []KeptFile, want map[string]string) bool {
	if len(kept) == 0 {
		return false
	}
	all := make([]KeptFile, len(kept))
	copy(all, kept)
	var shared []KeptFile
	for i, f := range all {
		// Not kept although the bytes were the signed ones: the record still says what they were signed as.
		if f.Hash == "" && (f.Why == whyKeepOff || f.Why == whyTooLarge) {
			if h, ok := core.NormalizeContentHash(want[f.Path]); ok {
				all[i].Hash = h
			}
		}
		if inSharedRecord(ctx, cfg, all[i]) {
			shared = append(shared, all[i])
		}
	}
	if p, ok := keptRecordPath(filepath.Join(cfg.LocalDir, "kept"), claim); ok {
		_, _ = writeOnce(p, KeptRecord{Claim: claim, Files: all})
	}
	if len(shared) == 0 {
		return false
	}
	p, ok := keptRecordPath(cfg.KeptDir, claim)
	if !ok {
		return false
	}
	wrote, err := writeOnce(p, KeptRecord{Claim: claim, Files: shared})
	return wrote && err == nil
}

// inSharedRecord: a file kept in the shared store, or one not kept whose path git tracks. A file kept in
// this checkout only (git does not track it) is never named in the shared record.
func inSharedRecord(ctx context.Context, cfg *config.Config, f KeptFile) bool {
	switch f.Where {
	case "shared":
		return true
	case "no":
		p := filepath.FromSlash(f.Path)
		return !filepath.IsAbs(p) && filepath.IsLocal(p) && trackedByGit(ctx, cfg, f.Path)
	}
	return false
}

// writeOnce writes rec to path through a temporary file and a rename, unless path exists: a record is
// written once per claim. It reports whether it wrote.
func writeOnce(path string, rec KeptRecord) (bool, error) {
	if _, err := os.Lstat(path); err == nil {
		return false, nil
	}
	b, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		return false, err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return false, err
	}
	tmp, err := os.CreateTemp(dir, ".kept-*")
	if err != nil {
		return false, err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(append(b, '\n')); err != nil {
		tmp.Close()
		return false, err
	}
	if err := tmp.Close(); err != nil {
		return false, err
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return false, err
	}
	return true, nil
}

// KeptAnswer is the answer to query "kept" (SPEC §9.12): the files a claim is about, as the say that
// signed it recorded them, and how each stands now.
type KeptAnswer struct {
	Claim string `json:"claim"`
	// Record is the record read: "local" (this checkout made the say), "shared" (committed with the
	// claim; files git tracks only) or "none" (no record here: signed before records were written, or
	// by a checkout that kept nothing git tracks).
	Record string      `json:"record"`
	Files  []KeptState `json:"files"`
}

// KeptState is one file of a record, and how it stands now.
type KeptState struct {
	KeptFile
	// Current compares the working copy at path with hash: "same", "changed", or "gone" (missing, not a
	// regular file, a link); "" when the record has no hash or path is not a path in the repository.
	Current string `json:"current,omitempty"`
	// Here: a copy named by the hash is in this checkout's content stores now (.kton/blobs or
	// .kton/local/blobs); its bytes are not hashed here, so a reader checks them before it opens them.
	Here bool `json:"here"`
	// Signed: the claim, in this repository's registry, carries the hash. It covers the hash, never the
	// path: the path is always the record's word (a record is not signed, and anyone who can push could
	// bind a signed hash to another path), so "same" says this path holds the signed bytes, and "changed"
	// names a path the claim may never have been about (kton-review N3 on #442).
	Signed bool `json:"signed"`
}

// askKept answers query "kept": a read of the records and the working copy, without the index.
func askKept(ctx context.Context, cfg *config.Config, in AskRequest) (*AskResult, error) {
	switch {
	case in.Ref == "":
		return nil, Refuse("argument", "SPEC §9.12", "query kept requires ref: the claim id, or a unique start of it")
	case len(in.Refs) > 0 || in.Sparql != "" || in.Cursor != "":
		return nil, Refuse("argument", "SPEC §9.12", "query kept takes one claim id as ref, nothing else")
	case in.Filter.Active():
		return nil, Refuse("filter.invalid", "SPEC §9.12", "query kept takes no filter")
	}
	own, _ := binaries.OpenNektonSource(cfg.NektonDir)
	id, msg := resolveKeptClaim(cfg, own, in.Ref)
	if msg != "" {
		return nil, Refuse("argument", "SPEC §9.12", "%s", msg)
	}
	ans := KeptAnswer{Claim: id, Record: "none", Files: []KeptState{}}
	var rec *KeptRecord
	for _, where := range []struct{ name, dir string }{{"local", filepath.Join(cfg.LocalDir, "kept")}, {"shared", cfg.KeptDir}} {
		if rec = readKeptRecord(where.dir, id); rec != nil {
			ans.Record = where.name
			break
		}
	}
	var signed map[string]bool
	if own != nil {
		signed = signedHashes(own, id)
	}
	var lines []string
	if rec != nil {
		for _, f := range rec.Files {
			s := KeptState{KeptFile: f}
			if h, ok := core.NormalizeContentHash(f.Hash); ok {
				s.Hash = h
				s.Current = currentOf(cfg, f.Path, h)
				s.Here = keptHere(cfg, h)
				s.Signed = signed[h]
			} else {
				s.Hash = ""
			}
			ans.Files = append(ans.Files, s)
			lines = append(lines, f.Path)
		}
	}
	return &AskResult{Query: in.Query, Ref: id, Raw: strings.Join(lines, "\n"), Kept: &ans, FilterApplied: (&AskFilter{}).Describe()}, nil
}

// resolveKeptClaim takes a whole claim id, or a start of one (at least six hex digits, with or without
// sha256:) that names exactly one claim of this repository's registry or one record here. A short id that
// names none, or several, is refused, naming them; a whole id is taken as it is (a claim of a federation
// source has no record here, and the answer says so).
func resolveKeptClaim(cfg *config.Config, own *nregistry.Registry, ref string) (id, refusal string) {
	if norm, ok := core.NormalizeContentHash(ref); ok {
		return norm, ""
	}
	prefix := strings.ToLower(strings.TrimRight(strings.TrimSpace(ref), ".…"))
	hx := strings.TrimPrefix(prefix, "sha256:")
	if len(hx) < 6 || strings.Trim(hx, "0123456789abcdef") != "" {
		return "", "ref " + strconv.Quote(ref) + " is not a claim id: give sha256:<hex>, or at least its first six hex digits"
	}
	prefix = "sha256:" + hx
	seen := map[string]bool{}
	if own != nil {
		for _, r := range own.RawRecords() {
			if c := strings.ToLower(r.ClaimID); strings.HasPrefix(c, prefix) {
				seen[c] = true
			}
		}
	}
	for _, dir := range []string{filepath.Join(cfg.LocalDir, "kept"), cfg.KeptDir} {
		entries, _ := os.ReadDir(filepath.Join(dir, hx[:2]))
		for _, e := range entries {
			name := strings.TrimSuffix(e.Name(), ".json")
			if norm, ok := core.NormalizeContentHash(name); ok && name+".json" == e.Name() && strings.HasPrefix(norm, prefix) {
				seen[norm] = true
			}
		}
	}
	ids := make([]string, 0, len(seen))
	for c := range seen {
		ids = append(ids, c)
	}
	sort.Strings(ids)
	switch len(ids) {
	case 1:
		return ids[0], ""
	case 0:
		return "", "no claim of this repository's registry and no record here begins with " + prefix + " (federation sources are not searched): give the whole id"
	}
	return "", strconv.Quote(ref) + " is the start of " + strconv.Itoa(len(ids)) + " claims (" + strings.Join(ids, ", ") + "): give more of it"
}

// readKeptRecord reads claim's record under dir: a regular file (never a link) whose claim is claim; nil
// when there is none, or it is not one.
func readKeptRecord(dir, claim string) *KeptRecord {
	p, ok := keptRecordPath(dir, claim)
	if !ok {
		return nil
	}
	if st, err := os.Lstat(p); err != nil || !st.Mode().IsRegular() {
		return nil
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return nil
	}
	var rec KeptRecord
	if json.Unmarshal(b, &rec) != nil {
		return nil
	}
	if norm, ok := core.NormalizeContentHash(rec.Claim); !ok || norm != claim {
		return nil
	}
	return &rec
}

// currentOf compares the working copy at rel with hash. Only a path in the repository is read, a link is
// never followed (a link is "gone": say never keeps one), and the read neither leaves the repository through
// a linked folder nor blocks (repofile).
func currentOf(cfg *config.Config, rel, hash string) string {
	p := filepath.FromSlash(rel)
	if filepath.IsAbs(p) || !filepath.IsLocal(p) {
		return ""
	}
	if st, err := os.Lstat(filepath.Join(cfg.RepoRoot, p)); err != nil || !st.Mode().IsRegular() {
		return "gone"
	}
	h, _, err := repofile.Hash(cfg.RepoRoot, p, true)
	switch {
	case err != nil:
		return "gone"
	case h == hash:
		return "same"
	}
	return "changed"
}

// keptHere: the bytes of hash (normalized) are in the shared or this checkout's content store. Looked at,
// not opened: a store that is not there is not made.
func keptHere(cfg *config.Config, hash string) bool {
	hx := strings.TrimPrefix(hash, "sha256:")
	for _, dir := range []string{cfg.BlobsDir, filepath.Join(cfg.LocalDir, "blobs")} {
		if st, err := os.Lstat(filepath.Join(dir, hx[:2], hx)); err == nil && st.Mode().IsRegular() {
			return true
		}
	}
	return false
}

// dirExists: dir is a directory (not a link to one). A say commits the shared store and the record directory
// whenever they are there, so what an earlier say left uncommitted (its commit met git's lock) goes with the
// next one (kton-review F1 on #442).
func dirExists(dir string) bool {
	st, err := os.Lstat(dir)
	return err == nil && st.IsDir()
}
