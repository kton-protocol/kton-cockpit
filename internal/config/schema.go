package config

// schema.go is the schema of cockpit.config.json for this build (ADR-033 section 1.2): the core's own sections
// (core.schema.json) and the fragments of the units this binary links (module.Config), and what a
// configuration names that this build does not hold: a section or verb of a unit the binary does not link,
// refused at use (module.absent) and listed by doctor, and a key nothing declares, refused by doctor and
// warned about by every other command.

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"sort"
	"sync"

	"github.com/kton-protocol/kton-cockpit/cockpit/buildgen"
	"github.com/kton-protocol/kton-cockpit/cockpit/module"
)

// CoreSchema is the schema of the core's sections only.
//
//go:embed core.schema.json
var CoreSchema []byte

// CoreVerbs are the verbs the core's schema names under `verbs`.
var CoreVerbs = []string{"publish", "say", "ask", "identity"}

// Schema is the schema of cockpit.config.json for this build: the core's, with each linked unit's sections
// added under "properties" (after the core's, by section name) and its verbs under verbs' "properties". A
// unit's section that is the core's, or a verb the core names, is an error: one key, one owner.
func Schema() ([]byte, error) { return schemaOf(module.Configs()) }

func schemaOf(units []module.UnitConfig) ([]byte, error) {
	keys, vals, err := orderedObject(CoreSchema)
	if err != nil {
		return nil, fmt.Errorf("core schema: %w", err)
	}
	pi := slices.Index(keys, "properties")
	if pi < 0 {
		return nil, fmt.Errorf("core schema: no properties")
	}
	pkeys, pvals, err := orderedObject(vals[pi])
	if err != nil {
		return nil, fmt.Errorf("core schema properties: %w", err)
	}
	type added struct {
		name   string
		schema []byte
	}
	var sections []added
	var verbs []string
	verbOwner := map[string]string{}
	for _, u := range units {
		for _, s := range u.Sections {
			if slices.Contains(pkeys, s.Name) {
				return nil, fmt.Errorf("unit %s: the section %s is the core's", u.Unit, s.Name)
			}
			sections = append(sections, added{s.Name, s.Schema})
		}
		for _, v := range u.Verbs {
			if slices.Contains(CoreVerbs, v) {
				return nil, fmt.Errorf("unit %s: the verb %s is the core's", u.Unit, v)
			}
			verbs = append(verbs, v)
			verbOwner[v] = u.Unit
		}
	}
	sort.Slice(sections, func(i, j int) bool { return sections[i].name < sections[j].name })
	sort.Strings(verbs)
	for _, s := range sections {
		pkeys, pvals = append(pkeys, s.name), append(pvals, s.schema)
	}
	if len(verbs) > 0 {
		vi := slices.Index(pkeys, "verbs")
		vkeys, vvals, err := orderedObject(pvals[vi])
		if err != nil {
			return nil, fmt.Errorf("core schema verbs: %w", err)
		}
		vpi := slices.Index(vkeys, "properties")
		if vpi < 0 {
			return nil, fmt.Errorf("core schema verbs: no properties")
		}
		ks, vs, err := orderedObject(vvals[vpi])
		if err != nil {
			return nil, fmt.Errorf("core schema verbs: %w", err)
		}
		for _, v := range verbs {
			d, _ := json.Marshal(map[string]string{"type": "boolean", "description": fmt.Sprintf(
				"A verb of the %s module (ADR-009, ADR-033 section 1.2): off unless true here.", verbOwner[v])})
			ks, vs = append(ks, v), append(vs, d)
		}
		vvals[vpi] = writeObject(ks, vs)
		pvals[vi] = writeObject(vkeys, vvals)
	}
	vals[pi] = writeObject(pkeys, pvals)
	var out bytes.Buffer
	if err := json.Indent(&out, writeObject(keys, vals), "", "  "); err != nil {
		return nil, err
	}
	out.WriteByte('\n')
	return out.Bytes(), nil
}

// orderedObject reads a JSON object's keys and values in the order written.
func orderedObject(b []byte) (keys []string, vals []json.RawMessage, err error) {
	dec := json.NewDecoder(bytes.NewReader(b))
	t, err := dec.Token()
	if err != nil {
		return nil, nil, err
	}
	if d, ok := t.(json.Delim); !ok || d != '{' {
		return nil, nil, fmt.Errorf("not a JSON object")
	}
	for dec.More() {
		t, err := dec.Token()
		if err != nil {
			return nil, nil, err
		}
		var v json.RawMessage
		if err := dec.Decode(&v); err != nil {
			return nil, nil, err
		}
		keys, vals = append(keys, t.(string)), append(vals, v)
	}
	return keys, vals, nil
}

func writeObject(keys []string, vals []json.RawMessage) []byte {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, k := range keys {
		if i > 0 {
			b.WriteByte(',')
		}
		kb, _ := json.Marshal(k)
		b.Write(kb)
		b.WriteByte(':')
		var c bytes.Buffer
		if json.Compact(&c, vals[i]) != nil {
			c.Reset()
			c.Write(vals[i])
		}
		b.Write(c.Bytes())
	}
	b.WriteByte('}')
	return b.Bytes()
}

