// The one short message of this window in the status bar.

/** How long a message stands there. */
export const STATUS_MS = 8000;

export interface StatusOptions {
  /** kept until it is replaced or cleared: it asks the person to do something */
  readonly sticky?: boolean | undefined;
  /** replaces or clears only while that text is shown */
  readonly onlyIf?: string | undefined;
  /** it comes by itself, maybe while nobody is here: kept until the window is in front, and STATUS_MS from then. It never replaces a sticky one */
  readonly untilFront?: boolean | undefined;
  /** with untilFront: the text for `n` of its kind that came while nobody was here, as one message holds one of them only */
  readonly many?: ((n: number) => string) | undefined;
}

export class StatusLine {
  private shown: { dispose(): unknown } | undefined;
  private text = "";
  private sticky = false;
  private held: { readonly many: StatusOptions["many"]; readonly n: number } | undefined;
  constructor(private readonly o: { /** without `ms`: until it is disposed */ show(text: string, ms?: number): { dispose(): unknown }; /** the window is in front now */ front(): boolean }) {}
  /** A new one replaces the one shown, an empty text clears it. */
  set(text: string, o: StatusOptions = {}): void {
    if ((o.onlyIf !== undefined && this.text !== o.onlyIf) || (o.untilFront && this.sticky)) return;
    const n = this.held && o.many && this.held.many === o.many ? this.held.n + 1 : 1;
    const held = o.untilFront === true && !this.o.front();
    this.shown?.dispose();
    this.text = n > 1 && o.many ? o.many(n) : text;
    this.held = held ? { many: o.many, n } : undefined;
    this.sticky = o.sticky === true && text !== "";
    this.shown = this.text === "" ? undefined : this.sticky || held ? this.o.show(this.text) : this.o.show(this.text, STATUS_MS);
  }
  /** The window came to the front, or left it. */
  focused(front: boolean): void {
    if (front && this.held) this.set(this.text);
  }
}
