// The warnings an ask answer carries (cockpit #405): kept over the command line and over stdio, one line for the window and
// for each view (once per view, not per block).
import { test } from "node:test";
import assert from "node:assert/strict";
import { chmodSync, mkdtempSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { fakeCockpit } from "./helpers.js";
import { StdioTransport } from "../src/transport/stdio.js";
import { warningLine, warningsOf } from "../src/warnings.js";
import { CompositionHost, type Backend, type Plan } from "../src/composition/host.js";
import type { Loaded } from "../src/packages/model.js";

const W = "this checkout's own claims (key abcdef0123456789, .kton/keys/self/me.pub) are left out of every answer here: no trust tier holds its public half (`cockpit keygen` names the line to add)";
const SP = { head: { vars: ["n"] }, results: { bindings: [] } };

test("warnings over the command line: kept from the answer, strings only; none when the answer carries none", async () => {
  // the fake answers each argv0 with its first matching entry, so each case gets its own fake
  const warned = fakeCockpit([{ argv0: "ask", stdout: JSON.stringify({ query: "sparql", ref: "", raw: "", results: SP, warnings: [W, 4, ""] }) }]);
  const a = await warned.transport.ask({ query: "sparql", name: "q" });
  assert.ok(a.ok);
  assert.deepEqual(warningsOf(a.value), [W]);
  assert.deepEqual(a.value.results?.results.bindings, [], "the answer is otherwise the same");
  const plain = fakeCockpit([{ argv0: "ask", stdout: JSON.stringify({ query: "sparql", ref: "", raw: "", results: SP }) }]);
  const b = await plain.transport.ask({ query: "sparql", name: "q" });
  assert.ok(b.ok);
  assert.deepEqual(warningsOf(b.value), []);
});

test("warnings over stdio: kept from the answer, strings only", async () => {
  const FAKE = join(process.cwd(), "test", "fixtures", "fake-serve.mjs");
  chmodSync(FAKE, 0o755);
  const t = new StdioTransport({ executable: FAKE, cwd: mkdtempSync(join(tmpdir(), "fake-serve-")), timeoutMs: 5000 });
  try {
    const out = await t.ask({ query: "sparql", name: "warned", format: "sparql-results+json" });
    assert.ok(out.ok);
    assert.deepEqual(warningsOf(out.value), ["this checkout's own claims (key abcdef0123456789, .kton/keys/self/me.pub) are left out of every answer here: no trust tier holds its public half"]);
    const plain = await t.ask({ query: "sparql", name: "count", format: "sparql-results+json" });
    assert.ok(plain.ok);
    assert.deepEqual(warningsOf(plain.value), []);
  } finally {
    t.dispose();
  }
});

test("warningLine: the one line names the short key id; the tooltip has the full text and the line to run", () => {
  assert.equal(warningLine([]), undefined);
  const l = warningLine([W]);
  assert.equal(l?.text, "Your own claims are not visible to your queries: key abcdef01 is in no trust tier");
  assert.ok(l?.tooltip.includes(W) && /Run: cockpit doctor/.test(l.tooltip));
  assert.match(warningLine(["something without a key"])?.text ?? "", /^Your own records are not visible to your queries: your own key is in no trust tier$/);
});

test("warningLine names only the kinds the warnings name: fotons alone never reads as claims", () => {
  const F = "this checkout's own fotons (key 1234567890abcdef, .kton/keys/self/fotons.pub) are left out of every answer here: no trust tier holds its public half (`cockpit keygen` names the line to add)";
  assert.equal(warningLine([F])?.text, "Your own fotons are not visible to your queries: key 12345678 is in no trust tier");
  assert.equal(warningLine([W, F])?.text, "Your own claims and fotons are not visible to your queries: keys abcdef01, 12345678 are in no trust tier");
  assert.equal(warningLine([W, "an unknown warning"])?.text, "Your own records are not visible to your queries: key abcdef01 is in no trust tier");
});

test("a view shows the warning line once, not once per block: the host posts it on a change only, resends it with a new set, and clears it with the next answer that has none", async () => {
  const posted: Array<Record<string, unknown>> = [];
  const plan = {
    root: { package: "p", composition: "c" },
    subject: { iri: `https://kton.dev/o/${"1".repeat(64)}`, claim: `sha256:${"1".repeat(64)}` },
    uses: ["a#one", "b#two", "c#three"].map((key) => ({ key, block: "@workbench/rows", requires: ["query@1"], optional: [], query: { package: "p", name: `q-${key}`, hash: "h" }, params: {}, options: {} })),
  } as unknown as Plan;
  const loaded = { controls: new Map(), byHash: new Map(), packages: {} } as unknown as Loaded;
  const h = new CompositionHost(plan, loaded, { query: async () => SP } as unknown as Backend, { post: (m) => posted.push(m as Record<string, unknown>), log: () => undefined });
  await h.onMessage({ type: "kton:ready" });
  posted.length = 0;
  const line = warningLine([W])?.text ?? "";
  for (let i = 0; i < 3; i++) h.setWarning(line); // three blocks' asks carry it
  assert.equal(posted.filter((m) => m["type"] === "kton-workbench:warning").length, 1, "one line for the view");
  assert.equal(posted.find((m) => m["type"] === "kton-workbench:warning")?.["text"], line);
  // a frame that reloads gets it with its set
  posted.length = 0;
  await h.onMessage({ type: "kton:ready" });
  assert.equal(posted.find((m) => m["type"] === "kton:set")?.["warning"], line);
  // the next answer without it clears it
  posted.length = 0;
  h.setWarning("");
  h.setWarning("");
  assert.deepEqual(posted.filter((m) => m["type"] === "kton-workbench:warning").map((m) => m["text"]), [""]);
});

test("the frame has one warning element, placed in the bar and drawn again after each redraw", async () => {
  const fs = await import("node:fs");
  const frame = fs.readFileSync(join(process.cwd(), "media", "workbench", "design", "frame-design.js"), "utf8");
  assert.equal((frame.match(/id: "wb-warning"/g) ?? []).length, 1, "one element, found by id");
  assert.match(frame, /kton-workbench:warning"\) \{\s*warningText = /);
  assert.match(frame, /showSigned\(\);\s*showWarning\(\);/, "after the bar is rebuilt");
});
