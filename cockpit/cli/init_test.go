package cli

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/internal/config"
)

// init asks the backends how to bind the folder: a git working tree with a GitHub origin becomes
// git mode with that owner and name; a folder no backend recognises becomes local mode, bound to
// itself (ADR-004).
func TestInit_TheBackendThatRecognisesTheFolderBindsIt(t *testing.T) {
	read := func(dir string) map[string]any {
		t.Helper()
		b, err := os.ReadFile(config.ConfigPath(dir))
		must(t, err)
		var c struct {
			Repo map[string]any `json:"repo"`
		}
		must(t, json.Unmarshal(b, &c))
		return c.Repo
	}

	gitDir := t.TempDir()
	for _, args := range [][]string{{"init", "--quiet"}, {"remote", "add", "origin", "git@github.com:someone/somewhere.git"}} {
		c := exec.Command("git", args...)
		c.Dir = gitDir
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	t.Chdir(gitDir)
	must(t, runInit(context.Background()))
	if repo := read(gitDir); repo["owner"] != "someone" || repo["name"] != "somewhere" || repo["mode"] != nil {
		t.Errorf("a GitHub working tree was not bound in git mode: %v", repo)
	}

	plain := t.TempDir()
	t.Chdir(plain)
	must(t, runInit(context.Background()))
	if repo := read(plain); repo["mode"] != "local" || repo["root"] != plain {
		t.Errorf("a plain folder was not bound in local mode to itself: %v", repo)
	}
}

// A git working tree without an origin has no remote for the guard to check (SPEC §5.2). init refuses there and
// writes nothing, naming the remote to add: a configuration with an empty repo.remote failed every later call,
// keygen, doctor and config included, and adding the remote afterwards did not repair it (cockpit-runtime's fresh
// container, 18.12.). Once the origin is there, init and keygen work.
func TestInit_AGitRepositoryWithoutAnOriginIsRefusedAndWritesNothing(t *testing.T) {
	t.Setenv("KTON_KEYS", t.TempDir())
	dir := t.TempDir()
	gitAt(t, dir, "init", "--quiet", "-b", "main")
	t.Chdir(dir)
	err := runInit(context.Background())
	if err == nil || !strings.Contains(err.Error(), "git remote add origin") {
		t.Fatalf("init in a git repository without an origin: want refused, naming `git remote add origin`, got %v", err)
	}
	if _, serr := os.Stat(filepath.Join(dir, ".kton")); !os.IsNotExist(serr) {
		t.Errorf("a refused init wrote .kton/: %v", serr)
	}

	gitAt(t, dir, "remote", "add", "origin", filepath.Join(t.TempDir(), "origin.git"))
	must(t, runInit(context.Background()))
	must(t, runKeygen(context.Background(), []string{"lead"}))
}
