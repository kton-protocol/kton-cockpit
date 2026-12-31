// The one short message of this window in the status bar.

/** How long a message stands there. */
export const STATUS_MS = 8000;

export class StatusLine {
  private shown: { dispose(): unknown } | undefined;
  private text = "";
  private held = false;
  constructor(private readonly o: { /** without `ms`: until it is disposed */ show(text: string, ms?: number): { dispose(): unknown }; /** the window is in front now */ front(): boolean }) {}
  /**
   * A new one replaces it, an empty text clears it. sticky: kept until then. onlyIf: replaces or clears only while that text is shown.
   * untilFront: for something that happens while nobody is here: kept until the window is in front, and STATUS_MS from then.
   */
  set(text: string, o: { readonly sticky?: boolean | undefined; readonly onlyIf?: string | undefined; readonly untilFront?: boolean | undefined } = {}): void {
    if (o.onlyIf !== undefined && this.text !== o.onlyIf) return;
    this.shown?.dispose();
    this.text = text;
    this.held = o.untilFront === true && !this.o.front();
    this.shown = text === "" ? undefined : o.sticky || this.held ? this.o.show(text) : this.o.show(text, STATUS_MS);
  }
  /** The window came to the front, or left it. */
  focused(front: boolean): void {
    if (front && this.held) this.set(this.text);
  }
}
