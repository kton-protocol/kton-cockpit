// Transport step 3: the checkout's branch and the pulls of the federation sources (cockpit SPEC §9.8), as the status bar, the head and the table say them.
import { test } from "node:test";
import assert from "node:assert/strict";
import { ago, attention, cliOf, failedPulls, first, headFrom, isBranchMismatch, mismatchHead, readAtCell, TRANSPORT_TEXT } from "../src/transport-state.js";
import { TransportWatch } from "../src/transport-watch.js";
import { parseFederation } from "../src/transport/setup.js";
import { assertDoctorReport } from "../src/transport/schema.js";
import { parseSourcePullFailed } from "../src/events.js";
import type { StatusId } from "../src/ui/host.js";

const NOW = Date.parse("2026-12-08T14:00:00Z");
const src = (name: string, pull?: { at: string; ok: boolean; error?: string }, extra: Record<string, unknown> = {}) => ({ name, kind: "git", readAt: "0123456789abcdef0123456789abcdef01234567", records: 1, claims: 1, verifiedRecords: 1, verifiedClaims: 1, ...(pull ? { pull } : {}), ...extra });

test("the head line: branch, head and read age; detached; no head or local mode says nothing; a problem rides along", () => {
  assert.deepEqual(headFrom({ mode: "git", remote: "r", branch: "scenario", head: "1a2b3c4d5e6f", detached: false, branchFrom: "checkout" }, "2 min ago"), { text: "origin/scenario @ 1a2b3c4 · read 2 min ago" });
  assert.deepEqual(headFrom({ mode: "git", branch: "", head: "1a2b3c4d5e6f", detached: true }, "just now"), { text: "detached @ 1a2b3c4" });
  assert.equal(headFrom({ mode: "local", branch: "", detached: false }, ""), undefined, "local mode: no line");
  assert.equal(headFrom(undefined, ""), undefined, "an older cockpit");
  assert.deepEqual(headFrom({ mode: "git", branch: "x", head: "abcdef0123", detached: false, problem: "git: not a repository" }, ""), { text: "origin/x @ abcdef0", problem: "git: not a repository" });
});

test("the status item speaks only on attention: none, a branch mismatch (fields or the message as it is), one failed pull, two", () => {
  assert.equal(attention(undefined, [], NOW), undefined);
  const both = attention({ message: "cockpit: refusing to act — branch mismatch: x", written: "main", checkout: "other" }, [], NOW);
  assert.equal(both?.text, "⎇ other, not main · nothing works until they match");
  assert.equal(both?.tone, "error", "a branch mismatch is an error: the window cannot act at all");
  assert.match(both?.tooltip ?? "", /refusing to act — branch mismatch: x\nCLI: cockpit doctor --json/);
  const plain = attention({ message: "cockpit: refusing to act — branch mismatch: names main, other is checked out" }, [], NOW);
  assert.equal(plain?.text, "⎇ branch mismatch: cockpit: refusing to act — branch mismatch: names main, other is checked out", "never parsed into fields");
  assert.equal(plain?.tone, "error");
  const one = attention(undefined, [{ source: "peer", error: "ssh: timed out\nmore", at: "2026-12-08T13:58:00Z" }], NOW);
  assert.equal(one?.text, "⚠ pull from peer failed");
  assert.equal(one?.tone, "warning", "everything else stays a warning");
  assert.equal(attention({ message: "m: branch mismatch" }, [{ source: "a", error: "e", at: "2026-12-08T13:58:00Z" }], NOW)?.tone, "error", "a mismatch with a failed pull: the error colour");
  assert.equal(one?.tooltip, "peer: pull failed 2 min ago: ssh: timed out\nCLI: cockpit federation list --json");
  const two = attention(undefined, [{ source: "a", error: "e", at: "2026-12-08T13:58:00Z" }, { source: "b", error: "f", at: "2026-12-08T13:59:30Z" }], NOW);
  assert.equal(two?.text, "⚠ pull failed: 2 sources");
  assert.ok(isBranchMismatch("x branch mismatch y") && !isBranchMismatch("the cockpit is down"));
});

