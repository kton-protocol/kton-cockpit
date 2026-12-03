// What a window keeps from its last start (the doctor report, the template list), keyed by the cockpit's version and registries.
import { test } from "node:test";
import assert from "node:assert/strict";
import { CachedRead, readStartupKey, settleDoctor, startupKey } from "../src/startup-cache.js";
import type { Transport } from "../src/transport/port.js";

const memory = () => {
  const m = new Map<string, unknown>();
  return { m, store: { get: (k: string) => m.get(k), set: (k: string, v: unknown) => void m.set(k, v) } };
};

test("startup cache: a kept value is used at once, whatever the key of this start will be", () => {
  const { m, store } = memory();
  m.set("s", { key: "v1\nr1", value: { ready: true } });
  assert.deepEqual(new CachedRead<{ ready: boolean }>(store, "s").get(), { ready: true });
  assert.equal(new CachedRead(store, "other").get(), undefined, "a slot of another read is empty");
  m.set("bad", "not an entry");
  assert.equal(new CachedRead(store, "bad").get(), undefined, "a value that is no entry is none");
});

test("startup cache: a refresh with the same key keeps the entry, says unchanged when the read agrees, and replaces the value when it differs", async () => {
  const { m, store } = memory();
  const c = new CachedRead<string[]>(store, "s");
  const first = await c.refresh("k", async () => ["a"]);
  assert.deepEqual(first, { value: ["a"], changed: true }, "nothing was kept before");
  assert.deepEqual(await c.refresh("k", async () => ["a"]), { value: ["a"], changed: false });
  assert.deepEqual(await c.refresh("k", async () => ["a", "b"]), { value: ["a", "b"], changed: true }, "the refresh replaced the value");
  assert.deepEqual(c.get(), ["a", "b"]);
  assert.deepEqual(m.get("s"), { key: "k", value: ["a", "b"] });
});

test("startup cache: a changed key drops the kept value, so a read that fails leaves none of the old cockpit's", async () => {
  const { store } = memory();
  const c = new CachedRead<string>(store, "s");
  await c.refresh("v1", async () => "old");
  await assert.rejects(c.refresh("v2", async () => { throw new Error("down"); }), /down/);
  assert.equal(c.get(), undefined, "dropped");
  await c.refresh("v1", async () => "old");
  await assert.rejects(c.refresh("v1", async () => { throw new Error("down"); }), /down/);
  assert.equal(c.get(), "old", "the same key keeps what it had when a read fails");
  assert.deepEqual(await c.refresh("v3", async () => "new"), { value: "new", changed: true });
  assert.equal(c.get(), "new");
});

test("startup cache: the key is the version text and the set of registries, in any order", async () => {
  assert.equal(startupKey(" cockpit v1\n", ["b", "a", "a"]), startupKey("cockpit v1", ["a", "b"]));
  assert.notEqual(startupKey("cockpit v1", ["a"]), startupKey("cockpit v2", ["a"]));
  assert.notEqual(startupKey("cockpit v1", ["a"]), startupKey("cockpit v1", ["a", "b"]));
  const t = {
    version: async () => ({ ok: true, value: { text: "cockpit v1" } }),
    indexRegistries: async () => { throw new Error("unknown command"); },
  } as unknown as Transport;
  assert.equal(await readStartupKey(t, "/repo"), startupKey("cockpit v1", []), "a cockpit that cannot list its registries keys on its version alone");
});

test("the key counts only the registries this window's repository reads: other repositories, eviction and an empty cold listing of the shared index do not move it", async () => {
  const listing = (regs: { id: string; readBy?: string[] }[]) => ({
    version: async () => ({ ok: true, value: { text: "cockpit v1" } }),
    indexRegistries: async () => ({ ok: true, value: { kind: "registries", answering: true, registries: regs.map((r) => ({ id: r.id, records: 1, ...(r.readBy ? { readBy: r.readBy } : {}) })), roots: [] } }),
  }) as unknown as import("../src/transport/port.js").Transport;
  const mine = await readStartupKey(listing([{ id: "own", readBy: ["/repo/"] }, { id: "other", readBy: ["/elsewhere"] }]), "/repo");
  assert.equal(mine, startupKey("cockpit v1", ["own"]), "only the registries read for /repo (a trailing slash is the same root)");
  assert.equal(await readStartupKey(listing([{ id: "own", readBy: ["/repo"] }, { id: "other", readBy: ["/elsewhere"] }, { id: "third", readBy: ["/x"] }]), "/repo"), mine, "another repository's registry does not move the key");
  assert.equal(await readStartupKey(listing([{ id: "own" }]), "/repo"), startupKey("cockpit v1", []), "an older cockpit without readBy: the version alone");
});

test("clear drops the kept value", () => {
  const m = new Map<string, unknown>([["s", { key: "k", value: 1 }]]);
  const c = new CachedRead<number>({ get: (k) => m.get(k), set: (k, v) => void m.set(k, v) }, "s");
  assert.equal(c.get(), 1);
  c.clear();
  assert.equal(c.get(), undefined);
});

/** One start's doctor settling against a kept report (or none), with the outcome of the fresh read. */
async function settle(o: { kept?: string; fresh: () => Promise<string>; keysNow?: string; current?: boolean }): Promise<{ rebuilt: number; kept: string | undefined; logs: string[] }> {
  const m = new Map<string, unknown>(o.kept !== undefined ? [["d", { key: "k", value: o.kept }]] : []);
  const kept = new CachedRead<string>({ get: (k) => m.get(k), set: (k, v) => void m.set(k, v) }, "d");
  let rebuilt = 0;
  const logs: string[] = [];
  await settleDoctor<string, string>({
    kept, usedKept: o.kept !== undefined, key: async () => "k", read: o.fresh,
    keysNow: o.keysNow ?? `ids from ${o.kept ?? "none"}`, keysOf: async (r) => `ids from ${r}`, same: (a, b) => a === b,
    current: () => o.current ?? true, rebuild: () => void rebuilt++, log: (l) => void logs.push(l),
  });
  return { rebuilt, kept: kept.get(), logs };
}

test("doctor at start: a fresh report that settles the keys as the kept one did changes nothing; one that settles them differently builds the window again", async () => {
  assert.deepEqual(await settle({ kept: "A", fresh: async () => "A" }), { rebuilt: 0, kept: "A", logs: [] });
  assert.equal((await settle({ kept: "A", fresh: async () => "B", keysNow: "ids from B" })).rebuilt, 0, "a changed report with the same key ids: no rebuild");
  const r = await settle({ kept: "A", fresh: async () => "B" });
  assert.equal(r.rebuilt, 1);
  assert.equal(r.kept, "B");
  assert.equal((await settle({ kept: "A", fresh: async () => "B", current: false })).rebuilt, 0, "a window built again meanwhile does nothing");
});

test("doctor at start: a failed fresh read drops another start's report and builds again without it; without a kept report it builds nothing (no loop)", async () => {
  const fail = async (): Promise<string> => { throw new Error("doctor down"); };
  const r = await settle({ kept: "A", fresh: fail });
  assert.equal(r.rebuilt, 1, "built again without the kept report");
  assert.equal(r.kept, undefined, "the kept report is dropped");
  assert.match(r.logs[0] ?? "", /could not be read at start: doctor down/);
  assert.equal((await settle({ fresh: fail })).rebuilt, 0, "the second start, now without a kept report, fails without a rebuild");
  assert.equal((await settle({ kept: "A", fresh: fail, current: false })).rebuilt, 0, "a superseded window does nothing");
});
