package anchormod

import (
	"context"
	"fmt"
	"slices"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/internal/anchor"
	"github.com/kton-protocol/kton-cockpit/internal/config"
	"github.com/kton-protocol/kton-cockpit/internal/recordhook"
)

// Request is what Anchor is asked: the id of a record this repository holds (a foton or a claim, whole).
type Request struct {
	ID string `json:"id"`
}

// Result is what Anchor did: the record, its kind ("foton" or "claim"), the entry in the log, and for a claim
// held deferred the scope its chain waits in.
type Result struct {
	ID            string `json:"id"`
	Kind          string `json:"kind"`
	LogIndex      int64  `json:"logIndex"`
	UUID          string `json:"uuid"`
	DeferredScope string `json:"deferredScope,omitempty"`
}

// Anchor witnesses a record this repository already holds in the Rekor transparency log and stores the proof
// beside it as kton §8.1 verification material, as the record hook does for a record it has just written
// (SPEC §11.3), and persists the registry it wrote. It is `kton anchor --store`, moved here (kton #103/#104),
// with the record named by its id: what is submitted is the envelope the store holds.
//
// Anchoring PUBLISHES the record, permanently (SPEC §11.3, disclosure), so the module is off until anchor.enabled
// or claims.allowedModules naming anchor turns it on (ADR-033 section 7): module.off before that. The log and its
// pinned key are the anchor section's rekorUrl and rekorPubkey.
func Anchor(ctx context.Context, c *cockpit.Cockpit, in Request) (*Result, error) {
	cfg, err := c.Config(ctx)
	if err != nil {
		return nil, err
	}
	if !on(cfg) {
		return nil, cockpit.ModuleOff(recordhook.Anchor, onLine)
	}
	if in.ID == "" {
		return nil, cockpit.Refuse("argument", "SPEC §11.3", "anchor needs the id of a record this repository holds")
	}
	a, err := anchor.Stored(ctx, cfg, in.ID)
	if err != nil {
		return nil, err
	}
	kind, dir := "foton", "plankton"
	if a.Kind == recordhook.Claim {
		kind, dir = "claim", "nekton"
	}
	if _, err := cockpit.Persist(ctx, cfg, []string{config.Rel(dir)}, fmt.Sprintf("anchor: rekor-entry on %s %s", kind, a.ID)); err != nil {
		return nil, fmt.Errorf("the record was anchored and the proof attached, but persisting it failed: %w", err)
	}
	return &Result{ID: a.ID, Kind: kind, LogIndex: a.LogIndex, UUID: a.UUID, DeferredScope: a.DeferredScope}, nil
}

// on says whether the configuration turns the module on (ADR-033 section 7): anchor.enabled, the switch of its
// own section, or its name in claims.allowedModules. The section merely being there is not it: a configuration
// written from the core's Raw carries an empty anchor section, and an empty section anchors nothing.
func on(cfg *config.Config) bool {
	return cfg.Raw.Anchor.Enabled || slices.Contains(cfg.Raw.Claims.AllowedModules, recordhook.Anchor)
}
