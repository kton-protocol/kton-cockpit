//go:build docker

package indexmod

import (
	"context"
	"testing"

	"kton.dev/plankton/core"

	"github.com/kton-protocol/kton-cockpit/cockpit"
)

// publishIn publishes one run with the given envRef and class (either may be empty) and returns its id.
func publishIn(t *testing.T, n *neutralRepo, name, envRef, class string) cockpit.PublishResult {
	t.Helper()
	n.r.Write(t, "data/"+name+".in", name+" in\n")
	n.r.Write(t, "data/"+name+".out", name+" out\n")
	_, out, err := Publish(context.Background(), nil, cockpit.PublishRequest{Inputs: []string{"data/" + name + ".in"},
		Outputs: []string{"data/" + name + ".out"}, Cmd: "run " + name, EnvRef: envRef, Environment: class})
	if err != nil || out.FotonID == "" {
		t.Fatalf("publish %s (envRef %q, class %q): %v", name, envRef, class, err)
	}
	return out
}

// publishCheck publishes a spectrum-check foton that reads a spectrum file of its own and writes a report, and returns
// the foton and the spectrum's id (the file's hash, the id a qualifies-as names).
func publishCheck(t *testing.T, n *neutralRepo, name string) (cockpit.PublishResult, string) {
	t.Helper()
	spectrum := `{"spectrum":"` + name + `","members":[]}` + "\n"
	n.r.Write(t, "data/"+name+".spectrum.json", spectrum)
	n.r.Write(t, "data/"+name+".report.json", `[]`+"\n")
	_, out, err := Publish(context.Background(), nil, cockpit.PublishRequest{Inputs: []string{"data/" + name + ".spectrum.json"},
		Outputs: []string{"data/" + name + ".report.json"}, Cmd: "check " + name})
	if err != nil || out.FotonID == "" {
		t.Fatalf("publish the check %s: %v", name, err)
	}
	return out, core.HashBytes([]byte(spectrum))
}

