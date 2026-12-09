package workflowmod

import (
	"context"
	"encoding/json"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/module"
	"github.com/kton-protocol/kton-cockpit/internal/config"
	"github.com/kton-protocol/kton-cockpit/internal/jobs"
)

type runID struct {
	ID string `json:"id"`
}

// serve's workflow/run, run/list and run/status (SPEC §12.5).
func methods() map[string]module.Method {
	at := func(dir string) *cockpit.Cockpit { return cockpit.New(cockpit.Start{Dir: dir}) }
	return map[string]module.Method{
		"workflow/run": {Params: func() any { return new(WorkflowRunRequest) },
			Call: func(ctx context.Context, s module.Connection, dir string, p any) (any, error) {
				in, cc := *p.(*WorkflowRunRequest), at(dir)
				id, err := QueueRun(ctx, cc, in)
				if err != nil {
					return nil, err
				}
				in.RunID = id
				s.Go(func(rctx context.Context) {
					if _, err := WorkflowRun(rctx, cc, in); err != nil {
						state := jobs.Failed
						if rctx.Err() != nil {
							state = jobs.Cancelled
						}
						_ = EndRun(context.Background(), cc, id, state, err.Error())
					}
				}, func() { _ = EndRun(context.Background(), cc, id, jobs.Cancelled, "the serve connection ended") })
				return map[string]string{"runId": id}, nil
			}},
		"run/list": {Params: func() any { return new(RunListRequest) },
			Call: func(ctx context.Context, _ module.Connection, dir string, p any) (any, error) {
				return ListRuns(ctx, at(dir), *p.(*RunListRequest))
			}},
		"run/status": {Params: func() any { return new(runID) },
			Call: func(ctx context.Context, _ module.Connection, dir string, p any) (any, error) {
				return RunStatus(ctx, at(dir), p.(*runID).ID)
			}},
	}
}

// Events a frontend gets for runs (SPEC §12.5).
const (
	EventRunStarted  = "events/runStarted"
	EventRunState    = "events/runState"
	EventRunFinished = "events/runFinished"
)

// RunEvent is a run of the checkout's jobs journal that started, changed state or ended, whoever runs
// it (serve, the command line, the machine's jobs runner).
type RunEvent struct {
	ID     string          `json:"id"`
	Kind   string          `json:"kind"`
	Ray    *jobs.Ray       `json:"ray,omitempty"`
	Origin json.RawMessage `json:"origin,omitempty"`
	State  string          `json:"state"`
	// Start and End are the journal's: when the run was queued and, once it ended, when it ended.
	Start string `json:"start"`
	End   string `json:"end,omitempty"`
	Error string `json:"error,omitempty"`
}

// runEvents sends what changed in the jobs journal since the last look. The first look takes the
// journal as it is and sends nothing: events name what happens after a connection starts watching.
func runEvents(dir string) func(emit func(string, any)) {
	var cfg *config.Config
	var runs map[string]string // the runs by id, with the state last sent; nil until first read
	return func(emit func(string, any)) {
		var err error
		if cfg == nil {
			if cfg, err = config.Load(context.Background(), dir); err != nil {
				return
			}
		}
		all, err := jobs.Runs(jobs.Dir(cfg.LocalDir))
		if err != nil {
			return
		}
		first := runs == nil
		if first {
			runs = map[string]string{}
		}
		// Oldest first, so a run's started comes before another's finished in the order they happened.
		for i := len(all) - 1; i >= 0; i-- {
			r := all[i]
			was, seen := runs[r.ID]
			runs[r.ID] = r.State
			if first || was == r.State {
				continue
			}
			ev := RunEvent{ID: r.ID, Kind: r.Kind, Ray: r.Ray, Origin: r.Origin, State: r.State, Start: r.Start, End: r.End, Error: r.Error}
			if !seen {
				emit(EventRunStarted, ev)
			}
			switch {
			case jobs.Terminal(r.State):
				emit(EventRunFinished, ev)
			case seen:
				emit(EventRunState, ev)
			}
		}
	}
}
