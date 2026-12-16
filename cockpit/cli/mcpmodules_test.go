package cli

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/module"
	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
	"github.com/kton-protocol/kton-cockpit/internal/config"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type probeIn struct {
	Ref string `json:"ref"`
}

// probeModule is a module with one tool that reads and one that signs; each answers what it was called with.
func probeModule(name string) module.Module {
	answer := func(_ context.Context, dir string, in any) (any, error) {
		out := map[string]any{"dir": dir}
		if p, ok := in.(*probeIn); ok {
			out["ref"] = p.Ref
		}
		return out, nil
	}
	return module.Module{Name: name, Tools: []module.Tool{
		{Name: "read", Description: "reads", Input: func() any { return &probeIn{} }, Call: answer},
		{Name: "bare", Description: "takes nothing", Call: answer},
		{Name: "sign", Description: "signs", Input: func() any { return &probeIn{} }, Call: answer, Signs: true},
	}}
}

// linkModules makes the MCP door see mods as the linked modules, and the configuration name the signing words
// in verbs (as a module's configuration fragment will, ADR-033 section 1.2) for this test.
func linkModules(t *testing.T, verbs map[string]bool, mods ...module.Module) {
	t.Helper()
	prevMods, prevOff := mcpModules, moduleToolOff
	mcpModules = func() []module.Module { return mods }
	moduleToolOff = func(cfg *config.Config, m module.Module, tool module.Tool) error {
		if tool.Signs && verbs[module.VerbName(m, tool)] && cockpit.ModuleOn(cfg, m.Name) {
			return nil
		}
		return cockpit.ModuleToolOff(cfg, m, tool)
	}
	t.Cleanup(func() { mcpModules, moduleToolOff = prevMods, prevOff })
}

func toolNames(t *testing.T, cs *mcp.ClientSession) []string {
	t.Helper()
	var names []string
	for tool, err := range cs.Tools(context.Background(), nil) {
		if err != nil {
			t.Fatal(err)
		}
		names = append(names, tool.Name)
	}
	slices.Sort(names)
	return names
}

func moduleRepo(t *testing.T, allowed ...string) *testrepo.Repo {
	t.Helper()
	r := testrepo.New(t)
	raw := testrepo.DefaultConfig()
	raw.Claims.AllowedModules = allowed
	r.WriteConfig(t, raw)
	r.Use(t)
	return r
}

// A module's tools are on the MCP door as <module>_<name> only where the repository turns the module on; a
// call runs the module's Go API for the repository, with the arguments decoded strictly; and the ceiling is
// asked again on every call, so a module turned off since the server started is refused module.off (ADR-033
// sections 7 and 8, SPEC §6.4).
func TestMCP_AModuleToolIsServedOnlyWhereTheModuleIsOn(t *testing.T) {
	linkModules(t, nil, probeModule("probe"))
	moduleRepo(t)
	if got := toolNames(t, connect(t, mcpOptions{})); !slices.Equal(got, []string{"cockpit_ask", "cockpit_publish", "cockpit_say"}) {
		t.Fatalf("with the module off: %v", got)
	}

	r := moduleRepo(t, "probe")
	cs := connect(t, mcpOptions{})
	if got := toolNames(t, cs); !slices.Equal(got, []string{"cockpit_ask", "cockpit_publish", "cockpit_say", "probe_bare", "probe_read"}) {
		t.Fatalf("with the module on, its tools that sign nothing: %v", got)
	}
	got, msg := callTool(t, cs, "probe_read", map[string]any{"ref": "sha256:ab"})
	if msg != "" {
		t.Fatalf("probe_read: %s", msg)
	}
	root, _ := filepath.EvalSymlinks(r.Root)
	dir, _ := filepath.EvalSymlinks(got["dir"].(string))
	if got["ref"] != "sha256:ab" || dir != root {
		t.Errorf("probe_read answered %v, want the ref and the repository %s", got, root)
	}
	if _, msg := callTool(t, cs, "probe_read", map[string]any{"ref": "x", "extra": 1}); msg == "" {
		t.Error("an argument the tool's input does not name: want refused")
	}
	if _, msg := callTool(t, cs, "probe_bare", map[string]any{}); msg != "" {
		t.Errorf("probe_bare: %s", msg)
	}
	if _, msg := callTool(t, cs, "probe_bare", map[string]any{"ref": "x"}); msg == "" {
		t.Error("an argument to a tool that takes none: want refused")
	}

	raw := testrepo.DefaultConfig()
	r.WriteConfig(t, raw)
	if _, msg := callTool(t, cs, "probe_read", map[string]any{"ref": "x"}); !strings.Contains(msg, "probe is off") || !strings.Contains(msg, "allowedModules") {
		t.Errorf("after the module was turned off: %q, want module.off naming the line", msg)
	}
}

