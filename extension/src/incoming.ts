// Incoming claims: which claim arrived from which federation source, as this window saw it. The cockpit says that a source holds new
// records (`events/sourcePulled`, stdio) and `ask feed` (SPEC §9.10) names them with the registry each came from; on the command line
// there are no events and the poll tick asks the feed from the last cursor. "Seen" is this window's own time: the cockpit records no
// arrival time (so the label says "seen"). Nothing is written anywhere; the log lives in memory for the window.

import type { Transport } from "./transport/port.js";
import { claimTitle } from "./ui/claim.js";
import { rowsOf } from "./ui/queries.js";

export interface IncomingEntry {
  readonly id: string;
  readonly source: string;
  readonly seenAt: number;
}

/** What the view lists: a claim this window can read, its title, and what a listener ran for it. */
export interface IncomingRow extends IncomingEntry {
  readonly title: string;
  /** "ran <listener> → <workflow or action> · <state>" from the listen-ran claims; "no listener" when none names the claim */
  readonly ran: string;
}

/** The most entries kept in memory. */
export const KEEP = 500;
const PAGE = 10_000;
const NS = "PREFIX nk: <https://kton.dev/v/>\nPREFIX dct: <http://purl.org/dc/terms/>\nPREFIX rdfs: <http://www.w3.org/2000/01/rdf-schema#>\n";

/** The claims this window reads, newest first, with their template, signer and a title: one ask for a whole batch, matched by id here. */
export const DETAIL_QUERY = `${NS}SELECT ?c ?pred ?tpl ?from ?when ?title WHERE {
  ?c a nk:Claim .
  OPTIONAL { ?c nk:predicate ?pred }
  OPTIONAL { ?c nk:template ?tpl }
  OPTIONAL { ?c nk:signer ?s . ?s rdfs:label ?from }
  OPTIONAL { ?c dct:created ?when }
  OPTIONAL { ?c ?tp ?title . FILTER(STRENDS(STR(?tp), "/title")) }
} ORDER BY DESC(?when) LIMIT 2000`;

/** Every listen-ran claim (a package's template, found by its name): which claim it names, the workflow or action, its state and its signer. One ask for a whole batch. */
export const RAN_QUERY = `${NS}SELECT ?claim ?workflow ?action ?state ?joined ?listener WHERE {
  ?r a nk:Claim ; nk:predicate ?p .
  FILTER(STRENDS(STR(?p), "/listen-ran"))
  ?r ?pc ?claim . FILTER(STRENDS(STR(?pc), "/claim"))
  OPTIONAL { ?r ?pw ?workflow . FILTER(STRENDS(STR(?pw), "/workflow")) }
  OPTIONAL { ?r ?pa ?action . FILTER(STRENDS(STR(?pa), "/action")) }
  OPTIONAL { ?r ?ps ?state . FILTER(STRENDS(STR(?ps), "/state")) }
  OPTIONAL { ?r ?pj ?joined . FILTER(STRENDS(STR(?pj), "/joined")) }
  OPTIONAL { ?r nk:signer ?sg . ?sg rdfs:label ?listener }
} LIMIT 2000`;

export const INCOMING_TEXT = {
  noListener: "no listener",
  ran: (listener: string, what: string, state: string) => `ran ${listener} → ${what}${state ? ` · ${state}` : ""}`,
  /** a wake the listener's action joined: where it stands in its session */
  woke: (listener: string, session: string, state: "kept" | "delivered") => `ran ${listener} \u2192 woke ${session} \u00b7 ${state === "delivered" ? "delivered" : "kept (session not running)"}`,
} as const;

const hexOf = (v: string | undefined): string | undefined => /([0-9a-f]{64})$/.exec(v ?? "")?.[1];

export class Incoming {
  /** newest first */
  readonly entries: IncomingEntry[] = [];
  private cursor: string | undefined;
  private running: Promise<void> | undefined;
  private again = false;

  constructor(
    private readonly t: Transport,
    private readonly now: () => number = Date.now,
    private readonly log: (line: string) => void = () => undefined,
  ) {}

