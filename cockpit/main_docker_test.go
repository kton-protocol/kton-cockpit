//go:build docker

package cockpit

import (
	"os"
	"testing"

	"github.com/kton-protocol/kton-cockpit/internal/testdaemon"
)

// The index daemons these tests start are labelled and never restarted by the engine (see testdaemon).
func TestMain(m *testing.M) {
	testdaemon.Setup()
	os.Exit(m.Run())
}
