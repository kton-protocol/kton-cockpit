package workflowmod

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/internal/jobs"
	"github.com/kton-protocol/kton-cockpit/internal/testrepo"
)

// A run queued after the start of a connection's events was fixed, but before the watch took its
// first look, is new to the watch: its runStarted is sent even when it ended before that look. Serve
// answers initialize once StartEvents returns and runs Watch afterwards, so a workflow/run right after
// initialize falls exactly here (the CI run of #311 lost its runStarted).
func TestEvents_ARunQueuedRightAfterTheStartIsStartedAndFinished(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	ctx := context.Background()
	c := cockpit.New(cockpit.Start{})
	start, err := c.StartEvents(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	id, err := QueueRun(ctx, c, WorkflowRunRequest{Name: "greet"})
	if err != nil {
		t.Fatal(err)
	}
	if err := EndRun(ctx, c, id, jobs.Succeeded, ""); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var got []string
	wctx, cancel := context.WithTimeout(ctx, 600*time.Millisecond)
	defer cancel()
	_ = c.Watch(wctx, start, 100*time.Millisecond, func(method string, _ any) {
		mu.Lock()
		got = append(got, method)
		mu.Unlock()
	})
	mu.Lock()
	defer mu.Unlock()
	started, finished := false, false
	for _, m := range got {
		started = started || m == EventRunStarted
		finished = finished || (m == EventRunFinished && started)
	}
	if !started || !finished {
		t.Fatalf("want runStarted then runFinished for a run queued after the start, got %v", got)
	}
}
