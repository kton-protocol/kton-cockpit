package cockpit

// pathstatus.go is what the store holds of paths in the working tree, asked of the backend (ADR-011
// section 2a, the Inspector port): untracked, durable or changed. SPEC §12.1.

import (
	"context"
	"path/filepath"

	"github.com/kton-protocol/kton-cockpit/cockpit/backend"
	"github.com/kton-protocol/kton-cockpit/internal/config"
)

// PathStatus is what the store holds of one path.
type PathStatus struct {
	Path string `json:"path"`
	// State is untracked (the store does not hold it), durable (it holds it as it is on disk) or
	// changed (it holds it, and the file on disk differs).
	State string `json:"state"`
}

// Status says, per repo-relative path, what the store holds of it, in the order asked. A backend that
// cannot say (local mode, one without an Inspector) is refused with status.unsupported.
func (c *Cockpit) Status(ctx context.Context, paths []string) ([]PathStatus, error) {
	cfg, err := c.Config(ctx)
	if err != nil {
		return nil, err
	}
	return StatusOf(ctx, cfg, paths)
}

// StatusOf is Cockpit.Status over a configuration already loaded.
func StatusOf(ctx context.Context, cfg *config.Config, paths []string) ([]PathStatus, error) {
	insp, ok := cfg.Backend.(backend.Inspector)
	if !ok {
		return nil, Refuse("status.unsupported", "SPEC §12.1", "the %s backend cannot say what its store holds of a path", cfg.Raw.Repo.ModeOrDefault())
	}
	for _, p := range paths {
		if !filepath.IsLocal(filepath.FromSlash(p)) {
			return nil, Refuse("argument", "", "%q is not a path inside the repository", p)
		}
	}
	st, err := insp.Status(ctx, cfg.Repo, paths)
	if err != nil {
		return nil, Refuse(StoreCode(err), "", "%v", err)
	}
	out := make([]PathStatus, 0, len(paths))
	for _, p := range paths {
		s, ok := st[p]
		if !ok {
			return nil, Refuse("store", "", "the backend said nothing of %s", p)
		}
		out = append(out, PathStatus{Path: p, State: s.String()})
	}
	return out, nil
}