test("read at: the commit alone without a pull; '<sha7> · 12 min ago' with one; a failed pull in the warning with the first line of its error", () => {
  const full = "0123456789abcdef0123456789abcdef01234567";
  assert.deepEqual(readAtCell(src("a") as never, NOW), { readAt: full, readAtTip: "", readAtWarn: "", readAtWarnTip: "" }, "an older cockpit: today's cell");
  const ok = readAtCell(src("a", { at: "2026-12-08T13:48:00Z", ok: true }, { pull: { at: "2026-12-08T13:48:00Z", ok: true, by: "listen" } }) as never, NOW);
  assert.equal(ok.readAt, "0123456 · 12 min ago");
  assert.equal(ok.readAtTip, `${full} · pulled 2026-12-08T13:48:00Z (listen)`);
  assert.equal(ok.readAtWarn, "");
  const bad = readAtCell(src("a", { at: "2026-12-08T13:58:00Z", ok: false, error: "fatal: unable to access\nsecond line" }) as never, NOW);
  assert.equal(bad.readAt, full, "the commit is still there to copy");
  assert.equal(bad.readAtWarn, "pull failed 2 min ago: fatal: unable to access; showing what was read at 0123456");
  assert.equal(bad.readAtWarnTip, "fatal: unable to access\nsecond line", "the full error is the tooltip");
  assert.equal(ago("2026-12-08T13:59:40Z", NOW), "just now");
  assert.equal(first("\n\n  a b \nc"), "a b");
});

test("failed pulls: from the listing, from an event, the newer attempt wins, and a later good pull ends it", () => {
  const list = [src("a", { at: "2026-12-08T13:00:00Z", ok: false, error: "x" }), src("b", { at: "2026-12-08T13:00:00Z", ok: true }), src("c")] as never[];
  assert.deepEqual(failedPulls(list, new Map()).map((f) => f.source), ["a"]);
  const ev = new Map([["b", { source: "b", error: "now", at: "2026-12-08T13:30:00Z" }], ["a", { source: "a", error: "newer", at: "2026-12-08T13:30:00Z" }]]);
  assert.deepEqual(failedPulls(list, ev).map((f) => [f.source, f.error]), [["a", "newer"], ["b", "now"]]);
  const later = [src("b", { at: "2026-12-08T14:00:00Z", ok: true })] as never[];
  assert.deepEqual(failedPulls(later, new Map([["b", { source: "b", error: "old", at: "2026-12-08T13:30:00Z" }]])), []);
});

test("the status item: a refused mismatch shows and the next good answer clears it; an event shows a failed pull at once; the listing clears it", () => {
  const set: Array<[string, string, string | undefined]> = [];
  const logs: string[] = [];
  const w = new TransportWatch({ setStatus: (id: StatusId, text: string, _t?: string, c?: string, tone?: string) => void set.push([id, text, tone && c ? `${tone}:${c}` : undefined]), log: (l) => logs.push(l) }, "open", () => NOW);
  w.refusal("the cockpit is down");
  assert.deepEqual(set, [], "another refusal is not this item's");
  w.refusal("cockpit: refusing to act — branch mismatch: names main, other is checked out");
  assert.deepEqual(set.at(-1), ["transport", "⎇ branch mismatch: cockpit: refusing to act — branch mismatch: names main, other is checked out", "error:open"]);
  assert.ok(logs.some((l) => /branch mismatch/.test(l)), "the full refusal goes to the Output channel");
  w.refused({ reason: "branch mismatch", written: "main", checkout: "other" });
  assert.equal(set.at(-1)?.[1], "⎇ other, not main · nothing works until they match");
  assert.equal(set.at(-1)?.[2], "error:open");
  w.answered();
  assert.equal(set.at(-1)?.[1], "", "cleared by the next good answer");
  w.pullFailed({ source: "peer", error: "boom", at: "2026-12-08T13:59:00Z" });
  assert.equal(set.at(-1)?.[1], "⚠ pull from peer failed");
  assert.equal(set.at(-1)?.[2], "warning:open");
  assert.ok(logs.some((l) => /pull of peer failed/.test(l)));
  w.setSources([src("peer", { at: "2026-12-08T14:00:00Z", ok: true })] as never[]);
  assert.equal(set.at(-1)?.[1], "", "a later good pull in the listing ends it");
});

test("the cockpit's answers: federation list carries pull, doctor carries repo and refused; an older answer has neither and is no error", () => {
  const [a, b] = parseFederation([{ name: "a", kind: "git", readAt: "abc", records: 1, claims: 1, verifiedRecords: 1, verifiedClaims: 1, pull: { at: "2026-12-08T13:00:00Z", ok: false, error: "x", by: "listen", extra: 1 } }, { name: "b", kind: "git", records: 0, claims: 0, verifiedRecords: 0, verifiedClaims: 0, pull: "nonsense" }]);
  assert.deepEqual(a?.pull, { at: "2026-12-08T13:00:00Z", ok: false, error: "x", by: "listen" });
  assert.equal(b?.pull, undefined);
  const d = assertDoctorReport({ ready: true, steps: [], fields: {}, repo: { mode: "git", remote: "r", branch: "main", branchFrom: "written", head: "abc", detached: false } });
  assert.deepEqual(d.repo, { mode: "git", branch: "main", detached: false, remote: "r", head: "abc", branchFrom: "written" });
  assert.equal(assertDoctorReport({ ready: true, steps: [], fields: {} }).repo, undefined);
  assert.deepEqual(assertDoctorReport({ ready: false, steps: [], fields: {}, refused: { reason: "branch mismatch", written: "main", checkout: "x" } }).refused, { reason: "branch mismatch", written: "main", checkout: "x" });
  assert.deepEqual(parseSourcePullFailed({ source: "peer", error: "e", at: "t" }), { source: "peer", error: "e", at: "t" });
  assert.equal(parseSourcePullFailed({ error: "e" }), undefined);
  assert.equal(TRANSPORT_TEXT.failedOne("x"), "⚠ pull from x failed");
});

