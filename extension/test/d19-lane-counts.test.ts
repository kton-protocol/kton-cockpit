// D19 (a): a per-lane count on the reviews-waiting side-bar entry (tree option count: "waiting"): the lane nodes say "2 waiting · oldest 6 d", the view says the total, the
// badge counts the commits waiting only; the rows counted are the ones the view's own answer line counts. See D19A-PLAN.md.
import { test } from "node:test";
import assert from "node:assert/strict";
import { join } from "node:path";
import { pathToFileURL } from "node:url";
import { buildTree, treeDeclOf, type PlacedTree } from "../src/side-bar.js";
import { isWaiting, reviewsWaitingRows, whyInWords } from "../src/reviews-waiting.js";

const NOW = Date.parse("2026-12-10T12:00:00Z");
const ago = (days: number) => new Date(NOW - days * 86_400_000).toISOString();
type R = Record<string, string>;
const row = (lane: string, since: string, o: R = {}): R => ({ lane, repo: `${lane}-app`, branch: "main", commit: `${lane}${since}`, title: `a commit of ${lane}`, author: "u", since, review: "not reviewed", reviewed: "no", status: "", reason: "", reviewMuted: "yes", where: "", ...o });
const reviewed = (lane: string, since: string) => row(lane, since, { review: "reviewed by r", reviewed: "yes", reviewMuted: "" });
const down = (lane: string, repo: string, why: string) => ({ lane, repo: "", branch: "", where: repo, commit: "", title: `${repo} · can't be read`, author: "", since: "", review: "", reviewed: "no", status: "unavailable", reason: whyInWords(why), reviewMuted: "" });
const tree = (o: Record<string, unknown> = {}) => treeDeclOf({ label: "title", description: ["author"], parent: "lane", count: "waiting", ...o }) as NonNullable<ReturnType<typeof treeDeclOf>>;
const placed = (t = tree()): PlacedTree => ({ key: "p/waiting", package: "p", composition: "waiting", title: "Waiting for review", tree: t, source: { package: "p", id: "waiting", format: "rows", columns: [] }, acts: [] });
const build = (rows: R[], t = tree()) => buildTree(0, placed(t), { ok: true, rows }, { me: "me", now: () => NOW });

test("the option is a literal: count: \"waiting\" is read, anything else is not", () => {
  assert.equal(treeDeclOf({ label: "t", count: "waiting" })?.count, "waiting");
  assert.equal(treeDeclOf({ label: "t", count: "all" })?.count, undefined);
  assert.equal(treeDeclOf({ label: "t", count: { word: "waiting" } })?.count, undefined, "an object is no form of it");
  assert.equal(treeDeclOf({ label: "t" })?.count, undefined);
});

test("a lane node says '2 waiting · oldest 6 d'; the view says the total; the badge and its tooltip count the commits waiting in how many lanes", () => {
  const b = build([row("lane-x", ago(6)), row("lane-x", ago(2)), row("lane-y", ago(1))]);
  assert.deepEqual(b.nodes.map((n) => [n.label, n.description]), [["lane-x", "2 waiting · oldest 6 d"], ["lane-y", "1 waiting · oldest 1 d"]]);
  assert.equal(b.description, "3 waiting");
  assert.deepEqual(b.badge, { value: 3, tooltip: "3 commits waiting for review in 2 lanes" });
  const one = build([row("lane-x", ago(0.01))]);
  assert.equal(one.description, "1 waiting");
  assert.deepEqual(one.badge, { value: 1, tooltip: "1 commit waiting for review in 1 lane" });
});

test("nothing waiting: no view description, no badge, no '0' on a lane node, 'nothing waiting' on hover", () => {
  const b = build([reviewed("lane-x", ago(3))]);
  assert.equal(b.description, undefined);
  assert.equal(b.badge, undefined);
  assert.equal(b.nodes[0]?.description, undefined, "no number at 0");
  assert.equal(b.nodes[0]?.tooltip, "nothing waiting");
  assert.equal(build([]).badge, undefined);
});

