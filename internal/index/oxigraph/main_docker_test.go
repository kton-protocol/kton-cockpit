//go:build docker

package oxigraph_test

import (
	"os"
	"testing"

	"github.com/kton-protocol/kton-cockpit/internal/testdaemon"
)

// The daemons these tests start are labelled and never restarted by the engine; a killed run leaves them
// stopped, and the next run removes those whose store directory is gone.
func TestMain(m *testing.M) {
	testdaemon.Setup()
	os.Exit(m.Run())
}
