package workflowmod

import (
	"context"
	"encoding/json"
	"fmt"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/gitmick/ktonpkg/scope"
	"github.com/google/jsonschema-go/jsonschema"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/module"
	"github.com/kton-protocol/kton-cockpit/internal/config"
	"github.com/kton-protocol/kton-cockpit/internal/mcpsurface"
	"github.com/kton-protocol/kton-cockpit/internal/packages"
)

// tools are the MCP tools that run the installed workflows, served only with `cockpit mcp --runs`: run_<name>
// per workflow package, and the tools the allowed verticles declare for a ray (ktonpkg v0.3.0:
// mcp/<name>.json). A package that declares its ray's tool is served by that declaration, not twice.
func tools(ctx context.Context, dir string) ([]module.Tool, error) {
	cfg, err := config.Load(ctx, dir)
	if err != nil {
		return nil, err
	}
	c := cockpit.New(cockpit.Start{Dir: dir})
	runs, err := runTools(ctx, cfg, c)
	if err != nil {
		return nil, err
	}
	declared, err := declaredTools(cfg, c)
	if err != nil {
		return nil, err
	}
	for _, d := range declared {
		runs = slices.DeleteFunc(runs, func(t module.Tool) bool { return t.Name == mcpsurface.ToolName("run", d.Ray) })
	}
	return append(runs, declared...), nil
}

func asTool(name, desc, ray string, schema *jsonschema.Schema, call func(context.Context, map[string]any) (any, error)) (module.Tool, error) {
	in, err := json.Marshal(schema)
	return module.Tool{Name: name, Description: desc, Ray: ray, Input: in, Call: call}, err
}

// runTools are the tools of the installed workflow packages: run_<name> binds the arguments to
// the ray's holes and runs it as WorkflowRun does, each step a recorded foton in the image the
// configuration pins. A required hole is a required argument; nothing falls back to the package's
// test data, as with workflow run.
func runTools(ctx context.Context, cfg *config.Config, c *cockpit.Cockpit) ([]module.Tool, error) {
	all, err := packages.List(cfg.RepoRoot)
	if err != nil {
		return nil, err
	}
	var out []module.Tool
	seen := map[string]bool{}
	for _, in := range all {
		prof, _ := in.Revision.Profile()
		if (prof != scope.ProfileWorkflow && prof != scope.ProfileVerticle) || seen[in.Package.Name] {
			continue
		}
		if ray, err := in.Revision.Ray(); err != nil || ray == nil {
			continue // a verticle without steps has nothing to run
		}
		seen[in.Package.Name] = true
		show, err := WorkflowShow(ctx, c, in.Package.Name)
		if err != nil {
			return nil, err
		}
		props := map[string]*jsonschema.Schema{}
		var required, steps []string
		for _, h := range show.Holes {
			what := "a repo-relative file for the step " + h.Step + "'s slot " + h.Slot
			if h.Type == "param" {
				what = "the value of the step " + h.Step + "'s parameter " + h.Param
			} else if h.Type == "dir" {
				what = "a repo-relative folder for the step " + h.Step + "'s slot " + h.Slot
			}
			if h.Description != "" {
				what = h.Description + " (" + what + ")"
			}
			props[h.Name] = &jsonschema.Schema{Type: "string", Description: what}
			if h.Required {
				required = append(required, h.Name)
			}
		}
		for _, st := range show.Steps {
			steps = append(steps, st.ID)
		}
		props["dir"] = &jsonschema.Schema{Type: "string", Description: "the repo-relative working directory (default work/" + show.Name + ")"}
		name := show.Name
		t, err := asTool(mcpsurface.ToolName("run", name),
			fmt.Sprintf("Run the workflow %s (%s): steps %s, each recorded as a foton in the image this "+
				"repository pins; returns each step's outputs with their hashes and foton id.", name, show.Label, strings.Join(steps, " → ")), "",
			mcpsurface.ObjectSchema(props, required), func(ctx context.Context, args map[string]any) (any, error) {
				req := WorkflowRunRequest{Name: name, Bindings: map[string]string{}}
				for k, v := range args {
					if k == "dir" {
						req.Dir = fmt.Sprint(v)
						continue
					}
					req.Bindings[k] = fmt.Sprint(v)
				}
				return WorkflowRun(ctx, c, req)
			})
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, nil
}

// declaredTools are the tools the allowed verticles declare for a ray: the declaration names the tool,
// says what it does and gives its input schema; bind maps the ray's hole to an input field.
func declaredTools(cfg *config.Config, c *cockpit.Cockpit) (tools []module.Tool, err error) {
	voc, err := packages.Allowed(cfg.RepoRoot, cfg.Raw.Claims.AllowedPackages, cfg.Raw.Claims.AllowedModules)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(voc.MCPTools))
	for n, t := range voc.MCPTools {
		if t.Ray != "" {
			names = append(names, n)
		}
	}
	sort.Strings(names)
	for _, name := range names {
		t, src := voc.MCPTools[name], voc.From["mcp:"+name]
		var schema jsonschema.Schema
		if err := json.Unmarshal(t.Input, &schema); err != nil {
			return nil, fmt.Errorf("the MCP tool %s of %s: its input is not a JSON Schema: %v", name, src.Name, err)
		}
		bind, pkg := t.Bind, src.Name
		var lead []string // the holes a caller must fill: what a run is about
		for hole, field := range bind {
			if slices.Contains(schema.Required, field) {
				lead = append(lead, hole)
			}
		}
		if schema.Type == "" {
			schema.Type = "object"
		}
		desc := strings.TrimSpace(t.Description + fmt.Sprintf(" (declared by the package %s)", pkg))
		tool, err := asTool(name, desc, pkg, &schema, func(ctx context.Context, args map[string]any) (any, error) {
			req := WorkflowRunRequest{Name: pkg, Bindings: map[string]string{}}
			for hole, field := range bind {
				if a, ok := args[field]; ok && fmt.Sprint(a) != "" {
					req.Bindings[hole] = fmt.Sprint(a)
				}
			}
			req.Dir = runDir(pkg, req.Bindings, lead)
			return WorkflowRun(ctx, c, req)
		})
		if err != nil {
			return nil, err
		}
		tools = append(tools, tool)
	}
	return tools, nil
}

// runDir is where a declared ray tool runs: work/<package>/<name of what the run is about>, the
// first lead hole bound, else the first bound. Two calls with different sources do not overwrite
// each other's files, and the same source lands in the same place, where the same work is the same
// record. A folder of resources beside the source does not name the run: several sources share one.
func runDir(pkg string, bindings map[string]string, lead []string) string {
	holes := make([]string, 0, len(bindings))
	for h := range bindings {
		holes = append(holes, h)
	}
	sort.Strings(holes)
	sort.Strings(lead)
	holes = append(slices.Clone(lead), holes...)
	for _, h := range holes {
		base := path.Base(filepath.ToSlash(bindings[h]))
		if bindings[h] == "" {
			continue
		}
		if stem := strings.TrimSuffix(base, path.Ext(base)); stem != "" && stem != "." && stem != "/" {
			return path.Join("work", pkg, regexp.MustCompile(`[^A-Za-z0-9._-]`).ReplaceAllString(stem, "_"))
		}
	}
	return ""
}
