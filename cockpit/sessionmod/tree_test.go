package sessionmod

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// treeHost has sessions a, b and c, and a tree: group g under the root with session a, group h under g with
// session b; c is in no node and hangs under the root.
func treeHost(t *testing.T) *Host {
	t.Helper()
	h := host(t, fake{})
	for _, n := range []string{"a", "b", "c"} {
		h.Config.Sessions[n] = &Session{Dir: t.TempDir(), ID: newID()}
	}
	h.Config.Tree = &TreeConfig{Root: "mh", Machine: "m1", Nodes: []NodeConfig{
		{Node: "g", Label: "Group G", Attrs: map[string]any{"areas": []any{"x", "y"}}},
		{Node: "sa", Session: "a", Parent: "g"},
		{Node: "h", Parent: "g"},
		{Node: "sb", Session: "b", Parent: "h"},
	}}
	if err := h.save(); err != nil {
		t.Fatal(err)
	}
	return h
}

func nodes(tr Tree) map[string]TreeNode {
	m := map[string]TreeNode{}
	for _, n := range tr.Nodes {
		m[n.Node] = n
	}
	return m
}

func TestTreeShape(t *testing.T) {
	h := treeHost(t)
	tr, err := h.Tree()
	if err != nil {
		t.Fatal(err)
	}
	var order []string
	for _, n := range tr.Nodes {
		order = append(order, n.Node)
	}
	if tr.Root != "mh" || strings.Join(order, " ") != "mh g sa h sb c" {
		t.Fatalf("root first, parents before children, config order, unnamed sessions last: %s %v", tr.Root, order)
	}
	m := nodes(tr)
	if g := m["g"]; g.Kind != "group" || g.Label != "Group G" || g.Parent != "mh" || g.Machine != "" {
		t.Fatalf("a group with no parent hangs under the root: %+v", g)
	}
	if b, _ := json.Marshal(m["g"].Attrs); string(b) != `{"areas":["x","y"]}` {
		t.Fatalf("attrs pass through as given: %s", b)
	}
	if s := m["sb"]; s.Kind != "session" || s.Session != "b" || s.Machine != "m1" || s.Label != "sb" {
		t.Fatalf("a session leaf: %+v", s)
	}
	if c := m["c"]; c.Kind != "session" || c.Parent != "mh" || c.Session != "c" {
		t.Fatalf("a session no node names hangs under the root: %+v", c)
	}
	if len(tr.Problems) != 0 {
		t.Fatalf("no problems: %+v", tr.Problems)
	}
	b, _ := json.Marshal(tr)
	for _, f := range []string{`"root":"mh"`, `"kind":"group"`, `"problems":[]`} {
		if !strings.Contains(string(b), f) {
			t.Fatalf("JSON has %s: %s", f, b)
		}
	}
}

func TestTreeWithoutConfigIsRootAndSessions(t *testing.T) {
	h := host(t, fake{})
	h.Config.Sessions["a"] = &Session{Dir: t.TempDir()}
	tr, err := h.Tree()
	if err != nil {
		t.Fatal(err)
	}
	if tr.Root != "local" || len(tr.Nodes) != 2 || tr.Nodes[1].Session != "a" || tr.Nodes[1].Parent != "local" {
		t.Fatalf("%+v", tr)
	}
}

// Every bad node is ignored and listed with its reason; the rest of the tree stands.
func TestTreeProblems(t *testing.T) {
	h := treeHost(t)
	h.Config.Tree.Nodes = append(h.Config.Tree.Nodes,
		NodeConfig{Node: "bad name"},
		NodeConfig{Node: "mh"},
		NodeConfig{Node: "g"},
		NodeConfig{Node: "ghost", Session: "nobody"},
		NodeConfig{Node: "orphan", Parent: "nowhere"},
		NodeConfig{Node: "under-leaf", Parent: "sa"},
		NodeConfig{Node: "p", Parent: "q"},
		NodeConfig{Node: "q", Parent: "p"},
		NodeConfig{Node: "below-cycle", Parent: "p"},
		NodeConfig{Node: "twice-a", Session: "a"},
	)
	tr, err := h.Tree()
	if err != nil {
		t.Fatal(err)
	}
	m := nodes(tr)
	for _, n := range []string{"ghost", "orphan", "under-leaf", "p", "q", "below-cycle", "twice-a"} {
		if _, in := m[n]; in {
			t.Errorf("%s is in the tree", n)
		}
	}
	want := map[string]string{
		"bad name":    "plain name",
		"mh":          "root's name",
		"g":           "declared twice",
		"ghost":       `session "nobody"`,
		"orphan":      `parent "nowhere" is not a node`,
		"under-leaf":  `parent "sa" is a session`,
		"p":           "cycle",
		"q":           "cycle",
		"below-cycle": "cycle",
		"twice-a":     `session "a" is already the node "sa"`,
	}
	got := map[string]string{}
	for _, p := range tr.Problems {
		got[p.Node] = p.Reason
	}
	for n, w := range want {
		if !strings.Contains(got[n], w) {
			t.Errorf("%s: reason %q, want it to say %q", n, got[n], w)
		}
	}
	if len(m) != 6 {
		t.Fatalf("the good nodes stand: %v", m)
	}
}

