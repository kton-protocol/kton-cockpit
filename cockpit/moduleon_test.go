package cockpit

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit/module"
	"github.com/kton-protocol/kton-cockpit/internal/binaries"
	"github.com/kton-protocol/kton-cockpit/internal/config"
)

// A linked module is off until the configuration turns it on (ADR-033 section 7): its tool is refused
// module.off, the reason naming the line that turns it on; on, a tool that signs nothing may run, and one that
// signs is a verb, refused verb.disabled until verbs names it as <module>.<name> (SPEC §6.4).
func TestModuleToolOff_OffUntilConfiguredAndASigningToolIsAVerb(t *testing.T) {
	noop := func(context.Context, string, any) (any, error) { return nil, nil }
	m := module.Module{Name: "probe"}
	read, sign := module.Tool{Name: "read", Call: noop}, module.Tool{Name: "sign", Call: noop, Signs: true}
	code := func(err error) string {
		var r *Refusal
		if errors.As(err, &r) {
			return r.Code
		}
		return ""
	}
	off := &config.Config{Raw: config.Raw{Claims: config.Claims{AllowedModules: []string{"other"}}}}
	for _, tool := range []module.Tool{read, sign} {
		err := ModuleToolOff(off, m, tool)
		if code(err) != "module.off" || !strings.Contains(err.Error(), `"allowedModules": ["probe"]`) {
			t.Errorf("%s with the module off: %v, want module.off naming the line", tool.Name, err)
		}
	}
	on := &config.Config{Raw: config.Raw{Claims: config.Claims{AllowedModules: []string{"other", "probe"}}}}
	if err := ModuleToolOff(on, m, read); err != nil {
		t.Errorf("a tool that signs nothing, module on: %v", err)
	}
	if err := ModuleToolOff(on, m, sign); code(err) != "verb.disabled" || !strings.Contains(err.Error(), `"probe.sign"`) {
		t.Errorf("a signing tool verbs does not name: %v, want verb.disabled naming probe.sign", err)
	}
	if ModuleOn(off, "probe") || !ModuleOn(on, "probe") {
		t.Error("ModuleOn does not follow claims.allowedModules")
	}
	r := ModuleOff("probe", "x")
	if r.Code != "module.off" || r.Clause != "SPEC §6.4" || !strings.Contains(r.Reason, "probe is off") || !strings.Contains(r.Reason, "x in .kton/cockpit.config.json") {
		t.Errorf("ModuleOff = %+v", r)
	}
}

// A module's own section turns it on (ADR-033 section 7), as its name in claims.allowedModules does; a signing
// tool is on where verbs names <module>.<name> true (ADR-036 section 2, config.Verbs).
func TestModuleToolOff_ItsOwnSectionTurnsAModuleOnAndVerbsTurnsItsSigningToolOn(t *testing.T) {
	noop := func(context.Context, string, any) (any, error) { return nil, nil }
	m := module.Module{Name: "probe", Config: module.Config{Sections: []module.Section{{Name: "probeSection", Schema: []byte(`{}`)}}}}
	read, sign := module.Tool{Name: "read", Call: noop}, module.Tool{Name: "sign", Call: noop, Signs: true}
	withSection := &config.Config{Sections: []string{"repo", "probeSection"}}
	if err := ModuleToolOff(withSection, m, read); err != nil {
		t.Errorf("the module's own section is configured: %v, want on", err)
	}
	if err := ModuleToolOff(&config.Config{Sections: []string{"repo", "otherSection"}}, m, read); err == nil {
		t.Error("another section configured: want module.off")
	}
	if err := ModuleToolOff(withSection, m, sign); err == nil {
		t.Error("a signing tool verbs does not name: want verb.disabled")
	}
	withSection.Raw.Verbs.Modules = map[string]bool{"probe.sign": true}
	if err := ModuleToolOff(withSection, m, sign); err != nil {
		t.Errorf("verbs names probe.sign true: %v, want on", err)
	}
	withSection.Raw.Verbs.Modules["probe.sign"] = false
	if err := ModuleToolOff(withSection, m, sign); err == nil || !ModuleVerbOn(&config.Config{Raw: config.Raw{Verbs: config.Verbs{Modules: map[string]bool{"x.y": true}}}}, "x.y") {
		t.Error("verbs names probe.sign false: want verb.disabled; ModuleVerbOn must follow verbs")
	}
}

// The public view of a record is what the kernel read, field for field, nothing added (ADR-036 section 3).
func TestRecordOf_IsTheRecordAsRead(t *testing.T) {
	d := &binaries.FotonDetail{ID: "sha256:r", Cmd: "cd w && Rscript s.R", Kind: "script", EnvRef: "oci://img@sha256:00",
		SignerKeyID: "k", Inputs: []binaries.FotonFile{{Path: "w/s.R", Hash: "sha256:1"}, {Path: "w/d.csv", Hash: "sha256:2"}},
		Outputs: []binaries.FotonFile{{Path: "w/o.csv", Hash: "sha256:3"}}}
	want := &Record{ID: "sha256:r", Cmd: "cd w && Rscript s.R", EnvRef: "oci://img@sha256:00",
		Inputs:  []RecordFile{{Path: "w/s.R", Hash: "sha256:1"}, {Path: "w/d.csv", Hash: "sha256:2"}},
		Outputs: []RecordFile{{Path: "w/o.csv", Hash: "sha256:3"}}}
	if got := RecordOf(d); !reflect.DeepEqual(got, want) {
		t.Errorf("RecordOf = %+v\nwant %+v", got, want)
	}
}
