// Incoming claims: which claim arrived from which federation source, as this window saw it. The cockpit says that a source holds new
// records (`events/sourcePulled`, stdio) and `ask feed` (SPEC §9.10) names them with the registry each came from; on the command line
// there are no events and the poll tick asks the feed from the last cursor. "Seen" is this window's own time: the cockpit records no
// arrival time (so the label says "seen"). Nothing is written anywhere; the log lives in memory for the window.

import { unreadOf, type UnreadSource } from "./unread.js";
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
/** The safety cap of pages one read takes (10 million records at PAGE each): far above any feed, never the end of a baseline. */
export const MAX_PAGES = 1000;
const NS = "PREFIX nk: <https://kton.dev/v/>\nPREFIX dct: <http://purl.org/dc/terms/>\nPREFIX rdfs: <http://www.w3.org/2000/01/rdf-schema#>\n";

/** How many claim ids one ask names. */
export const CHUNK = 200;

/** An id of a claim as the feed names it: 64 hex, after `sha256:` or the kton IRI; anything else is no id and never reaches a query. */
export const hexOf = (v: string | undefined): string | undefined => /^(?:sha256:|https:\/\/kton\.dev\/o\/)?([0-9a-f]{64})$/.exec(v ?? "")?.[1];

/** `VALUES ?<name> { <iri> … }` over validated hex only (the text is built from nothing but 64 hex digits and a fixed prefix). */
const valuesOf = (name: string, hexes: readonly string[]): string => `VALUES ?${name} { ${hexes.filter((h) => /^[0-9a-f]{64}$/.test(h)).map((h) => `<https://kton.dev/o/${h}>`).join(" ")} }`;

/** The claims named (at most one chunk), whenever they were made: their template, signer and a title. Only what this window reads comes back. */
export const detailQuery = (hexes: readonly string[]): string => `${NS}SELECT ?c ?pred ?tpl ?from ?when ?title WHERE {
  ${valuesOf("c", hexes)}
  ?c a nk:Claim .
  OPTIONAL { ?c nk:predicate ?pred }
  OPTIONAL { ?c nk:template ?tpl }
  OPTIONAL { ?c nk:signer ?s . ?s rdfs:label ?from }
  OPTIONAL { ?c dct:created ?when }
  OPTIONAL { ?c ?tp ?title . FILTER(STRENDS(STR(?tp), "/title")) }
} LIMIT 5000`;

/** The listen-ran claims (a package's template, found by its name) that name one of these claims: the workflow or action, state, wake id and signer. */
export const ranQuery = (hexes: readonly string[]): string => `${NS}SELECT ?claim ?workflow ?action ?state ?joined ?listener WHERE {
  ${valuesOf("claim", hexes)}
  ?r a nk:Claim ; nk:predicate ?p .
  FILTER(STRENDS(STR(?p), "/listen-ran"))
  ?r ?pc ?claim . FILTER(STRENDS(STR(?pc), "/claim"))
  OPTIONAL { ?r ?pw ?workflow . FILTER(STRENDS(STR(?pw), "/workflow")) }
  OPTIONAL { ?r ?pa ?action . FILTER(STRENDS(STR(?pa), "/action")) }
  OPTIONAL { ?r ?ps ?state . FILTER(STRENDS(STR(?ps), "/state")) }
  OPTIONAL { ?r ?pj ?joined . FILTER(STRENDS(STR(?pj), "/joined")) }
  OPTIONAL { ?r nk:signer ?sg . ?sg rdfs:label ?listener }
} LIMIT 5000`;

export const INCOMING_TEXT = {
  noListener: "no listener",
  ran: (listener: string, what: string, state: string) => `ran ${listener} → ${what}${state ? ` · ${state}` : ""}`,
  /** a wake the listener's action joined: where it stands in its session */
  woke: (listener: string, session: string, state: "kept" | "delivered") => `ran ${listener} \u2192 woke ${session} \u00b7 ${state === "delivered" ? "delivered" : "kept (session not running)"}`,
} as const;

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
    /**
     * The sources a feed page went past (kton-cockpit #608: `ask feed` answers from the rest and names them in `unreadSources`), and whether
     * the page read the sources now (a page from a kept index did not, so it cannot say one is readable again). The area says them as a
     * query's are (D15): a problem per source, one log line, cleared by a read that has them all.
     */
    private readonly onUnread: (list: readonly UnreadSource[], read: boolean) => void = () => undefined,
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

  /** Whether the baseline (the first read, which only fixes the present) is still being taken: until the feed says there is no more. */
  private baselineOpen = true;
  /** The most pages one read takes: a safety cap far above any feed; when it is hit the read stops and the next goes on from the cursor. */
  maxPages = MAX_PAGES;

  /**
   * The first read only fixes the present (the claims that were there are not incoming); later reads list what came after it. The baseline
   * pages until the feed says there is no more: a feed longer than one read's cap is taken over several reads, every one of them baseline,
   * and none of its old claims is ever listed as incoming. A read that fails keeps the progress it made.
   */
  private async read(): Promise<void> {
    const baseline = this.baselineOpen;
    let cursor = this.cursor ?? "";
    let more = false;
    for (let pages = 0; pages < this.maxPages; pages++) {
      const out = await this.t.ask({ query: "feed", ...(cursor ? { cursor } : {}), limit: PAGE });
      if (!out.ok) {
        if (/unknown query|feed/i.test(out.refusal.reason)) this.log(`incoming: the cockpit's feed refused: ${out.refusal.reason}`);
        if (baseline && cursor) this.cursor = cursor;
        return;
      }
      const v = out.value as { unreadSources?: unknown; index?: { kept?: unknown } };
      this.onUnread(unreadOf(v.unreadSources), v.index?.kept !== true);
      const page = out.value.feed;
      if (!page || typeof page.cursor !== "string") {
        if (baseline && cursor) this.cursor = cursor;
        return;
      }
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
      more = page.more === true;
      if (!more) break;
    }
    this.cursor = cursor;
    if (baseline) {
      if (more) this.log(`incoming: the baseline stopped after ${this.maxPages} pages and goes on at the next read (the claims already there are never listed as incoming)`);
      else this.baselineOpen = false;
    }
  }

  /** The listed rows: only the claims this window can read (one detail ask), with what a listener ran (one more ask), both for the whole batch. */
  async rows(): Promise<IncomingRow[]> {
    // the ids come from the feed: only 64 hex digits go into a query, a chunk of them per ask, however old the claims are
    const hexes = [...new Set(this.entries.map((e) => hexOf(e.id)).filter((h): h is string => !!h))];
    if (!hexes.length) return [];
    const readable = new Map<string, Record<string, string>>();
    const ranRows: Array<Record<string, string>> = [];
    for (let i = 0; i < hexes.length; i += CHUNK) {
      const chunk = hexes.slice(i, i + CHUNK);
      const [detail, ran] = await Promise.all([this.t.ask({ query: "sparql", sparql: detailQuery(chunk), format: "sparql-results+json", timeoutSeconds: 60 }), this.t.ask({ query: "sparql", sparql: ranQuery(chunk), format: "sparql-results+json", timeoutSeconds: 60 })]);
      if (detail.ok) {
        for (const r of rowsOf(detail.value)) {
          const h = hexOf(r["c"]);
          if (h && !readable.has(h)) readable.set(h, r);
        }
      }
      if (ran.ok) ranRows.push(...rowsOf(ran.value));
    }
    const ranBy = new Map<string, string[]>();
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
