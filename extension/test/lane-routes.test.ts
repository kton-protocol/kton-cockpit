// Which lane a message is for: its area through the lane package's routes query, never anything else; without that query no
// message is any lane's.
import { test } from "node:test";
import assert from "node:assert/strict";
import { LaneRoutes, laneMessages, laneOfRoute, ROUTES_TTL_MS } from "../src/sessions/lane-routes.js";

const tick = () => new Promise((r) => setImmediate(r));

function harness(o: { available?: boolean; answers?: Record<string, Array<Record<string, string>>>; fail?: string } = {}) {
  const asked: string[] = [];
  const logs: string[] = [];
  let changed = 0;
  let t = 0;
  let available = o.available ?? true;
  const r = new LaneRoutes({
    available: () => available,
    routes: async (area) => {
      asked.push(area);
      if (o.fail === area) throw new Error("no answer");
      return o.answers?.[area] ?? [];
    },
    changed: () => void changed++,
    log: (l) => void logs.push(l),
    now: () => t,
  });
  return { r, asked, logs, changed: () => changed, advance: (ms: number) => void (t += ms), setAvailable: (v: boolean) => void (available = v) };
}

const ROUTES = {
  qa: [{ lane: "urn:kton:lane:core-1", session: "core-1", key: "k1", areas: "qa, review" }],
  ops: [{ lane: "urn:kton:lane:ops-1", session: "ops-1", areas: "ops" }, { lane: "urn:kton:lane:ops-2", session: "ops-2", areas: "ops" }],
  bare: [{ lane: "urn:kton:lane:x", session: "" }],
};

test("lane routes: an area routes to the sessions the routes rows name (each asked once, bound AREA); unknown until answered", async () => {
  const h = harness({ answers: ROUTES });
  assert.equal(h.r.routedTo("qa"), undefined, "not asked yet");
  assert.equal(h.r.knows(["qa"]), false);
  h.r.want(["qa", "qa", "ops", "none", ""]);
  h.r.want(["qa"]);
  await tick();
  assert.deepEqual(h.asked, ["qa", "ops", "none"], "one ask per area; an empty area is none");
  assert.deepEqual(h.r.routedTo("qa"), ["core-1"]);
  assert.deepEqual(h.r.routedTo("ops"), ["ops-1", "ops-2"], "two rows (a clash): both");
  assert.deepEqual(h.r.routedTo("none"), [], "no row: a gap, no lane");
  assert.equal(h.r.knows(["qa", "ops", "none"]), true);
  assert.equal(h.changed(), 3);
  assert.ok(h.logs.some((l) => /area ops routes to 2 of them \(ops-1, ops-2\): a clash/.test(l)));
  assert.ok(h.logs.includes("lane routes: area qa -> core-1"));
  assert.equal(laneOfRoute(ROUTES.bare[0]!), "urn:kton:lane:x", "no session column value: the lane's IRI");
});

test("lane routes: asked again after the TTL, kept meanwhile; changed only when the answer changes; a failed ask keeps the last answer", async () => {
  const answers: Record<string, Array<Record<string, string>>> = { qa: [...ROUTES.qa] };
  const h = harness({ answers });
  h.r.want(["qa"]);
  await tick();
  h.advance(ROUTES_TTL_MS - 1);
  h.r.want(["qa"]);
  assert.equal(h.asked.length, 1);
  h.advance(1);
  h.r.want(["qa"]);
  await tick();
  assert.equal(h.asked.length, 2);
  assert.equal(h.changed(), 1, "same answer: no change");
  answers["qa"] = [{ session: "core-2" }];
  h.advance(ROUTES_TTL_MS);
  h.r.want(["qa"]);
  await tick();
  assert.deepEqual(h.r.routedTo("qa"), ["core-2"]);
  assert.equal(h.changed(), 2);
  const f = harness({ fail: "qa" });
  f.r.want(["qa"]);
  await tick();
  assert.deepEqual(f.r.routedTo("qa"), []);
  assert.ok(f.logs.some((l) => /area qa could not be read: no answer/.test(l)));
});

test("lane routes: without the lane package's routes query nothing is asked and no area is known (no N open, no toast)", async () => {
  const h = harness({ available: false, answers: ROUTES });
  h.r.want(["qa"]);
  await tick();
  assert.deepEqual(h.asked, []);
  assert.equal(h.r.routedTo("qa"), undefined);
  assert.equal(h.r.knows([]), false);
  assert.deepEqual([...laneMessages([{ msg: "1", area: "qa" }], (a) => h.r.routedTo(a))], []);
});

test("the open messages by lane: each message's area through its route; an area routing nowhere (or unknown) counts for no lane; to and lane columns are not read", () => {
  const routes: Record<string, string[]> = { qa: ["core-1"], ops: ["ops-1", "ops-2"], gap: [] };
  const m = laneMessages(
    [{ msg: "1", area: "qa" }, { msg: "2", area: " qa " }, { msg: "3", area: "ops" }, { msg: "4", area: "gap" }, { msg: "5", area: "unknown" }, { msg: "6", to: "core-1", lane: "core-1" }],
    (a) => routes[a],
  );
  assert.deepEqual([...m].map(([k, v]) => [k, v.map((r) => r["msg"])]), [["core-1", ["1", "2"]], ["ops-1", ["3"]], ["ops-2", ["3"]]]);
});
