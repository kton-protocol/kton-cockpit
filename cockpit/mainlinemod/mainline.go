// Package mainlinemod is the module mainline (ADR-034, SPEC §12.1): every record a branch checkout persists also
// goes to the plankton branch (main, or persist.records.branch) of the bound remote, without a merge and without
// checking that branch out. After a write is persisted on its own branch, it takes the plankton branch's store,
// has the core add this checkout's records the branch lacks through the plankton kernel's union
// (cockpit.CopyRecords: never a file copy, so an identical payload's co-signature is kept and a differing twin
// leaves the record on the branch as it is: the first there wins) with the blobs a record names whose bytes exist
// only as blobs (an index query run, a reproduction), commits that onto the branch's head and pushes without force through the backend's
// RefWriter. A push refused because the branch moved is redone on the new head, a bounded number of times.
//
// Nekton, kept notes, say's blobs and work files stay on the checkout's branch. Nothing is kept about what was
// sent: what the plankton branch lacks is computed each time (SPEC §13). With persist.share false a record goes only
// once its locators' commits are on the remote (ADR-029's gate).
//
// The module opens no kernel store itself: only the core does (MH 15.12.). It is off until persist.records configures it. The core never imports it; cockpit/defaults does.
package mainlinemod

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"

	"github.com/kton-protocol/kton-cockpit/cockpit"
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
		out.Pending, out.Held, out.Skipped = p.lacking+p.held, p.held, p.skipped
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
	lacking   int      // records the plankton branch lacks and this attempt adds
	held      int      // records it lacks that wait for their commits to be shared
	blobs     bool     // blobs were added
	skipped   []string // blobs not sent: their bytes are not what their name says
}

func (p *plan) close() { os.RemoveAll(p.dir) }

var planktonRel, blobsRel = config.Rel("plankton"), config.Rel("blobs")

func prepare(ctx context.Context, cfg *config.Config, rw backend.RefWriter, branch string, unshared map[string]bool) (*plan, error) {
	dir, err := os.MkdirTemp("", "cockpit-mainline-")
	if err != nil {
		return nil, err
	}
	p := &plan{dir: dir, paths: []string{planktonRel}}
	if p.base, err = rw.Base(ctx, cfg.Repo, branch, []string{planktonRel}, dir); err != nil {
		p.close()
		return nil, fmt.Errorf("fetching the plankton branch %s failed: %v", branch, err)
	}
	var hold func(cockpit.RecordView) bool
	if unshared != nil {
		hold = func(v cockpit.RecordView) bool { return namesAny(v, unshared) }
	}
	// The union is the core's, through the kernel (ADR-034 item 1.2; only the core touches kernel stores).
	c, err := cockpit.CopyRecords(ctx, cfg, dir, hold)
	if err != nil {
		p.close()
		return nil, fmt.Errorf("adding this checkout's records to the plankton branch's store: %v", err)
	}
	p.lacking, p.held, p.blobs, p.skipped = c.Added, c.Held, c.Blobs, c.Skipped
	if p.blobs {
		p.paths = append(p.paths, blobsRel)
	}
	return p, nil
}

// commitish is a full commit hash as a locator writes it (sha1 or sha256 repositories).
var commitish = regexp.MustCompile(`[0-9a-f]{64}|[0-9a-f]{40}`)

// namesAny says whether a record's payload or its material names one of the commits (ADR-029's gate): a locator
// carries the commit it pins, whatever the host's form of it, inside the signed statements the material holds.
func namesAny(v cockpit.RecordView, commits map[string]bool) bool {
	texts := append([]string{v.Payload}, v.Material...)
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
	var out []string
	if s != nil && len(s.Skipped) > 0 {
		out = append(out, fmt.Sprintf("mainline: %d blob(s) in .kton/blobs are not the bytes their name says and are not sent: %s",
			len(s.Skipped), strings.Join(s.Skipped, ", ")))
	}
	if s == nil || !s.Lacks() {
		return out
	}
	line := fmt.Sprintf("records.pending: the plankton branch %s lacks %d record(s) of this checkout", s.Branch, s.Pending)
	if s.Held > 0 {
		line += fmt.Sprintf(", %d of them waiting for their commits to be shared (persist.share is false)", s.Held)
	}
	if s.Reason != "" {
		line += ": " + s.Reason
	}
	return append(out, line+" — the next write or `cockpit sync` sends them")
}
