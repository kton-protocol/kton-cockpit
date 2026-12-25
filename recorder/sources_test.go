package recorder

import "testing"

// The id in ktontrace.c follows its source: a change of the shim without a new id would leave an old installed
// shim looking like this program's own.
func TestShimSourceID(t *testing.T) {
	src, err := Sources.ReadFile("shim/ktontrace.c")
	if err != nil {
		t.Fatal(err)
	}
	if n := len(shimSource.FindAll(src, -1)); n != 1 {
		t.Fatalf("ktontrace.c names %d ids, want one", n)
	}
	if got, want := OwnShimID(), shimSourceSum(src); got != want {
		t.Fatalf("shim_source in ktontrace.c is %s; its source changed, so write %s there", got, want)
	}
}
