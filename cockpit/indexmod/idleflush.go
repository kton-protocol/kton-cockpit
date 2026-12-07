package indexmod

// idleflush.go is who waits for an idle index after a build left its write-ahead log above the threshold
// (internal/index/oxigraph/idleflush.go). A command line command that ends after its answer starts a detached
// `cockpit index flush`: whoever waits for the command (a script, the extension, scale.py) waits for it to end
// and for its output to close, and the flush child holds neither. A process that stays (mcp, serve, listen run,
// a Go program embedding the cockpit) waits in a goroutine.

import (
	"context"
	"fmt"
	"os"
	"os/exec"

	"github.com/kton-protocol/kton-cockpit/cockpit/module"
	"github.com/kton-protocol/kton-cockpit/internal/config"
	"github.com/kton-protocol/kton-cockpit/internal/index/oxigraph"
)

func init() { oxigraph.SetIdleWaiter(waitForIdle) }

func waitForIdle(dir, repo string) {
	if cli, ends := module.CommandLine(); cli && ends {
		if err := startFlushCommand(dir, repo); err == nil {
			return
		}
	}
	oxigraph.GoFlushWhenIdle(dir)
}

// flushCommand is `cockpit index flush` for the index in dir, run in repo, detached: its own session, no
// terminal, nothing of this process's output.
func flushCommand(exe, dir, repo string) *exec.Cmd {
	cmd := exec.Command(exe, "index", "flush")
	cmd.Dir = repo
	cmd.Env = append(os.Environ(), "COCKPIT_INDEX_DIR="+dir)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = nil, nil, nil
	detach(cmd)
	return cmd
}

func startFlushCommand(dir, repo string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	cmd := flushCommand(exe, dir, repo)
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

// runIndexFlush is `cockpit index flush`: oxigraph.FlushWhenIdle on the index this configuration uses.
func runIndexFlush(ctx context.Context, args []string) error {
	if len(args) != 0 {
		return fmt.Errorf("usage: cockpit index flush")
	}
	cfg, err := config.Load(ctx, ".")
	if err != nil {
		return err
	}
	if k := cfg.Raw.Index.KindOrDefault(); k != "oxigraph" {
		fmt.Printf("index.kind is %s: no daemon to flush\n", k)
		return nil
	}
	if cfg.Raw.Index.URL != "" {
		fmt.Println("index.url names a daemon this cockpit did not start: it is not flushed from here")
		return nil
	}
	dir, err := oxigraph.Dir()
	if err != nil {
		return err
	}
	f, err := oxigraph.FlushWhenIdle(ctx, dir)
	if err != nil {
		return err
	}
	if f == nil {
		fmt.Println("nothing flushed (see " + oxigraph.FlushLog + " in the index directory)")
		return nil
	}
	fmt.Printf("flushed %.2f GB of the store's write-ahead log: the daemon restarted on it in %.0f s\n", float64(f.WAL)/(1<<30), f.Seconds)
	return nil
}