// tools@1's tool-of-run: the tool is the record's envRef (an oci digest or a bare sha256); state is trusted for a
// standing qualification by a key of TIER, untrusted when only other keys qualify it, not-qualified when it is
// withdrawn, objected to or absent; a run whose envRef pins no digest has no tool, and a run without envRef is no
// row, nor is a run that declares a class, whose tool travels in its kton-env/v1 statement (a later step).
func TestNeutralPackages_ToolsToolOfRun(t *testing.T) {
	t.Setenv("COCKPIT_INDEX_DIR", t.TempDir())
	n := newToolsRepo(t, oxigraphImage)
	img, bare, other := sha('1'), sha('2'), sha('3')
	class, class2 := sha('4'), sha('5')
	inImage := publishIn(t, n, "a", "oci://registry.invalid/r@"+img, "").FotonID
	onBare := publishIn(t, n, "b", bare, "").FotonID
	onHost := publishIn(t, n, "c", "host:somewhere", "").FotonID
	noEnv := publishIn(t, n, "d", "", "").FotonID
	inOther := publishIn(t, n, "e", other, "").FotonID
	publishIn(t, n, "f", other, class) // a v1 run in a class: its envRef is a kton-env/v1 statement, not in the index
	made := sha('8')                   // its qualification's check names no foton in view
	onMade := publishIn(t, n, "g", made, "").FotonID
	checked, spectrum := publishCheck(t, n, "check") // the spectrum-check foton the qualifications name, and what it read
	check := checked.FotonID
	unread := sha('9') // its qualification names a spectrum its check did not read
	onUnread := publishIn(t, n, "h", unread, "").FotonID

	tc := n.say(t, "lead", "tool", img, map[string]string{"name": "r", "version": "4.4.3", "type": "image", "normaliser": noEnv})
	n.say(t, "lead", "qualifies-as", img, map[string]string{"spectrum": spectrum, "check": check, "verdict": "qualified", "value": "qualifies"})
	// bare: qualified only by the peer.
	n.say(t, "peer", "qualifies-as", bare, map[string]string{"spectrum": spectrum, "check": check, "verdict": "qualified", "value": "q"})
	// other: qualified by the lead and objected to by the peer.
	q := n.say(t, "lead", "qualifies-as", other, map[string]string{"spectrum": spectrum, "check": check, "verdict": "qualified", "value": "q"})
	n.say(t, "peer", "objects-to", q, map[string]string{"why": "not connected"})
	// made: qualified by the lead, its check a made-up hash.
	// unread: qualified by the lead with a real check foton that read another spectrum than the one named.
	n.say(t, "lead", "qualifies-as", unread, map[string]string{"spectrum": class2, "check": check, "verdict": "qualified", "value": "q"})
	n.say(t, "lead", "qualifies-as", made, map[string]string{"spectrum": spectrum, "check": sha('6'), "verdict": "qualified", "value": "q"})

	rows := n.ask(t, "tool-of-run", nil, nil)
	want(t, "tool-of-run: every run with an envRef", colOf(rows, "run"), sortedOf(iriOf(inImage), iriOf(onBare), iriOf(onHost), iriOf(inOther), iriOf(onMade), iriOf(onUnread)))
	for _, r := range rows {
		switch r["run"] {
		case iriOf(inImage):
			if r["tool"] != iriOf(img) || r["class"] != "" || r["envRef"] != "oci://registry.invalid/r@"+img ||
				r["state"] != "trusted" || r["name"] != "r" || r["version"] != "4.4.3" || r["type"] != "image" ||
				r["normaliser"] != iriOf(noEnv) || r["t"] != iriOf(tc) || r["tier"] != "leads" || r["objected"] != "false" {
				t.Errorf("the run in the qualified image: %v", r)
			}
		case iriOf(onBare):
			if r["tool"] != iriOf(bare) || r["class"] != "" || r["state"] != "trusted" || r["t"] != "" {
				t.Errorf("a run on a bare digest, no class, qualified by the peer (any tier): %v", r)
			}
		case iriOf(onHost):
			if r["tool"] != "" || r["envRef"] != "host:somewhere" || r["state"] != "not-qualified" {
				t.Errorf("a run on a host pins no tool: %v", r)
			}
		case iriOf(onMade):
			if r["tool"] != iriOf(made) || r["state"] != "check-missing" {
				t.Errorf("a qualification whose check names no foton in view is not trusted: %v", r)
			}
		case iriOf(onUnread):
			if r["tool"] != iriOf(unread) || r["state"] != "check-unread" {
				t.Errorf("a qualification whose check did not read the spectrum it names is not trusted: %v", r)
			}
		case iriOf(inOther):
			if r["tool"] != iriOf(other) || r["state"] != "not-qualified" || r["objected"] != "true" {
				t.Errorf("a run in an identity whose qualification a trusted key objected to: %v", r)
			}
		}
	}
	one := n.ask(t, "tool-of-run", map[string]string{"TIER": "leads"}, map[string]string{"RUN": iriOf(onBare)})
	if len(one) != 1 || one[0]["state"] != "untrusted" {
		t.Errorf("RUN on the bare digest, TIER leads: only the peer qualifies it: %v", one)
	}
	if o := n.ask(t, "tool-of-run", map[string]string{"TIER": "leads"}, map[string]string{"RUN": iriOf(inOther)}); len(o) != 1 || o[0]["state"] != "trusted" || o[0]["objected"] != "false" {
		t.Errorf("RUN in the objected identity, TIER leads: the peer's objection is not the leads': %v", o)
	}
	// The lead withdraws its qualification of the image by replacing its own claim.
	n.say(t, "lead", "qualifies-as", img, map[string]string{"spectrum": spectrum, "check": check, "verdict": "withdrawn", "value": "taken back"})
	if w := n.ask(t, "tool-of-run", nil, map[string]string{"RUN": iriOf(inImage)}); len(w) != 1 || w[0]["state"] != "not-qualified" {
		t.Errorf("after the qualifier withdrew: %v", w)
	}
}