  /** Read what arrived since the last read: one at a time (a call during a read asks once more after it). */
  refresh(): Promise<void> {
    if (this.running) {
      this.again = true;
      return this.running;
    }
    this.running = (async () => {
      try {
        do {
          this.again = false;
          await this.read();
        } while (this.again);
      } catch (e) {
        this.log(`incoming: ${e instanceof Error ? e.message : String(e)}`);
      } finally {
        this.running = undefined;
      }
    })();
    return this.running;
  }

  /** The first read only fixes the present (the claims that were there are not incoming); later reads list what came after it. */
  private async read(): Promise<void> {
    const baseline = this.cursor === undefined;
    let cursor = this.cursor ?? "";
    for (let pages = 0; pages < 50; pages++) {
      const out = await this.t.ask({ query: "feed", ...(cursor ? { cursor } : {}), limit: PAGE });
      if (!out.ok) {
        if (/unknown query|feed/i.test(out.refusal.reason)) this.log(`incoming: the cockpit's feed refused: ${out.refusal.reason}`);
        return;
      }
      const page = out.value.feed;
      if (!page || typeof page.cursor !== "string") return;
      cursor = page.cursor;
      if (!baseline) {
        // a registry read from its start again holds old records after the cursor: they are not incoming
        const old = new Set(page.reread ?? []);
        const at = this.now();
        for (const r of page.records) {
          if (r.kind !== "claim" || r.registry === "own" || old.has(r.registry)) continue;
          if (this.entries.some((e) => e.id === r.id && e.source === r.registry)) continue;
          this.entries.unshift({ id: r.id, source: r.registry, seenAt: at });
        }
        if (this.entries.length > KEEP) this.entries.length = KEEP;
      }
      if (!page.more) break;
    }
    this.cursor = cursor;
  }

  /** The listed rows: only the claims this window can read (one detail ask), with what a listener ran (one more ask), both for the whole batch. */
  async rows(): Promise<IncomingRow[]> {
    if (!this.entries.length) return [];
    const [detail, ran] = await Promise.all([this.t.ask({ query: "sparql", sparql: DETAIL_QUERY, format: "sparql-results+json", timeoutSeconds: 60 }), this.t.ask({ query: "sparql", sparql: RAN_QUERY, format: "sparql-results+json", timeoutSeconds: 60 })]);
    if (!detail.ok) return [];
    const readable = new Map<string, Record<string, string>>();
    for (const r of rowsOf(detail.value)) {
      const h = hexOf(r["c"]);
      if (h && !readable.has(h)) readable.set(h, r);
    }
    const ranBy = new Map<string, string[]>();
    const ranRows = ran.ok ? rowsOf(ran.value) : [];
    // the wakes a listener's action joined: one ask for every wake of the session module, never one per row. A cockpit without the method
    // (or with no session home) says nothing here and the line stays as without the wake.
    const wakes = new Map<string, { session: string; state: "kept" | "delivered" }>();
    if (ranRows.some((r) => r["joined"]) && this.t.sessionWakes) {
      const w = await this.t.sessionWakes().catch(() => undefined);
      if (w?.ok) for (const x of w.value) wakes.set(x.wake, { session: x.session, state: x.state });
    }
    {
      for (const r of ranRows) {
        const h = hexOf(r["claim"]);
        if (!h) continue;
        const what = r["workflow"] || r["action"] || "a rule";
        const woke = r["joined"] ? wakes.get(r["joined"]) : undefined;
        const line = woke ? INCOMING_TEXT.woke(r["listener"] || "a listener", woke.session, woke.state) : INCOMING_TEXT.ran(r["listener"] || "a listener", what, r["state"] ?? "");
        const list = ranBy.get(h) ?? [];
        if (!list.includes(line)) list.push(line);
        ranBy.set(h, list);
      }
    }
    const out: IncomingRow[] = [];
    for (const e of this.entries) {
      const h = hexOf(e.id);
      const d = h ? readable.get(h) : undefined;
      if (!h || !d) continue;
      out.push({ ...e, title: claimTitle(d["title"], d["tpl"] ?? d["pred"], d["from"]), ran: (ranBy.get(h) ?? [INCOMING_TEXT.noListener]).join("; ") });
    }
    return out;
  }
}
