// The current lane claims, read once for everything that asks about lanes: the lane package's `lanes` query lists them all in one
// ask, and which lane a key signs for (`lane`, KEY bound) or an area routes to (`routes`, AREA bound) is then looked up here by
// the same rules. A window with a dozen open areas otherwise asked a dozen times at its start, each ask waiting for the one before.
//
// Pure (no VS Code): the asks come in through the deps.

/** One reading answers every question that comes this soon after it. */
export const LANE_CLAIMS_TTL_MS = 10_000;

type Rows = ReadonlyArray<Readonly<Record<string, string>>>;

export interface LaneClaimsDeps {
  /** the `lanes` query's rows: every current lane claim, closed ones too */
  lanes(): Promise<Rows>;
  now(): number;
}

// as the routes query trims: spaces and tabs around a name
const trimmed = (s: string): string => s.replace(/^[ \t]+|[ \t]+$/g, "");

export class LaneClaims {
  private read: { rows: Promise<Rows>; at: number } | undefined;
  constructor(private readonly d: LaneClaimsDeps) {}

  private rows(): Promise<Rows> {
    const t = this.d.now();
    if (this.read && t - this.read.at < LANE_CLAIMS_TTL_MS) return this.read.rows;
    const read = { rows: this.d.lanes(), at: t };
    this.read = read;
    // the age counts from the answer (those who ask meanwhile share it); a failed reading answers nobody later
    read.rows.then(() => (read.at = this.d.now()), () => void (this.read === read && (this.read = undefined)));
    return read.rows;
  }

  /** The `lane` query's rows for one key id. */
  async ofKey(key: string): Promise<Rows> {
    return (await this.rows()).filter((r) => (r["key"] ?? "").toLowerCase() === key.toLowerCase());
  }

  /** The `routes` query's rows for one area: the open claims that list it in areas as a whole name. */
  async ofArea(area: string): Promise<Rows> {
    return (await this.rows()).filter((r) => r["state"] !== "closed" && (r["areas"] ?? "").split(",").map(trimmed).includes(trimmed(area)));
  }
}
