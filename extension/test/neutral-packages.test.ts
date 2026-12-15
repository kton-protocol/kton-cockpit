// ADR-035: the shell reads decisions, messages and their answers through the packages the cockpit admits, by the
// names those packages declare (queries by name, the decision control by its kind), never by a name of its own. A
// window without them says so in one line where the view would be.
import { test } from "node:test";
import assert from "node:assert/strict";
import { cpSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { PackagesArea, type ActPath, type CompositionUi } from "../src/composition/area.js";
import type { Transport } from "../src/transport/port.js";
import type { UiListing } from "../src/packages/listing.js";
import { listed, PKGS, reader, type Fixture } from "./pkg-helpers.js";

const SUBJECT = { kind: "claim" as const, iri: `https://kton.dev/o/${"1".repeat(64)}`, id: `sha256:${"1".repeat(64)}`, claim: `sha256:${"1".repeat(64)}` };

/** hostile/good (one review view, one control of kind decision, `approve`, signing `approves`), with files added in a copy */
function goodWith(files: Record<string, unknown>): Fixture {
  const dir = mkdtempSync(join(tmpdir(), "neutral-"));
  cpSync(join(PKGS, "hostile", "good"), dir, { recursive: true });
  for (const [p, v] of Object.entries(files)) writeFileSync(join(dir, p), JSON.stringify(v));
  try {
    return listed(dir, "hostile-good");
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
}

function area(fx: Fixture, queries: Array<{ name: string; package?: string }> = []): PackagesArea {
  const t = {
    uiList: async () => ({ ok: true, value: { packages: [fx.pkg] } as UiListing }),
    uiCat: async (pkg: string, h: string) => reader(fx)(pkg, h),
    list: async () => ({ ok: true, value: { templates: [], queries: queries.map((q) => ({ parameters: [], ...q })), workflows: [] } }),
  } as unknown as Transport;
  const ui: CompositionUi = {
    showComposition: () => ({ post: () => undefined, urls: new Map() }),
    showLeaf: () => ({ post: () => undefined }),
    closePanel: () => undefined,
    markStale: () => undefined,
    openPanels: () => [],
    info: () => undefined,
    error: () => undefined,
    log: () => undefined,
  };
  const path: ActPath = { act: async () => "signed", open: async () => "opened", identityName: () => "qa-decider" };
  return new PackagesArea(t, ui, path);
}

const DECISION = (template: string) => ({ kind: "decision", about: "subject.claim", say: { template } });
const RECORD = (template: string) => ({ kind: "record", about: "subject.claim", say: { template } });

test("ADR-035: the decision control of a package whose review view applies is its one control of kind decision, whatever its template is called", async () => {
  const a = area(goodWith({}));
  await a.refresh();
  const c = a.decisionControlFor(SUBJECT);
  assert.deepEqual([c?.package, c?.name, c?.template], ["hostile-good", "approve", "approves"], "approves names no decides, and is still the decision control");
});

test("ADR-035: a control of kind record (a withdrawal) is no decision control; two of kind decision name none", async () => {
  const withdraw = area(goodWith({ "controls/withdraw.json": RECORD("approves") }));
  await withdraw.refresh();
  assert.equal(withdraw.decisionControlFor(SUBJECT)?.name, "approve", "the record control is left out");
  const two = area(goodWith({ "controls/second.json": DECISION("approves") }));
  await two.refresh();
  assert.equal(two.decisionControlFor(SUBJECT), undefined, "two controls of kind decision: neither is chosen by order");
  assert.deepEqual(two.controlsOf("hostile-good", "decision").map((c) => c.name), ["approve", "second"]);
  assert.deepEqual(two.decisionTemplates(), [{ package: "hostile-good", template: "approves" }, { package: "hostile-good", template: "approves" }]);
});

test("ADR-035: the providers of a query name are the admitted packages that bring it; several are asked qualified, one plainly", async () => {
  const a = area(goodWith({}), [{ name: "messages", package: "threads" }, { name: "messages", package: "old-messages" }, { name: "proposals", package: "decisions" }]);
  assert.equal(a.queryProviders("messages"), undefined, "before the packages are read nothing is known");
  await a.refresh();
  assert.deepEqual(a.queryProviders("messages"), ["old-messages", "threads"]);
  assert.deepEqual(a.queryProviders("proposals"), ["decisions"]);
  assert.deepEqual(a.queryProviders("items"), ["hostile-good"], "a package read through ui list brings its own queries");
  assert.deepEqual(a.queryProviders("answers"), []);
  assert.equal(a.queryNameFor("threads", "messages"), "threads/messages");
  assert.equal(a.queryNameFor("decisions", "proposals"), "proposals");
});
