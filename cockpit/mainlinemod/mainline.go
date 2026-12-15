// Package mainlinemod is the module mainline (ADR-034, SPEC §12.1): every record a branch checkout persists also
// goes to the plankton branch (main, or persist.records.branch) of the bound remote, without a merge and without
// checking that branch out. After a write is persisted on its own branch, it takes the plankton branch's store,
// adds this checkout's records the branch lacks through the plankton kernel's union (Registry.Add, CarryMaterial;
// never a file copy, so an identical payload's co-signature is kept and a differing twin leaves the record on the
// branch as it is: the first there wins), adds the blobs a record names whose bytes exist only as blobs (an index
// query run, a reproduction), commits that onto the branch's head and pushes without force through the backend's
// RefWriter. A push refused because the branch moved is redone on the new head, a bounded number of times.
//
// Nekton, kept notes, say's blobs and work files stay on the checkout's branch. Nothing is kept about what was
// sent: what the plankton branch lacks is computed each time (SPEC §13). With persist.share false a record goes only
// once its locators' commits are on the remote (ADR-029's gate).
//
// It is off until persist.records configures it. The core never imports it; cockpit/defaults does.
package mainlinemod

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"kton.dev/plankton/blobstore"
	"kton.dev/plankton/core"
	"kton.dev/plankton/foton"
	"kton.dev/plankton/registry"

	"github.com/kton-protocol/kton-cockpit/cockpit/backend"
	"github.com/kton-protocol/kton-cockpit/cockpit/module"
	"github.com/kton-protocol/kton-cockpit/internal/config"
	"github.com/kton-protocol/kton-cockpit/internal/recordhook"
)

// Name is the module's name.
const Name = recordhook.Mainline

// Tries bounds the writes one send makes when the plankton branch keeps moving; a variable so a test can lower it.
var Tries = 8

// beforeWrite runs between taking the plankton branch's head and writing onto it; a test moves the branch there.
var beforeWrite = func() {}

func init() {
	recordhook.RegisterPersisted(Send)
	module.Register(module.Module{Name: Name, Notes: notes})
}

// Send sends this checkout's records the plankton branch lacks (ADR-034 item 1). It does nothing where
// persist.records is not configured, and nothing on the plankton branch itself, whose own persist is its records
// push. It never fails the write it follows: what it could not send is in the answer.
func Send(ctx context.Context, cfg *config.Config) (*recordhook.Sent, error) {
	return run(ctx, cfg, true)
}

// Lacking computes, without writing anything, what the plankton branch lacks of this checkout's records: what
// doctor says.
func Lacking(ctx context.Context, cfg *config.Config) (*recordhook.Sent, error) {
	return run(ctx, cfg, false)
}

func run(ctx context.Context, cfg *config.Config, write bool) (*recordhook.Sent, error) {
	rec := cfg.Raw.Persist.Records
	if rec == nil {
		return nil, nil
	}
	rw, ok := cfg.Backend.(backend.RefWriter)
	if !ok {
		return nil, &recordhook.Failure{Code: "records.unsupported", Clause: "SPEC §12.1",
			Err: fmt.Errorf("repo.mode %s has no second ref to write records to", cfg.Raw.Repo.ModeOrDefault())}
	}
	out := &recordhook.Sent{Branch: rec.BranchOrDefault()}
	if !cfg.Raw.CommitEnabled() {
		return out, nil // nothing is made durable here (persist.commit false), so nothing goes elsewhere either
	}
	if bn, ok := cfg.Backend.(backend.BranchNamer); ok {
		if cur, err := bn.CurrentBranch(ctx, cfg.Repo); err == nil && cur == out.Branch {
			return out, nil // the plankton branch's own persist pushed its records
		}
	}
	var unshared map[string]bool
	if !cfg.Raw.ShareEnabled() {
		list, err := rw.Unshared(ctx, cfg.Repo)
		if err != nil {
			out.Reason = "reading which commits the remote holds failed: " + err.Error()
			return out, nil
		}
		unshared = map[string]bool{}
		for _, c := range list {
			unshared[strings.ToLower(c)] = true
		}
	}
	for try := 1; ; try++ {
		p, err := prepare(ctx, cfg, rw, out.Branch, unshared)
		if err != nil {
			out.Reason = err.Error()
			return out, nil
		}
		out.Pending, out.Held = p.lacking+p.held, p.held
		if !write || p.lacking == 0 && !p.blobs {
			p.close()
			return out, nil
		}
		beforeWrite()
		commit, err := rw.Write(ctx, cfg.Repo, out.Branch, p.base, p.dir, p.paths,
			fmt.Sprintf("records: %d from %s", p.lacking, cfg.Identity.SessionID))
		p.close()
		var refused *backend.RefRefusal
		switch {
		case err == nil:
			out.Commit = commit
			if commit != "" {
				out.Sent = p.lacking
			}
			out.Pending = p.held
			return out, nil
		case errors.As(err, &refused) && refused.Moved && try < Tries:
			continue // the push is the lock: take the new head and write again
		case errors.As(err, &refused) && refused.Moved:
			out.Reason = fmt.Sprintf("the plankton branch moved on each of %d tries: %s", try, refused.Reason)
			return out, nil
		default:
			out.Reason = err.Error()
			return out, nil
		}
	}
}

