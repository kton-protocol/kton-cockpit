// The output channel tells how an open ended (FLAKE-531): "planning" first, then "shown" or the refusal; nothing goes to the toast that was not there.
import { test } from "node:test";
import assert from "node:assert/strict";
import { join } from "node:path";
import { PackagesArea, type ActPath, type CompositionUi } from "../src/composition/area.js";
import { loadBuiltin } from "../src/packages/vendored.js";
import type { Transport } from "../src/transport/port.js";
import { listed, PKGS, reader, type Fixture } from "./pkg-helpers.js";

const SUBJECT = { kind: "claim" as const, iri: `https://kton.dev/o/${"1".repeat(64)}`, id: `sha256:${"1".repeat(64)}`, claim: `sha256:${"1".repeat(64)}` };

function world(fx: Fixture, release?: Promise<void>) {
  const logs: string[] = [];
  const errors: string[] = [];
  const t = {
    uiList: async () => ({ ok: true, value: { packages: [fx.pkg] } }),
    uiCat: async (pkg: string, h: string) => reader(fx)(pkg, h),
    list: async () => ({ ok: true, value: { queries: [] } }),
    ask: async () => {
      if (release) await release;
      return { ok: true, value: { results: { head: { vars: [] }, results: { bindings: [] } } } };
    },
  } as unknown as Transport;
  const ui = { showComposition: () => ({ post: () => undefined, urls: new Map() }), showLeaf: () => ({ post: () => undefined }), closePanel: () => undefined, openPanels: () => [], info: () => undefined, error: (x: string) => errors.push(x), log: (l: string) => logs.push(l) } as unknown as CompositionUi;
  const path: ActPath = { act: async () => "signed", open: async () => "opened", identityName: () => "qa" };
  return { area: new PackagesArea(t, ui, path, new Map(), loadBuiltin(join(process.cwd(), "media", "workbench"))), logs, errors };
}
const good = () => listed(join(PKGS, "hostile", "good"), "hostile-good", "1");

test("open log: an entry that opens says planning, then shown", async () => {
  const w = world(good());
  await w.area.refresh();
  const key = `hostile-good/${w.area.loaded?.entries[0]?.file}`;
  assert.ok(await w.area.openSlot(key, SUBJECT));
  const mine = w.logs.filter((l) => l.startsWith("open "));
  assert.deepEqual(mine, [`open ${key}: planning`, `open ${key}: shown`]);
});

test("open log: a refused open says why, in the log as well as the toast, and never says shown", async () => {
  const fx = good();
  (fx.pkg as unknown as { ui: Array<Record<string, unknown>> }).ui = fx.pkg.ui.map((e) => ({ ...e, scopes: { records: "../x" } }));
  const w = world(fx);
  await w.area.refresh();
  const key = `hostile-good/${w.area.loaded?.entries[0]?.file}`;
  assert.equal(await w.area.openSlot(key, SUBJECT), undefined);
  const mine = w.logs.filter((l) => l.startsWith("open "));
  assert.equal(mine[0], `open ${key}: planning`);
  assert.match(mine[1] ?? "", new RegExp(`^open ${key}: refused: its scopes\\.records "\\.\\./x" is not a scope label$`));
  assert.equal(mine.some((l) => /: shown$/.test(l)), false);
  assert.equal(w.errors.length, 1, "the toast is as it was");
  // an entry nobody declares, and a subject it does not accept
  assert.equal(await w.area.openSlot("hostile-good/none.json", SUBJECT), undefined);
  assert.ok(w.logs.includes("open hostile-good/none.json: refused: no admitted package declares it"));
  assert.equal(await w.area.openSlot(key, { kind: "scope", iri: "urn:x", id: "x" } as never), undefined);
  assert.ok(w.logs.some((l) => l === `open ${key}: refused: it does not accept this subject (scope)`));
});

test("open log: an open that waits on the ask gate says planning and nothing else until it is answered", async () => {
  let go!: () => void;
  const release = new Promise<void>((r) => (go = r));
  const w = world(good(), release);
  await w.area.refresh();
  const key = `hostile-good/${w.area.loaded?.entries[0]?.file}`;
  const pending = w.area.openSlot(key, SUBJECT);
  await new Promise((r) => setTimeout(r, 30));
  const waiting = w.logs.filter((l) => l.startsWith("open "));
  assert.ok(waiting[0] === `open ${key}: planning`);
  go();
  await pending;
  assert.ok(w.logs.includes(`open ${key}: shown`) || w.logs.some((l) => l.startsWith(`open ${key}: refused`)), "it ended one way or the other");
});

test("open log: an open that throws says planning, then failed with the message, rethrows, and says nothing else", async () => {
  const w = world(good());
  await w.area.refresh();
  const key = `hostile-good/${w.area.loaded?.entries[0]?.file}`;
  // a subject that throws when the entry reads it: the throw happens inside the open, past the refusals
  const subject = { iri: SUBJECT.iri, id: SUBJECT.id, claim: SUBJECT.claim, get kind(): string { throw new Error("the subject could not be read"); } };
  await assert.rejects(() => w.area.openSlot(key, subject as never), /the subject could not be read/);
  assert.deepEqual(w.logs.filter((l) => l.startsWith("open ")), [`open ${key}: planning`, `open ${key}: failed: the subject could not be read`]);
});
