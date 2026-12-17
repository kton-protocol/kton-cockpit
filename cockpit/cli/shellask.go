package cli

// shellask.go is `cockpit ask` typed at a shell: the query and the reference as words, the answer
// as lines a person reads. It builds the same AskRequest the JSON form takes and calls the same
// handler; --json prints the full answer instead.
//
//	cockpit ask                                   the questions there are
//	cockpit ask producer out/clean.csv
//	cockpit ask about runs/means
//	cockpit ask by signer me
//	cockpit ask reproductions out/clean.csv --min 2 --tier peer
//	cockpit ask sparql query.rq --limit 100       (- reads the query from stdin)

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"os"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/internal/binaries"
	"github.com/kton-protocol/kton-cockpit/internal/cliargs"
	"github.com/kton-protocol/kton-cockpit/internal/config"
	"github.com/kton-protocol/kton-cockpit/internal/packages"
	"github.com/kton-protocol/kton-cockpit/internal/termsafe"
)

var askQueries = []struct{ name, arg, what string }{
	{"record", "<run|file|sha256:id>", "what a record says: command, inputs, outputs, environment, who signed"},
	{"producer", "<file|sha256:hash>", "the runs that made these bytes"},
	{"uses", "<file|sha256:hash>", "the runs that took these bytes as input"},
	{"lineage", "<file|sha256:hash>", "the chain of runs behind these bytes"},
	{"reproductions", "<file|sha256:hash>", "how many independent parties produced these bytes"},
	{"about", "<run|file|sha256:id>", "the claims about a run, a file or a record"},
	{"by", "signer|predicate|object <value>", "claims by a signer (me), of a kind (a template name), or naming a value"},
	{"scope", "<sha256:scope-id>", "a scope's chain: head, length, whether it branched"},
	{"sparql", "<query.rq|-|--name Q>", "a SELECT or ASK over the trusted dataset (docs/sparql.md): your own, or a vocabulary package's by name"},
	{"feed", "[cursor]", "the trusted records in the order they arrived, after a cursor, and the next cursor"},
	{"kept", "<claim-id>", "the files a claim is about, as its say kept them, and whether each is unchanged since"},
}

func askOverview() {
	fmt.Println("cockpit ask <question> <reference> [--tier T] [--signer KEYID] [--level L0|L1|L2] [--scope ID] [--min N] [--json]")
	fmt.Println()
	for _, q := range askQueries {
		fmt.Printf("  %-14s %-34s %s\n", q.name, q.arg, q.what)
	}
	fmt.Println()
	fmt.Println("a reference is a file (its bytes), a run folder (work/<slug>: the record its run made), or sha256:…")
	fmt.Println("only records a key in your trust tiers verifies are answered; the rest are counted, never shown.")
}

// Question is one entry of `ask --json`: a built-in question, or a package's named query, which is
// asked as `ask sparql --name <name>` with its $VAR parameters bound by --bind.
type Question struct {
	Name    string   `json:"name"`
	Arg     string   `json:"arg,omitempty"`
	What    string   `json:"what"`
	Package string   `json:"package,omitempty"`
	Params  []string `json:"params,omitempty"`
}

func askListing(cfg *config.Config) []Question {
	out := []Question{}
	for _, q := range askQueries {
		out = append(out, Question{Name: q.name, Arg: q.arg, What: q.what})
	}
	if cfg == nil {
		return out
	}
	voc, err := packages.Allowed(cfg.RepoRoot, cfg.Raw.Claims.AllowedPackages, cfg.Raw.Claims.AllowedModules)
	if err != nil {
		return out
	}
	names := slices.Sorted(maps.Keys(voc.Queries))
	for _, n := range names {
		params, about := queryParams(string(voc.Queries[n]))
		out = append(out, Question{Name: n, Arg: "--name " + n, What: about, Package: voc.From["query:"+n].Name, Params: params})
	}
	return out
}

