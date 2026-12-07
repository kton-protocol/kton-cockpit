// The warnings an ask answer carries (cockpit #405, SPEC §9.1): this checkout's own signing key is in no trust tier, so
// what it signs is left out of every answer and an empty view looks like "nothing is there". A warning never changes the
// answer; the window says it once in the status bar and once at the top of each view that was asked.
import type { AskResult } from "./transport/port.js";

/** The warnings of an answer (strings only), possibly none. */
export function warningsOf(v: Pick<AskResult, "warnings"> | undefined): readonly string[] {
  return Array.isArray(v?.warnings) ? v.warnings.filter((w): w is string => typeof w === "string" && w !== "") : [];
}

/** What the person reads: one line, and the full texts with the line to run. */
export interface WarningLine {
  readonly text: string;
  readonly tooltip: string;
}

/** The key id (first 8 hex digits) a warning names: "… (key <hex>, <path>) …". */
function keyShort(w: string): string | undefined {
  const m = /\(key ([0-9a-f]{8,})\b/i.exec(w);
  return m ? (m[1] as string).slice(0, 8).toLowerCase() : undefined;
}

/** The one line for the window, or undefined when no answer carried a warning. */
export function warningLine(warnings: readonly string[]): WarningLine | undefined {
  if (warnings.length === 0) return undefined;
  const ids = [...new Set(warnings.map(keyShort).filter((k): k is string => !!k))];
  const text = `Your own claims are not visible to your queries: ${ids.length ? `key ${ids.join(", ")}` : "your own key"} ${ids.length > 1 ? "are" : "is"} in no trust tier`;
  return { text, tooltip: `${warnings.join("\n")}\n\nRun: cockpit doctor` };
}