// A module's tool that signs is a verb (ADR-009, ADR-036 section 2): served only where the configuration's
// verbs names it as <module>.<name>, and refused verb.disabled on a call once it no longer does; without its
// module on it is not served even where verbs names it (SPEC §6.4).
func TestMCP_AModuleToolThatSignsIsAVerbUnderTheCeiling(t *testing.T) {
	verbs := map[string]bool{"probe.sign": true}
	linkModules(t, verbs, probeModule("probe"))
	moduleRepo(t)
	if got := toolNames(t, connect(t, mcpOptions{})); slices.Contains(got, "probe_sign") {
		t.Fatalf("named in verbs but the module off: %v", got)
	}
	moduleRepo(t, "probe")
	cs := connect(t, mcpOptions{})
	if got := toolNames(t, cs); !slices.Contains(got, "probe_sign") {
		t.Fatalf("named in verbs, module on: %v", got)
	}
	if _, msg := callTool(t, cs, "probe_sign", map[string]any{"ref": "x"}); msg != "" {
		t.Fatalf("probe_sign: %s", msg)
	}
	delete(verbs, "probe.sign")
	if _, msg := callTool(t, cs, "probe_sign", map[string]any{"ref": "x"}); !strings.Contains(msg, `verbs names "probe.sign"`) {
		t.Errorf("after verbs stopped naming it: %q, want verb.disabled", msg)
	}
	if got := toolNames(t, connect(t, mcpOptions{})); slices.Contains(got, "probe_sign") {
		t.Errorf("not named in verbs, a new server: %v", got)
	}
}

// A module cannot take a name of the core's tools: the server refuses to start (SPEC §6.4).
func TestMCP_AModuleToolCannotTakeACoreToolsName(t *testing.T) {
	linkModules(t, nil, module.Module{Name: "cockpit", Tools: []module.Tool{{Name: "publish",
		Call: func(context.Context, string, any) (any, error) { return nil, nil }}}})
	moduleRepo(t, "cockpit")
	if _, err := mcpServer(context.Background(), mcpOptions{}); err == nil || !strings.Contains(err.Error(), "cockpit_publish") {
		t.Errorf("a module tool named cockpit_publish: %v, want refused", err)
	}
}

// One name, one tool, across every kind the server serves: a module tool that would take a vocabulary tool's
// name (here a module called ask beside the package query ask_open, which the module door alone would not
// refuse) stops the server at start rather than replacing the query's tool (SPEC §6.4).
func TestMCP_NoTwoToolsOfOneNameAcrossVocabularyAndModules(t *testing.T) {
	vocabRepo(t)
	linkModules(t, nil, module.Module{Name: "ask", Tools: []module.Tool{{Name: "open",
		Call: func(context.Context, string, any) (any, error) { return nil, nil }}}})
	moduleToolOff = func(*config.Config, module.Module, module.Tool) error { return nil }
	if _, err := mcpServer(context.Background(), mcpOptions{}); err != nil {
		t.Fatalf("without --vocabulary there is no ask_open to clash with: %v", err)
	}
	if _, err := mcpServer(context.Background(), mcpOptions{vocabulary: true}); err == nil || !strings.Contains(err.Error(), "ask_open") {
		t.Errorf("a module tool named like a vocabulary tool: %v, want the server refused naming ask_open", err)
	}
}

// The check itself: a name of the core's or a name twice is refused, distinct names pass (SPEC §6.4).
func TestOneToolPerName_RefusesTheCoresNamesAndAnyNameTwice(t *testing.T) {
	tool := func(name string) vocabTool { return vocabTool{tool: &mcp.Tool{Name: name}} }
	if err := oneToolPerName([]vocabTool{tool("ask_open"), tool("say_requests"), tool("probe_read")}); err != nil {
		t.Errorf("distinct names: %v", err)
	}
	for _, tools := range [][]vocabTool{{tool("ask_open"), tool("ask_open")}, {tool("cockpit_publish")}} {
		if err := oneToolPerName(tools); err == nil {
			t.Errorf("%s: want refused", tools[len(tools)-1].tool.Name)
		}
	}
}
