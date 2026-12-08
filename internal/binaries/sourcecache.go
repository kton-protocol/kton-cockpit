package binaries

import (
	"context"
	"path/filepath"

	"github.com/kton-protocol/kton-cockpit/cockpit/source"
	"github.com/kton-protocol/kton-cockpit/internal/config"
)

// SourceCache is where a federation source keeps what it fetched — the directory Inputs hands its
// kind. Outside the repository.
func SourceCache(cfg *config.Config, name string) (string, error) {
	base, err := cacheDir(cfg)
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "sources", name), nil
}

// SourceContext is ctx carrying one round over the repository's shared source caches: the git sources
// on one remote share one bare repository there, and one round fetches it once (ADR-027).
func SourceContext(ctx context.Context, cfg *config.Config) context.Context {
	base, err := cacheDir(cfg)
	if err != nil {
		return ctx
	}
	return source.WithShared(ctx, filepath.Join(base, "remotes"))
}

// PullsFile is where the last pull attempt per source is kept (cockpit.PullSources): beside the clones in
// the source cache, outside the repository. Cache metadata for a display; nothing decides on it.
func PullsFile(cfg *config.Config) (string, error) {
	base, err := cacheDir(cfg)
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "pulls.json"), nil
}
