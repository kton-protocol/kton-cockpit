package cockpit

import (
	"context"
	"errors"
	"testing"

	"github.com/kton-protocol/kton-cockpit/internal/testrepo"
)

// This package does not link the index module (it imports the cockpit, so a test here cannot), which
// is exactly a binary without it: what needs the index refuses module.absent (ADR-012), and
// everything that reads or writes records still answers (PRINCIPLES.md, principle 6).

func absentCode(err error) string {
	var r *Refusal
	if errors.As(err, &r) && r.Clause == "ADR-012" {
		return r.Code
	}
	return ""
}

func TestIndexAbsent_WhatNeedsTheIndexRefusesModuleAbsent(t *testing.T) {
	ctx := context.Background()
	r := testrepo.New(t)
	raw := testrepo.DefaultConfig()
	raw.Query.Image = "oci://example.invalid/sparql@sha256:0000000000000000000000000000000000000000000000000000000000000000"
	r.WriteConfig(t, raw)
	r.Use(t)
	c := New(Start{})
	for name, in := range map[string]AskRequest{
		"free":         {Query: "sparql", Sparql: "SELECT ?s WHERE { ?s ?p ?o }"},
		"named":        {Query: "sparql", Name: "open"},
		"reproducible": {Query: "sparql", Sparql: "ASK { }", Reproducible: true},
	} {
		if _, err := c.Ask(ctx, in); absentCode(err) != "module.absent" {
			t.Errorf("ask sparql (%s): want module.absent, got %v", name, err)
		}
	}
	if _, err := c.WorkflowList(ctx); absentCode(err) != "module.absent" {
		t.Errorf("workflow list: want module.absent, got %v", err)
	}
	// A watch that follows an oxigraph view cannot start without the module that holds it.
	raw.Index.Kind = "oxigraph"
	r.WriteConfig(t, raw)
	if _, err := c.StartEvents(ctx, ""); absentCode(err) != "module.absent" {
		t.Errorf("serve events over index.kind oxigraph: want module.absent, got %v", err)
	}
}

func TestIndexAbsent_RecordsAreStillReadAndWritten(t *testing.T) {
	ctx := context.Background()
	r := describesRepo(t)
	pub := publishOne(t, r)
	claim := sayValue(t, pub.FotonID, "describes", "a step")
	c := New(Start{})
	for _, in := range []AskRequest{
		{Query: "record", Ref: pub.FotonID},
		{Query: "about", Ref: pub.FotonID},
		{Query: "producer", Ref: "data/out.csv"},
	} {
		out, err := c.Ask(ctx, in)
		if err != nil {
			t.Fatalf("ask %s without the index module: %v", in.Query, err)
		}
		if in.Query == "about" && len(out.Claims) == 0 {
			t.Errorf("about answered nothing, want the claim %s", claim)
		}
	}
	feed, err := c.Ask(ctx, AskRequest{Query: "feed"})
	if err != nil || feed.Feed == nil || len(feed.Feed.Records) == 0 {
		t.Fatalf("feed without the index module: %v %+v", err, feed)
	}
	// And a configuration that names no oxigraph index starts its events as before.
	if _, err := c.StartEvents(ctx, ""); err != nil {
		t.Errorf("events without an index: %v", err)
	}
}
