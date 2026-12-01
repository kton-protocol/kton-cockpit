package cockpit

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/kton-protocol/kton-cockpit/internal/config"
	"github.com/kton-protocol/kton-cockpit/internal/index/oxigraph"
	"github.com/kton-protocol/kton-cockpit/internal/packages"
)

// A free query (SPEC §9.9) is SPARQL someone wrote, read over the dataset a vocabulary query reads:
// every plankton record of the union, attributed only where a key of this repository's trust tiers
// verifies it, and the claims such a key signed. It narrows itself, so ref and filter are refused
// beside it, and what it may not do is checked before it runs: only SELECT and ASK, no SERVICE, no
// FROM.

// SparqlAnswer is a free query's answer.
type SparqlAnswer struct {
	// Form is SELECT or ASK.
	Form string `json:"form"`
	// Dataset is the projection it read: claims (a claim is a node, ADR-013) or nanopub.
	Dataset string `json:"dataset"`
	// Vars are a SELECT's variables in the query's order; Rows bind them by name, each value in its
	// lexical form (an IRI, a literal's text). A content node is https://kton.dev/o/<hex>, the
	// record or file sha256:<hex>.
	Vars []string            `json:"vars"`
	Rows []map[string]string `json:"rows"`
	// Boolean is an ASK's answer.
	Boolean *bool `json:"boolean,omitempty"`
	// Results is the same answer in the standard SPARQL 1.1 Query Results JSON, where every value
	// keeps its type (uri, literal, bnode), datatype and language; only with format
	// "sparql-results+json".
	Results *SparqlResults `json:"results,omitempty"`
	// LoadedGraphs is how many graphs `cockpit load` put in for this repository the query's named graphs
	// were, and LoadMissing how many on the checkout's load list could not be loaded again (ADR-017).
	LoadedGraphs int `json:"loadedGraphs,omitempty"`
	LoadMissing  int `json:"loadMissing,omitempty"`
	// ClaimGraphs are the claim graphs the query's named graphs were, one per scope and one for the
	// unscoped claims (ADR-018): an answer is stamped with exactly the graphs it was computed over.
	// RepeatedLabels are the names more than one of them carries: read by name, such a scope reads all
	// of them.
	ClaimGraphs []oxigraph.ClaimGraph `json:"claimGraphs,omitempty"`
	// closed are the scopes the answer was computed without (ADR-023), for the answer's own closed list.
	closed []oxigraph.ClosedRef

	// Run is the record a reproducible query left (ADR-020): its foton, its manifest, its result.
	Run            *QueryRun `json:"run,omitempty"`
	RepeatedLabels []string  `json:"repeatedLabels,omitempty"`
	// Truncated says Rows stop at the limit and the query had more.
	Truncated bool `json:"truncated,omitempty"`
	Limit     int  `json:"limit"`
	// Via says where it was evaluated: the index daemon and how many registries it read, or a
	// container for this query alone.
	Via string `json:"via"`
	// From is the package a named query came from, and where it is installed.
	From string `json:"from,omitempty"`

	terms []map[string]oxigraph.Term
}

func (a *SparqlAnswer) standard() *SparqlResults {
	r := &SparqlResults{Boolean: a.Boolean}
	if a.Boolean != nil {
		return r
	}
	r.Head.Vars = a.Vars
	r.Results = &struct {
		Bindings []map[string]SparqlTerm `json:"bindings"`
	}{Bindings: []map[string]SparqlTerm{}}
	for _, row := range a.terms {
		b := map[string]SparqlTerm{}
		for k, t := range row {
			b[k] = SparqlTerm{Type: t.Type, Value: t.Value, Datatype: t.Datatype, Lang: t.Lang}
		}
		r.Results.Bindings = append(r.Results.Bindings, b)
	}
	return r
}

// SparqlResults is a document in SPARQL 1.1 Query Results JSON (W3C).
type SparqlResults struct {
	Head struct {
		Vars []string `json:"vars,omitempty"`
	} `json:"head"`
	Results *struct {
		Bindings []map[string]SparqlTerm `json:"bindings"`
	} `json:"results,omitempty"`
	Boolean *bool `json:"boolean,omitempty"`
}

// SparqlTerm is one bound value: type uri, literal or bnode, its value, and a literal's datatype or
// language.
type SparqlTerm struct {
	Type     string `json:"type"`
	Value    string `json:"value"`
	Datatype string `json:"datatype,omitempty"`
	Lang     string `json:"xml:lang,omitempty"`
}

