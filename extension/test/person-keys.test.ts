// The keys of this window's person (member@1 revision 2's keys query): read bound to the person key id, again after the TTL;
// without the query or after a failed read, none (the window falls back to its person key, agent key and the setting),
// logged once.
import { test } from "node:test";
import assert from "node:assert/strict";
import { PersonKeys, PERSON_KEYS_TTL_MS, keyIdsOf } from "../src/ui/person-keys.js";

const P = "1111222233334444";
const L = "eeee111122223333";
const settle = async () => {
  for (let i = 0; i < 5; i++) await new Promise((r) => setImmediate(r));
};

function setup(o: { available?: boolean | undefined; fail?: () => boolean } = {}) {
  const s = { now: 0, asked: [] as string[], logs: [] as string[], changed: 0, available: "available" in o ? o.available : true };
  const k = new PersonKeys({
    available: () => s.available,
    keys: async (person) => {
      s.asked.push(person);
      if (o.fail?.()) throw new Error("refused");
      return [{ keyid: person, via: "self" }, { key: `https://kton.dev/agent/${L}`, via: "link" }];
    },
    changed: () => void s.changed++,
    log: (l) => void s.logs.push(l),
    now: () => s.now,
  });
  return { k, s };
}

test("keyIdsOf: the keyid column, else the key's agent IRI; lower case, each once; anything else is left out", () => {
  assert.deepEqual(keyIdsOf([{ keyid: P.toUpperCase() }, { key: `https://kton.dev/agent/${L}` }, { keyid: P }, { keyid: "nope" }, {}]), [P, L].sort());
});

test("PersonKeys: asked once per TTL, bound to the person key id; the answer's ids count only for that person", async () => {
  const { k, s } = setup();
  k.want(P.toUpperCase());
  k.want(P);
  await settle();
  assert.deepEqual(s.asked, [P]);
  assert.deepEqual(k.ids(P), [P, L].sort());
  assert.deepEqual(k.ids("aaaabbbbccccdddd"), []);
  assert.equal(s.changed, 1);
  k.want(P);
  await settle();
  assert.equal(s.asked.length, 1, "known and fresh: not asked again");
  s.now += PERSON_KEYS_TTL_MS;
  k.want(P);
  await settle();
  assert.equal(s.asked.length, 2, "asked again after the TTL");
  assert.equal(s.changed, 1, "the same answer draws nothing again");
});

test("PersonKeys: packages not read yet: nothing asked, nothing logged; not offered: none, logged once", async () => {
  const { k, s } = setup({ available: undefined });
  k.want(P);
  assert.deepEqual([s.asked, s.logs], [[], []]);
  s.available = false;
  k.want(P);
  k.want(P);
  assert.equal(s.logs.length, 1);
  assert.match(s.logs[0] ?? "", /offers no keys query/);
  assert.deepEqual(k.ids(P), []);
  assert.deepEqual(s.asked, []);
});

test("PersonKeys: a failed read gives none and is logged once; a later good read counts again", async () => {
  let failing = true;
  const { k, s } = setup({ fail: () => failing });
  k.want(P);
  await settle();
  assert.deepEqual(k.ids(P), []);
  s.now += PERSON_KEYS_TTL_MS;
  k.want(P);
  await settle();
  assert.equal(s.logs.filter((l) => /could not be read/.test(l)).length, 1, "logged once");
  failing = false;
  s.now += PERSON_KEYS_TTL_MS;
  k.want(P);
  await settle();
  assert.deepEqual(k.ids(P), [P, L].sort());
  // a good answer, then a failure: back to none (never a stale key)
  failing = true;
  s.now += PERSON_KEYS_TTL_MS;
  k.want(P);
  await settle();
  assert.deepEqual(k.ids(P), []);
  assert.equal(s.logs.filter((l) => /could not be read/.test(l)).length, 2, "a new failure after a good read is logged again");
});
