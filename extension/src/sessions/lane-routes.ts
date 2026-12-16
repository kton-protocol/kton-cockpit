// Which lane a message is for: messages carry an area, and an area routes to each lane whose current lane claim lists it (the
// lane package's `routes` query, bound AREA). A message is a lane's when its area routes to the lane: the Sessions rows count
// them (N open) and point 7's toasts tell them. Nothing else maps an area to a lane: without the admitted lane package's routes
// query no message is any lane's (no N open, no toast).
//
// Pure (no VS Code): the asks come in through the deps.
import type { Row } from "../ui/queries.js";

/** An area's routes are asked again after this long (the answer kept meanwhile). */
export const ROUTES_TTL_MS = 60_000;

export interface LaneRoutesDeps {
  /** whether the admitted packages bring the lane package's routes query */
  available(): boolean;
  /** the routes query's rows for one area */
  routes(area: string): Promise<ReadonlyArray<Readonly<Record<string, string>>>>;
  /** the lane an area routes to changed (or became known) */
  changed(): void;
  log(line: string): void;
  now(): number;
}

/** The lane a routes row names: its session (the Sessions rows' key), else the lane's IRI. */
export function laneOfRoute(r: Readonly<Record<string, string>>): string {
  return (r["session"] ?? "").trim() || (r["lane"] ?? "").trim();
}

export class LaneRoutes {
  private readonly known = new Map<string, { to: readonly string[]; at: number }>();
  private readonly asking = new Set<string>();
  constructor(private readonly d: LaneRoutesDeps) {}

  available(): boolean {
    return this.d.available();
  }

  /** The lane names an area routes to; undefined while it is not known yet (or the routes query is not there). */
  routedTo(area: string): readonly string[] | undefined {
    if (!this.d.available()) return undefined;
    return this.known.get(area)?.to;
  }

  /** Whether every one of these areas is known (always false without the routes query). */
  knows(areas: Iterable<string>): boolean {
    if (!this.d.available()) return false;
    for (const a of areas) if (a && !this.known.has(a)) return false;
    return true;
  }

  /** Ask for the areas not known yet or known longer than ROUTES_TTL_MS ago (one ask per area at a time). */
  want(areas: Iterable<string>): void {
    if (!this.d.available()) return;
    const t = this.d.now();
    for (const area of new Set(areas)) {
      if (!area || this.asking.has(area)) continue;
      const k = this.known.get(area);
      if (k && t - k.at < ROUTES_TTL_MS) continue;
      this.asking.add(area);
      void this.ask(area);
    }
  }

  private async ask(area: string): Promise<void> {
    const before = this.known.get(area);
    let to: string[];
    try {
      const rows = await this.d.routes(area);
      to = [...new Set(rows.map(laneOfRoute).filter(Boolean))].sort();
      if (to.length > 1) this.d.log(`lane routes: area ${area} routes to ${to.length} of them (${to.join(", ")}): a clash, its messages count for each`);
    } catch (e) {
      // kept as before (or none): a failed ask is no answer
      to = [...(before?.to ?? [])];
      this.d.log(`lane routes: area ${area} could not be read: ${e instanceof Error ? e.message : String(e)}`);
    } finally {
      this.asking.delete(area);
    }
    this.known.set(area, { to, at: this.d.now() });
    if (!before || before.to.join("\n") !== to.join("\n")) {
      if (!before) this.d.log(`lane routes: area ${area} -> ${to.length ? to.join(", ") : "no lane"}`);
      else this.d.log(`lane routes: area ${area} now -> ${to.length ? to.join(", ") : "no lane"}`);
      this.d.changed();
    }
  }
}

/** The open messages by the lane they are for: each message's area through `routedTo` (an area routing to no lane, or unknown, counts for none). */
export function laneMessages(open: readonly Row[], routedTo: (area: string) => readonly string[] | undefined): Map<string, Row[]> {
  const out = new Map<string, Row[]>();
  for (const m of open) {
    const area = (m["area"] ?? "").trim();
    if (!area) continue;
    for (const lane of routedTo(area) ?? []) out.set(lane, [...(out.get(lane) ?? []), m]);
  }
  return out;
}
