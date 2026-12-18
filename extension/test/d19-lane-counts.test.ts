// D19 (a): a per-lane count on the reviews-waiting side-bar entry (tree option count: "waiting"): the lane nodes say "2 waiting · oldest 6 d", the view's description says the
// total (the commits waiting only; never a view badge: only the Decisions view sets one); the rows counted are the ones the view's own answer line counts. See D19A-PLAN.md.
import { test } from "node:test";
import assert from "node:assert/strict";
/** the count the view's description says ("3 waiting · 1 cannot be read" → 3; no description → undefined); a slot tree has no badge */
const shownN = (b: { description?: string }): number | undefined => { const n = /^(\d+) waiting/.exec(b.description ?? "")?.[1]; return n === undefined ? undefined : Number(n); };
import { join } from "node:path";
import { pathToFileURL } from "node:url";
import { buildTree, reviewsDescription, treeDeclOf, type PlacedTree } from "../src/side-bar.js";
import { whyInWords } from "../src/reviews-waiting.js";
import { countOptionsOf, isCounted, type CountOptions } from "../src/rows-count.js";

const NOW = Date.parse("2026-12-10T12:00:00Z");
const ago = (days: number) => new Date(NOW - days * 86_400_000).toISOString();
type R = Record<string, string>;
const row = (lane: string, since: string, o: R = {}): R => ({ lane, repo: `${lane}-app`, branch: "main", commit: `${lane}${since}`, title: `a commit of ${lane}`, author: "u", since, review: "not reviewed", reviewed: "no", status: "", reason: "", reviewMuted: "yes", where: "", ...o });
const reviewed = (lane: string, since: string) => row(lane, since, { review: "reviewed by r", reviewed: "yes", reviewMuted: "" });
const down = (lane: string, repo: string, why: string) => ({ lane, repo: "", branch: "", where: repo, commit: "", title: `${repo} · can't be read`, author: "", since: "", review: "", reviewed: "no", status: "unavailable", reason: whyInWords(why), reviewMuted: "" });
const tree = (o: Record<string, unknown> = {}) => treeDeclOf({ label: "title", description: ["author"], parent: "lane", count: "waiting", ...o }) as NonNullable<ReturnType<typeof treeDeclOf>>;
// the rows block of the view maps what it counts: d19.waiting mutes the unreadable row only (`muted: "reason"`); the tree counts with the same options
const VIEW: CountOptions = { muted: "reason" };
const placed = (t = tree(), countRows: CountOptions = VIEW): PlacedTree => ({ key: "p/waiting", package: "p", composition: "waiting", title: "Waiting for review", tree: t, source: { package: "p", id: "waiting", format: "rows", columns: [] }, acts: [], countRows });
const build = (rows: R[], t = tree(), countRows: CountOptions = VIEW) => buildTree(0, placed(t, countRows), { ok: true, rows }, { me: "me", now: () => NOW });

test("the option is a literal: count: \"waiting\" is read, anything else is not", () => {
  assert.equal(treeDeclOf({ label: "t", count: "waiting" })?.count, "waiting");
  assert.equal(treeDeclOf({ label: "t", count: "all" })?.count, undefined);
  assert.equal(treeDeclOf({ label: "t", count: { word: "waiting" } })?.count, undefined, "an object is no form of it");
  assert.equal(treeDeclOf({ label: "t" })?.count, undefined);
});

test("a lane node says '2 waiting' and starts folded, the oldest commit's age is in its tooltip; the view's description says the total commits waiting; no view badge", () => {
  const b = build([row("lane-x", ago(6)), row("lane-x", ago(2)), row("lane-y", ago(1))]);
  assert.deepEqual(b.nodes.map((n) => [n.label, n.description]), [["lane-x", "2 waiting"], ["lane-y", "1 waiting"]]);
  assert.deepEqual(b.nodes.map((n) => n.tooltip), ["2 waiting · oldest 6 d", "1 waiting · oldest 1 d"]);
  assert.ok(b.nodes.every((n) => n.collapsed === true), "the count is the answer: the commits come on expand");
  assert.equal(b.description, "3 waiting");
  assert.equal("badge" in b, false, "a slot tree never sets a view badge");
  const one = build([row("lane-x", ago(0.01))]);
  assert.equal(one.description, "1 waiting");
  assert.equal("badge" in one, false);
});