// tools@1's qualification lists each qualifies-as with its check foton's report and each objection; a replaced
// claim is not standing, a withdrawn one says so. CLAIM and TOOL narrow it.
func TestNeutralPackages_ToolsQualification(t *testing.T) {
	t.Setenv("COCKPIT_INDEX_DIR", t.TempDir())
	n := newToolsRepo(t, oxigraphImage)
	tool := sha('1')
	check, class := publishCheck(t, n, "check")
	report := core.HashBytes([]byte("[]\n"))
	other, _ := publishCheck(t, n, "other") // a real check foton that read another spectrum
	first := n.say(t, "lead", "qualifies-as", tool, map[string]string{"spectrum": class, "check": check.FotonID, "verdict": "qualified", "value": "qualifies", "class": class})
	second := n.say(t, "lead", "qualifies-as", tool, map[string]string{"spectrum": class, "check": check.FotonID, "verdict": "withdrawn", "value": "taken back"})
	o := n.say(t, "peer", "objects-to", first, map[string]string{"why": "fed twice", "evidence": check.FotonID})
	n.say(t, "", "qualifies-as", sha('2'), map[string]string{"spectrum": class, "check": sha('9'), "verdict": "qualified", "value": "another"})
	unread := n.say(t, "", "qualifies-as", sha('3'), map[string]string{"spectrum": class, "check": other.FotonID, "verdict": "qualified", "value": "unread"})

	rows := n.ask(t, "qualification", nil, map[string]string{"TOOL": iriOf(tool)})
	want(t, "qualification TOOL: both claims about it", colOf(rows, "q"), sortedOf(iriOf(first), iriOf(second)))
	for _, r := range rows {
		// A string that is a whole sha256:... is projected as its IRI.
		if r["checkRun"] != iriOf(check.FotonID) || r["check"] != iriOf(check.FotonID) || r["report"] != iriOf(report) ||
			r["spectrum"] != iriOf(class) || r["tier"] != "leads" {
			t.Errorf("a qualification with its check foton and report: %v", r)
		}
		switch r["q"] {
		case iriOf(first):
			if r["standing"] != "false" || r["withdrawn"] != "false" || r["checkReads"] != "true" || r["qualified"] != "true" ||
				r["class"] != iriOf(class) || r["o"] != iriOf(o) ||
				r["why"] != "fed twice" || r["evidence"] != iriOf(check.FotonID) || r["oTier"] != "peers" {
				t.Errorf("the first, replaced and objected to: %v", r)
			}
		case iriOf(second):
			if r["standing"] != "true" || r["withdrawn"] != "true" || r["checkReads"] != "true" || r["qualified"] != "false" || r["o"] != "" {
				t.Errorf("the withdrawal: %v", r)
			}
		}
	}
	if one := n.ask(t, "qualification", nil, map[string]string{"CLAIM": iriOf(second)}); len(one) != 1 {
		t.Errorf("qualification CLAIM: one row: %v", one)
	}
	if u := n.ask(t, "qualification", nil, map[string]string{"CLAIM": iriOf(unread)}); len(u) != 1 ||
		u[0]["checkRun"] != iriOf(other.FotonID) || u[0]["checkReads"] != "false" || u[0]["qualified"] != "false" {
		t.Errorf("a qualification whose check foton did not read the spectrum it names is not qualified: %v", u)
	}
	if m := n.ask(t, "qualification", nil, map[string]string{"TOOL": iriOf(sha('2'))}); len(m) != 1 || m[0]["checkReads"] != "false" || m[0]["qualified"] != "false" {
		t.Errorf("a qualification whose check names no foton in view is not qualified: %v", m)
	}
	if all := n.ask(t, "qualification", nil, nil); len(all) != 4 {
		t.Errorf("qualification: every claim, its objection a row of its own: %v", all)
	}
}

