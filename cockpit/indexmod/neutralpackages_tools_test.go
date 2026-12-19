package indexmod

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/gitmick/ktonpkg/scope"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/workflowmod"
)

// tools@1 (ADR-038 section 6, SPEC §8.13): the words for tools, sealed like the other neutral packages but not one
// of neutralPackages, which every neutral repository installs.
const toolsQualifiesAs = "https://kton.dev/v/qualifies-as"

// newToolsRepo is a neutral repository with tools@1 installed and allowed as well.
func newToolsRepo(t *testing.T, image string) *neutralRepo {
	t.Helper()
	n := newNeutralRepo(t, image)
	if inst, err := workflowmod.Install(context.Background(), n.c, workflowmod.InstallRequest{Path: sealedNeutral(t, "tools"), Allow: true}); err != nil || !inst.Allowed {
		t.Fatalf("install tools@1 --allow: %+v %v", inst, err)
	}
	return n
}

func sha(c byte) string { return "sha256:" + strings.Repeat(string(c), 64) }

// Every template of tools@1 signs, with only its required fields and with all of them; a required field missing
// or a value outside an enum is refused.
func TestNeutralPackages_ToolsInstallAndSignWithEveryTemplate(t *testing.T) {
	n := newToolsRepo(t, "")
	ctx := context.Background()
	tool, spectrum, potential, revision := sha('a'), sha('b'), publishOne(t, n.r).FotonID, sha('c')
	q := n.say(t, "", "qualifies-as", tool, map[string]string{"spectrum": spectrum, "check": sha('d'), "verdict": "qualified", "value": "qualifies"})
	for _, c := range []struct {
		template, subject string
		fields            map[string]string
	}{
		{"tool", tool, map[string]string{"name": "r"}},
		{"tool", tool, map[string]string{"name": "r", "version": "4.4.3", "type": "image", "description": "R in an image", "normaliser": potential}},
		{"tool", "https://service.invalid/api", map[string]string{"name": "a remote service", "type": "remote-service"}},
		{"used-for", tool, map[string]string{"purpose": "analyses", "rationale": "the validated version"}},
		{"used-for", revision, map[string]string{"purpose": "analyses", "rationale": "r", "not-for": "graphics"}},
		{"normaliser", potential, map[string]string{"description": "drops the run header", "rationale": "it holds the time", "scope": "tool-wide"}},
		{"normaliser", potential, map[string]string{"description": "d", "rationale": "r", "scope": "test", "removes": "timestamps", "spectrum": spectrum}},
		{"comparator", potential, map[string]string{"description": "compares a number", "rationale": "rounding", "verdicts": `["within 0.02","outside 0.02"]`}},
		{"comparator", potential, map[string]string{"description": "d", "rationale": "r", "verdicts": `["within"]`, "decides": "equal enough", "for": "test-mc", "spectrum": spectrum}},
		{"installed", revision, map[string]string{"class": spectrum, "identity": tool, "programs": `["Rscript"]`}},
		{"installed", revision, map[string]string{"class": spectrum, "identity": tool, "programs": `["Rscript"]`, "state": "removed"}},
		{"qualifies-as", tool, map[string]string{"spectrum": spectrum, "check": sha('d'), "verdict": "withdrawn", "value": "taken back", "class": spectrum, "revision": revision}},
		{"objects-to", q, map[string]string{"why": "the comparator was fed the candidate twice"}},
		{"objects-to", q, map[string]string{"why": "see the record", "evidence": potential}},
		{"composed-of", sha('f'), map[string]string{"parts": `["` + spectrum + `"]`}},
		{"composed-of", sha('f'), map[string]string{"parts": `["` + spectrum + `"]`, "revision": revision}},
	} {
		n.say(t, "", c.template, c.subject, c.fields)
	}
	for _, c := range []struct {
		template, subject string
		fields            map[string]string
	}{
		{"tool", tool, map[string]string{"version": "4.4.3"}},
		{"tool", tool, map[string]string{"name": "r", "type": "container"}},
		{"used-for", tool, map[string]string{"purpose": "analyses"}},
		{"normaliser", potential, map[string]string{"description": "d", "rationale": "r"}},
		{"normaliser", potential, map[string]string{"description": "d", "rationale": "r", "scope": "everything"}},
		{"comparator", potential, map[string]string{"description": "d", "rationale": "r"}},
		{"installed", revision, map[string]string{"class": spectrum, "identity": tool, "programs": "[]", "state": "gone"}},
		{"qualifies-as", tool, map[string]string{"spectrum": spectrum, "check": sha('d'), "verdict": "qualified"}},
		{"qualifies-as", tool, map[string]string{"spectrum": spectrum, "check": sha('d'), "verdict": sha('e'), "value": "a hash"}},
		{"qualifies-as", tool, map[string]string{"spectrum": spectrum, "check": sha('d'), "verdict": "passed", "value": "another word"}},
		{"objects-to", q, map[string]string{"evidence": potential}},
		{"composed-of", sha('f'), map[string]string{"revision": revision}},
	} {
		if _, err := n.c.Say(ctx, cockpit.SayRequest{Subject: c.subject, Template: c.template, Fields: c.fields}); err == nil {
			t.Errorf("say %s %v: want a missing required field or a value outside the enum refused", c.template, c.fields)
		}
	}
}

