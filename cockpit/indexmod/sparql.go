package indexmod

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/kton-protocol/kton-cockpit/cockpit"

	"github.com/kton-protocol/kton-cockpit/internal/binaries"
	"github.com/kton-protocol/kton-cockpit/internal/config"
	"github.com/kton-protocol/kton-cockpit/internal/index"
	"github.com/kton-protocol/kton-cockpit/internal/index/oxigraph"
	"github.com/kton-protocol/kton-cockpit/internal/packages"
	"github.com/kton-protocol/kton-cockpit/internal/trace"
)

const (
	sparqlLimit      = 1000
	sparqlMaxLimit   = 10000
	sparqlTimeout    = 30 * time.Second
	sparqlMaxTimeout = oxigraph.MaxQueryTimeout // the daemon's own query timeout too
)

// datasetLine is the dataset a query names in its first line (`# dataset: nanopub`), a comment to
// SPARQL, so a query file says which projection it is written for; claims when it names none.
func datasetLine(q string) string {
	first, _, _ := strings.Cut(strings.TrimSpace(q), "\n")
	if v, ok := strings.CutPrefix(strings.TrimSpace(first), "# dataset:"); ok {
		if v = strings.TrimSpace(v); v == oxigraph.DatasetNanopub {
			return v
		}
	}
	return oxigraph.DatasetClaims
}

