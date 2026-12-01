package workflowmod

import "testing"

// A run is named after what a caller must give, not after a folder that happens to sort first.
func TestRunDir_NamesARunAfterItsRequiredInput(t *testing.T) {
	b := map[string]string{"resources": "docs/shared", "source": "docs/one.md"}
	if got := runDir("render", b, []string{"source"}); got != "work/render/one" {
		t.Errorf("want work/render/one, got %s", got)
	}
	if got := runDir("render", map[string]string{"source": "docs/two.md"}, nil); got != "work/render/two" {
		t.Errorf("want work/render/two, got %s", got)
	}
}