// plan is one attempt: the plankton branch's head and store in a directory of its own, with this checkout's records
// the head lacks added to it through the kernel.
type plan struct {
	dir, base string
	paths     []string
	lacking   int  // records the plankton branch lacks and this attempt adds
	held      int  // records it lacks that wait for their commits to be shared
	blobs     bool // blobs were added
}

func (p *plan) close() { os.RemoveAll(p.dir) }

var planktonRel, blobsRel = config.Rel("plankton"), config.Rel("blobs")

func prepare(ctx context.Context, cfg *config.Config, rw backend.RefWriter, branch string, unshared map[string]bool) (*plan, error) {
	dir, err := os.MkdirTemp("", "cockpit-mainline-")
	if err != nil {
		return nil, err
	}
	p := &plan{dir: dir, paths: []string{planktonRel}}
	fail := func(format string, a ...any) (*plan, error) {
		p.close()
		return nil, fmt.Errorf(format, a...)
	}
	if p.base, err = rw.Base(ctx, cfg.Repo, branch, []string{planktonRel}, dir); err != nil {
		return fail("fetching the plankton branch %s failed: %v", branch, err)
	}
	// The branch's store, written by the kernel. Its numbering is the temporary directory's own and never travels.
	dst, err := registry.Open(filepath.Join(dir, filepath.FromSlash(planktonRel)))
	if err != nil {
		return fail("opening the plankton branch's store: %v", err)
	}
	// This checkout's store, read only.
	src, err := registry.OpenUnion(cfg.PlanktonDir)
	if err != nil {
		return fail("reading this checkout's store: %v", err)
	}
	own, _ := blobstore.Open(cfg.BlobsDir)
	for _, r := range src.Records(0) {
		id := r.FotonID
		if unshared != nil && namesAny(r.Envelope, src.Material(id), unshared) {
			if lacks(dst, id, r.Envelope, src) {
				p.held++
			}
			continue
		}
		before, had := dst.Envelope(id)
		got, isNew, err := dst.Add(r.Envelope)
		if err != nil {
			if errors.Is(err, registry.ErrPersist) {
				return fail("adding %s to the plankton branch's store: %v", id, err)
			}
			continue // a record the kernel refuses is not this checkout's to send
		}
		carried, err := dst.CarryMaterial(src, got)
		if err != nil {
			return fail("carrying the material of %s: %v", got, err)
		}
		after, _ := dst.Envelope(got)
		if isNew || carried > 0 || !had || core.EnvelopeKey(before) != core.EnvelopeKey(after) {
			p.lacking++
		}
		if own != nil {
			if f, ok := src.Foton(got); ok && blobOnly(f, src.Material(got)) {
				added, err := copyBlobs(cfg.BlobsDir, dir, f)
				if err != nil {
					return fail("the blobs of %s: %v", got, err)
				}
				p.blobs = p.blobs || added
			}
		}
	}
	if p.blobs {
		p.paths = append(p.paths, blobsRel)
	}
	return p, nil
}

// lacks says whether the plankton branch's store lacks what this checkout holds of id, without writing: the record,
// or a signature over the same payload. A twin whose payload differs does not count: the first on the branch wins.
func lacks(dst *registry.Registry, id string, env core.Envelope, src *registry.Registry) bool {
	have, ok := dst.Envelope(id)
	if !ok {
		return true
	}
	if have.PayloadType != env.PayloadType || have.Payload != env.Payload {
		return false
	}
	sigs := map[string]bool{}
	for _, s := range have.Signatures {
		sigs[s.KeyID+"\x00"+s.Sig] = true
	}
	for _, s := range env.Signatures {
		if !sigs[s.KeyID+"\x00"+s.Sig] {
			return true
		}
	}
	held := map[registry.VerificationMaterial]bool{}
	for _, m := range dst.Material(id) {
		held[m] = true
	}
	for _, m := range src.Material(id) {
		if !held[m] {
			return true
		}
	}
	return false
}

