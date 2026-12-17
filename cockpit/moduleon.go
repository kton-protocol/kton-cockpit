package cockpit

import (
	"fmt"
	"slices"

	"github.com/kton-protocol/kton-cockpit/cockpit/module"
	"github.com/kton-protocol/kton-cockpit/internal/config"
)

// ModuleOn reports whether the repository's configuration turns the module on (ADR-033 section 7): by the
// module's own section where it has one (module.Config, ADR-033 section 1.2), otherwise by its name in
// claims.allowedModules.
func ModuleOn(cfg *config.Config, name string) bool {
	m, ok := module.Lookup(name)
	if !ok {
		m = module.Module{Name: name}
	}
	return moduleOn(cfg, m)
}

func moduleOn(cfg *config.Config, m module.Module) bool {
	if slices.Contains(cfg.Raw.Claims.AllowedModules, m.Name) {
		return true
	}
	return slices.ContainsFunc(m.Config.Sections, func(s module.Section) bool { return cfg.HasSection(s.Name) })
}

// ModuleVerbOn reports whether the configuration's verbs names a module's signing word, <module>.<name>, as
// true (ADR-036 section 2): a module's verbs enter the ceiling through its own configuration (ADR-033 section
// 1.2, config.Verbs.Modules), off unless named.
func ModuleVerbOn(cfg *config.Config, verb string) bool { return cfg.Raw.Verbs.On(verb) }

// ModuleOff is the refusal of a module that is linked but off in this repository (ADR-033 section 7): its code
// module.off, and a reason naming the configuration line that turns it on.
func ModuleOff(name, line string) *Refusal {
	return &Refusal{Code: "module.off", Clause: "SPEC §6.4",
		Reason: fmt.Sprintf("the module %s is off in this repository: %s in .kton/cockpit.config.json turns it on", name, line)}
}

// ModuleToolOff is why a module's MCP tool may not run in this repository, nil when it may (SPEC §6.4): the
// module off is module.off, naming claims.allowedModules; a tool that signs and that verbs does not name is
// verb.disabled, naming <module>.<name>. The MCP door asks it when it starts and again on every call, so the
// ceiling is the configuration as it is now, never what the server saw.
func ModuleToolOff(cfg *config.Config, m module.Module, t module.Tool) error {
	if !moduleOn(cfg, m) {
		return ModuleOff(m.Name, fmt.Sprintf(`"claims": {"allowedModules": [%q]}`, m.Name))
	}
	if t.Signs && !ModuleVerbOn(cfg, module.VerbName(m, t)) {
		return &Refusal{Code: "verb.disabled", Clause: "SPEC §6.4",
			Reason: fmt.Sprintf("%s signs, so it is a verb (ADR-009): it is off until the configuration's verbs names %q",
				module.ToolName(m, t), module.VerbName(m, t))}
	}
	return nil
}