func shellAsk(ctx context.Context, args []string) error {
	if len(args) == 0 {
		askOverview()
		return nil
	}
	if len(args) == 1 && args[0] == "--json" {
		cfg, _ := config.Load(ctx, ".")
		return printJSON(askListing(cfg))
	}
	if args[0] == "sparql" {
		return shellSparql(ctx, args[1:])
	}
	if args[0] == "feed" {
		return shellFeed(ctx, args[1:])
	}
	if args[0] == "kept" {
		return shellKept(ctx, args[1:])
	}
	in := cockpit.AskRequest{Query: args[0]}
	var filter cockpit.AskFilter
	asJSON := false
	var pos []string
	for i := 1; i < len(args); i++ {
		a := args[i]
		val := func() (string, error) {
			if i+1 >= len(args) {
				return "", fmt.Errorf("%s needs a value", a)
			}
			i++
			return args[i], nil
		}
		var err error
		switch a {
		case "--json":
			asJSON = true
		case "--tier":
			filter.TrustTier, err = val()
		case "--signer":
			filter.Signer, err = val()
		case "--level":
			filter.Level, err = val()
		case "--scope":
			filter.Scope, err = val()
		case "--min":
			var v string
			if v, err = val(); err == nil {
				filter.MinReproductions, err = strconv.Atoi(v)
			}
		default:
			if strings.HasPrefix(a, "--") {
				return fmt.Errorf("unknown flag %s — cockpit ask lists the questions", a)
			}
			pos = append(pos, a)
		}
		if err != nil {
			return err
		}
	}
	if filter != (cockpit.AskFilter{}) {
		in.Filter = &filter
	}

	cfg, err := config.Load(ctx, ".")
	if err != nil {
		return err
	}
	if in.Query == "by" {
		if len(pos) != 2 {
			return fmt.Errorf("usage: cockpit ask by signer|predicate|object <value>   (cockpit ask by signer me)")
		}
		in.Axis, in.Ref = pos[0], pos[1]
		switch {
		case in.Axis == "signer" && in.Ref == "me":
			if in.Ref, err = ownClaimsKeyID(cfg); err != nil {
				return err
			}
		case in.Axis == "predicate" && !strings.Contains(in.Ref, ":"):
			in.Ref = predicateOf(cfg, in.Ref)
		}
	} else {
		if len(pos) != 1 {
			for _, q := range askQueries {
				if q.name == in.Query {
					return fmt.Errorf("usage: cockpit ask %s %s", q.name, q.arg)
				}
			}
			return fmt.Errorf("no question %q — cockpit ask lists them", in.Query)
		}
		in.Ref = pos[0]
		// A run folder stands for its record. A file is left to ask, which hashes it itself and
		// says so (resolvedFrom); a record id is taken as it is.
		if fi, serr := os.Stat(in.Ref); serr == nil && fi.IsDir() {
			id, note, rerr := resolveRef(ctx, cfg, in.Ref)
			if rerr != nil {
				return rerr
			}
			fmt.Fprintf(os.Stderr, "(%s)\n", note)
			in.Ref = id
		} else if serr == nil && (in.Query == "record" || in.Query == "about") {
			// record wants a record; about over a file asks about its bytes.
			id, note, rerr := resolveRef(ctx, cfg, in.Ref)
			if rerr != nil {
				return rerr
			}
			if in.Query == "record" {
				ans, aerr := cockpit.New(cockpit.Start{}).Ask(ctx, cockpit.AskRequest{Query: "producer", Ref: in.Ref})
				if aerr == nil && len(ans.Included) > 0 {
					id = ans.Included[0]
					note = in.Ref + " → the record that made it " + cliargs.ID(id)
				}
			}
			fmt.Fprintf(os.Stderr, "(%s)\n", note)
			in.Ref = id
		}
	}

	out, err := cockpit.New(cockpit.Start{}).Ask(ctx, in)
	exitIfRefused(err)
	if err != nil {
		return err
	}
	warnAsk(out)
	if asJSON {
		return printJSON(out)
	}
	printAnswer(ctx, cfg, out, in.Filter)
	return nil
}