// tools@1's class, steps-described and parts: the standing installs of a class with its parts, the standing
// normaliser and comparator claims, and a composed spectrum's parts and the composed spectra a part is in.
func TestNeutralPackages_ToolsClassStepsDescribedParts(t *testing.T) {
	t.Setenv("COCKPIT_INDEX_DIR", t.TempDir())
	n := newToolsRepo(t, oxigraphImage)
	tool, class, base, ext, rev := sha('1'), sha('4'), sha('5'), sha('6'), sha('7')
	// The lead's first claim about rev is replaced by its second (replace: previous): only the second is listed.
	first := n.say(t, "lead", "installed", rev, map[string]string{"class": class, "identity": tool, "programs": `["R"]`})
	now := n.say(t, "lead", "installed", rev, map[string]string{"class": class, "identity": tool, "programs": `["Rscript"]`})
	gone := n.say(t, "lead", "installed", sha('8'), map[string]string{"class": class, "identity": tool, "programs": `["R"]`, "state": "removed"})
	n.say(t, "", "installed", sha('9'), map[string]string{"class": base, "identity": tool, "programs": `["R"]`})
	n.say(t, "", "composed-of", class, map[string]string{"parts": `["` + base + `","` + ext + `"]`, "revision": rev})

	cls := n.ask(t, "class", nil, map[string]string{"CLASS": iriOf(class)})
	want(t, "class: its installs", colOf(cls, "revision"), sortedOf(iriOf(rev), iriOf(sha('8'))))
	want(t, "class: the standing claims only, the replaced one left out", colOf(cls, "i"), sortedOf(iriOf(now), iriOf(gone)))
	for _, r := range cls {
		if r["i"] == iriOf(first) || (r["i"] == iriOf(now) && r["programs"] != `["Rscript"]`) {
			t.Errorf("the replaced install is listed: %v", r)
		}
	}
	for _, r := range cls {
		if r["identity"] != iriOf(tool) || r["parts"] != `["`+base+`","`+ext+`"]` || r["tier"] != "leads" ||
			(r["i"] == iriOf(gone)) != (r["state"] == "removed") {
			t.Errorf("an install of the class, with its parts: %v", r)
		}
	}
	want(t, "class TIER self", colOf(n.ask(t, "class", map[string]string{"TIER": "self"}, nil), "class"), sortedOf(iriOf(base)))

	step := publishIn(t, n, "norm", "", "").FotonID
	cmp := publishIn(t, n, "cmp", "", "").FotonID
	n.say(t, "", "normaliser", step, map[string]string{"description": "first", "rationale": "r", "scope": "test"})
	n.say(t, "", "normaliser", step, map[string]string{"description": "drops the header", "rationale": "it holds the time", "scope": "tool-wide", "removes": "the header"})
	c := n.say(t, "peer", "comparator", cmp, map[string]string{"description": "compares", "rationale": "rounding", "verdicts": `["within","outside"]`, "for": "test-mc", "spectrum": base})
	steps := n.ask(t, "steps-described", nil, nil)
	want(t, "steps-described: the standing claims", colOf(steps, "kind"), sortedOf("comparator", "normaliser"))
	for _, r := range steps {
		if (r["kind"] == "normaliser" && (r["step"] != iriOf(step) || r["scope"] != "tool-wide" || r["removes"] != "the header")) ||
			(r["kind"] == "comparator" && (r["c"] != iriOf(c) || r["verdicts"] != `["within","outside"]` || r["spectrum"] != iriOf(base) || r["tier"] != "peers")) {
			t.Errorf("a described step: %v", r)
		}
	}
	if one := n.ask(t, "steps-described", nil, map[string]string{"STEP": iriOf(cmp)}); len(one) != 1 || one[0]["kind"] != "comparator" {
		t.Errorf("steps-described STEP: %v", one)
	}

	n.say(t, "", "composed-of", sha('a'), map[string]string{"parts": `["` + base + `"]`})
	want(t, "parts: every composed spectrum", colOf(n.ask(t, "parts", nil, nil), "composed"), sortedOf(iriOf(class), iriOf(sha('a'))))
	of := n.ask(t, "parts", nil, map[string]string{"SPECTRUM": iriOf(base)})
	want(t, "parts SPECTRUM base: the composed spectra it is in", colOf(of, "composed"), sortedOf(iriOf(class), iriOf(sha('a'))))
	for _, r := range of {
		if r["relation"] != "part-of" {
			t.Errorf("base is a part: %v", r)
		}
	}
	mine := n.ask(t, "parts", nil, map[string]string{"SPECTRUM": iriOf(class)})
	if len(mine) != 1 || mine[0]["relation"] != "composed-of" || mine[0]["revision"] != iriOf(rev) {
		t.Errorf("parts SPECTRUM the composed one: its own claim: %v", mine)
	}
}

