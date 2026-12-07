package source

import (
	"encoding/json"
	"testing"
)

// A source's loads come along unless its entry says "loads": false; anything but a boolean there is refused
// when the configuration loads (ADR-017, section 6).
func TestLoadsOn_OnUnlessFalse(t *testing.T) {
	spec := func(s string) Spec {
		var sp Spec
		if err := json.Unmarshal([]byte(s), &sp); err != nil {
			t.Fatal(err)
		}
		return sp
	}
	for in, want := range map[string]bool{
		`{"name":"b","kind":"dir","path":"x"}`:               true,
		`{"name":"b","kind":"dir","path":"x","loads":true}`:  true,
		`{"name":"b","kind":"dir","path":"x","loads":false}`: false,
	} {
		if got := LoadsOn(spec(in)); got != want {
			t.Errorf("%s: want %v, got %v", in, want, got)
		}
		if err := Validate([]Spec{spec(in)}); err != nil {
			t.Errorf("%s: %v", in, err)
		}
	}
	if err := Validate([]Spec{spec(`{"name":"b","kind":"dir","path":"x","loads":"no"}`)}); err == nil {
		t.Error(`"loads": "no" was taken`)
	}
}
