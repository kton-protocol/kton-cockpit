package workflowmod

import (
	"context"
	"errors"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/gitmick/ktonpkg"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/backend"
	"github.com/kton-protocol/kton-cockpit/internal/config"
	"github.com/kton-protocol/kton-cockpit/internal/gitrange"
)

// A git-range input (ADR-030): a folder hole bound to range:<since>..<C> is given the commits since..C of this
// checkout as a shallow bare repository of plain files, which the backend writes into the run's own folder
// (<run>/.range/<hole>/); the hole is then bound to that folder as to any other, so its files reach the step
// as declared inputs (Step.Paths) and its record names each by hash.

// rangeInput is one hole bound to a range.
type rangeInput struct {
	hole, since, commit, dir string // dir is repo-relative
}

// RangeDir is the folder a range bound to hole is written into, repo-relative: in the run's folder, beside its
// steps' folders.
func RangeDir(run, hole string) string { return path.Join(run, ".range", hole) }

// rangeBindings finds the range bindings and checks what needs no git: each binds a folder hole, both sides
// are full hashes, and the backend writes ranges. It rebinds each such hole to its folder in bindings.
func rangeBindings(cfg *config.Config, b *ktonpkg.Bundle, work string, bindings ktonpkg.Bindings) ([]rangeInput, error) {
	var out []rangeInput
	for name, v := range bindings {
		since, commit, isRange, err := gitrange.Binding(v)
		if !isRange {
			continue
		}
		h := b.Ray.Hole(name)
		switch {
		case h == nil:
			continue // Plan refuses a hole the workflow does not have
		case h.Slot == "":
			return nil, cockpit.Refuse("workflow.range", "SPEC §7.5", "the hole %s is a parameter, and a range binds a folder hole only", name)
		case !ktonpkg.IsDirSlot(h.Slot):
			return nil, cockpit.Refuse("workflow.range", "SPEC §7.5", "the hole %s is the file %s, and a range binds a folder hole only", name, h.Slot)
		case err != nil:
			return nil, cockpit.Refuse("workflow.range", "SPEC §7.5", "the hole %s: %v", name, err)
		}
		out = append(out, rangeInput{hole: name, since: since, commit: commit, dir: RangeDir(work, name)})
	}
	if len(out) == 0 {
		return nil, nil
	}
	if _, ok := cfg.Backend.(backend.RangeWriter); !ok {
		return nil, cockpit.Refuse("workflow.range", "SPEC §7.5", "repo.mode %q writes no git range", cfg.Raw.Repo.ModeOrDefault())
	}
	sort.Slice(out, func(i, j int) bool { return out[i].hole < out[j].hole })
	for _, r := range out {
		bindings[r.hole] = r.dir
	}
	return out, nil
}

// writeRanges has the backend write each range into its folder; a range the backend refuses is refused
// workflow.range, and what was written of the others is removed, so a refused run leaves no range behind.
func writeRanges(ctx context.Context, cfg *config.Config, ranges []rangeInput) (err error) {
	if len(ranges) == 0 {
		return nil
	}
	rw := cfg.Backend.(backend.RangeWriter)
	defer func() {
		if err != nil {
			for _, r := range ranges {
				_ = os.RemoveAll(filepath.Join(cfg.RepoRoot, filepath.FromSlash(r.dir)))
			}
		}
	}()
	for _, r := range ranges {
		dir := filepath.Join(cfg.RepoRoot, filepath.FromSlash(r.dir))
		// A run folder is reused: the last run's range must not pass for this one's.
		if err := os.RemoveAll(dir); err != nil {
			return cockpit.Refuse("io", "", "the range of %s: %v", r.hole, err)
		}
		if err := rw.WriteRange(ctx, cfg.Repo, r.since, r.commit, dir); err != nil {
			var rr *backend.RangeRefused
			if errors.As(err, &rr) {
				return cockpit.Refuse("workflow.range", "SPEC §7.5", "the hole %s: %s", r.hole, rr.Reason)
			}
			return cockpit.Refuse("io", "", "the range of %s: %v", r.hole, err)
		}
	}
	return nil
}

// rangeStaged are the staged pack files that came from a range, and the objects folders of the slots they
// were staged into.
func rangeStaged(ranges []rangeInput, stage []ktonpkg.Stage) (files, slots []string) {
	for _, sg := range stage {
		for _, r := range ranges {
			rel, ok := strings.CutPrefix(sg.From, r.dir+"/")
			// Only the pack and its index are regenerable; the refs, shallow, HEAD and config stay committed,
			// so the record names the range (since, C and every boundary commit) and a reader can write the
			// pack again.
			if !ok || !strings.HasPrefix(rel, "objects/") {
				continue
			}
			files = append(files, sg.To)
			if objects := strings.TrimSuffix(sg.To, "/"+rel) + "/objects"; !slices.Contains(slots, objects) {
				slots = append(slots, objects)
			}
		}
	}
	return files, slots
}

// removeSlots removes the objects folders of the slots a range was staged into, once the step is published.
func removeSlots(cfg *config.Config, slots []string) {
	for _, s := range slots {
		_ = os.RemoveAll(filepath.Join(cfg.RepoRoot, filepath.FromSlash(s)))
	}
}

// removeRanges removes the folders the ranges were written into, and .range when nothing else is in it.
func removeRanges(cfg *config.Config, ranges []rangeInput) {
	for _, r := range ranges {
		dir := filepath.Join(cfg.RepoRoot, filepath.FromSlash(r.dir))
		_ = os.RemoveAll(dir)
		_ = os.Remove(filepath.Dir(dir)) // only when empty
	}
}
