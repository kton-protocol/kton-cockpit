package cli

// sync.go is `cockpit sync`: the one command for "bring this repository up to date with the others",
// whatever the backend. It replaces telling people to run `git pull` and `git push`, which only
// means something in git mode (ADR-011).
//
//	cockpit sync
//
// The backend takes in what others shared and shares what is durable here only (persist.share);
// with persist.records, the records the plankton branch lacks go there (ADR-034); then every federation source
// that can be pulled is.

import (
	"context"
	"fmt"
	"os"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/backend"
	"github.com/kton-protocol/kton-cockpit/internal/config"
)

func runSync(ctx context.Context, args []string) error {
	asJSON := len(args) == 1 && args[0] == "--json"
	if len(args) > 0 && !asJSON {
		return fmt.Errorf("usage: cockpit sync [--json]")
	}
	cfg, err := config.Load(ctx, ".")
	if err != nil {
		return err
	}
	out := []Synced{}
	emit := printSynced
	if asJSON {
		emit = func(s Synced) { out = append(out, s) }
	}
	mode := cfg.Raw.Repo.ModeOrDefault()
	repo := Synced{Name: "repository"}
	if sy, ok := cfg.Backend.(backend.Syncer); ok {
		was, _ := sy.Head(ctx, cfg.Repo)
		now, err := sy.Sync(ctx, cfg.Repo)
		if err != nil {
			return fmt.Errorf("%s: %v\n(nothing was taken in)", mode, err)
		}
		for _, n := range now.Notes {
			fmt.Fprintln(os.Stderr, n)
		}
		repo.Was, repo.Now = was.ID, now.ID
		switch {
		case now.Rejected:
			repo.Note = "sharing was refused: " + now.Reason
		case !cfg.Repo.Share:
			repo.Note = "not shared (persist.share is off)"
		}
	} else {
		repo.Note = string(mode) + " mode keeps nothing shared — nothing to take in"
	}
	emit(repo)
	// The records the plankton branch lacks go there (ADR-034): what a write left pending.
	if cfg.Raw.Persist.Records != nil {
		sent, err := cockpit.SendRecords(ctx, cfg)
		if err != nil {
			return err
		}
		s := Synced{Name: "records", Now: sent.Commit}
		switch p := cockpit.RecordsPending(sent); {
		case p != nil:
			s.Note = p.Code + ": " + p.Reason
		case sent.Sent > 0:
			s.Note = fmt.Sprintf("%d record(s) sent to %s", sent.Sent, sent.Branch)
		default:
			s.Note = "the plankton branch " + sent.Branch + " has every record"
		}
		emit(s)
	}
	pulled, err := cockpit.PullSources(cockpit.PulledBy(ctx, cockpit.PulledBySync), cfg, "")
	for _, s := range pulled {
		emit(s)
	}
	if err != nil {
		return err
	}
	if asJSON {
		return printJSON(out)
	}
	return nil
}
