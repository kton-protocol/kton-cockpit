package listenmod

import (
	"context"
	"embed"
	"io/fs"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/module"
)

//go:embed words
var embedded embed.FS

func init() {
	words, err := fs.Sub(embedded, "words")
	if err != nil {
		panic(err)
	}
	module.Register(module.Module{
		Name:  "listen",
		Words: words,
		Commands: []module.Command{
			{Name: "run", Usage: "[--since CURSOR] [--interval DURATION] [--once]   run installed workflows on claims that match a rule; one JSON line per pass", Run: runListen},
			{Name: "rules", Usage: "[--json]   the rules the listener follows, and the ones it does not with why", Run: runRules,
				Answer: func(ctx context.Context, dir string) (any, error) {
					return Rules(ctx, cockpit.New(cockpit.Start{Dir: dir}))
				}},
		},
	})
}
