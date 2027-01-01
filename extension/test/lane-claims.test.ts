// Every question about lanes from one reading of the current lane claims, by the rules of the lane package's lane and routes queries.
import { test } from "node:test";
import assert from "node:assert/strict";
import { LANE_CLAIMS_TTL_MS, LaneClaims } from "../src/sessions/lane-claims.js";

const CLAIMS = [
  { lane: "urn:kton:lane:core-1", session: "core-1", key: "AB12", areas: "qa,\treview ", state: "open" },
  { lane: "urn:kton:lane:ui-1", session: "ui-1", key: "cd34", areas: "review-ui", state: "open" },
  { lane: "urn:kton:lane:old-1", session: "old-1", key: "ef56", areas: "qa", state: "closed" },
];
const names = (rows: ReadonlyArray<Readonly<Record<string, string>>>) => rows.map((r) => r["session"]);

test("lane claims: an area routes to the open claims that list it as a whole name, a key to every claim naming it (a closed one too), all from one ask", async () => {
  let asks = 0;
  const c = new LaneClaims({ lanes: async () => (asks++, CLAIMS), now: () => 0 });
  const got = await Promise.all([c.ofArea("review"), c.ofArea(" qa"), c.ofArea("rev"), c.ofArea("review-ui"), c.ofKey("ab12"), c.ofKey("EF56"), c.ofKey("ab")]);
  assert.deepEqual(got.map(names), [["core-1"], ["core-1"], [], ["ui-1"], ["core-1"], ["old-1"], []]);
  assert.equal(asks, 1);
});

test("lane claims: a reading answers for a while from its answer on, then it is read again; a failed one answers only those who waited for it", async () => {
  let t = 0;
  let asks = 0;
  let answer: (rows: typeof CLAIMS) => void = () => undefined;
  let fail: (e: Error) => void = () => undefined;
  const c = new LaneClaims({ lanes: () => (asks++, new Promise((r, x) => ([answer, fail] = [r, x]))), now: () => t });
  const first = c.ofArea("qa");
  t = 5000;
  answer(CLAIMS);
  assert.deepEqual(names(await first), ["core-1"]);
  t = 5000 + LANE_CLAIMS_TTL_MS - 1;
  await c.ofArea("qa");
  assert.equal(asks, 1, "the age counts from the answer, not from the ask");
  t++;
  const both = [c.ofArea("qa"), c.ofKey("ab12")];
  assert.equal(asks, 2);
  fail(new Error("no answer"));
  for (const p of both) await assert.rejects(p, /no answer/);
  void c.ofArea("qa");
  assert.equal(asks, 3, "asked again at once after a failure");
});

test("lane claims: a reading that takes longer than its time to live is still shared by those who ask meanwhile", () => {
  let t = 0;
  let asks = 0;
  const c = new LaneClaims({ lanes: () => (asks++, new Promise(() => undefined)), now: () => t });
  void c.ofArea("qa");
  t = LANE_CLAIMS_TTL_MS + 1;
  void c.ofKey("ab12");
  assert.equal(asks, 1);
});