test("the head's lines for a refused mismatch: the item's line, and the fix with the CLI part only where the cockpit's message names one", () => {
  assert.deepEqual(mismatchHead({ message: "branch mismatch", written: "main", checkout: "other" }), { line: "\u2387 other, not main \u00b7 nothing works until they match", fix: "Check out main, or rebind this window" });
  assert.equal(mismatchHead({ message: "refusing to act \u2014 branch mismatch: names main. CLI: cockpit bind --branch main", written: "main" }).fix, "Check out main, or rebind this window: cockpit bind --branch main");
  assert.equal(mismatchHead({ message: "branch mismatch: run `cockpit config repo.branch main` to rebind" }).fix, "Check out the branch the configuration names, or rebind this window: cockpit config repo.branch main");
  assert.equal(mismatchHead({ message: "branch mismatch: no command here", written: "x" }).fix, "Check out x, or rebind this window", "never an invented command");
  assert.equal(cliOf("nothing"), undefined);
  assert.equal(TRANSPORT_TEXT.fix("m", undefined), "Check out m, or rebind this window");
});

// ---- the cockpit's structured refusal (kton-cockpit #460): code binding.branch-mismatch, branch {written, checkout} ----
import { fakeCockpit } from "./helpers.js";
import { StdioTransport } from "../src/transport/stdio.js";
import { TransportNotSent } from "../src/transport/port.js";
import { observed } from "../src/transport-watch.js";
import { join } from "node:path";
import { mkdtempSync } from "node:fs";
import { tmpdir } from "node:os";

const BRANCH = (checkout: string) => ({ code: "binding.branch-mismatch", clause: "SPEC §5.2", reason: "cockpit: refusing to act — branch mismatch: cockpit.config.json names the branch main", branch: { written: "main", checkout } });
const recorder = () => {
  const set: Array<[string, string, string | undefined]> = [];
  const w = new TransportWatch({ setStatus: (id: StatusId, text: string, _t?: string, _c?: string, tone?: string) => void set.push([id, text, tone]), log: () => undefined }, "open", () => NOW);
  return { w, set };
};

test("CLI: exit 2 with the refusal object on stdout carries `branch`; the item says both branches in the error colour; a detached checkout says 'detached'", async () => {
  const { transport } = fakeCockpit([{ argv0: "ask", exit: 2, stdout: JSON.stringify(BRANCH("other")) }]);
  const { w, set } = recorder();
  const t = observed(transport, w);
  const a = await t.ask({ query: "about", ref: `sha256:${"a".repeat(64)}` });
  assert.ok(!a.ok);
  assert.deepEqual(a.refusal.branch, { written: "main", checkout: "other" });
  assert.deepEqual(set.at(-1), ["transport", "⎇ other, not main · nothing works until they match", "error"]);
  const detached = fakeCockpit([{ argv0: "ask", exit: 2, stdout: JSON.stringify(BRANCH("")) }]);
  const d = recorder();
  await observed(detached.transport, d.w).ask({ query: "about", ref: `sha256:${"a".repeat(64)}` });
  assert.equal(d.set.at(-1)?.[1], "⎇ detached, not main · nothing works until they match");
});

test("CLI: doctor --json exits 3 with `refused` (reason, code, both branches) and does not fail; the head and the item come from its fields", async () => {
  const body = { ready: false, steps: [{ must: true, text: "refusing" }], refused: { reason: "branch mismatch", code: "binding.branch-mismatch", written: "main", checkout: "" }, fields: {}, repo: { mode: "git", branch: "", detached: false, problem: "refusing" } };
  const { transport } = fakeCockpit([{ argv0: "doctor", exit: 3, stdout: JSON.stringify(body) }]);
  const d = await transport.doctor();
  assert.deepEqual(d.refused, { reason: "branch mismatch", code: "binding.branch-mismatch", written: "main", checkout: "" });
  const { w, set } = recorder();
  w.refused(d.refused as never);
  assert.equal(set.at(-1)?.[1], "⎇ detached, not main · nothing works until they match");
});

