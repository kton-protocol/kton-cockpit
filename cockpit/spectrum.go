package cockpit

import (
	"context"

	"kton.dev/plankton/core"

	"github.com/kton-protocol/kton-cockpit/internal/binaries"
)

// subjectEnvironment is the environment class the run being reproduced recorded: the subject's own
// descriptor.environment when the subject is a foton, and otherwise the one class every recorded
// producer of the subject's output agrees on. Empty when there is none, or when the producers name
// different classes, since then there is no one normaliser the comparison could be judged through.
func subjectEnvironment(ctx context.Context, r *binaries.Runner, in SayRequest) string {
	if f, err := r.Foton(ctx, in.Subject); err == nil && f != nil {
		return descriptorEnvironment(f)
	}
	prod, err := r.Producer(ctx, in.SubjectOutputHash)
	if err != nil || prod == nil {
		return ""
	}
	class := ""
	for _, rec := range prod.Records {
		f, err := r.Foton(ctx, rec.ID)
		if err != nil || f == nil {
			continue
		}
		c := descriptorEnvironment(f)
		if c == "" {
			continue
		}
		if class != "" && c != class {
			return ""
		}
		class = c
	}
	return class
}

func descriptorEnvironment(f *core.Foton) string {
	c, _ := f.Protocol.Descriptor["environment"].(string)
	return c
}