test("an unreadable repository: the lane says \"can't be read\" with the warning icon and the reason in its tooltip, never a number, last among the lanes; the badge tooltip adds it, nothing is counted for it", () => {
  const b = build([down("lane-a", "app-a", "main is no branch of app-a"), row("lane-b", ago(3)), down("lane-c", "app-c", "app-c has no remote origin"), row("lane-d", ago(1))]);
  assert.deepEqual(b.nodes.map((n) => n.label), ["lane-b", "lane-d", "lane-a", "lane-c"], "the readable lanes first, the others last, each group in the source's order");
  const a = b.nodes.find((n) => n.label === "lane-a");
  assert.equal(a?.description, "can't be read");
  assert.equal(a?.icon, "warning");
  assert.equal(a?.tooltip, "app-a: no branch main in app-a");
  assert.equal(b.nodes.find((n) => n.label === "lane-b")?.icon, undefined);
  assert.equal(b.description, "2 waiting", "the unreadable ones add nothing");
  assert.deepEqual(b.badge, { value: 2, tooltip: "2 commits waiting for review in 2 lanes · 2 repositories can't be read" });
  const one = build([down("lane-a", "app-a", "x"), row("lane-b", ago(1))]);
  assert.match(one.badge?.tooltip ?? "", / · 1 repository can't be read$/);
  // only unreadable rows: no total, no badge, but the lane says so
  const none = build([down("lane-a", "app-a", "x")]);
  assert.equal(none.badge, undefined);
  assert.equal(none.description, undefined);
  assert.equal(none.nodes[0]?.description, "can't be read");
});

test("a lane with a commit waiting and a repository that cannot be read says both (the number is still only the commits)", () => {
  const b = build([row("lane-x", ago(4)), down("lane-x", "other", "x")]);
  assert.equal(b.nodes[0]?.description, "1 waiting · oldest 4 d · can't be read");
  assert.equal(b.nodes[0]?.icon, "warning");
  assert.equal(b.badge?.value, 1);
});

test("with all: true the reviewed commits are rows but never counted, in a lane, the view or the badge", () => {
  const b = build([row("lane-x", ago(5)), reviewed("lane-x", ago(9)), reviewed("lane-y", ago(2))]);
  assert.equal(b.nodes.find((n) => n.label === "lane-x")?.description, "1 waiting · oldest 5 d", "oldest is the oldest waiting, not the oldest reviewed");
  assert.equal(b.nodes.find((n) => n.label === "lane-y")?.description, undefined);
  assert.equal(b.badge?.value, 1);
  assert.equal(b.description, "1 waiting");
});

test("a tree without the option is unchanged: the child count is the lane's description and the badge is the declared one", () => {
  const plain = buildTree(0, placed(treeDeclOf({ label: "title", parent: "lane", badge: { count: "rows" } }) as never), { ok: true, rows: [row("lane-x", ago(1)), down("lane-x", "app", "x")] }, { me: "me", now: () => NOW });
  assert.equal(plain.nodes[0]?.description, "2");
  assert.equal(plain.description, undefined);
  assert.equal(plain.badge?.value, 2);
});

// ---- the rows counted are the view's: the answer line "{n} commits waiting" of a rows block that mutes the reviewed rows and leaves the unreadable one uncounted
const media = (p: string): Promise<{ mount: (el: unknown, ctx: unknown) => void }> => import(pathToFileURL(join(process.cwd(), "media", "workbench", p)).href) as never;
const esc = (s: string) => String(s).replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" })[c] as string);
async function answerLineN(rows: R[]): Promise<number> {
  const m = await media("viewers/rows/rows.js");
  const cols = ["lane", "title", "since", "status", "done"];
  const bindings = rows.map((r) => Object.fromEntries(cols.map((c) => [c, { value: c === "done" ? (r["reviewed"] === "yes" ? "reviewed" : "") : (r[c] ?? "") }])));
  const el = { innerHTML: "", clientWidth: 0, querySelectorAll: () => [], querySelector: () => null };
  m.mount(el, { use: { options: { columns: ["title"], answerLine: "{n} commits waiting", muted: "done", notCounted: "status" }, acts: [] }, kit: { esc }, request: async () => ({ head: { vars: cols }, results: { bindings } }), intent: async () => ({}), setState: () => undefined });
  await new Promise((r) => setTimeout(r, 15));
  const n = /data-answer-line>(\d+) commits? waiting/.exec(el.innerHTML)?.[1];
  assert.ok(n !== undefined, el.innerHTML.slice(0, 300));
  return Number(n);
}

test("the number the tree counts equals the view's answer line {n} over the same rows (reviewed muted, unreadable not counted)", async () => {
  const sets: R[][] = [
    [row("lane-x", ago(6)), row("lane-x", ago(2)), row("lane-y", ago(1))],
    [row("lane-x", ago(6)), reviewed("lane-x", ago(9)), down("lane-y", "app", "x"), row("lane-z", ago(1)), reviewed("lane-z", ago(2))],
    [reviewed("lane-x", ago(3)), reviewed("lane-y", ago(1))],
  ];
  for (const rows of sets) {
    const viewN = rows.some(isWaiting) ? await answerLineN(rows) : 0;
    assert.equal(build(rows).badge?.value ?? 0, viewN, JSON.stringify(rows.map((r) => [r["lane"], r["reviewed"], r["status"]])));
    assert.equal(rows.filter(isWaiting).length, viewN);
  }
});

test("on the source's own rows: the unreadable repository row and the reviewed ones (all) are not waiting, a commit without a review is", async () => {
  const rows = await reviewsWaitingRows(
    { reviews: "q", repos: [{ lane: "lane-x", repo: "app", head: "main" }, { lane: "lane-y", repo: "gone", head: "main" }], all: true },
    {
      reviews: async () => ({ rows: [{ approvedCommit: { value: "https://example.org/c1" } }] }),
      reviewedState: async (repo) => (repo === "gone" ? { why: "gone has no remote origin" } : { commits: [{ sha: "1".repeat(40), subject: "one", author: "u", date: ago(2), parents: [] }, { sha: "2".repeat(40), subject: "two", author: "u", date: ago(3), parents: [] }] }) as never,
    },
  );
  assert.ok(rows.rows.some((r) => r["status"] === "unavailable") && rows.rows.length === 3);
  assert.equal(rows.rows.filter(isWaiting).length, rows.rows.filter((r) => r["status"] === "" && r["reviewed"] === "no").length);
});
