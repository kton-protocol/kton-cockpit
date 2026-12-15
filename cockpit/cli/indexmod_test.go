package cli

// The command line's own tests run `cockpit index …` in this process: they link the index module as
// the tests' build (internal/devbuild/cockpit) does through cockpit/defaults. The package itself does not import it.
import _ "github.com/kton-protocol/kton-cockpit/cockpit/indexmod"
