// What a window keeps from its last start (the doctor report, the template list), keyed by the cockpit's version and registries.
import { test } from "node:test";
import assert from "node:assert/strict";
import { CachedRead, readStartupKey, startupKey } from "../src/startup-cache.js";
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
  assert.equal(await readStartupKey(t), startupKey("cockpit v1", []), "a cockpit that cannot list its registries keys on its version alone");
});
