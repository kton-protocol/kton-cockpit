package watch

import "testing"

// On Windows filepath.Rel answers `..\x` for a folder outside the repository: still outside (kton-review on
// kton-cockpit #981, the same bug class as keygen's).
func TestCwdInRepoOnWindows(t *testing.T) {
	if r, ok := cwdInRepo(`C:\work\repo`, `C:\work\elsewhere`); ok {
		t.Errorf("a folder outside the repository is inside: %q", r)
	}
	if r, ok := cwdInRepo(`C:\work\repo`, `C:\work\repo\models\run1`); !ok || r != "models/run1" {
		t.Errorf("a folder inside: %q %v, want models/run1", r, ok)
	}
}
