package listenmod

import (
	"strings"
	"testing"
)

// `listen rules` says what a rule does: the workflow it runs, or the module action it calls (ADR-026 A1),
// never an empty workflow for a rule that names an action (cockpit-runtime, workgroup@1 walkthrough).
func TestRuleLine_NamesTheActionOrTheWorkflow(t *testing.T) {
	action := ruleLine(Rule{ID: "sha256:aaaa", On: "posts", OnField: "to=christof-claims", Action: "session.wake", Hole: "christof", Value: "id"})
	if !strings.Contains(action, ": call session.wake, hole christof <- id") || strings.Contains(action, "run ") {
		t.Errorf("an action rule reads %q", action)
	}
	workflow := ruleLine(Rule{ID: "sha256:bbbb", On: "posts", Workflow: "review", Hole: "claim", Value: "id"})
	if !strings.Contains(workflow, ": run review, hole claim <- id") {
		t.Errorf("a workflow rule reads %q", workflow)
	}
}
