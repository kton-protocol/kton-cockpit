package recordermod

import (
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/kton-protocol/kton-cockpit/recorder/containerrepro"
)

// `cockpit recorder reproduce --unpublished -project P -path F [-sha H]` makes one recorded file version
// again in containers, for a recording that was never published (ADR-033 section 10): the plan from
// ktonwatch's /api/reproplan, the inputs from the recorder's CAS, each call in a container of its own, the
// result in <out>/<stamp>-<name>/kton-repro.json. It is what kton-repro did (recorder/containerrepro); the
// published form, `reproduce <foton>`, is unchanged. It needs no cockpit repository: a recording is not one.

// unpublishedAsked says whether reproduce's arguments ask for the unpublished form.
func unpublishedAsked(args []string) bool {
	for _, a := range args {
		switch a {
		case "--unpublished", "-unpublished", "--unpublished=true", "-unpublished=true":
			return true
		}
	}
	return false
}

func cmdReproduceUnpublished(args []string, out io.Writer) error {
	fs := flag.NewFlagSet("recorder reproduce --unpublished", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.Bool("unpublished", true, "")
	o := containerrepro.Flags(fs)
	if err := fs.Parse(args); err != nil {
		return fmt.Errorf("recorder reproduce --unpublished: %w", err)
	}
	if fs.NArg() > 0 || o.Project == "" || o.Path == "" {
		return fmt.Errorf("recorder reproduce: usage: cockpit recorder reproduce --unpublished -project P -path F [-sha H] [-watch URL] [-cas DIR] [-out DIR] [-image-r IMG] [-image-nonmem IMG] [-rtol X] [-nonmem-license FILE] (got %s)", strings.Join(args, " "))
	}
	if _, err := containerrepro.Run(o, out); err != nil {
		return fmt.Errorf("recorder reproduce --unpublished: %w", err)
	}
	return nil
}
