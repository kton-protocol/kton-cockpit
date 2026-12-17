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
  /**
   * Further key ids (16 hex) of this window's person (kton.identity.alsoMine, and the keys member@1's keys query answers for
   * the person): a proposal naming one as its decider waits for this window too. Never used to sign, never to count a decision.
   */
  readonly alsoMine?: readonly string[];
}

/**
 * A proposal's named `decider` (an optional column of the proposals query: a key id, a signer IRI or a key name, several
 * separated by spaces or commas). One that names someone else is not for this window: not shown, not counted. No decider:
 * anyone with a person key may decide, as before. Every key of this window's person counts as the person here (isMyKey):
 * the decision is still signed with the window's person key.
 */
export function namedForMe(proposal: Row, k: WindowKeys): boolean {
  const d = (proposal["decider"] ?? "").split(/[,\s]+(?![^(]*\))/).filter(Boolean);
  if (d.length === 0) return true;
  return d.some((x) => isMyKey(x, k));
}

/**
 * Whether a decider names one of this window's person's keys: the person (isThisWindow), the window's agent key (its key id,
 * its signer IRI, its key name or signer label), or a further key id of the person (alsoMine: the setting and member@1's keys
 * answer; as an id or a signer IRI). Only for
 * what waits for this window, never for who signs.
 */
export function isMyKey(x: string, k: WindowKeys): boolean {
  if (isThisWindow(x, k)) return true;
  const norm = (v: string) => v.replace(/\s*\([^)]*\)\s*$/, "").trim().toLowerCase();
  const ids = new Set([k.agent.keyId, ...(k.alsoMine ?? [])].map(norm).filter((v) => /^[0-9a-f]{16}$/.test(v)));
  const names = new Set([k.agent.keyName, k.agent.keyName ? `${k.agent.keyName}-claims` : ""].filter(Boolean).map(norm));
  const v = norm(x);
  const id = signerKeyId(v) ?? v;
  return ids.has(id) || names.has(v);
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
 * Answers (messages with `answers`) to messages signed by this window's person or agent key, that nothing ended. Which
 * row is an answer is the messages query's to say (ADR-035: threads' `answers` is the thread's root, for a post of kind
 * answer); the shell names no message kind.
 *  - a claim that references the answer (`answers` the answer, or it cited in `evidence`, `closes` or `about`) signed by the
 *    key that signed the request, or by the window's person key, ends it: an agent-key claim ends only answers to
 *    agent-key requests, never the person's;
 *  - so does a later message on the answer's thread by one of those keys (threads: what a key says later on a thread
 *    ends what waited for it there);
 *  - a newer request with no such reference ends nothing.
 * An answer the window's own keys signed is not waiting for it, and a Noted is no answer. Oldest first.
 */
export function waitingAnswers(messages: readonly Row[], k: WindowKeys): WaitingAnswer[] {
  const mineIds = new Map<string, "person" | "agent">();
  if (k.person.keyId) mineIds.set(k.person.keyId, "person");
  if (k.agent.keyId) mineIds.set(k.agent.keyId, "agent");
  if (mineIds.size === 0) return [];
  const byId = new Map(messages.filter((m) => m["msg"]).map((m) => [idOf(m["msg"] as string), m]));
  const at = (r: Row) => (r["when"] ? Date.parse(r["when"]) : NaN);
  const out: WaitingAnswer[] = [];
  for (const a of messages) {
    // a Noted answers what it noted, but asks nothing back: never an answer that waits (it would ping-pong)
    if (!a["answers"] || !a["msg"] || isNoted(a)) continue;
    const req = byId.get(idOf(a["answers"]));
    const reqKey = signerKeyId(req?.["s"]);
    const by = reqKey ? mineIds.get(reqKey) : undefined;
    if (!req || !by) continue;
    const answerKey = signerKeyId(a["s"]);
    if (answerKey && mineIds.has(answerKey)) continue; // this window signed it itself
    const aid = idOf(a["msg"]);
    const thread = a["thread"] ? idOf(a["thread"]) : undefined;
    const ended = messages.some((c) => {
      if (c === a) return false;
      const ck = signerKeyId(c["s"]);
      if (!ck || (ck !== reqKey && ck !== k.person.keyId)) return false;
      if (refsOf(c).has(aid)) return true;
      return thread !== undefined && c["thread"] !== undefined && idOf(c["thread"]) === thread && at(c) > at(a);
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

/**
 * The answers to a key's requests from threads@1 revision 5's answers-since (ME bound to that key): its rows are answer posts on
 * threads the key opened (`answers` the request) and closes about messages it signed (`closes` set), with the claim as `d`.
 * An answer waits unless:
 *  - this window's own keys signed it;
 *  - a closes row is about it, its request or its thread;
 *  - a row of the requesting key or the window's person key refers to it (a Noted) or comes later on its thread (as
 *    waitingAnswers); such a row is an answers-since row or any message the window has (`open`: the open threads and the
 *    other packages' messages).
 * The answer row is the open message of the same claim where there is one (its title, its provider), else the row itself with
 * `msg` its claim; the request likewise, else just its id. Oldest first.
 */
export function waitingSince(rows: readonly Row[], by: "person" | "agent", k: WindowKeys, open: readonly Row[]): WaitingAnswer[] {
  const me = by === "person" ? k.person.keyId : k.agent.keyId;
  if (!me) return [];
  const mine = new Set([k.person.keyId, k.agent.keyId].filter(Boolean));
  const enders = new Set([me, k.person.keyId].filter(Boolean));
  const openById = new Map(open.filter((m) => m["msg"]).map((m) => [idOf(m["msg"] as string), m]));
  const at = (r: Row) => (r["when"] ? Date.parse(r["when"]) : NaN);
  const threadOf = (r: Row) => idOf(r["thread"] || r["answers"] || "");
  const closed = new Set(rows.filter((r) => r["closes"]).flatMap((r) => [r["answers"], r["closes"]]).filter((x): x is string => !!x).map(idOf));
  const out: WaitingAnswer[] = [];
  for (const r of rows) {
    if (r["closes"] || !r["answers"] || !r["d"]) continue;
    const key = signerKeyId(r["s"]);
    if (key && mine.has(key)) continue; // this window signed it itself
    const aid = idOf(r["d"]);
    const thread = threadOf(r);
    if (closed.has(aid) || closed.has(thread) || closed.has(idOf(r["answers"]))) continue;
    // as waitingAnswers: a row of the requesting key or the person key that refers to the answer (a Noted) or comes later on
    // its thread ends it; such a row may be an answers-since row or any message the window has (a question post, a Noted of another package)
    const ended = [...rows, ...open].some((c) => {
      if (c === r || (c["msg"] !== undefined && idOf(c["msg"]) === aid)) return false;
      const ck = signerKeyId(c["s"]);
      if (ck === undefined || !enders.has(ck)) return false;
      if (refsOf(c).has(aid)) return true;
      return (c["thread"] || c["answers"]) !== undefined && threadOf(c) === thread && at(c) > at(r);
    });
    if (ended) continue;
    const { d: _d, closes: _c, ...cols } = r;
    const answer: Row = openById.get(aid) ?? { ...cols, msg: r["d"] };
    const request: Row = openById.get(idOf(r["answers"])) ?? { msg: r["answers"] };
    out.push({ answer, request, by });
  }
  return oldestFirst(out.map((w) => w.answer)).map((a) => out.find((w) => w.answer === a) as WaitingAnswer);
}
