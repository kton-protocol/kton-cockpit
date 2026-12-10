// sealedAt (kton-cockpit #543): the day a revision was sealed, shown where a version is named. Display only: nothing picks, sorts or compares by it.
import { test } from "node:test";
import assert from "node:assert/strict";
import { join } from "node:path";
import { loadPackages, pickVersion } from "../src/packages/model.js";
import { assertUiListing, dayLocal, sealedDate, type UiListing } from "../src/packages/listing.js";
import { deriveInventory } from "../src/arch/inventory.js";
import { PackagesArea, type ActPath, type CompositionUi } from "../src/composition/area.js";
import { Problems } from "../src/problems.js";
import { loadBuiltin } from "../src/packages/vendored.js";
import type { Transport } from "../src/transport/port.js";
import { listed, PKGS, reader, type Fixture } from "./pkg-helpers.js";

const good = (label: string): Fixture => listed(join(PKGS, "hostile", "good"), "hostile-good", label, (_p, b) => b);
const h8 = (r: string) => r.replace(/^sha256:/, "").slice(0, 8);

test("sealedAt: read as RFC 3339, the day as signed; a value that is no time is left out, never a refusal; a listing without it reads as today", () => {
  const raw = (sealedAt?: unknown) => ({ packages: [{ name: "x", package: "sha256:1", revision: "sha256:2", label: "1", dir: ".kton/packages/x@1", allowed: true, ui: [], blocks: [], compositions: [], refused: [], members: [], ...(sealedAt !== undefined ? { sealedAt } : {}) }] });
  const at = (v?: unknown) => assertUiListing(JSON.parse(JSON.stringify(raw(v)))).packages[0]?.sealedAt;
  assert.equal(at("2026-12-03T23:30:00+02:00"), "2026-12-03T23:30:00+02:00", "kept as signed");
  assert.equal(sealedDate("2026-12-03T23:30:00+02:00"), "2026-12-03", "the day as signed: no zone conversion");
  assert.equal(sealedDate("2026-12-03T10:00:00.123Z"), "2026-12-03");
  for (const bad of ["yesterday", "2026-12-03", "2026-13-45T00:00:00Z", 5, null]) assert.equal(at(bad), undefined, String(bad));
  assert.equal(at(), undefined);
  assert.equal(sealedDate(undefined), "");
  assert.equal(sealedDate("garbage"), "");
  // in prose the day is written local first, from the digits as signed (never a Date: no zone conversion); a raw value keeps the ISO form
  assert.equal(dayLocal(sealedDate("2026-12-03T23:30:00+02:00")), "03.12.2026");
  assert.equal(dayLocal("2026-01-09"), "09.01.2026");
  for (const bad of ["", undefined, "garbage", "2026-1-9", "03.12.2026"]) assert.equal(dayLocal(bad), "", String(bad));
});

test("sealedAt: the versions of a name carry the day of each revision; without it the versions read exactly as before", async () => {
  const one = good("1"), two = good("2");
  const dated = await loadPackages({ packages: [{ ...one.pkg, sealedAt: "2026-12-01T09:00:00Z" }, { ...two.pkg, sealedAt: "2026-12-03T09:00:00Z" }] } as UiListing, reader(one, two));
  assert.deepEqual(dated.versions[0]?.sealed, { [two.pkg.revision]: "2026-12-03", [one.pkg.revision]: "2026-12-01" });
  const plain = await loadPackages({ packages: [one.pkg, two.pkg] } as UiListing, reader(one, two));
  assert.equal("sealed" in (plain.versions[0] ?? {}), false, "no sealedAt: no field");
});

test("sealedAt orders nothing: the version in use is the cockpit's mark, else the last listed, whatever the dates say (pinned)", async () => {
  const one = good("1"), two = good("2");
  // the earlier row has the LATER date: still the last listed is used, and a usable mark beats both
  const rows = [{ ...one.pkg, sealedAt: "2026-12-09T00:00:00Z" }, { ...two.pkg, sealedAt: "2026-01-01T00:00:00Z" }];
  assert.equal(pickVersion(rows as never).revision, two.pkg.revision);
  assert.equal(pickVersion([{ ...rows[0], usable: true }, rows[1]] as never).revision, one.pkg.revision);
  const loaded = await loadPackages({ packages: rows } as UiListing, reader(one, two));
  assert.equal(loaded.versions[0]?.used, two.pkg.revision);
  assert.ok(loaded.entries.every((e) => e.revision === two.pkg.revision));
});

