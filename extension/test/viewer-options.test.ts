// Every option the shell reads from a block's use must be declared by the viewer, or the planner refuses the composition ("block rows declares
// no option X") and the view does not open. The units that call a helper directly miss that: these plan a composition through the real planner.
import { test } from "node:test";
import assert from "node:assert/strict";
import { join } from "node:path";
import { readFileSync } from "node:fs";
import { BUILTIN, loadBuiltin } from "../src/packages/vendored.js";
import { planComposition, type Subject } from "../src/composition/slots.js";
import { withBuiltin } from "../src/composition/qm-area.js";
import { loadPackages, type Loaded } from "../src/packages/model.js";
import { listed, reader } from "./pkg-helpers.js";

const media = join(process.cwd(), "media", "workbench");
const SUBJECT: Subject = { kind: "scope", iri: "urn:kton:x", id: "x" };
const loaded: Loaded = { packages: {}, entries: [], controls: new Map(), refusals: [] } as unknown as Loaded;

/** Plan a one-block composition of `block` carrying `options`; the planner's error, or undefined. */
async function planWith(block: string, options: Record<string, unknown>): Promise<string | undefined> {
  const decl = { composition: "t", kind: "view", subject: { kind: "scope" }, params: [], parts: [{ id: "p", heading: "p", blocks: [{ id: "b", use: { package: BUILTIN, block }, query: { package: BUILTIN, query: "q" }, options }] }] };
  const b = loadBuiltin(media);
  const pk = withBuiltin(loaded, b, { decl, params: {}, packages: [] });
  const withQuery = { ...pk, [BUILTIN]: { ...(pk[BUILTIN] as object), queries: { q: { path: "q", hash: "builtin:q", text: "SELECT * WHERE {}" } } } };
  try {
    await planComposition({ package: BUILTIN, composition: "t" }, withQuery as never, SUBJECT, {}, "qa", async () => ({}));
    return undefined;
  } catch (e) {
    return (e as Error).message;
  }
}

const valueFor = (spec: unknown): unknown => (spec && typeof spec === "object" && "set" in (spec as object) ? ["x"] : "x");

test("planner: a rows use carrying approvalLines plans (the view opens), the shell-read options of the rows block too", async () => {
  assert.equal(await planWith("rows", { approvalLines: "spec.lines/element-lines|spec-repo" }), undefined);
  assert.equal(await planWith("rows", { openArtifact: ["sha256=digest", "unit=unitClaim"] }), undefined, "openArtifact plans as a list of part=column");
  assert.equal(await planWith("rows", { openArtifact: [] }), undefined, "an empty list: every default");
  assert.equal(await planWith("rows", { age: ["when", "since"] }), undefined, "age plans as a list of columns");
  assert.equal(await planWith("rows", { pickArtifact: ["evidence|runs.pkg/artifacts-of-run|run=run", "record:proof|runs.pkg/artifacts-of-test|test=test|many"] }), undefined, "pickArtifact plans as a list of declarations");
  assert.match((await planWith("rows", { notAnOption: "x" })) ?? "", /declares no option notAnOption/, "the planner does refuse an undeclared option: this test would fail on a missing declaration");
  // every option the shell reads from a rows use (annotate.ts, area.ts, qm-area.ts) and every layout option the shell writes
  for (const name of ["subject", "approvalLines", "requireReviewed", "changesBetween", "changesReviews", "cite", "citeColumns", "citeStructured", "differs", "differsLead", "narrowKeep", "chunk", "openAct", "openLabel", "cols", "line2", "columns", "match", "emptyText", "caption", "ruleState", "keys", "rules", "labels", "title"]) {
    const spec = (JSON.parse(readFileSync(join(media, "viewers", "rows", "viewer.json"), "utf8")) as { accepts: Record<string, unknown> }).accepts[name];
    assert.ok(spec !== undefined, `rows declares ${name}`);
    assert.equal(await planWith("rows", { [name]: valueFor(spec) }), undefined, `a rows use with ${name} plans`);
  }
});

test("every option a viewer.json declares plans for that viewer, and the shell's own options for the push and queue blocks are declared", async () => {
  for (const block of ["rows", "push", "queue", "notice", "filter"]) {
    const accepts = (JSON.parse(readFileSync(join(media, "viewers", block, "viewer.json"), "utf8")) as { accepts: Record<string, unknown> }).accepts;
    for (const [name, spec] of Object.entries(accepts)) {
      const err = await planWith(block, { [name]: valueFor(spec) });
      assert.ok(err === undefined || !/declares no option/.test(err), `${block}: ${name}: ${err ?? ""}`);
    }
  }
});

test("planner: a side-bar tree that names bySurface is placed (the vendored plan mirror knows the field, ktonpkg v0.11.2)", async () => {
  const f = listed(join(process.cwd(), "test", "e2e", "packages", "views", "qa.nbs"), "qa.nbs");
  const l = await loadPackages({ packages: [f.pkg] }, reader(f));
  const packages = { ...l.packages, [BUILTIN]: loadBuiltin(media) };
  const subject: Subject = { kind: "scope", iri: "https://kton.dev/scope/qa.nbs%2Fsurface-tree", id: "qa.nbs/surface-tree" };
  const plan = await planComposition({ package: "qa.nbs", composition: "surface-tree" }, packages as never, subject, {}, "qa", async () => ({}));
  assert.equal((plan.root as { options?: { tree?: { bySurface?: string } } }).options?.tree?.bySurface, "name");
});

test("planner: the Run traces rows use with its pickArtifact option and a sign act plans, and the plan carries the declarations", async () => {
  const fix = listed(join(process.cwd(), "test", "e2e", "packages", "workbench", "qa.decide"), "qa.decide", "1", (path, b) => (path === "ui/compositions/decision.json" || path === "ui/compositions/traces.json" ? Buffer.from(b.toString().replaceAll("@OWNER_HEAD@", `sha256:${"a".repeat(64)}`)) : b));
  const l = await loadPackages({ packages: [fix.pkg] }, reader(fix));
  const packages = { ...l.packages, [BUILTIN]: loadBuiltin(media) };
  const subject: Subject = { kind: "claim", iri: `https://kton.dev/o/${"1".repeat(64)}`, id: `sha256:${"1".repeat(64)}`, claim: `sha256:${"1".repeat(64)}` } as never;
  const plan = await planComposition({ package: "qa.decide", composition: "traces" }, packages as never, subject, {}, "qa", async () => ({ results: { bindings: [] } }));
  const use = plan.uses[0] as unknown as { options: { pickArtifact?: string[]; target?: string }; acts: Array<{ control?: { name?: string } | string }> };
  assert.deepEqual(use.options.pickArtifact, ["shot|qa.decide/run-artifacts|run=run", "evidence|qa.decide/run-artifacts|run=run"]);
  assert.equal(use.options.target, "sha256");
  assert.equal(use.acts.length, 1);
});

test("planner: chunk is a literal (\"50\"); a number is refused with the type named, and the compositions that write the string keep planning", async () => {
  assert.equal(await planWith("rows", { chunk: "50" }), undefined);
  assert.match((await planWith("rows", { chunk: 50 })) ?? "", /option chunk of block rows is literal; 50 is not/);
});