// shellSparql is `cockpit ask sparql <file|-|--name QUERY> [--bind VAR=VALUE]... [--bind-iri VAR=IRI]... [--bind-typed VAR=VALUE^^DATATYPE]... [--limit N] [--timeout S]
// [--json|--results-json]`: the query from a file, stdin, or an allowed vocabulary package by name, the rows as tab-separated lines under the variables. --results-json prints the
// answer alone in the standard SPARQL 1.1 Query Results JSON, for a tool that reads that.
func shellSparql(ctx context.Context, args []string) error {
	in := cockpit.AskRequest{Query: "sparql"}
	asJSON, standard := false, false
	var pos []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch a {
		case "--json":
			asJSON = true
		case "--results-json":
			standard, in.Format = true, cockpit.SparqlFormatStandard
		case "--reproducible":
			in.Reproducible = true // a query run (ADR-020)
		case "--graph":
			if i+1 >= len(args) {
				return fmt.Errorf("--graph needs a scope name, a seed id or a loaded file's sha256")
			}
			i++
			in.Graphs = append(in.Graphs, args[i])
		case "--name", "--bind":
			if i+1 >= len(args) {
				return fmt.Errorf("%s needs a value", a)
			}
			i++
			if a == "--name" {
				in.Name = args[i]
				continue
			}
			k, v, ok := strings.Cut(args[i], "=")
			if !ok {
				return fmt.Errorf("--bind takes VAR=VALUE, not %q", args[i])
			}
			if in.Bind == nil {
				in.Bind = map[string]string{}
			}
			in.Bind[k] = v
		case "--bind-iri", "--bind-typed":
			// A typed term (SPEC §9.9): --bind-iri VAR=IRI, --bind-typed VAR=VALUE^^xsd:integer.
			if i+1 >= len(args) {
				return fmt.Errorf("%s needs VAR=VALUE", a)
			}
			i++
			k, v, ok := strings.Cut(args[i], "=")
			if !ok {
				return fmt.Errorf("%s takes VAR=VALUE, not %q", a, args[i])
			}
			term := cockpit.BoundTerm{Type: "iri", Value: v}
			if a == "--bind-typed" {
				j := strings.LastIndex(v, "^^")
				if j < 0 {
					return fmt.Errorf("--bind-typed takes VAR=VALUE^^DATATYPE (e.g. N=12^^xsd:integer), not %q", args[i])
				}
				term = cockpit.BoundTerm{Type: "literal", Value: v[:j], Datatype: v[j+2:]}
			}
			if in.BindTerms == nil {
				in.BindTerms = map[string]cockpit.BoundTerm{}
			}
			in.BindTerms[k] = term
		case "--limit", "--timeout":
			if i+1 >= len(args) {
				return fmt.Errorf("%s needs a value", a)
			}
			i++
			n, err := strconv.Atoi(args[i])
			if err != nil {
				return fmt.Errorf("%s takes a number, not %q", a, args[i])
			}
			if a == "--limit" {
				in.Limit = n
			} else {
				in.TimeoutSeconds = n
			}
		default:
			if strings.HasPrefix(a, "--") {
				return fmt.Errorf("unknown flag %s — usage: cockpit ask sparql <query.rq|-|--name QUERY> [--bind VAR=VALUE]... [--bind-iri VAR=IRI]... [--bind-typed VAR=VALUE^^DATATYPE]... [--limit N] [--timeout S] [--graph SCOPE|sha256]... [--reproducible] [--json|--results-json]", a)
			}
			pos = append(pos, a)
		}
	}
	if len(pos) != 1 && !(in.Name != "" && len(pos) == 0) {
		return fmt.Errorf("usage: cockpit ask sparql <query.rq|-|--name QUERY> [--bind VAR=VALUE]... [--bind-iri VAR=IRI]... [--bind-typed VAR=VALUE^^DATATYPE]... [--limit N] [--timeout S] [--graph SCOPE|sha256]... [--reproducible] [--json|--results-json]")
	}
	if in.Name == "" {
		var q []byte
		var err error
		if pos[0] == "-" {
			q, err = io.ReadAll(os.Stdin)
		} else {
			q, err = os.ReadFile(pos[0])
		}
		if err != nil {
			return err
		}
		in.Sparql = string(q)
	}

	out, err := cockpit.New(cockpit.Start{}).Ask(ctx, in)
	exitIfRefused(err)
	if err != nil {
		return err
	}
	warnAsk(out)
	if standard {
		if out.Sparql.Truncated {
			fmt.Fprintf(os.Stderr, "(cut at %d rows; --limit raises it)\n", out.Sparql.Limit)
		}
		return printJSON(out.Sparql.Results)
	}
	if asJSON {
		return printJSON(out)
	}
	a := out.Sparql
	if a.Boolean != nil {
		fmt.Println(*a.Boolean)
	} else {
		fmt.Println(graphicList(a.Vars, "\t"))
		for _, row := range a.Rows {
			vals := make([]string, len(a.Vars))
			for i, v := range a.Vars {
				vals[i] = graphicOnly(row[v])
			}
			fmt.Println(strings.Join(vals, "\t"))
		}
		if a.Truncated {
			fmt.Printf("(cut at %d rows; --limit raises it)\n", a.Limit)
		}
	}
	fmt.Printf("(%s)\n", graphicOnly(a.Via))
	return nil
}