// SparqlFormatStandard asks for Results beside Rows.
const SparqlFormatStandard = "sparql-results+json"

const (
	sparqlLimit      = 1000
	sparqlMaxLimit   = 10000
	sparqlTimeout    = 30 * time.Second
	sparqlMaxTimeout = 120 * time.Second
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

func askSparql(ctx context.Context, cfg *config.Config, in AskRequest) (*AskResult, error) {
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
	case in.Filter.active():
		return nil, refuse("filter.invalid", "SPEC §9.9", "query sparql takes no filter: the query narrows itself (prov:wasAttributedTo is the signer)")
	case in.Limit < 0 || in.Limit > sparqlMaxLimit:
		return nil, refuse("argument", "SPEC §9.9", "limit must be from 1 to %d, not %d", sparqlMaxLimit, in.Limit)
	case in.Format != "" && in.Format != SparqlFormatStandard:
		return nil, refuse("argument", "SPEC §9.9", "format is %q or empty, not %q", SparqlFormatStandard, in.Format)
	case in.Dataset != "" && in.Dataset != oxigraph.DatasetClaims && in.Dataset != oxigraph.DatasetNanopub:
		return nil, refuse("argument", "SPEC §9.9", "dataset is %q (the default) or %q, not %q", oxigraph.DatasetClaims, oxigraph.DatasetNanopub, in.Dataset)
	case len(in.Graphs) > 0 && !in.Reproducible:
		return nil, refuse("argument", "ADR-020", "graphs narrows a query run: ask with reproducible")
	case in.WithoutClosed && !in.Reproducible:
		return nil, refuse("argument", "ADR-023", "withoutClosed acknowledges what a query run leaves out: ask with reproducible")
	case in.TimeoutSeconds < 0 || time.Duration(in.TimeoutSeconds)*time.Second > sparqlMaxTimeout:
		return nil, refuse("argument", "SPEC §9.9", "timeoutSeconds must be from 1 to %d, not %d", int(sparqlMaxTimeout/time.Second), in.TimeoutSeconds)
	}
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
	var ans *SparqlAnswer
	var run *QueryRun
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
				t, _ := v.sparqlTerm()
				bound[k] = t
			}
		}
		ans, run, err = queryRun(ctx, cfg, in.Sparql, dataset, bound, in.Graphs, in.WithoutClosed, timeout)
		if err == nil && len(ans.Rows) > limit {
			return nil, refuse("query.not-reproducible", "ADR-020", "the query run's answer has %d rows, more than the limit %d: no part of an answer passes for all of it; raise limit or narrow the query", len(ans.Rows), limit)
		}
	} else {
		ans, err = runSparql(ctx, cfg, in.Sparql, dataset, timeout)
	}
	if err != nil {
		return nil, err
	}
	ans.Run = run
	ans.Limit, ans.Dataset, ans.From = limit, dataset, from
	if len(ans.Rows) > limit {
		ans.Rows, ans.terms, ans.Truncated = ans.Rows[:limit], ans.terms[:limit], true
	}
	if in.Format == SparqlFormatStandard {
		ans.Results = ans.standard()
	}
	return &AskResult{Query: in.Query, Sparql: ans, Closed: ans.closed,
		FilterApplied: "none — the query narrows itself; a record is attributed only where a key in your trust tiers verifies it, and only claims such a key signed are in it"}, nil
}

