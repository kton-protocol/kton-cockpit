package recordermod

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"

	"github.com/kton-protocol/kton-cockpit/cockpit"
)

// The ids a person sees. A folder set up on a steps store (improve) holds records rebuilt from the steps, each under an
// id of its own that nobody else has. What the recorder shows, in text and in --json, is the id the step was published
// under, which its publisher and everybody else use; the rebuilt record's own id is a detail of the folder. This file is
// the one place that decides it: text goes through short and shownID, --json through printJSON. In git every record is
// here under the id it was published as, and nothing changes.
//
// That a rebuilt record stands for the published one is the step's word, not something checked here. So the files the
// folder keeps (the manifest, the marks, what was checked in) hold the ids of the records, and so does what the core is
// asked for. What is
// signed for others to read (a note, a description, what a new step is based on) names the published id.

// PublishedLister is optional on a Resolver: a backend that rebuilds records from its steps answers, for each record
// here that has another id than the foton it was published as, that foton: the record's id to the publisher's.
type PublishedLister interface {
	PublishedIDs(ctx context.Context, repoRoot string) (map[string]string, error)
}

var published struct {
	sync.Mutex
	all   map[string]string // record here -> the foton it was published as
	shown map[string]string // all, without the fotons two records here stand for: there the records' ids tell them apart
}

// loadPublished reads the published ids for the command that starts. When the backend cannot say them the records' own
// ids are shown, and stderr says so.
func loadPublished(ctx context.Context, c *cockpit.Cockpit) {
	var all map[string]string
	if l, ok := currentResolver().(PublishedLister); ok {
		root, err := repoRoot(ctx, c)
		if err == nil {
			all, err = l.PublishedIDs(ctx, root)
		}
		if err != nil {
			all = nil
			fmt.Fprintf(os.Stderr, "the published ids could not be read, so the ids shown are this folder's own: %v\n", err)
		}
	}
	setPublished(all)
}

func setPublished(all map[string]string) {
	count := map[string]int{}
	for _, p := range all {
		count[p]++
	}
	shown := map[string]string{}
	for id, p := range all {
		if p != "" && p != id && count[p] == 1 && all[p] == "" {
			shown[id] = p
		}
	}
	published.Lock()
	defer published.Unlock()
	published.all, published.shown = all, shown
}

// shownID is the id a person sees for a record: the one it was published as, else its own.
func shownID(id string) string {
	published.Lock()
	defer published.Unlock()
	if p := published.shown[id]; p != "" {
		return p
	}
	return id
}

func shownIDs(ids []string) []string {
	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = shownID(id)
	}
	return out
}

// publisherID is the foton a record was published as, also when two records here stand for it; its own id when it is
// not known to have another.
func publisherID(id string) string {
	published.Lock()
	defer published.Unlock()
	if p := published.all[id]; p != "" {
		return p
	}
	return id
}

// names says whether one of ids is the record: by its own id or by the one it was published as. A rebuilt record names
// what it is based on by the published id.
func names(ids []string, record string) bool {
	return slices.Contains(ids, record) || slices.Contains(ids, publisherID(record))
}

// aboutRecord is the core's answer to "about" for a record here. What was said about the foton it was published as is
// about the same step, so both are asked and the claims joined, each once.
func aboutRecord(ctx context.Context, c *cockpit.Cockpit, id string) (*cockpit.AskResult, error) {
	res, err := c.Ask(ctx, cockpit.AskRequest{Query: "about", Ref: id})
	noteUnread(res)
	p := publisherID(id)
	if err != nil || res == nil || p == id {
		return res, err
	}
	more, err := c.Ask(ctx, cockpit.AskRequest{Query: "about", Ref: p})
	noteUnread(more)
	if err != nil {
		return nil, err
	}
	if more == nil {
		return res, nil
	}
	both := *res
	both.Claims, both.Records = slices.Clone(res.Claims), slices.Clone(res.Records)
	have := map[string]bool{}
	for _, cl := range res.Claims {
		have[cl.ID] = true
	}
	for _, cl := range more.Claims {
		if !have[cl.ID] {
			both.Claims = append(both.Claims, cl)
		}
	}
	have = map[string]bool{}
	for _, r := range res.Records {
		have[r.ID] = true
	}
	for _, r := range more.Records {
		if !have[r.ID] {
			both.Records = append(both.Records, r)
		}
	}
	return &both, nil
}

// recordOf are the fields that say which step an object of an answer is, the first one there deciding.
var recordOf = []string{"id", "step", "version", "foton"}

// shownJSON is an answer with the ids a person sees. Each object whose own id was replaced gets the field record, the
// id of the record in this folder, for the core's verbs that read a record by it. An answer with nothing to replace is
// given back as it is, byte for byte.
func shownJSON(b []byte) ([]byte, error) {
	published.Lock()
	shown := published.shown
	published.Unlock()
	found := false
	for id := range shown {
		if bytes.Contains(b, []byte(id)) {
			found = true
			break
		}
	}
	if !found {
		return b, nil
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	var v any
	if err := d.Decode(&v); err != nil {
		return nil, err
	}
	var out bytes.Buffer
	e := json.NewEncoder(&out)
	e.SetIndent("", "  ")
	if err := e.Encode(shownValue(v, shown)); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func shownValue(v any, shown map[string]string) any {
	switch v := v.(type) {
	case string:
		if p := shown[v]; p != "" {
			return p
		}
	case []any:
		for i := range v {
			v[i] = shownValue(v[i], shown)
		}
	case map[string]any:
		out := make(map[string]any, len(v)+1)
		if _, taken := v["record"]; !taken {
			for _, k := range recordOf {
				id, ok := v[k].(string)
				if !ok || !strings.HasPrefix(id, "sha256:") {
					continue // no field of it, or a step's own name (ST-7)
				}
				if shown[id] != "" {
					out["record"] = id
				}
				break
			}
		}
		for k, x := range v {
			if k == "publishedAs" { // from the records' ids to the published ones: that is its content
				out[k] = x
				continue
			}
			if k == "record" { // a record's own id, by its name
				out[k] = x
				continue
			}
			if p := shown[k]; p != "" {
				k = p
			}
			out[k] = shownValue(x, shown)
		}
		return out
	}
	return v
}