// Absent is a key of the configuration that belongs to a unit this binary does not link: a top-level
// section ("listen") or a verb ("verbs.ray.extract"). Reason is module.absent's (buildgen.NotInThisBuild).
type Absent struct {
	Key    string `json:"key"`
	Module string `json:"module"`
	Reason string `json:"reason"`
}

// Unknown is a key neither the core, nor a unit this binary links, nor any unit of the catalog declares: a
// typo, or a section of a unit newer than this binary. Nearest is the known key it is closest to, if any.
type Unknown struct {
	Key     string `json:"key"`
	Nearest string `json:"nearest,omitempty"`
}

// Text is what doctor says of the key and every other command warns.
func (u Unknown) Text() string {
	s := fmt.Sprintf("cockpit.config.json: %s is no setting of the core or of any module", u.Key)
	if u.Nearest != "" {
		s += fmt.Sprintf(" (did you mean %s?)", u.Nearest)
	}
	return s
}

// Keys is what a configuration names that this build does not hold.
type Keys struct {
	Absent  []Absent
	Unknown []Unknown
}

// CheckKeys reads a configuration file's top-level keys and its verbs against this build: the core's
// schema, the linked units' sections and verbs (module.Configs) and the catalog's (buildgen). It refuses
// nothing itself; a file that is not a JSON object has no keys to report.
func CheckKeys(b []byte) Keys { return checkKeys(b, module.Configs()) }

func checkKeys(b []byte, units []module.UnitConfig) Keys {
	var k Keys
	keys, vals, err := orderedObject(b)
	if err != nil {
		return k
	}
	coreKeys, coreVals, _ := orderedObject(CoreSchema)
	coreSections, _, _ := orderedObject(coreVals[slices.Index(coreKeys, "properties")])
	linked := map[string]bool{}
	for _, u := range units {
		for _, s := range u.Sections {
			linked[s.Name] = true
		}
		for _, v := range u.Verbs {
			linked["verbs."+v] = true
		}
	}
	cat, _ := buildgen.Load()
	known := slices.Clone(coreSections)
	for _, v := range CoreVerbs {
		known = append(known, "verbs."+v)
	}
	for key := range linked {
		known = append(known, key)
	}
	if cat != nil {
		for _, u := range cat.Units {
			known = append(known, u.Sections...)
			for _, v := range u.Verbs {
				known = append(known, "verbs."+v)
			}
		}
	}
	judge := func(key, owner string, inCatalog bool) {
		switch {
		case linked[key] || slices.Contains(known, key) && !inCatalog:
		case inCatalog:
			k.Absent = append(k.Absent, Absent{Key: key, Module: owner, Reason: fmt.Sprintf("%s: %s", key, buildgen.NotInThisBuild(owner))})
		default:
			k.Unknown = append(k.Unknown, Unknown{Key: key, Nearest: nearest(key, known)})
		}
	}
	for i, key := range keys {
		owner, inCatalog := "", false
		if cat != nil && !slices.Contains(coreSections, key) {
			if u, ok := cat.SectionOwner(key); ok {
				owner, inCatalog = u.Name, true
			}
		}
		judge(key, owner, inCatalog)
		if key != "verbs" {
			continue
		}
		vkeys, _, err := orderedObject(vals[i])
		if err != nil {
			continue
		}
		for _, v := range vkeys {
			owner, inCatalog := "", false
			if cat != nil && !slices.Contains(CoreVerbs, v) {
				if u, ok := cat.VerbOwner(v); ok {
					owner, inCatalog = u.Name, true
				}
			}
			judge("verbs."+v, owner, inCatalog)
		}
	}
	return k
}

// nearest is the known key closest to key by edit distance, if it is close enough to be a typo of it.
func nearest(key string, known []string) string {
	best, bestD := "", len(key)/2+2
	for _, k := range known {
		if d := distance(key, k); d < bestD {
			best, bestD = k, d
		}
	}
	return best
}

func distance(a, b string) int {
	prev := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur := make([]int, len(b)+1)
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev = cur
	}
	return prev[len(b)]
}

// Warnings, when set, is where Load warns once per configuration file of each key nothing declares (ADR-033
// section 1.2: a warning, never a refusal, so an older cockpit keeps working where a newer module's section
// is configured). The command line sets it to stderr; doctor, which refuses such a key, and a library leave
// it nil.
var Warnings io.Writer

var warned sync.Map

func warnUnknown(path string, b []byte) {
	w := Warnings
	if w == nil {
		return
	}
	for _, u := range CheckKeys(b).Unknown {
		if _, done := warned.LoadOrStore(path+"\x00"+u.Key, true); !done {
			fmt.Fprintf(w, "cockpit: warning: %s; `cockpit doctor` refuses it\n", u.Text())
		}
	}
}
