//go:build !docker

package workflowmod

import (
	"context"
	"errors"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/internal/testrepo"
)

// This test binary links no index module: workflow list needs one and refuses module.absent (ADR-012).
func TestWorkflowList_WithoutTheIndexModuleIsModuleAbsent(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	_, err := WorkflowList(context.Background(), cockpit.New(cockpit.Start{}))
	var ref *cockpit.Refusal
	if !errors.As(err, &ref) || ref.Code != "module.absent" || ref.Clause != "ADR-012" {
		t.Fatalf("want module.absent, got %v", err)
	}
}