test("stdio: -32001 at initialize and on a later request carries the code and the branches; a good answer afterwards clears the item", async () => {
  for (const mode of ["init", "later"]) {
    const dir = mkdtempSync(join(tmpdir(), "mm-"));
    const t = new StdioTransport({ executable: join(process.cwd(), "test", "fixtures", "fake-serve.mjs"), cwd: dir, env: { FAKE_SERVE_LOG: join(dir, "log.jsonl"), FAKE_SERVE_MISMATCH: mode }, timeoutMs: 5000 });
    const { w, set } = recorder();
    const o = observed(t, w);
    try {
      if (mode === "init") {
        await assert.rejects(o.ask({ query: "about", ref: `sha256:${"a".repeat(64)}` }), (e: Error) => e instanceof TransportNotSent && e.refusal?.code === "binding.branch-mismatch" && e.refusal.branch?.written === "main");
      } else {
        const out = await o.ask({ query: "about", ref: `sha256:${"a".repeat(64)}` });
        assert.ok(!out.ok && out.refusal.branch?.checkout === "other");
      }
      assert.deepEqual(set.at(-1), ["transport", "⎇ other, not main · nothing works until they match", "error"], mode);
    } finally {
      t.dispose();
    }
  }
  // the next good answer ends it (any answer that is no refusal)
  const { w, set } = recorder();
  w.refusedBy(BRANCH("other"));
  assert.equal(set.at(-1)?.[1], "⎇ other, not main · nothing works until they match");
  w.answered();
  assert.equal(set.at(-1)?.[1], "");
});

test("a cockpit without the code: the message alone is shown as it is", () => {
  const { w, set } = recorder();
  w.refusedBy({ code: "binding", reason: "cockpit: refusing to act — branch mismatch: names main" });
  assert.equal(set.at(-1)?.[1], "⎇ branch mismatch: cockpit: refusing to act — branch mismatch: names main");
  assert.equal(set.at(-1)?.[2], "error");
  const other = recorder();
  other.w.refusedBy({ code: "argument", reason: "some other refusal" });
  assert.deepEqual(other.set, [], "another refusal is not this item's");
});

test("observed: a call that never binds (version, session wakes) is no sign a branch mismatch is over; a bound answer ends it; a throwing watch never changes the caller's result", async () => {
  const { w, set } = recorder();
  const fake = {
    ask: async () => ({ ok: false as const, refusal: { code: "binding.branch-mismatch", reason: "r", branch: { written: "main", checkout: "other" } } }),
    version: async () => ({ ok: true as const, value: { text: "cockpit v0.5.25" } }),
    sessionWakes: async () => ({ ok: true as const, value: [] }),
    templates: async () => ({ ok: true as const, value: [] }),
  };
  const t = observed(fake, w);
  await t.ask();
  const shown = "⎇ other, not main · nothing works until they match";
  assert.equal(set.at(-1)?.[1], shown, "a refused ask shows the mismatch");
  await t.version();
  assert.equal(set.at(-1)?.[1], shown, "a successful version() leaves it shown: it does not bind");
  await t.sessionWakes();
  assert.equal(set.at(-1)?.[1], shown, "nor does session wakes");
  await t.templates();
  assert.equal(set.at(-1)?.[1], "", "an answer that loaded the configuration ends it");
  // a refusal from a call that does not bind is still watched
  const refusing = observed({ version: async () => ({ ok: false as const, refusal: { code: "binding.branch-mismatch", reason: "r", branch: { written: "main", checkout: "" } } }) }, w);
  await refusing.version();
  assert.equal(set.at(-1)?.[1], "⎇ detached, not main · nothing works until they match");
  // a watch whose status item throws: the answer is still the answer, the failure still the failure
  const bad = new TransportWatch({ setStatus: () => { throw new Error("no status item"); }, log: () => undefined }, "open", () => NOW);
  const guarded = observed({ ask: async () => ({ ok: true as const, value: 1 }), say: async () => ({ ok: false as const, refusal: { code: "binding.branch-mismatch", reason: "r" } }), publish: async () => { throw Object.assign(new Error("x"), { refusal: { code: "binding.branch-mismatch", reason: "r" } }); } }, bad);
  assert.deepEqual(await guarded.ask(), { ok: true, value: 1 });
  assert.equal((await guarded.say()).ok, false);
  await assert.rejects(guarded.publish(), /^Error: x$/);
});