// tools@1's templates carry no level and no tolerance field (ADR-038 section 3); qualifies-as keeps the field names
// of the qualified-environments example's template, spectrum, check and value as strings and verdict pinned to
// qualified or withdrawn; every predicate is under https://kton.dev/v/tools/
// but qualifies-as, which keeps kton's https://kton.dev/v/qualifies-as; and the package names no IRI outside the
// neutral namespaces, no company and no person.
func TestNeutralPackages_ToolsCarryNoNonNeutralIRIAndNoPersonName(t *testing.T) {
	p, err := scope.Open(sealedNeutral(t, "tools"))
	need(t, err)
	rev, _, err := p.Sealed()
	need(t, err)
	ts, err := rev.Templates()
	need(t, err)
	want := []string{"comparator", "composed-of", "installed", "normaliser", "objects-to", "qualifies-as", "tool", "used-for"}
	var got []string
	for name := range ts {
		got = append(got, name)
	}
	if len(got) != len(want) {
		t.Errorf("tools@1 brings the templates %v, want %v", got, want)
	}
	predicate := regexp.MustCompile(`"predicate":\s*"([^"]+)"`)
	for _, name := range want {
		b, ok := ts[name]
		if !ok {
			t.Errorf("tools@1 brings no template %s", name)
			continue
		}
		s := string(b)
		for _, bad := range []string{`"level"`, `"tolerance"`} {
			if strings.Contains(s, bad) {
				t.Errorf("tools@1's %s has the field %s", name, bad)
			}
		}
		m := predicate.FindStringSubmatch(s)
		switch {
		case m == nil:
			t.Errorf("tools@1's %s has no predicate", name)
		case name == "qualifies-as" && m[1] != toolsQualifiesAs:
			t.Errorf("qualifies-as signs %s, want kton's %s", m[1], toolsQualifiesAs)
		case name != "qualifies-as" && m[1] != "https://kton.dev/v/tools/"+name:
			t.Errorf("tools@1's %s signs %s, want https://kton.dev/v/tools/%s", name, m[1], name)
		}
	}
	if !regexp.MustCompile(`"verdict":\s*\{"type":\s*"enum",\s*"required":\s*true,\s*"values":\s*\["qualified",\s*"withdrawn"\]\}`).Match(ts["qualifies-as"]) {
		t.Errorf("qualifies-as: want verdict a required enum of qualified and withdrawn, the only verdict a reader counts being qualified")
	}
	for _, f := range []string{"spectrum", "check", "value"} {
		if !regexp.MustCompile(`"` + f + `":\s*\{"type":\s*"string",\s*"required":\s*true\}`).Match(ts["qualifies-as"]) {
			t.Errorf("qualifies-as: want %s a required string, as the example's template has it", f)
		}
	}

	allowed := []string{"https://kton.dev/", "http://www.w3.org/", "http://purl.org/dc/terms/", "urn:kton:"}
	iri := regexp.MustCompile(`(https?://[^\s"'<>)\]}]+|urn:[A-Za-z0-9:._-]+)`)
	root := neutralSource(t, "tools")
	files := 0
	need(t, filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		files++
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		s, rel := string(b), strings.TrimPrefix(path, root+string(filepath.Separator))
		for _, bad := range []string{"scinteco", "example.org"} {
			if strings.Contains(strings.ToLower(s), bad) {
				t.Errorf("tools@1/%s names %q", rel, bad)
			}
		}
		for _, m := range iri.FindAllString(s, -1) {
			ok := false
			for _, a := range allowed {
				ok = ok || strings.HasPrefix(m, a)
			}
			if !ok {
				t.Errorf("tools@1/%s names the IRI %s, outside the neutral namespaces", rel, m)
			}
		}
		if strings.Contains(s, "MH") {
			t.Errorf("tools@1/%s names MH", rel)
		}
		return nil
	}))
	if files < 8+5+1 {
		t.Fatalf("read %d files of tools/: the sources are missing", files)
	}
}