var printJSON = cliargs.EmitJSON

// predicateOf maps a template name to its predicate, so `ask by predicate working-on` works.
func predicateOf(cfg *config.Config, name string) string {
	for _, t := range readTemplates(cfg) {
		if t.Name == name {
			return t.Predicate
		}
	}
	return name
}

func printAnswer(ctx context.Context, cfg *config.Config, out *cockpit.AskResult, filter *cockpit.AskFilter) {
	tier := map[string]string{}
	for _, r := range out.Records {
		if r.Verified {
			tier[r.ID] = r.Tier
		}
	}
	r := binaries.New(cfg)
	if out.ResolvedFrom != "" {
		fmt.Printf("(%s → its bytes %s)\n", graphicOnly(out.ResolvedFrom), graphicOnly(cliargs.ID(out.Ref)))
	}

	switch out.Query {
	case "record":
		for _, id := range out.Included {
			rec, err := r.FotonByID(ctx, id)
			if err != nil {
				fmt.Printf("%s  [%s]\n", graphicOnly(id), graphicOnly(tier[id]))
				continue
			}
			fmt.Printf("record   %s\n", graphicOnly(id))
			fmt.Printf("signed   %s (tier %s)\n", graphicOnly(shortID(rec.SignerKeyID)), graphicOnly(tier[id]))
			fmt.Printf("command  %s\n", graphicOnly(rec.Cmd))
			if rec.EnvRef != "" {
				fmt.Printf("ran in   %s\n", graphicOnly(rec.EnvRef))
			}
			for _, f := range rec.Inputs {
				fmt.Printf("  in   %-48s %s\n", graphicOnly(f.Path), graphicOnly(cliargs.ID(f.Hash)))
			}
			for _, f := range rec.Outputs {
				fmt.Printf("  out  %-48s %s\n", graphicOnly(f.Path), graphicOnly(cliargs.ID(f.Hash)))
			}
		}
	case "producer", "uses", "lineage":
		for _, f := range out.Fotons {
			cmd := ""
			if rec, err := r.FotonByID(ctx, f.ID); err == nil {
				cmd = rec.Cmd
			}
			fmt.Printf("%s  %-8s %s\n", graphicOnly(cliargs.ID(f.ID)), graphicOnly(tier[f.ID]), graphicOnly(cmd))
		}
	case "reproductions":
		fmt.Printf("↻%d — %d distinct verified signer(s) produced these bytes\n", out.VerifiedSigners, out.VerifiedSigners)
		// One row per producer the answer shows, each with its own signer's tier (SPEC §9.3): a record
		// two trusted keys signed is two producers, and its entries carry one tier each.
		for _, rv := range out.Records {
			if slices.Contains(out.Included, rv.ID) && filter.KeepsProducer(cfg, rv) {
				fmt.Printf("  %s  %s\n", graphicOnly(cliargs.ID(rv.ID)), graphicOnly(rv.Tier))
			}
		}
	case "about", "by":
		names := map[string]string{}
		for _, t := range readTemplates(cfg) {
			names[t.Predicate] = t.Name
		}
		for _, c := range out.Claims {
			what := names[c.Predicate]
			if what == "" {
				what = c.Predicate
			}
			fmt.Printf("%s  %-8s %-12s about %s  %s", graphicOnly(cliargs.ID(c.ID)), graphicOnly(tier[c.ID]), graphicOnly(what), graphicOnly(cliargs.ID(c.Subject)), fieldsLine(c.Object))
			if c.When != "" {
				fmt.Printf("  (%s)", graphicOnly(c.When))
			}
			fmt.Println()
		}
	default:
		fmt.Println(graphicLines(out.Raw))
	}
	if len(out.Included) == 0 && out.Query != "scope" {
		fmt.Println("nothing verified answers this")
	}
	if n := len(out.Excluded); n > 0 {
		fmt.Printf("%d record(s) not shown: no key in your trust tiers verifies them\n", n)
	}
}

