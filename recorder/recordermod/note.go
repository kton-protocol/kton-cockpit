package recordermod

import (
	"context"
	"slices"
)

// `cockpit recorder note`: words about a step. --draft (notedraft.go) is a draft for a step not yet checked in,
// from an assistant (the CLI side of kton_note): stored, marked as drafted, signed by nobody.
func cmdNote(ctx context.Context, args []string) error {
	if slices.Contains(args, "--draft") {
		return cmdNoteDraft(ctx, args)
	}
	return usage("note")
}