// commitish is a full commit hash as a locator writes it (sha1 or sha256 repositories).
var commitish = regexp.MustCompile(`[0-9a-f]{64}|[0-9a-f]{40}`)

// namesAny says whether a record's payload or its material names one of the commits (ADR-029's gate): a locator
// carries the commit it pins, whatever the host's form of it, inside the signed statements the material holds.
func namesAny(env core.Envelope, material []registry.VerificationMaterial, commits map[string]bool) bool {
	texts := []string{env.Payload}
	for _, m := range material {
		texts = append(texts, m.Material)
	}
	for _, t := range texts {
		if scan(t, commits, 4) {
			return true
		}
	}
	return false
}

// scan looks for a commit in s, in what s decodes to as base64, and in the strings of the JSON that is, depth deep.
func scan(s string, commits map[string]bool, depth int) bool {
	for _, h := range commitish.FindAllString(strings.ToLower(s), -1) {
		if commits[h] || len(h) == 64 && commits[h[:40]] {
			return true
		}
	}
	if depth == 0 {
		return false
	}
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		return false
	}
	if scan(string(b), commits, depth-1) {
		return true
	}
	var v any
	if json.Unmarshal(b, &v) != nil {
		return false
	}
	return scanJSON(v, commits, depth-1)
}

func scanJSON(v any, commits map[string]bool, depth int) bool {
	switch x := v.(type) {
	case string:
		return scan(x, commits, depth)
	case []any:
		for _, e := range x {
			if scanJSON(e, commits, depth) {
				return true
			}
		}
	case map[string]any:
		for _, e := range x {
			if scanJSON(e, commits, depth) {
				return true
			}
		}
	}
	return false
}

// blobOnly says a foton carries no locator, in its payload or as locator material: its bytes exist, if anywhere,
// only as blobs (ADR-034 item 3).
func blobOnly(f *core.Foton, material []registry.VerificationMaterial) bool {
	for _, m := range material {
		if m.Scheme == foton.LocatorScheme {
			return false
		}
	}
	for _, refs := range [][]core.FileRef{f.Inputs, f.Outputs} {
		for _, r := range refs {
			if len(r.URI) > 0 {
				return false
			}
		}
	}
	return true
}

// contentHash is a sha256 a blob may be named by in a JSON blob (a query run's manifest naming its pinned lists).
var contentHash = regexp.MustCompile(`[0-9a-f]{64}`)

// copyBlobs copies into dir's blob store the blobs f names and, from each JSON blob copied, the blobs it names in
// turn, as long as this checkout holds them. It says whether it copied any.
func copyBlobs(blobsDir, dir string, f *core.Foton) (bool, error) {
	var queue []string
	for _, refs := range [][]core.FileRef{f.Inputs, f.Outputs} {
		for _, r := range refs {
			queue = append(queue, r.Hash)
		}
	}
	seen, added := map[string]bool{}, false
	for len(queue) > 0 {
		h := strings.TrimPrefix(strings.ToLower(queue[0]), "sha256:")
		queue = queue[1:]
		if len(h) != 64 || seen[h] {
			continue
		}
		seen[h] = true
		from := filepath.Join(blobsDir, h[:2], h)
		b, err := os.ReadFile(from)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return added, err
		}
		if core.HashBytes(b) != "sha256:"+h {
			continue // not the bytes the name says: never sent
		}
		to := filepath.Join(dir, filepath.FromSlash(blobsRel), h[:2], h)
		if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
			return added, err
		}
		if err := os.WriteFile(to, b, 0o644); err != nil {
			return added, err
		}
		added = true
		if json.Valid(b) {
			queue = append(queue, contentHash.FindAllString(string(b), -1)...)
		}
	}
	return added, nil
}

// notes is what doctor says (ADR-034 item 7): how many records the plankton branch lacks, and why.
func notes(ctx context.Context, dir string) []string {
	cfg, err := config.Load(ctx, dir)
	if err != nil || cfg.Raw.Persist.Records == nil {
		return nil
	}
	s, err := Lacking(ctx, cfg)
	if err != nil {
		return []string{fmt.Sprintf("persist.records: %v", err)}
	}
	if s == nil || !s.Lacks() {
		return nil
	}
	line := fmt.Sprintf("records.pending: the plankton branch %s lacks %d record(s) of this checkout", s.Branch, s.Pending)
	if s.Held > 0 {
		line += fmt.Sprintf(", %d of them waiting for their commits to be shared (persist.share is false)", s.Held)
	}
	if s.Reason != "" {
		line += ": " + s.Reason
	}
	return []string{line + " — the next write or `cockpit sync` sends them"}
}