type templateInfo struct {
	Name      string                       `json:"name"`
	Target    string                       `json:"target"`
	Predicate string                       `json:"predicate"`
	Fields    map[string]templateFieldInfo `json:"fields"`
}

type templateFieldInfo struct {
	Type     string   `json:"type"`
	Required bool     `json:"required"`
	Values   []string `json:"values"`
}

// readTemplates lists the templates say signs with, by the name say takes: the set say reads (the
// repository's template directory and the admitted packages' templates, SPEC §9.11), less a template
// the ceiling does not allow (SPEC §8.1) and one say refuses (its predicate or context is no IRI). A
// package template left out for its predicate is not listed; a qualified <package>/<name> is. The
// predicate is the one say signs, resolved (kton-review N3 on #180). When the set cannot be read,
// say refuses every template, and nothing is listed.
func readTemplates(cfg *config.Config) []templateInfo {
	set, origins, err := binaries.New(cfg).TemplatesWithOrigins()
	if err != nil {
		return nil
	}
	var out []templateInfo
	for _, name := range set.Names() {
		if origins[name].Package == "" && !cfg.AllowsTemplate(name) {
			continue // the ceiling, as say applies it (binaries.TemplateAllowed)
		}
		if origins[name].Problem != "" {
			continue
		}
		st, ok := set.Get(name)
		if !ok {
			continue
		}
		t := templateInfo{Name: name, Target: st.Target, Predicate: set.Resolve(st.Predicate)}
		if len(st.Fields) > 0 {
			t.Fields = map[string]templateFieldInfo{}
			for fn, f := range st.Fields {
				t.Fields[fn] = templateFieldInfo{f.Type, f.Required, f.Values}
			}
		}
		out = append(out, t)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// fieldsLine renders a claim's fields as name=value, the way they are typed; reference ids whole.
func fieldsLine(obj any) string {
	m, ok := obj.(map[string]any)
	if !ok {
		b, _ := json.Marshal(obj)
		return graphicOnly(string(b))
	}
	keys := slices.Sorted(maps.Keys(m))
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		v := fmt.Sprint(m[k]) // an id whole, so it is copied, never completed by hand (SPEC §9)
		if strings.ContainsAny(v, " \t") {
			v = strconv.Quote(v)
		}
		parts = append(parts, graphicOnly(k)+"="+graphicOnly(v))
	}
	return strings.Join(parts, " ")
}

// shellFeed is `cockpit ask feed [cursor] [--limit N] [--json]`: one line per trusted record after
// the cursor, then the cursor to pass next time.
func shellFeed(ctx context.Context, args []string) error {
	in := cockpit.AskRequest{Query: "feed"}
	asJSON := false
	for i := 0; i < len(args); i++ {
		switch a := args[i]; {
		case a == "--json":
			asJSON = true
		case a == "--limit":
			if i+1 >= len(args) {
				return fmt.Errorf("--limit needs a value")
			}
			i++
			n, err := strconv.Atoi(args[i])
			if err != nil {
				return fmt.Errorf("--limit takes a number, not %q", args[i])
			}
			in.Limit = n
		case strings.HasPrefix(a, "--"):
			return fmt.Errorf("unknown flag %s — usage: cockpit ask feed [cursor] [--limit N] [--json]", a)
		case in.Cursor == "":
			in.Cursor = a
		default:
			return fmt.Errorf("usage: cockpit ask feed [cursor] [--limit N] [--json]")
		}
	}
	out, err := cockpit.New(cockpit.Start{}).Ask(ctx, in)
	exitIfRefused(err)
	if err != nil {
		return err
	}
	warnAsk(out)
	if asJSON {
		return printJSON(out)
	}
	f := out.Feed
	for _, r := range f.Records {
		var by []string
		for _, s := range r.Signers {
			by = append(by, s.Name+" ("+s.Tier+")")
		}
		fmt.Printf("%s  %-5s  %s  %s\n", graphicOnly(r.ID), graphicOnly(r.Kind), graphicOnly(r.Registry), graphicList(by, ", "))
	}
	if f.Untrusted > 0 {
		fmt.Printf("(%d not verified by a key in your trust tiers: counted, not shown)\n", f.Untrusted)
	}
	if f.More {
		fmt.Println("(more after this page)")
	}
	fmt.Println("cursor:", graphicOnly(f.Cursor))
	return nil
}

// shellKept is `cockpit ask kept <claim-id> [--json]`: which record was read, then one line per file:
// how it stands now, whether its signed bytes are here, where the say kept them, and its path.
func shellKept(ctx context.Context, args []string) error {
	const usage = "usage: cockpit ask kept <claim-id> [--json]"
	in := cockpit.AskRequest{Query: "kept"}
	asJSON := false
	for _, a := range args {
		switch {
		case a == "--json":
			asJSON = true
		case strings.HasPrefix(a, "--"):
			return fmt.Errorf("unknown flag %s — %s", a, usage)
		case in.Ref == "":
			in.Ref = a
		default:
			return fmt.Errorf("%s", usage)
		}
	}
	if in.Ref == "" {
		return fmt.Errorf("%s", usage)
	}
	out, err := cockpit.New(cockpit.Start{}).Ask(ctx, in)
	exitIfRefused(err)
	if err != nil {
		return err
	}
	warnAsk(out)
	if asJSON {
		return printJSON(out)
	}
	k := out.Kept
	switch k.Record {
	case "none":
		fmt.Printf("%s: no record of what its say kept here\n", graphicOnly(k.Claim))
		return nil
	case "shared":
		fmt.Printf("%s: the shared record (files git tracks only)\n", graphicOnly(k.Claim))
	default:
		fmt.Printf("%s: this checkout's record\n", graphicOnly(k.Claim))
	}
	for _, f := range k.Files {
		now := f.Current
		if now == "" {
			now = "-"
		}
		bytes := "signed bytes not here"
		if f.Here {
			bytes = "signed bytes here"
		}
		if f.Hash == "" {
			bytes = "no hash"
		}
		where := f.Where
		if f.Why != "" {
			where += " (" + f.Why + ")"
		}
		fmt.Printf("  %-7s  %-21s  kept %s  %s\n", now, bytes, graphicOnly(where), graphicOnly(f.Path))
	}
	return nil
}

// warnAsk puts an answer's warnings on stderr, one line each, whatever form stdout takes (SPEC §6.2:
// a note for the person goes to stderr), and one line for each federation source it could not read
// (SPEC §9.8).
func warnAsk(out *cockpit.AskResult) {
	if out == nil {
		return
	}
	for _, w := range out.Warnings {
		fmt.Fprintf(os.Stderr, "warning: %s\n", termsafe.Graphic(w))
	}
	for _, s := range out.UnreadSources {
		fmt.Fprintf(os.Stderr, "%s\n", termsafe.Graphic(cockpit.UnreadLine(s)))
	}
}
