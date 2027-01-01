package container

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit/executor"
)

func TestMaskArgs_EmptiesWhatTheStepHides(t *testing.T) {
	got := strings.Join(maskArgs(executor.Step{Hide: []string{"keys", ".git"}, HideFiles: []string{"cockpit.config.json"}}), " ")
	for _, want := range []string{"--tmpfs /work/keys", "--tmpfs /work/.git", "--volume /dev/null:/work/cockpit.config.json:ro"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %q", want, got)
		}
	}
}

// In a git worktree .git is a file, and a tmpfs cannot be mounted over one: it is hidden as a file.
func TestMaskArgs_HidesAGitThatIsAFile(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, ".git"), []byte("gitdir: /elsewhere\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, ".kton"), 0o755); err != nil {
		t.Fatal(err)
	}
	got := strings.Join(maskArgs(executor.Step{Root: root, Hide: []string{".kton", ".git"}}), " ")
	if want := "--tmpfs /work/.kton --volume /dev/null:/work/.git:ro"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestRegisteredAsTheDefault(t *testing.T) {
	if e, ok := executor.Lookup(""); !ok || e != (Executor{}) {
		t.Fatalf("the container executor is not the default: %v %v", e, ok)
	}
}
