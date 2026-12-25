// The start's times in the output channel: what each command waited and took, and one line at the end.
import { test } from "node:test";
import assert from "node:assert/strict";
import { AskGate, gated } from "../src/transport/gate.js";
import { commandName, MAX_LINES, StartLog, type Timed } from "../src/transport/start-log.js";
import type { Transport } from "../src/transport/port.js";

const timed = (what: string, asked: number, started: number, ended: number, o: Partial<Timed> = {}): Timed => ({ what, asked, started, ended, background: false, failed: false, ...o });

test("start log: a line per command with its wait and its time, the steps, one sum at the end, and nothing after it", () => {
  let now = 1000;
  const lines: string[] = [];
  const l = new StartLog((x) => lines.push(x), () => now);
  l.note(timed("uiList", 1500, 1500, 1900));
  l.note(timed("ask proposals", 1900, 3100, 8100, { failed: true }));
  l.note(timed("uiCatMany abc", 2000, 2049, 2100, { background: true }));
  now = 9000;
  l.step("the inbox is shown");
  now = 10_000;
  l.end();
  l.end();
  l.step("late");
  l.note(timed("late", 1, 2, 3));
  assert.deepEqual(lines, [
    "start +0.5 s: uiList took 0.4 s",
    "start +2.1 s: ask proposals took 5.0 s, after 1.2 s in the queue, failed",
    "start +1.0 s: uiCatMany abc took 0.1 s (background)",
    "start +8.0 s: the inbox is shown",
    "start: done after 9.0 s, 3 commands; the slowest: ask proposals 5.0 s, uiList 0.4 s, uiCatMany abc 0.1 s",
  ]);
});

test("start log: a start with very many commands stops writing lines, and its sum counts all", () => {
  const lines: string[] = [];
  const l = new StartLog((x) => lines.push(x), () => 0);
  for (let i = 0; i < MAX_LINES + 5; i++) l.note(timed("ask q", 0, 0, 1));
  assert.equal(lines.length, MAX_LINES);
  l.end();
  assert.match(lines.at(-1) ?? "", new RegExp(`, ${MAX_LINES + 5} commands`));
});

test("start log: a command is named by its query or package, never by what is bound", () => {
  assert.equal(commandName("ask", [{ query: "sparql", name: "answers-since", bindTerms: { ME: { type: "literal", value: "secret" } } }]), "ask answers-since");
  assert.equal(commandName("ask", [{ query: "feed", text: "secret" }]), "ask");
  assert.equal(commandName("uiCatMany", [`sha256:${"ab".repeat(32)}`, ["x"]]), "uiCatMany abababababab");
  assert.equal(commandName("say", [{ text: "secret" }]), "say");
});

test("gate: each read and write is told with its wait, its time, its lane and whether it failed", async () => {
  let now = 0;
  const g = new AskGate(2, () => now);
  const seen: Timed[] = [];
  g.onTimed = (t) => void seen.push(t);
  let go!: () => void;
  const held = new Promise<void>((r) => (go = r));
  const t = gated({
    uiList: async () => { await held; now = 700; return { ok: true, value: {} }; },
    ask: async () => { now = 900; throw new Error("no such query"); },
    uiCatMany: async () => { now = 950; return new Map(); },
    federationPull: async () => { now = 2000; return { ok: true, value: {} }; },
  } as unknown as Transport, g) as unknown as Record<string, (...a: unknown[]) => Promise<unknown>>;
  const all = [t["uiList"]?.(), t["ask"]?.({ query: "sparql", name: "open" }).catch(() => undefined)];
  now = 200;
  go();
  await Promise.all(all);
  await t["uiCatMany"]?.("sha256:12", []);
  await t["federationPull"]?.();
  assert.deepEqual(seen, [
    timed("uiList", 0, 0, 700),
    timed("ask open", 0, 700, 900, { failed: true }),
    timed("uiCatMany 12", 900, 900, 950, { background: true }),
    timed("federationPull", 950, 950, 2000),
  ]);
});