test("nothing waiting: no view description, no badge, no '0' on a lane node, 'nothing waiting' on hover", () => {
  const b = build([{ ...reviewed("lane-x", ago(3)), done: "reviewed" }], tree(), { muted: "done" });
  assert.equal(b.description, undefined);
  assert.equal("badge" in b, false);
  assert.equal(b.nodes[0]?.description, undefined, "no number at 0");
  assert.equal(b.nodes[0]?.tooltip, "nothing waiting");
  assert.equal(build([]).description, undefined);
});

test("an unreadable repository: the lane says \"can't be read\" with the warning icon and the reason in its tooltip, never a number, last; nothing is counted for it, and the view's description adds how many cannot be read", () => {
  const b = build([down("lane-a", "app-a", "main is no branch of app-a"), row("lane-b", ago(3)), down("lane-c", "app-c", "app-c has no remote origin"), row("lane-d", ago(1))]);
  assert.deepEqual(b.nodes.map((n) => n.label), ["lane-b", "lane-d", "lane-a", "lane-c"], "the readable lanes first, the others last, each group in the source's order");
  const a = b.nodes.find((n) => n.label === "lane-a");
  assert.equal(a?.description, "can't be read");
  assert.equal(a?.icon, "warning");
  assert.equal(a?.tooltip, "app-a: no branch main in app-a");
  assert.equal(b.nodes.find((n) => n.label === "lane-b")?.icon, undefined);
  assert.equal(b.description, "2 waiting · 2 cannot be read", "the unreadable ones are not counted as waiting; the problem follows the count");
  assert.equal("badge" in b, false);
  const one = build([down("lane-a", "app-a", "x"), row("lane-b", ago(1))]);
  assert.equal(one.description, "1 waiting · 1 cannot be read");
  // only unreadable rows: no total, but not an empty view either (no data is not nothing open), and the lane says so
  const none = build([down("lane-a", "app-a", "x")]);
  assert.equal(none.description, "1 cannot be read");
  assert.equal(none.nodes[0]?.description, "can't be read");
});

test("a lane with a commit waiting and a repository that cannot be read says both (the number is still only the commits)", () => {
  const b = build([row("lane-x", ago(4)), down("lane-x", "other", "x")]);
  assert.equal(b.nodes[0]?.description, "1 waiting · can't be read");
  assert.equal(b.nodes[0]?.tooltip?.split("\n")[0], "1 waiting · oldest 4 d");
  assert.equal(b.nodes[0]?.icon, "warning");
  assert.equal(shownN(b), 1);
});

test("with all: true the reviewed commits are counted unless the view's own options mute them: the tree follows the rows block, whatever the package maps", () => {
  const rows = [row("lane-x", ago(5)), reviewed("lane-x", ago(9)), reviewed("lane-y", ago(2))];
  // d19.waiting: muted "reason", no notCounted, reviewed rows not muted: the answer line counts the reviewed rows shown, so the tree does
  const asView = build(rows);
  assert.equal(shownN(asView), 3);
  assert.equal(asView.nodes.find((n) => n.label === "lane-x")?.description, "2 waiting");
  assert.equal(asView.nodes.find((n) => n.label === "lane-x")?.tooltip, "2 waiting · oldest 9 d");
  assert.equal(asView.description, "3 waiting");
  // a package that mutes the reviewed ones (a column `done`) or leaves them out of the count (notCounted): the tree counts one
  const withDone = rows.map((r) => ({ ...r, done: r["reviewed"] === "yes" ? "reviewed" : "" }));
  for (const opts of [{ muted: "done" }, { notCounted: "done" }]) {
    const b = build(withDone, tree(), opts);
    assert.equal(shownN(b), 1, JSON.stringify(opts));
    assert.equal(b.nodes.find((n) => n.label === "lane-x")?.description, "1 waiting");
    assert.equal(b.nodes.find((n) => n.label === "lane-x")?.tooltip, "1 waiting · oldest 5 d", "oldest is the oldest counted row");
    assert.equal(b.nodes.find((n) => n.label === "lane-y")?.description, undefined);
  }
});

