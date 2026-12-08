// What is waiting for this person on Home: the age of a row, the proposals named for another decider, and the answers to
// requests this window's keys signed that nothing has ended yet (claims only: nothing is hidden or counted otherwise).
import { idOf } from "./queries.js";
import type { Row } from "./queries.js";
import { signerKeyId } from "../identity.js";

/** "5 min", "2 h", "3 d": the age of a claim from its `when`, compact; "" when it has none or it is not a time. */
export function ageText(when: string | undefined, now: number): string {
  const t = when ? Date.parse(when) : NaN;
  if (!Number.isFinite(t)) return "";
  const min = Math.max(0, Math.floor((now - t) / 60_000));
  if (min < 60) return `${Math.max(1, min)} min`;
  const h = Math.floor(min / 60);
  return h < 24 ? `${h} h` : `${Math.floor(h / 24)} d`;
}

/** Oldest first; a row with no usable `when` last, in the order it came. */
export function oldestFirst<T extends Row>(rows: readonly T[]): T[] {
  const t = (r: Row) => (r["when"] ? Date.parse(r["when"]) : NaN);
  return rows
    .map((r, i) => ({ r, i }))
    .sort((a, b) => {
      const [x, y] = [t(a.r), t(b.r)];
      if (Number.isFinite(x) && Number.isFinite(y)) return x - y || a.i - b.i;
      if (Number.isFinite(x)) return -1;
      if (Number.isFinite(y)) return 1;
      return a.i - b.i;
    })
    .map((x) => x.r);
}

/** The window's keys: their ids (as claim signers are named) and the names the window knows them by. */
export interface WindowKeys {
  readonly person: { readonly keyId: string; readonly keyName: string };
  readonly agent: { readonly keyId: string; readonly keyName: string };
  readonly hintName: string;
}

/**
 * A proposal's named `decider` (an optional column of the proposals query: a key id, a signer IRI or a key name, several
 * separated by spaces or commas). One that names someone else is not for this window: not shown, not counted. No decider:
 * anyone with a person key may decide, as before.
 */
export function namedForMe(proposal: Row, k: WindowKeys): boolean {
  const d = (proposal["decider"] ?? "").split(/[,\s]+(?![^(]*\))/).filter(Boolean);
  if (d.length === 0) return true;
  return d.some((x) => isThisWindow(x, k));
}

/**
 * Whether a name is this window's person. What may be written: the key id, the person IRI, the key's name or its signer label
 * ("<name>-claims", as a claim shows its signer, with or without the tier in brackets), the identity's name; case does not
 * matter. Never the agent key.
 */
export function isThisWindow(x: string, k: WindowKeys): boolean {
  const norm = (v: string) => v.replace(/\s*\([^)]*\)\s*$/, "").trim().toLowerCase();
  const mine = new Set(
    [k.person.keyId, k.person.keyName, `${k.person.keyName}-claims`, k.hintName, `${k.hintName}-claims`].filter((v) => v !== "" && v !== "-claims").map(norm),
  );
  return mine.has(norm(x)) || (signerKeyId(x) !== undefined && mine.has(signerKeyId(x) as string));
}

const refsOf = (c: Row): Set<string> => {
  const out = new Set<string>();
  for (const v of [c["answers"], c["about"], ...(c["closes"] ?? "").split(/[\s,]+/), ...(c["evidence"] ?? "").split(/[\s,]+/)]) if (v) out.add(idOf(v));
  return out;
};

export interface WaitingAnswer {
  readonly answer: Row;
  readonly request: Row;
  /** which of the window's keys signed the request */
  readonly by: "person" | "agent";
}

/**
 * Answers (messages with `answers`) to requests signed by this window's person or agent key, that nothing ended:
 *  - a claim that references the answer (`answers` the answer, or it cited in `evidence`, `closes` or `about`) signed by the
 *    key that signed the request, or by the window's person key, ends it: an agent-key claim ends only answers to
 *    agent-key requests, never the person's;
 *  - the requesting key withdrawing the request (a `withdraws` message with `answers` the request) ends every answer to it;
 *  - a newer request with no such reference ends nothing.
 * An answer the window's own keys signed is not waiting for it. Oldest first.
 */
export function waitingAnswers(messages: readonly Row[], k: WindowKeys): WaitingAnswer[] {
  const mineIds = new Map<string, "person" | "agent">();
  if (k.person.keyId) mineIds.set(k.person.keyId, "person");
  if (k.agent.keyId) mineIds.set(k.agent.keyId, "agent");
  if (mineIds.size === 0) return [];
  const byId = new Map(messages.filter((m) => m["msg"]).map((m) => [idOf(m["msg"] as string), m]));
  const out: WaitingAnswer[] = [];
  for (const a of messages) {
    if (!a["answers"] || !a["msg"] || kindEnds(a["kind"]) === "withdraws") continue; // a withdrawal is no answer
    const req = byId.get(idOf(a["answers"]));
    const reqKey = signerKeyId(req?.["s"]);
    const by = reqKey ? mineIds.get(reqKey) : undefined;
    if (!req || !by) continue;
    // only a request has answers that wait for its signer: a reply to an announcement, or a Noted on an answer, is none
    if (kindEnds(req["kind"]) !== "requests") continue;
    const answerKey = signerKeyId(a["s"]);
    if (answerKey && mineIds.has(answerKey)) continue; // this window signed it itself
    const aid = idOf(a["msg"]);
    const rid = idOf(req["msg"] as string);
    const ended = messages.some((c) => {
      if (c === a) return false;
      const ck = signerKeyId(c["s"]);
      if (!ck) return false;
      if (ck === reqKey && kindEnds(c["kind"]) === "withdraws" && refsOf(c).has(rid)) return true;
      return (ck === reqKey || ck === k.person.keyId) && refsOf(c).has(aid);
    });
    if (!ended) out.push({ answer: a, request: req, by });
  }
  return oldestFirst(out.map((w) => w.answer)).map((a) => out.find((w) => w.answer === a) as WaitingAnswer);
}

/**
 * A Noted, as the Noted act writes it: an `announces` with `answers` the message and the text EXACTLY "noted". Only that shape:
 * any other text, a longer one that contains "noted" too, is a normal message. A Noted is no open item of its own.
 */
export function isNoted(m: Row): boolean {
  return kindEnds(m["kind"]) === "announces" && !!m["answers"] && m["text"] === "noted";
}

/** The Noteds of a message (muted on its row and in its thread), oldest first. */
export function notedOf(messages: readonly Row[], msg: string | undefined): Row[] {
  if (!msg) return [];
  return oldestFirst(messages.filter((n) => isNoted(n) && idOf(n["answers"] as string) === idOf(msg)));
}

const kindEnds = (kind: string | undefined): string => (kind ?? "").replace(/[#/]$/, "").split(/[#/]/).pop() ?? "";