// sparqlVar is a variable name a binding may give a value to.
var sparqlVar = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// valuesClause is a VALUES clause that binds each variable of bind to a plain literal and each of
// terms to a typed term (an IRI, or a literal with a datatype). A value is always one RDF term,
// escaped or checked, never query text; a variable named in both is refused.
func valuesClause(bind map[string]string, terms map[string]BoundTerm) (string, error) {
	vals := map[string]string{}
	for k, v := range bind {
		vals[k] = quoteLiteral(v)
	}
	for k, t := range terms {
		if _, dup := vals[k]; dup {
			return "", fmt.Errorf("%s is bound twice, in bind and in bindTerms", k)
		}
		term, err := t.sparqlTerm()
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
// Braces and keywords are found outside comments, strings and IRIs, and a group is told from an
// expression's brace (EXISTS in a SELECT expression) by the parentheses around it.
func bindIntoWhere(q, clause string) (string, error) {
	first := whereBrace(q)
	if first < 0 {
		return "", fmt.Errorf("the query has no WHERE clause to bind into")
	}
	at := []int{first}
	// A SELECT's group is the first brace at the depth of its keyword: braces inside its expressions'
	// parentheses (EXISTS { }) are deeper (kton-review E1 on #190). A sub-select can sit in another
	// sub-select's expression, so the open ones are a stack of depths.
	var pending []int
	scanQuery(q, first+1, func(i int, kind byte, depth int) {
		switch kind {
		case 'S':
			pending = append(pending, depth)
		case '{':
			if n := len(pending); n > 0 && pending[n-1] == depth {
				at = append(at, i)
				pending = pending[:n-1]
			}
		}
	})
	for k := len(at) - 1; k >= 0; k-- {
		q = q[:at[k]+1] + clause + q[at[k]+1:]
	}
	return q, nil
}

// iriRef is an IRIREF as SPARQL's grammar has it: no space, no brace, no quote inside.
var iriRef = regexp.MustCompile("^<[^<>\"{}|^`\\\\\\x00-\\x20]*>")

// whereBrace is the index of the first "{" outside comments, strings and IRIs, or -1.
func whereBrace(q string) int {
	at := -1
	scanQuery(q, 0, func(i int, kind byte, depth int) {
		if kind == '{' && depth == 0 && at < 0 {
			at = i // a brace inside parentheses is an expression's (EXISTS in a SELECT expression)
		}
	})
	return at
}

// scanQuery walks q from start, past comments, strings and IRIs, and calls visit with each "{" (kind
// '{') and each SELECT keyword (kind 'S', at its first letter), with the parentheses open there.
func scanQuery(q string, start int, visit func(i int, kind byte, depth int)) {
	depth := 0 // parentheses open: an EXISTS { } in a SELECT expression is deeper than the SELECT
	for i := start; i < len(q); {
		switch c := q[i]; {
		case c == '#':
			for i < len(q) && q[i] != '\n' && q[i] != '\r' {
				i++
			}
		case c == '<':
			if m := iriRef.FindString(q[i:]); m != "" {
				i += len(m)
			} else {
				i++ // less-than in an expression
			}
		case c == '"' || c == '\'':
			i = skipString(q, i)
		case c == '(':
			depth++
			i++
		case c == ')':
			depth--
			i++
		case c == '{':
			visit(i, '{', depth)
			i++
		case (c == 'S' || c == 's') && isKeyword(q, i, "select"):
			visit(i, 'S', depth)
			i += len("select")
		default:
			i++
		}
	}
}

// isKeyword reports whether word (lower case) starts at i as a keyword: not part of a longer name, a
// variable (?select) or a prefixed name (ex:select).
func isKeyword(q string, i int, word string) bool {
	if len(q)-i < len(word) || !strings.EqualFold(q[i:i+len(word)], word) {
		return false
	}
	nameChar := func(b byte) bool {
		return b == '_' || b == '-' || b == ':' || b == '?' || b == '$' || b == '.' ||
			(b >= '0' && b <= '9') || (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
	}
	if i > 0 && nameChar(q[i-1]) {
		return false
	}
	if end := i + len(word); end < len(q) && nameChar(q[end]) && q[end] != '?' && q[end] != '$' {
		return false
	}
	return true
}

// skipString returns the index just past the string literal that starts at i, short or long form.
func skipString(q string, i int) int {
	quote := q[i : i+1]
	if strings.HasPrefix(q[i:], quote+quote+quote) {
		end := strings.Index(q[i+3:], quote+quote+quote)
		for end >= 0 && escaped(q, i+3+end) {
			next := strings.Index(q[i+3+end+1:], quote+quote+quote)
			if next < 0 {
				return len(q)
			}
			end += 1 + next
		}
		if end < 0 {
			return len(q)
		}
		return i + 3 + end + 3
	}
	for j := i + 1; j < len(q); j++ {
		switch q[j] {
		case '\\':
			j++
		case quote[0]:
			return j + 1
		case '\n', '\r':
			return j // an unterminated short string; the engine will say so
		}
	}
	return len(q)
}

// escaped reports whether the character at j follows an odd number of backslashes.
func escaped(q string, j int) bool {
	n := 0
	for k := j - 1; k >= 0 && q[k] == '\\'; k-- {
		n++
	}
	return n%2 == 1
}

func (a *SparqlAnswer) setGraphs(graphs []oxigraph.ClaimGraph) {
	a.ClaimGraphs, a.RepeatedLabels = graphs, oxigraph.RepeatedLabels(graphs)
}