test("a tree without the option is unchanged: the child count is the lane's description and the view's description is the declared count", () => {
  const plain = buildTree(0, placed(treeDeclOf({ label: "title", parent: "lane", badge: { count: "rows" } }) as never), { ok: true, rows: [row("lane-x", ago(1)), down("lane-x", "app", "x")] }, { me: "me", now: () => NOW });
  assert.equal(plain.nodes[0]?.description, "2");
  assert.equal(plain.description, "2", "the count alone without a where, never 'rows'");
  assert.equal("badge" in plain, false);
});

// ---- the rows counted are the view's: the answer line "{n} commits waiting" of the rows block of the same use, with the same `muted` / `notCounted` options
const media = (p: string): Promise<{ mount: (el: unknown, ctx: unknown) => void }> => import(pathToFileURL(join(process.cwd(), "media", "workbench", p)).href) as never;
const esc = (s: string) => String(s).replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" })[c] as string);
const COLS = ["lane", "title", "since", "status", "reason", "reviewed", "done", "flag"];
async function answerLineN(rows: R[], opts: CountOptions): Promise<number> {
  const m = await media("viewers/rows/rows.js");
  const bindings = rows.map((r) => Object.fromEntries(COLS.map((c) => [c, { value: r[c] ?? "" }])));
  const el = { innerHTML: "", clientWidth: 0, querySelectorAll: () => [], querySelector: () => null };
  m.mount(el, { use: { options: { columns: ["title"], answerLine: "{n} commits waiting", ...opts }, acts: [] }, kit: { esc }, request: async () => ({ head: { vars: COLS }, results: { bindings } }), intent: async () => ({}), setState: () => undefined });
  await new Promise((r) => setTimeout(r, 15));
  const n = /data-answer-line>(\d+) commits? waiting/.exec(el.innerHTML)?.[1];
  return n === undefined ? 0 : Number(n);
}
const withCols = (r: R): R => ({ ...r, done: r["reviewed"] === "yes" ? "reviewed" : "", flag: r["lane"] === "lane-z" ? "late" : "" });

test("the number the tree counts equals the view's answer line {n} over the same rows, for every mapping of muted / notCounted (the unreadable row muted by its reason, as d19.waiting maps it)", async () => {
  const sets: R[][] = [
    [row("lane-x", ago(6)), row("lane-x", ago(2)), row("lane-y", ago(1))],
    [row("lane-x", ago(6)), reviewed("lane-x", ago(9)), down("lane-y", "app", "x"), row("lane-z", ago(1)), reviewed("lane-z", ago(2))],
    [reviewed("lane-x", ago(3)), reviewed("lane-y", ago(1))],
    [down("lane-a", "app", "x")],
    [],
  ].map((rs) => rs.map(withCols));
  const mappings: CountOptions[] = [{ muted: "reason" }, { muted: "reason", notCounted: "done" }, { muted: "done", notCounted: "reason" }, { muted: "flag", notCounted: "reason" }, { notCounted: "flag", muted: "reason" }, { muted: "reason", notCounted: "nothing-there" }];
  for (const opts of mappings) {
    for (const rows of sets) {
      const viewN = await answerLineN(rows, opts);
      assert.equal(shownN(build(rows, tree(), opts)) ?? 0, viewN, `${JSON.stringify(opts)} over ${JSON.stringify(rows.map((r) => [r["lane"], r["reviewed"], r["status"], r["flag"]]))}`);
      assert.equal(rows.filter((r) => r["status"] !== "unavailable" && isCounted(r, opts)).length, viewN);
    }
  }
});

