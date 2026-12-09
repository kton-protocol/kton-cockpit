package gitrange

import (
	"strings"
	"testing"
)

// A rule's value range:FROM..TO parses at the first "..": both sides non-empty field names without ".."
// (ADR-029 item 3).
func TestFields_ParsesAtTheFirstSeparator(t *testing.T) {
	for v, want := range map[string][2]string{
		"range:since..commit": {"since", "commit"},
		"range:a.b..c.d":      {"a.b", "c.d"},
	} {
		if from, to, ok := Fields(v); !ok || from != want[0] || to != want[1] {
			t.Errorf("%s: got %q %q %v", v, from, to, ok)
		}
	}
	for _, v := range []string{"range:..x", "range:a..", "range:a..b..c", "range:ab", "range:", "field:a..b", "a..b"} {
		if _, _, ok := Fields(v); ok {
			t.Errorf("%s: want not a range value", v)
		}
	}
}

// A range binding names two full hashes of one object format; a ref or a short hash is refused (ADR-030
// item 3).
func TestBinding_TakesTwoFullHashesOnly(t *testing.T) {
	a, b := strings.Repeat("a", 40), strings.Repeat("B", 40)
	if s, c, isRange, err := Binding("range:" + a + ".." + b); !isRange || err != nil || s != a || c != strings.ToLower(b) {
		t.Errorf("two SHA-1 hashes: %q %q %v %v", s, c, isRange, err)
	}
	if _, _, isRange, err := Binding("range:" + strings.Repeat("1", 64) + ".." + strings.Repeat("2", 64)); !isRange || err != nil {
		t.Errorf("two SHA-256 hashes: %v %v", isRange, err)
	}
	if _, _, isRange, _ := Binding("data/folder"); isRange {
		t.Error("a path is not a range")
	}
	for _, v := range []string{"range:" + a[:12] + ".." + b, "range:main.." + b, "range:" + a, "range:" + a + ".." + strings.Repeat("c", 64),
		"range:" + a + ".." + strings.Repeat("g", 40), "range:" + a + ".." + b + ".." + b} {
		if _, _, isRange, err := Binding(v); !isRange || err == nil {
			t.Errorf("%s: want refused", v)
		}
	}
}

// The checkout form range:@remote..@head is the one value with "@" names; any other value naming one is no
// range value, so a field never shadows the form and the form never takes another name (ADR-030, amended on
// qualification f4adf43f).
func TestFields_TheCheckoutFormIsTheOnlyAtName(t *testing.T) {
	if from, to, ok := Fields(Checkout); !ok || from != Remote || to != Head || !IsCheckout("range:@remote..@head") {
		t.Errorf("the checkout form: %q %q %v", from, to, ok)
	}
	for _, v := range []string{"range:@remote..commit", "range:since..@head", "range:@head..@remote", "range:@remote..@HEAD",
		"range:@origin..@head", "range:@remote..@head..x"} {
		if _, _, ok := Fields(v); ok || IsCheckout(v) {
			t.Errorf("%s: want not a range value", v)
		}
	}
}