func (ix) Sparql(ctx context.Context, cfg *config.Config, in cockpit.AskRequest) (*cockpit.AskResult, error) {
	from := ""
	if in.Name != "" {
		if in.Sparql != "" {
			return nil, refuse("argument", "SPEC §9.9", "query sparql takes sparql or name, not both")
		}
		voc, err := packages.Allowed(cfg.RepoRoot, cfg.Raw.Claims.AllowedPackages, cfg.Raw.Claims.AllowedModules)
		if err != nil {
			return nil, refuse("vocabulary", "SPEC §9.9", "%v", err)
		}
		q, ok := voc.Queries[in.Name]
		if !ok {
			if c, hit := voc.Collision("query", in.Name); hit {
				return nil, refuse("query.collision", "SPEC §9.9", "%s", c.Reason())
			}
			return nil, refuse("query.unknown", "SPEC §9.9", "no allowed package brings the query %q — install a vocabulary package and name it in claims.allowedPackages", in.Name)
		}
		src := voc.From["query:"+in.Name]
		from, in.Sparql = src.Name+" ("+src.Dir+")", string(q)
	}
	if (len(in.Bind) > 0 || len(in.BindTerms) > 0) && in.Sparql != "" {
		clause, err := valuesClause(in.Bind, in.BindTerms)
		if err != nil {
			return nil, refuse("argument", "SPEC §9.9", "bind: %v", err)
		}
		if in.Sparql, err = bindIntoWhere(in.Sparql, clause); err != nil {
			return nil, refuse("argument", "SPEC §9.9", "bind: %v", err)
		}
	}
	switch {
	case in.Sparql == "":
		return nil, refuse("argument", "SPEC §9.9", "query sparql takes sparql: a SELECT or an ASK")
	case in.Ref != "" || len(in.Refs) > 0:
		return nil, refuse("argument", "SPEC §9.9", "query sparql takes no ref: the query names what it asks about")
	case in.Filter.Active():
		return nil, refuse("filter.invalid", "SPEC §9.9", "query sparql takes no filter: the query narrows itself (prov:wasAttributedTo is the signer)")
	case in.Limit < 0 || in.Limit > sparqlMaxLimit:
		return nil, refuse("argument", "SPEC §9.9", "limit must be from 1 to %d, not %d", sparqlMaxLimit, in.Limit)
	case in.Format != "" && in.Format != cockpit.SparqlFormatStandard:
		return nil, refuse("argument", "SPEC §9.9", "format is %q or empty, not %q", cockpit.SparqlFormatStandard, in.Format)
	case in.Dataset != "" && in.Dataset != oxigraph.DatasetClaims && in.Dataset != oxigraph.DatasetNanopub:
		return nil, refuse("argument", "SPEC §9.9", "dataset is %q (the default) or %q, not %q", oxigraph.DatasetClaims, oxigraph.DatasetNanopub, in.Dataset)
	case len(in.Graphs) > 0 && !in.Reproducible && (in.Dataset == oxigraph.DatasetNanopub || in.Dataset == "" && datasetLine(in.Sparql) == oxigraph.DatasetNanopub):
		return nil, refuse("argument", "SPEC §9.9", "graphs narrows a query of the claims dataset; a nanopub query is narrowed only as a query run (reproducible)")
	case in.TimeoutSeconds < 0 || time.Duration(in.TimeoutSeconds)*time.Second > sparqlMaxTimeout:
		return nil, refuse("argument", "SPEC §9.9", "timeoutSeconds must be from 1 to %d, not %d", int(sparqlMaxTimeout/time.Second), in.TimeoutSeconds)
	}
	tr := trace.From(ctx)
	tr.Mark("resolve the query (vocabulary, bind)")
	limit, timeout := in.Limit, time.Duration(in.TimeoutSeconds)*time.Second
	if limit == 0 {
		limit = sparqlLimit
	}
	if timeout == 0 {
		timeout = sparqlTimeout
	}
	dataset := in.Dataset
	if dataset == "" {
		dataset = datasetLine(in.Sparql)
	}
	var ans *answer
	var run *cockpit.QueryRun
	var err error
	if in.Reproducible {
		// A query run (ADR-020): over the pinned dataset in a container, recorded; never cut short.
		var bound map[string]string
		if len(in.Bind) > 0 || len(in.BindTerms) > 0 {
			bound = map[string]string{}
			for k, v := range in.Bind {
				bound[k] = v
			}
			for k, v := range in.BindTerms {
				t, _ := sparqlTerm(v)
				bound[k] = t
			}
		}
		ans, run, err = queryRun(ctx, cfg, in.Sparql, dataset, bound, in.Graphs, timeout)
		if err == nil && len(ans.Rows) > limit {
			return nil, refuse("query.not-reproducible", "ADR-020", "the query run's answer has %d rows, more than the limit %d: no part of an answer passes for all of it; raise limit or narrow the query", len(ans.Rows), limit)
		}
	} else {
		ans, err = runSparql(ctx, cfg, in.Sparql, dataset, in.Graphs, timeout)
	}
	if err != nil {
		return nil, err
	}
	ans.Run = run
	ans.Limit, ans.Dataset, ans.From = limit, dataset, from
	if len(ans.Rows) > limit {
		ans.Rows, ans.terms, ans.Truncated = ans.Rows[:limit], ans.terms[:limit], true
	}
	if in.Format == cockpit.SparqlFormatStandard {
		ans.Results = ans.standard()
	}
	tr.Mark("assemble the answer")
	return &cockpit.AskResult{Query: in.Query, Sparql: &ans.SparqlAnswer, Index: ans.index,
		FilterApplied: "none — the query narrows itself; a record is attributed only where a key in your trust tiers verifies it, and only claims such a key signed are in it"}, nil
}

// sparqlVar is a variable name a binding may give a value to.
var sparqlVar = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// valuesClause is a VALUES clause that binds each variable of bind to a plain literal and each of
// terms to a typed term (an IRI, or a literal with a datatype). A value is always one RDF term,
// escaped or checked, never query text; a variable named in both is refused.
func valuesClause(bind map[string]string, terms map[string]cockpit.BoundTerm) (string, error) {
	vals := map[string]string{}
	for k, v := range bind {
		vals[k] = quoteLiteral(v)
	}
	for k, t := range terms {
		if _, dup := vals[k]; dup {
			return "", fmt.Errorf("%s is bound twice, in bind and in bindTerms", k)
		}
		term, err := sparqlTerm(t)
		if err != nil {
			return "", fmt.Errorf("%s: %v", k, err)
		}
		vals[k] = term
	}
	names := make([]string, 0, len(vals))
	for k := range vals {
		if !sparqlVar.MatchString(k) {
			return "", fmt.Errorf("%q is not a variable name", k)
		}
		names = append(names, k)
	}
	sort.Strings(names)
	vars, row := make([]string, len(names)), make([]string, len(names))
	for i, k := range names {
		vars[i], row[i] = "?"+k, vals[k]
	}
	return fmt.Sprintf("\nVALUES (%s) { (%s) }\n", strings.Join(vars, " "), strings.Join(row, " ")), nil
}