// Only the verdict qualified counts (kton-review on #65). A repository that signs qualifies-as with the
// qualified-environments example's own template, whose verdict is any string (there a hash), gets rows from
// qualification with qualified false, and tool-of-run counts none of them: the tool stays not-qualified until a
// claim with the verdict qualified stands.
func TestNeutralPackages_ToolsCountOnlyTheVerdictQualified(t *testing.T) {
	t.Setenv("COCKPIT_INDEX_DIR", t.TempDir())
	n := newToolsRepo(t, oxigraphImage)
	n.r.Write(t, ".kton/templates/qualifies-as.json", `{
  "name": "qualifies-as",
  "target": "either",
  "predicate": "https://kton.dev/v/qualifies-as",
  "fields": {
    "spectrum": {"type": "string", "required": true},
    "check": {"type": "string", "required": true},
    "verdict": {"type": "string", "required": true},
    "value": {"type": "string", "required": true}
  }
}
`)
	raw := n.r.Config(t).Raw
	raw.Claims.AllowedTemplates = append(raw.Claims.AllowedTemplates, "qualifies-as")
	n.r.WriteConfig(t, raw)
	tool := sha('1')
	run := publishIn(t, n, "a", tool, "").FotonID
	checked, spectrum := publishCheck(t, n, "check") // a real check foton that read the spectrum: only the verdict keeps them from counting
	check := checked.FotonID
	hashed := n.say(t, "lead", "qualifies-as", tool, map[string]string{"spectrum": spectrum, "check": check, "verdict": sha('7'), "value": "a hash as the verdict"})
	worded := n.say(t, "peer", "qualifies-as", tool, map[string]string{"spectrum": spectrum, "check": check, "verdict": "passed", "value": "another word"})

	if r := n.ask(t, "tool-of-run", nil, map[string]string{"RUN": iriOf(run)}); len(r) != 1 || r[0]["state"] != "not-qualified" {
		t.Errorf("tool-of-run with only other verdicts: want not-qualified, got %v", r)
	}
	rows := n.ask(t, "qualification", nil, map[string]string{"TOOL": iriOf(tool)})
	want(t, "qualification: both claims, as rows", colOf(rows, "q"), sortedOf(iriOf(hashed), iriOf(worded)))
	for _, r := range rows {
		if r["qualified"] != "false" || r["standing"] != "true" {
			t.Errorf("a claim whose verdict is not qualified: %v", r)
		}
	}
	good := n.say(t, "", "qualifies-as", tool, map[string]string{"spectrum": spectrum, "check": check, "verdict": "qualified", "value": "q"})
	if r := n.ask(t, "tool-of-run", nil, map[string]string{"RUN": iriOf(run)}); len(r) != 1 || r[0]["state"] != "trusted" {
		t.Errorf("tool-of-run after a verdict qualified: want trusted, got %v", r)
	}
	if r := n.ask(t, "qualification", nil, map[string]string{"CLAIM": iriOf(good)}); len(r) != 1 || r[0]["qualified"] != "true" {
		t.Errorf("qualification of the claim with the verdict qualified: %v", r)
	}
}
