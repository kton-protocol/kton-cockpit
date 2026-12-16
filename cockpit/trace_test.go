package cockpit

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
	"github.com/kton-protocol/kton-cockpit/internal/trace"
)

// COCKPIT_TRACE prints a say's phases with their durations, so a slow say is measured where it is slow
// (userinterface, T12); without it, nothing is printed.
func TestSay_ATraceNamesItsPhases(t *testing.T) {
	r := testrepo.New(t)
	raw := testrepo.DefaultConfig()
	raw.Claims.AllowedTemplates = append(raw.Claims.AllowedTemplates, "describes")
	r.WriteConfig(t, raw)
	r.Use(t)
	var buf bytes.Buffer
	traceOut = &buf
	t.Cleanup(func() { traceOut = nil })
	say := func() {
		t.Helper()
		if _, err := New(Start{}).Say(context.Background(), SayRequest{Subject: "urn:example:x", Template: "describes", Fields: map[string]string{"value": "v"}}); err != nil {
			t.Fatal(err)
		}
	}
	say()
	if buf.Len() != 0 {
		t.Errorf("without COCKPIT_TRACE nothing is printed: %q", buf.String())
	}
	t.Setenv("COCKPIT_TRACE", "1")
	say()
	for _, want := range []string{"prepare", "scope's head", "sign and store", "persist", "confirm", "total"} {
		if !strings.Contains(buf.String(), want) {
			t.Errorf("the trace names %q:\n%s", want, buf.String())
		}
	}
}

// COCKPIT_TRACE prints an ask's phases as it prints a say's (MH 03.12.): opening the configuration, resolving
// the ref, the query and its answer, and the total; without it, nothing is printed.
func TestAsk_ATraceNamesItsPhases(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	var buf bytes.Buffer
	traceOut = &buf
	was := slowAsk
	slowAsk = time.Hour // a loaded machine's ask is no slow ask here
	t.Cleanup(func() { traceOut, slowAsk = nil, was })
	ask := func() {
		t.Helper()
		if _, err := New(Start{}).Ask(context.Background(), AskRequest{Query: "about", Ref: "sha256:" + strings.Repeat("0", 64)}); err != nil {
			t.Fatal(err)
		}
	}
	ask()
	if buf.Len() != 0 {
		t.Errorf("without COCKPIT_TRACE nothing is printed: %q", buf.String())
	}
	t.Setenv("COCKPIT_TRACE", "1")
	ask()
	for _, want := range []string{"trace ask: open (configuration)", "trace ask: resolve (ref, filter)", "trace ask: query and assemble", "trace ask: total"} {
		if !strings.Contains(buf.String(), want) {
			t.Errorf("the trace names %q:\n%s", want, buf.String())
		}
	}
}

// An ask slower than slowAsk says where its time went in one line on stderr, without COCKPIT_TRACE: a poll that
// failed on ai1 could not be measured again (a window's poll on ai1, 16.12.). Under the bound, nothing is printed.
func TestAsk_ASlowAskSaysWhereTheTimeWentInOneLine(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	t.Setenv("COCKPIT_TRACE", "")
	var buf bytes.Buffer
	traceOut = &buf
	was := slowAsk
	t.Cleanup(func() { traceOut, slowAsk = nil, was })
	ask := func() {
		t.Helper()
		if _, err := New(Start{}).Ask(context.Background(), AskRequest{Query: "about", Ref: "sha256:" + strings.Repeat("0", 64)}); err != nil {
			t.Fatal(err)
		}
	}
	slowAsk = time.Hour
	ask()
	if buf.Len() != 0 {
		t.Fatalf("an ask under the bound printed: %q", buf.String())
	}
	slowAsk = 0
	ask()
	out := buf.String()
	if strings.Count(out, "\n") != 1 || !strings.HasPrefix(out, "slow ask: ") {
		t.Fatalf("a slow ask printed %q, want one line starting with \"slow ask: \"", out)
	}
	if strings.Contains(out, "trace ask:") {
		t.Errorf("the slow line is the trace's lines: %q", out)
	}
}

// Its phases are the trace's: a quiet trace notes them and names those that took time, in order.
func TestTrace_ASlowLineNamesThePhasesThatTookTime(t *testing.T) {
	t.Setenv("COCKPIT_TRACE", "")
	var buf bytes.Buffer
	tr := trace.Slow("ask", &buf, 0)
	tr.Mark("quick")
	time.Sleep(30 * time.Millisecond)
	tr.Mark("the sources (federation)")
	time.Sleep(30 * time.Millisecond)
	tr.Mark("query (the engine)")
	tr.End()
	out := buf.String()
	i, j := strings.Index(out, "the sources (federation) 0.0"), strings.Index(out, "query (the engine) 0.0")
	if i < 0 || j < i || strings.Contains(out, "quick") {
		t.Fatalf("the slow line %q does not name the phases that took time in order", out)
	}
	buf.Reset()
	tr = trace.Slow("ask", &buf, time.Hour)
	tr.Mark("the sources (federation)")
	tr.End()
	if buf.Len() != 0 {
		t.Fatalf("a trace under its bound printed %q", buf.String())
	}
}
