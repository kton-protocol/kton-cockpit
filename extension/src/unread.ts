// Sources the cockpit left out of an ask (kton-cockpit #554: AskResult.unreadSources, SPEC §9.8). Only `source.unreadable` is a source this window
// was meant to read and could not; anything else, and a source the window may not read at all, is never named (the visibility rule).
export const UNREADABLE = "source.unreadable";

export interface UnreadSource {
  readonly name: string;
  readonly code: typeof UNREADABLE;
  readonly reason: string;
}

/** The unread sources of an answer's `unreadSources`: each {name, code: "source.unreadable", reason}; a row of any other code or shape is left out. */
export function unreadOf(list: unknown): UnreadSource[] {
  if (!Array.isArray(list)) return [];
  const seen = new Set<string>();
  const out: UnreadSource[] = [];
  for (const u of list) {
    const o = u && typeof u === "object" ? (u as Record<string, unknown>) : undefined;
    const name = typeof o?.["name"] === "string" ? (o["name"] as string) : "";
    if (!o || o["code"] !== UNREADABLE || !name || seen.has(name)) continue;
    seen.add(name);
    out.push({ name, code: UNREADABLE, reason: typeof o["reason"] === "string" ? (o["reason"] as string) : "" });
  }
  return out;
}