// bindIntoWhere puts the VALUES clause first in the query's outermost group, the WHERE clause's
// opening brace, and first in the group of every sub-select. There, every pattern and FILTER of those
// groups sees the bound variables: a FILTER that compares with an as-of date takes it as a parameter.
// A clause appended after the query would only be joined with the finished solutions, after every
// FILTER had run without it; and a sub-select is evaluated on its own, so a binding in the outer group
// does not reach it (userinterface, 20.11.). The clause has one row, so joining it into a group that
// does not use a variable binds that variable to its one value and changes nothing else.
//
// Braces and keywords are found outside comments, strings and IRIs (index.Scan), and a group is told
// from an expression's brace (EXISTS in a SELECT expression) by the parentheses around it.
func bindIntoWhere(q, clause string) (string, error) {
	r, toks, _ := index.Scan(q)
	var at []int // a query Scan cannot read to the end is left to the check that refuses it
	// A SELECT's group is the first brace at the depth of its keyword: braces inside its expressions'
	// parentheses (EXISTS { }) are deeper (kton-review E1 on #190). A sub-select can sit in another
	// sub-select's expression, so the open ones are a stack of depths.
	var pending []int
	for _, t := range toks {
		switch {
		case len(at) == 0 && t.Text == "{" && t.Paren == 0:
			at = append(at, t.Pos)
		case len(at) == 0:
		case t.Word && strings.EqualFold(t.Text, "select"):
			pending = append(pending, t.Paren)
		case t.Text == "{":
			if n := len(pending); n > 0 && pending[n-1] == t.Paren {
				at = append(at, t.Pos)
				pending = pending[:n-1]
			}
		}
	}
	if len(at) == 0 {
		return "", fmt.Errorf("the query has no WHERE clause to bind into")
	}
	var b strings.Builder
	prev := 0
	for _, p := range at {
		b.WriteString(string(r[prev : p+1]))
		b.WriteString(clause)
		prev = p + 1
	}
	b.WriteString(string(r[prev:]))
	return b.String(), nil
}

// answer is a free query's answer with the typed terms its rows came from, which only the standard
// form of the answer shows.
type answer struct {
	cockpit.SparqlAnswer
	terms []map[string]oxigraph.Term
	// index is the answer's index section when it has something to say beyond Via: the shared graphs its view
	// refused (ADR-025 D2.7).
	index *binaries.Answered
}

func (a *answer) setGraphs(graphs []oxigraph.ClaimGraph) {
	for _, g := range graphs {
		a.ClaimGraphs = append(a.ClaimGraphs, cockpit.ClaimGraph(g))
	}
	if !strings.HasPrefix(a.Via, "index") {
		// A container names its graphs for itself: no index graph an event names.
		for i := range a.ClaimGraphs {
			a.ClaimGraphs[i].Graph = ""
		}
	}
	a.RepeatedLabels = oxigraph.RepeatedLabels(graphs)
}

// standard is the answer in the standard SPARQL 1.1 Query Results JSON.
func (a *answer) standard() *cockpit.SparqlResults {
	r := &cockpit.SparqlResults{Boolean: a.Boolean}
	if a.Boolean != nil {
		return r
	}
	r.Head.Vars = a.Vars
	r.Results = &struct {
		Bindings []map[string]cockpit.SparqlTerm `json:"bindings"`
	}{Bindings: []map[string]cockpit.SparqlTerm{}}
	for _, row := range a.terms {
		b := map[string]cockpit.SparqlTerm{}
		for k, t := range row {
			b[k] = cockpit.SparqlTerm{Type: t.Type, Value: t.Value, Datatype: t.Datatype, Lang: t.Lang}
		}
		r.Results.Bindings = append(r.Results.Bindings, b)
	}
	return r
}
