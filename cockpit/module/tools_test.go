package module

import (
	"context"
	"testing"
)

func call(context.Context, string, any) (any, error) { return nil, nil }

type toolIn struct {
	Ref string `json:"ref"`
}

// A module's MCP tools are named <module>_<name> and, when they sign, <module>.<name> in verbs; the door
// refuses a tool it could not serve: no plain name, no Call, a name twice, an Input that is no struct
// (ADR-033 section 8, SPEC §6.4).
func TestRegister_ToolsAreNamedAndChecked(t *testing.T) {
	m := Module{Name: "rays", Tools: []Tool{
		{Name: "propose", Call: call, Input: func() any { return &toolIn{} }},
		{Name: "extract_now", Call: call, Signs: true},
	}}
	if err := registerT(t, m); err != nil {
		t.Fatalf("a module with two plain tools: %v", err)
	}
	got, _ := Lookup("rays")
	if len(got.Tools) != 2 || ToolName(got, got.Tools[0]) != "rays_propose" || VerbName(got, got.Tools[1]) != "rays.extract_now" {
		t.Errorf("names: %q %q", ToolName(got, got.Tools[0]), VerbName(got, got.Tools[1]))
	}
	for name, tools := range map[string][]Tool{
		"no call":          {{Name: "a"}},
		"no name":          {{Call: call}},
		"upper case":       {{Name: "Propose", Call: call}},
		"dash":             {{Name: "pro-pose", Call: call}},
		"dot":              {{Name: "pro.pose", Call: call}},
		"leading digit":    {{Name: "1a", Call: call}},
		"twice":            {{Name: "a", Call: call}, {Name: "a", Call: call}},
		"input not a ptr":  {{Name: "a", Call: call, Input: func() any { return toolIn{} }}},
		"input not struct": {{Name: "a", Call: call, Input: func() any { s := ""; return &s }}},
		"input nil value":  {{Name: "a", Call: call, Input: func() any { return nil }}},
	} {
		if err := registerT(t, Module{Name: "beta", Tools: tools}); err == nil {
			t.Errorf("%s: registered, want a refusal", name)
		}
	}
	if err := registerT(t, Module{Name: "gamma", Tools: []Tool{{Name: "a_2", Call: call}}}); err != nil {
		t.Errorf("a name of letters, digits and _: %v", err)
	}
}
