package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/module"
	"github.com/kton-protocol/kton-cockpit/internal/config"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// The modules whose tools the MCP door serves, and the ceiling it asks of each: the linked modules and the
// configuration's answer (cockpit.ModuleToolOff). Variables only so a test can link a module of its own and
// stand in for a configuration that names a module's signing word.
var (
	mcpModules    = module.All
	moduleToolOff = cockpit.ModuleToolOff
)

// moduleTools are the MCP tools of the linked modules that are on in the repository of cfg, each served as
// <module>_<name> (ADR-033 section 8, SPEC §6.4): a module that is off brings none, and a tool that signs is
// served only where the configuration's verbs names it. Every call asks the configuration again, as it is
// then, before the tool runs; a call's arguments are decoded strictly into the tool's input.
func moduleTools(cfg *config.Config) ([]vocabTool, error) {
	var out []vocabTool
	for _, m := range mcpModules() {
		for _, t := range m.Tools {
			if moduleToolOff(cfg, m, t) != nil {
				continue
			}
			name := module.ToolName(m, t)
			if strings.HasPrefix(name, "cockpit_") {
				return nil, fmt.Errorf("mcp: the module %s would serve %s, a name of the core's tools", m.Name, name)
			}
			schema, err := toolSchema(t)
			if err != nil {
				return nil, fmt.Errorf("mcp: the tool %s: %w", name, err)
			}
			out = append(out, vocabTool{
				tool: &mcp.Tool{Name: name, Description: t.Description, InputSchema: schema},
				call: moduleToolCall(m, t),
			})
		}
	}
	return out, nil
}

// toolSchema is the input schema of a module's tool, inferred from its input type; a tool without input takes
// an empty object.
func toolSchema(t module.Tool) (*jsonschema.Schema, error) {
	if t.Input == nil {
		return objectSchema(nil, nil), nil
	}
	// A struct's schema admits no property it does not name, so the server refuses an unknown argument
	// before the call; the decoder below refuses it again for a caller that reaches the handler otherwise.
	return jsonschema.ForType(reflect.TypeOf(t.Input()).Elem(), nil)
}

// moduleToolCall runs one module tool for the repository the server was started in: the configuration read
// now, its ceiling asked again, the arguments decoded strictly, then the module's Go API.
func moduleToolCall(m module.Module, t module.Tool) func(ctx context.Context, args map[string]any) (any, error) {
	return func(ctx context.Context, args map[string]any) (any, error) {
		cfg, err := config.Load(ctx, ".")
		if err != nil {
			return nil, err
		}
		if err := moduleToolOff(cfg, m, t); err != nil {
			return nil, err
		}
		var in any
		if t.Input != nil {
			in = t.Input()
			b, err := json.Marshal(args)
			if err != nil {
				return nil, err
			}
			dec := json.NewDecoder(bytes.NewReader(b))
			dec.DisallowUnknownFields()
			if err := dec.Decode(in); err != nil {
				return nil, cockpit.Refuse("argument", "SPEC §6.4", "%s: %v", module.ToolName(m, t), err)
			}
		}
		return t.Call(ctx, cfg.RepoRoot, in)
	}
}

// oneToolPerName refuses, before the server starts, a vocabulary, run, declared or module tool that would take a
// name of the core's tools (cockpit_…) or the name of another of them, so no tool silently replaces another
// (SPEC §6.2, SPEC §6.4).
func oneToolPerName(tools []vocabTool) error {
	names := map[string]bool{}
	for _, t := range tools {
		if strings.HasPrefix(t.tool.Name, "cockpit_") || names[t.tool.Name] {
			return fmt.Errorf("mcp: two tools would be named %s (the core's, a package's or a module's): the server does not start", t.tool.Name)
		}
		names[t.tool.Name] = true
	}
	return nil
}