function world(fixtures: () => Fixture[]) {
  const t = { uiList: async () => ({ ok: true, value: { packages: fixtures().map((f) => f.pkg) } }), uiCat: async (pkg: string, h: string) => reader(...fixtures())(pkg, h), list: async () => ({ ok: true, value: { queries: [] } }), ask: async () => ({ ok: true, value: { results: { head: { vars: [] }, results: { bindings: [] } } } }) } as unknown as Transport;
  const ui = { showComposition: () => ({ post: () => undefined, urls: new Map() }), showLeaf: () => ({ post: () => undefined }), closePanel: () => undefined, openPanels: () => [] } as unknown as CompositionUi;
  const path: ActPath = { act: async () => "signed", open: async () => "opened", identityName: () => "qa" };
  const area = new PackagesArea(t, ui, path, new Map(), loadBuiltin(join(process.cwd(), "media", "workbench")));
  area.problems = new Problems();
  return { area, problems: area.problems };
}

test("D8: the versions problem names each revision with the day it was sealed; without sealedAt the text is as it was", async () => {
  const one = good("1"), two = good("2");
  const dated = world(() => [{ ...one, pkg: { ...one.pkg, sealedAt: "2026-12-01T09:00:00Z" } }, { ...two, pkg: { ...two.pkg, sealedAt: "2026-12-03T09:00:00Z" } }]);
  await dated.area.refresh();
  const msg = dated.problems.visible().find((p) => p.key === "package:hostile-good#versions")?.message ?? "";
  assert.match(msg, new RegExp(`^Package hostile-good: using ${h8(two.pkg.revision)} \\(sealed 03.12.2026\\), not ${h8(one.pkg.revision)} \\(sealed 01.12.2026\\) \\(2 versions installed`));
  const plain = world(() => [one, two]);
  await plain.area.refresh();
  assert.match(plain.problems.visible().find((p) => p.key === "package:hostile-good#versions")?.message ?? "", new RegExp(`^Package hostile-good: using ${h8(two.pkg.revision)}, not ${h8(one.pkg.revision)} \\(2 versions`));
  // only one of them dated: only that one says it
  const half = world(() => [one, { ...two, pkg: { ...two.pkg, sealedAt: "2026-12-03T09:00:00Z" } }]);
  await half.area.refresh();
  assert.match(half.problems.visible().find((p) => p.key === "package:hostile-good#versions")?.message ?? "", new RegExp(`using ${h8(two.pkg.revision)} \\(sealed 03.12.2026\\), not ${h8(one.pkg.revision)} \\(2 versions`));
});

test("the architecture inventory's package rows carry the day (the installed table shows it in line 2, where an empty value is not drawn)", async () => {
  const one = good("1"), two = good("2");
  const listing = { packages: [{ ...one.pkg, sealedAt: "2026-12-01T09:00:00Z" }, two.pkg] } as UiListing;
  const loaded = await loadPackages(listing, reader(one, two));
  const inv = deriveInventory({ listing, loaded, templates: [], queries: [] });
  assert.deepEqual(inv.packages.map((p) => [p.state, p.sealed]), [["installed, not loaded", "2026-12-01"], ["admitted", ""]]);
});

import { revealText } from "../src/arch/reveal.js";

test("sealedAt in the package detail (the architecture view's reveal): the day as signed beside the revision; without it the summary is as before", async () => {
  const one = good("1");
  const loadedWith = async (sealedAt?: string) => {
    const pkg = { ...one.pkg, ...(sealedAt ? { sealedAt } : {}) };
    const listing = { packages: [pkg] } as UiListing;
    return { listing, loaded: await loadPackages(listing, reader(one)) };
  };
  const dated = await loadedWith("2026-12-03T23:30:00+02:00");
  const r = revealText({ kind: "package", package: "hostile-good" }, dated.loaded, dated.listing);
  assert.ok(typeof r !== "string");
  const summary = JSON.parse((r as { text: string }).text) as Record<string, unknown>;
  assert.equal(summary["sealed"], "2026-12-03", "the day as signed, no zone conversion");
  assert.deepEqual(Object.keys(summary).slice(0, 4), ["package", "id", "revision", "sealed"], "beside the revision");
  const plain = await loadedWith();
  const p = revealText({ kind: "package", package: "hostile-good" }, plain.loaded, plain.listing);
  assert.equal("sealed" in JSON.parse((p as { text: string }).text), false, "no sealedAt: no field");
});

test("sealedAt on a package's Home row: its tooltip says the day the loaded revision was sealed; no tooltip and no change without it", async () => {
  const one = good("1");
  const dated = world(() => [{ ...one, pkg: { ...one.pkg, sealedAt: "2026-12-03T09:00:00Z" } }]);
  await dated.area.refresh();
  const node = (area: PackagesArea) => area.homeNodes().flatMap((n) => n.children ?? []).find((n) => n.id === "pkg:hostile-good");
  assert.match(node(dated.area)?.tooltip ?? "", /^hostile-good 1: sealed 03.12.2026 \(revision [0-9a-f]{8}\)$/);
  assert.equal(node(dated.area)?.description, "admitted", "the description is untouched");
  const plain = world(() => [one]);
  await plain.area.refresh();
  assert.equal(node(plain.area)?.tooltip, undefined);
  assert.equal(node(plain.area)?.description, "admitted");
});