test("the shared rule: a value in muted or in notCounted keeps a row out of the count; options that are not column names are ignored", () => {
  assert.equal(isCounted({ a: "x" }, {}), true);
  assert.equal(isCounted({ a: "x" }, { muted: "a" }), false);
  assert.equal(isCounted({ a: "" }, { muted: "a" }), true);
  assert.equal(isCounted({ a: "x", b: "" }, { muted: "b", notCounted: "a" }), false);
  assert.deepEqual(countOptionsOf({ muted: "reason", notCounted: 3, answerLine: "x" }), { muted: "reason" });
  assert.deepEqual(countOptionsOf({ muted: { column: "x" } }), {});
  assert.deepEqual(countOptionsOf(undefined), {});
});

test("an unreadable repository that a package leaves counted is still never a commit in the tree: it is the warning on its lane (told apart by its status)", () => {
  const b = build([row("lane-x", ago(1)), down("lane-y", "app", "x")], tree(), {});
  assert.equal(shownN(b), 1);
  assert.equal(b.nodes.find((n) => n.label === "lane-y")?.description, "can't be read");
  assert.equal(b.nodes.find((n) => n.label === "lane-y")?.icon, "warning");
});

// ---- the plan mirror (vendored kton-web ktonpkg-mirror, 137dcb0) admits the option: a closed set [waiting], refuses any other value, passes it on
import { BUILTIN, loadBuiltin } from "../src/packages/vendored.js";
import { planComposition, type Subject } from "../src/composition/slots.js";
import type { MirrorPackage } from "../src/packages/model.js";

async function planWith(count: unknown): Promise<{ tree?: Record<string, unknown>; error?: string }> {
  const decl = { composition: "c1", kind: "view", subject: { kind: "scope" }, params: [], options: { place: "sidebar", tree: { label: "title", parent: "lane", ...(count !== undefined ? { count } : {}) } }, parts: [{ id: "p", heading: "Lanes", blocks: [{ id: "t", use: { package: BUILTIN, block: "rows" }, query: "q", empty: "show", options: { columns: ["title"] } }] }] };
  const p1: MirrorPackage = { name: "p1", id: "p1", revision: "1", blocks: {}, compositions: { c1: { decl, hash: "h", text: JSON.stringify(decl) } }, queries: { q: { path: "queries/q.rq", hash: "h", text: "SELECT * WHERE {}" } }, content: {}, controls: {}, templates: {}, viewers: {}, leaves: {} } as never;
  const subject: Subject = { kind: "scope", iri: "urn:kton:x", id: "x" };
  try {
    const plan = await planComposition({ package: "p1", composition: "c1" }, { [BUILTIN]: loadBuiltin(join(process.cwd(), "media", "workbench")), p1 } as never, subject, {}, "qa", async () => ({}));
    return { tree: (plan.root as { options?: { tree?: Record<string, unknown> } }).options?.tree as Record<string, unknown> };
  } catch (e) {
    return { error: (e as Error).message };
  }
}

test("the plan mirror: tree.count is the closed set [waiting]: it is passed on, an empty one is dropped, any other value is refused", async () => {
  assert.equal((await planWith("waiting")).tree?.["count"], "waiting", JSON.stringify(await planWith("waiting")));
  assert.equal("count" in ((await planWith("")).tree ?? {}), false);
  assert.equal("count" in ((await planWith(undefined)).tree ?? {}), false);
  assert.match((await planWith("all")).error ?? "", /tree count "all" is not one of waiting/);
  assert.match((await planWith({ word: "waiting" })).error ?? "", /not one of waiting/);
});

test("L2: the lanes are ordered by their oldest counted commit, oldest first; a lane with nothing waiting after them; a lane that cannot be read last", () => {
  const b = build([row("lane-new", ago(1)), down("lane-down", "app-d", "x"), row("lane-old", ago(9)), row("lane-mid", ago(4)), { ...reviewed("lane-none", ago(3)), done: "r" }], tree(), { muted: "done" });
  assert.deepEqual(b.nodes.map((n) => n.label), ["lane-old", "lane-mid", "lane-new", "lane-none", "lane-down"]);
});

