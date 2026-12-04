package module

import "sync/atomic"

// commandLine is what cli.Main says this process is: the cockpit's command line (its executable answers the
// command line's words), and whether the command it runs ends when its work is done.
var commandLine, oneShot atomic.Bool

// SetCommandLine marks this process as the cockpit's command line, running a command that ends when its work is
// done (oneShot) or one that stays (mcp, serve, listen run). cli.Main calls it; a Go program that embeds the
// cockpit does not, and stays neither.
func SetCommandLine(ends bool) {
	commandLine.Store(true)
	oneShot.Store(ends)
}

// CommandLine says whether this process is the cockpit's command line, and whether its command ends when its
// work is done. A module that has more to do after a command's answer starts its own executable for it only
// when both hold (index flush, idleflush.go); a process that stays does it in the process.
func CommandLine() (on, ends bool) { return commandLine.Load(), oneShot.Load() }
