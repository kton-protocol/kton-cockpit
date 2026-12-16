// The lane of a key: the lane package's `lane` query bound KEY (16 hex) answers the current lane claim of the lane that signs
// with that key. The Decisions view's Open the lane's session opens the session of the proposal's signer, found this way and
// never guessed from an area. Pure (no VS Code): the asks come in through the deps.

/** A key's lane is asked again after this long (the answer kept meanwhile). */
export const LANE_OF_KEY_TTL_MS = 60_000;

export interface LaneOfKeyDeps {
  /** whether the admitted packages bring the lane package's `lane` query */
  available(): boolean;
  /** the `lane` query's rows for one key id */
  lane(key: string): Promise<ReadonlyArray<Readonly<Record<string, string>>>>;
  /** a key's sessions changed (or became known) */
  changed(): void;
  log(line: string): void;
  now(): number;
}

export class LaneOfKey {
  private readonly known = new Map<string, { sessions: readonly string[]; at: number }>();
  private readonly asking = new Set<string>();
  constructor(private readonly d: LaneOfKeyDeps) {}

  available(): boolean {
    return this.d.available();
  }

  /** The sessions of the open lane claims naming this key; undefined while not known yet (or without the query). */
  sessionsOf(key: string): readonly string[] | undefined {
    if (!this.d.available()) return undefined;
    return this.known.get(key)?.sessions;
  }

  /** Ask for the keys not known yet or known longer than LANE_OF_KEY_TTL_MS ago (one ask per key at a time). */
  want(keys: Iterable<string>): void {
    if (!this.d.available()) return;
    const t = this.d.now();
    for (const key of new Set(keys)) {
      if (!key || this.asking.has(key)) continue;
      const k = this.known.get(key);
      if (k && t - k.at < LANE_OF_KEY_TTL_MS) continue;
      this.asking.add(key);
      void this.ask(key);
    }
  }

  private async ask(key: string): Promise<void> {
    const before = this.known.get(key);
    let sessions: string[];
    try {
      const rows = await this.d.lane(key);
      // a closed lane runs no session; two current claims are both kept (the reader does not pick)
      sessions = [...new Set(rows.filter((r) => (r["state"] ?? "open") !== "closed").map((r) => (r["session"] ?? "").trim()).filter(Boolean))].sort();
    } catch (e) {
      sessions = [...(before?.sessions ?? [])];
      this.d.log(`lane of key ${key}: could not be read: ${e instanceof Error ? e.message : String(e)}`);
    } finally {
      this.asking.delete(key);
    }
    this.known.set(key, { sessions, at: this.d.now() });
    if (!before || before.sessions.join("\n") !== sessions.join("\n")) {
      this.d.log(`lane of key ${key}: ${sessions.length ? sessions.join(", ") : "no lane"}`);
      this.d.changed();
    }
  }
}