test("L3: a commit row says its age (D26) before its other columns: '6 d · u'; a tree without the option shows no age", () => {
  const b = build([row("lane-x", ago(6)), row("lane-x", ago(0.0001))]);
  const kids = b.nodes[0]?.children ?? [];
  assert.deepEqual(kids.map((k) => k.description), ["6 d · u", "now · u"]);
  const plain = buildTree(0, placed(treeDeclOf({ label: "title", parent: "lane", description: ["author"] }) as never), { ok: true, rows: [row("lane-x", ago(6))] }, { me: "me", now: () => NOW });
  assert.equal(plain.nodes[0]?.children?.[0]?.description, "u");
  assert.equal(plain.nodes[0]?.collapsed, undefined, "folded only with count");
});

test("L4: a lane whose only rows are repositories that cannot be read is a leaf (no children, so no arrow); a lane with commits waiting and an unreadable repository keeps its children", () => {
  const b = build([down("lane-a", "app-a", "x"), row("lane-b", ago(3)), down("lane-b", "app-b2", "y"), { ...reviewed("lane-c", ago(2)), done: "r" }], tree(), { muted: "done" });
  const lane = (n: string) => b.nodes.find((x) => x.label === n);
  assert.equal(lane("lane-a")?.children, undefined, "nothing to show below it: a leaf");
  assert.equal(lane("lane-a")?.description, "can't be read");
  assert.equal(lane("lane-a")?.icon, "warning");
  assert.equal(lane("lane-a")?.tooltip, "app-a: x", "the reason is in its tooltip");
  assert.equal(lane("lane-b")?.children?.length, 2, "the commit and the unreadable repository stay below a lane that also has commits waiting");
  assert.equal(lane("lane-b")?.collapsed, true);
  assert.equal(lane("lane-c")?.children?.length, 1, "a lane with only a muted (reviewed) commit still has its row");
  // the unreadable row of a leaf lane is not a row of the tree: nothing can be asked of it
  assert.ok(![...b.rows.values()].some((r) => r["lane"] === "lane-a"));
});

test("the reviews-waiting view's description: the commits waiting, then how many repositories cannot be read only when any; no lane count; nothing waiting over unreadable repositories says only those; none at a real 0", () => {
  assert.equal(reviewsDescription({ waiting: 3, unreadable: 0 }), "3 waiting");
  assert.equal(reviewsDescription({ waiting: 3, unreadable: 2 }), "3 waiting · 2 cannot be read");
  assert.equal(reviewsDescription({ waiting: 1, unreadable: 1 }), "1 waiting · 1 cannot be read");
  assert.equal(reviewsDescription({ waiting: 0, unreadable: 0 }), undefined, "a real 0, every repository readable: no description");
  assert.equal(reviewsDescription({ waiting: 0, unreadable: 2 }), "2 cannot be read", "not a real 0: the view must not look empty");
  assert.equal(reviewsDescription({ waiting: 0, unreadable: 1 }), "1 cannot be read");
  assert.equal(build([down("lane-z", "app-z", "x"), down("lane-w", "app-w", "y")]).description, "2 cannot be read");
  // built: three commits in lane-x and lane-y and two unreadable repositories; no lane count in the description
  const b = build([row("lane-x", ago(6)), row("lane-x", ago(2)), row("lane-y", ago(1)), down("lane-z", "app-z", "x"), down("lane-w", "app-w", "y")]);
  assert.equal(b.description, "3 waiting · 2 cannot be read");
  assert.ok(!/lane/.test(b.description ?? ""));
  assert.ok(b.nodes.filter((n) => n.icon === "warning").length === 2, "the lane nodes keep their warning icons");
  assert.equal(build([row("lane-x", ago(6)), row("lane-y", ago(1))]).description, "2 waiting", "no problem part when every repository can be read");
});