func TestTakeHoldsBelowAndRelease(t *testing.T) {
	h := treeHost(t)
	var spawned [][]string
	h.spawn = func(args ...string) error { spawned = append(spawned, args); return nil }

	tk, merged, err := h.TakeNode("h", "mh-window")
	if err != nil || tk.Node != "h" || tk.By != "mh-window" || len(merged) != 0 {
		t.Fatalf("%+v %v %v", tk, merged, err)
	}
	// a wider take merges the one below it
	tg, merged, err := h.TakeNode("g", "mh-window")
	if err != nil || len(merged) != 1 || merged[0] != tk.ID {
		t.Fatalf("widen: %+v %v %v", tg, merged, err)
	}
	// a node already held through g stays under g's take
	again, _, err := h.TakeNode("sb", "other")
	if err != nil || again.ID != tg.ID {
		t.Fatalf("inside a hold: %+v %v", again, err)
	}
	tr, _ := h.Tree()
	m := nodes(tr)
	if hd := m["g"].Held; hd == nil || hd.State != "held" || hd.Take != tg.ID || hd.By != "mh-window" {
		t.Fatalf("g held: %+v", hd)
	}
	if hd := m["sb"].Held; hd == nil || hd.State != "below" || hd.Node != "g" || hd.Take != tg.ID {
		t.Fatalf("sb below g's take: %+v", hd)
	}
	if m["c"].Held != nil || m["mh"].Held != nil {
		t.Fatal("c and the root are free")
	}
	if _, _, err := h.TakeNode("nope", ""); err == nil || !strings.Contains(err.Error(), "session.node-unknown") {
		t.Fatalf("unknown node: %v", err)
	}

	// a rule's wake for a held session is kept, not typed
	if err := h.keepPending("b", Pending{Text: "look", Why: whyRule, At: now(), ID: "w1"}); err != nil {
		t.Fatal(err)
	}
	if r, err := h.Flush("b"); err != nil || !strings.Contains(r, "held by take "+tg.ID) {
		t.Fatalf("flush while held: %q %v", r, err)
	}
	if len(h.pending("b")) != 1 {
		t.Fatal("the wake is still kept")
	}

	if _, err := h.ReleaseNode("h"); err == nil || !strings.Contains(err.Error(), `held through take `+tg.ID) {
		t.Fatalf("release of a node held through another: %v", err)
	}
	freed, kept, err := h.Release("g")
	if err != nil || strings.Join(freed, " ") != "a b" {
		t.Fatalf("release frees a and b: %v %v", freed, err)
	}
	// ui-shell's status line: how many wakes waited, per freed session (a kept none: absent)
	if len(kept) != 1 || kept["b"] != 1 {
		t.Fatalf("kept = %v, want b: 1", kept)
	}
	if len(spawned) != 1 || !strings.HasPrefix(strings.Join(spawned[0], " "), "session flush b --home ") {
		t.Fatalf("only b has kept wakes: flushed in the background: %v", spawned)
	}
	if _, err := h.ReleaseNode("g"); err == nil || !strings.Contains(err.Error(), "session.not-held") {
		t.Fatalf("released twice: %v", err)
	}
	tr, _ = h.Tree()
	for _, n := range tr.Nodes {
		if n.Held != nil {
			t.Fatalf("all free: %+v", n)
		}
	}
}

// A take whose node left the tree is ignored and listed; it holds nothing.
func TestTakeOfAGoneNode(t *testing.T) {
	h := treeHost(t)
	tk, _, err := h.TakeNode("h", "")
	if err != nil {
		t.Fatal(err)
	}
	h.Config.Tree.Nodes = h.Config.Tree.Nodes[:2] // h and sb gone: b hangs under the root
	tr, _ := h.Tree()
	if len(tr.Problems) != 1 || !strings.Contains(tr.Problems[0].Reason, "take "+tk.ID) {
		t.Fatalf("%+v", tr.Problems)
	}
	if _, held := h.takenBy("b"); held {
		t.Fatal("b is free")
	}
	if b, err := os.ReadFile(h.takesPath()); err != nil || !strings.Contains(string(b), tk.ID) {
		t.Fatalf("the take is kept on disk until released: %s %v", b, err)
	}
	// it can be released while its node is gone, so it does not hold again when the node comes back (F1)
	if freed, err := h.ReleaseNode("h"); err != nil || len(freed) != 0 {
		t.Fatalf("release of a gone node's take: %v %v", freed, err)
	}
	h.Config.Tree = treeHost(t).Config.Tree
	if _, held := h.takenBy("b"); held {
		t.Fatal("b is free after h came back")
	}
	if _, err := h.ReleaseNode("h"); err == nil || !strings.Contains(err.Error(), "session.not-held") {
		t.Fatalf("nothing left to release: %v", err)
	}
}

// A session's node carries its folder, the one session open answers, so a window can open it at the click
// (ui-shell 15.12.); a group carries none.
func TestTreeSessionNodesCarryTheirFolder(t *testing.T) {
	h := treeHost(t)
	tr, err := h.Tree()
	if err != nil {
		t.Fatal(err)
	}
	m := nodes(tr)
	for node, s := range map[string]string{"sa": "a", "sb": "b", "c": "c"} {
		if got, want := m[node].Dir, h.Config.Sessions[s].Dir; got != want {
			t.Errorf("node %s dir %q, want %q", node, got, want)
		}
		o, err := h.Open(s)
		if err != nil {
			t.Fatal(err)
		}
		if o.Dir != m[node].Dir {
			t.Errorf("node %s dir %q, session open answers %q", node, m[node].Dir, o.Dir)
		}
	}
	for _, g := range []string{"mh", "g", "h"} {
		if m[g].Dir != "" {
			t.Errorf("group %s carries dir %q", g, m[g].Dir)
		}
	}
}
