package container_test

// Config.Layout asks the registered backend which directories to hide (.git for git mode); the
// reference backends are registered by binaries, so the tests of this package import them.
import _ "github.com/kton-protocol/kton-cockpit/cockpit/defaults"
