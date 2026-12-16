// The keys of this window's person: member@1's `keys` query (revision 2) bound PERSON to the person key id answers the
// person's own key (via self) and each key both sides linked and neither withdrew (via link). Every key id in the answer
// counts as the person for what waits for this window (a proposal's decider), never for signing and never to count a
// decision as a person's. Without the query, or when the read fails, the window uses its person and agent key and
// kton.identity.alsoMine only: logged once, no toast. Pure (no VS Code): the asks come in through the deps.

import { signerKeyId } from "../identity.js";

/** The person's keys are asked again after this long (the answer kept meanwhile). */
export const PERSON_KEYS_TTL_MS = 60_000;

export interface PersonKeysDeps {
  /** whether the admitted packages bring member@1's `keys` query; undefined while the packages are not read yet */
  available(): boolean | undefined;
  /** the `keys` query's rows for one person key id */
  keys(person: string): Promise<ReadonlyArray<Readonly<Record<string, string>>>>;
  /** the person's keys changed (or became known) */
  changed(): void;
  log(line: string): void;
  now(): number;
}

const HEX16 = /^[0-9a-f]{16}$/;

/** The key ids of the `keys` answer's rows (column keyid, else the key's agent IRI), lower case, each once. */
export function keyIdsOf(rows: ReadonlyArray<Readonly<Record<string, string>>>): string[] {
  const out = new Set<string>();
  for (const r of rows) {
    const id = (r["keyid"] ?? "").trim().toLowerCase() || (signerKeyId((r["key"] ?? "").trim().toLowerCase()) ?? "");
    if (HEX16.test(id)) out.add(id);
  }
  return [...out].sort();
}

export class PersonKeys {
  private known: { person: string; ids: readonly string[]; at: number } | undefined;
  private asking: string | undefined;
  /** what was logged last (not offered, or a failed read): logged once until it changes */
  private said: string | undefined;
  constructor(private readonly d: PersonKeysDeps) {}

  /** The key ids the query answered for this person; none without the query, before the first answer or after a failed read. */
  ids(person: string): readonly string[] {
    const p = person.trim().toLowerCase();
    if (this.d.available() !== true || this.known?.person !== p) return [];
    return this.known.ids;
  }

  /** Ask for the person's keys when not known yet or known longer than PERSON_KEYS_TTL_MS ago (one ask at a time). */
  want(person: string): void {
    const p = person.trim().toLowerCase();
    if (!HEX16.test(p)) return;
    const a = this.d.available();
    if (a === undefined) return;
    if (!a) {
      this.once("not offered", "keys of this person: the member package offers no keys query; only the person key, the agent key and kton.identity.alsoMine count");
      if (this.known?.ids.length) {
        this.known = undefined;
        this.d.changed();
      }
      return;
    }
    if (this.asking === p) return;
    if (this.known?.person === p && this.d.now() - this.known.at < PERSON_KEYS_TTL_MS) return;
    this.asking = p;
    void this.ask(p);
  }

  private async ask(person: string): Promise<void> {
    const before = this.known?.person === person ? this.known.ids : [];
    let ids: string[];
    try {
      ids = keyIdsOf(await this.d.keys(person));
      if (this.said !== undefined) this.d.log(`keys of this person: read again (${ids.length} keys)`);
      this.said = undefined;
    } catch (e) {
      // fall back to the person key, the agent key and the setting: never a stale or guessed key
      ids = [];
      this.once(`failed`, `keys of this person: could not be read (${e instanceof Error ? e.message : String(e)}); only the person key, the agent key and kton.identity.alsoMine count`);
    } finally {
      this.asking = undefined;
    }
    this.known = { person, ids, at: this.d.now() };
    if (before.join("\n") !== ids.join("\n")) {
      if (ids.length) this.d.log(`keys of this person: ${ids.join(", ")}`);
      this.d.changed();
    }
  }

  private once(what: string, line: string): void {
    if (this.said === what) return;
    this.said = what;
    this.d.log(line);
  }
}
