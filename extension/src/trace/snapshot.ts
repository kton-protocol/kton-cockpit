// Snapshot data for "Follow an element" (B5). DATA ONLY: a frame snapshot's markup is walked as arrays and strings; nothing here
// builds or renders HTML, and nothing in it is fetched. The result for an element is plain strings: role, name, text, value,
// visible, enabled and the aria-* attributes. The value of a password input is never read out: it is marked masked.
//
// The snapshot format (Playwright trace v8): a node is a string (text), `[TAG]` or `[TAG, {attrs}, ...children]` (an element), or
// `[[back, index]]`, a reference to a node of the snapshot `back` snapshots earlier in the same frame: its `index` among that
// snapshot's literal nodes in pre-order (strings and elements; references are not counted). A referenced node's children belong to
// the snapshot it came from.
//
// Selectors followed (Playwright's syntax, a chain joined by " >> "): internal:role=<role>[name="x"i|s], internal:testid=[data-testid="x"s],
// internal:attr=[attr="x"i|s], internal:text="x"i|s and text=…, nth=N, and CSS made of tag, #id, .class, [attr], [attr=v|^=|$=|*=|~=],
// with the descendant and child (>) combinators. Anything else (:has, :not, :nth-*, has-text, and/or, label, xpath, a list with
// commas) is said so, never guessed.

export type SnapNode = string | readonly unknown[];

export interface RawSnapshot {
  readonly frame: string;
  readonly name: string;
  readonly callId?: string;
  readonly timestamp: number;
  readonly html: SnapNode;
}

export interface El {
  readonly tag: string;
  readonly attrs: Readonly<Record<string, string>>;
  readonly kids: ReadonlyArray<El | string>;
}

export interface ElementState {
  readonly role: string;
  readonly name: string;
  readonly text: string;
  /** the value of an input or textarea; undefined for other elements */
  readonly value?: string;
  /** the value is that of a password input: never shown */
  readonly masked: boolean;
  readonly visible: boolean;
  readonly enabled: boolean;
  readonly aria: Readonly<Record<string, string>>;
}

export interface SnapshotHit {
  readonly name: string;
  readonly callId?: string;
  readonly timestamp: number;
  /** undefined: the element is not in the page at this snapshot */
  readonly state?: ElementState;
  /** the snapshot was cut at the node budget and the element is not in what was read: it may be in the part left out */
  readonly tooLarge?: boolean;
  /** how many elements the selector matched in the frame that had a match */
  readonly matches: number;
}

const MAX_DEPTH = 400;
/** A snapshot is read up to this many nodes counted as they would be walked (a shared subtree counts each time it is used). */
export const MAX_NODES = 200_000;
const isEl = (n: unknown): n is readonly unknown[] => Array.isArray(n) && n.length > 0 && typeof n[0] === "string";
const isRef = (n: unknown): n is readonly [readonly [number, number]] => Array.isArray(n) && n.length === 1 && Array.isArray(n[0]) && n[0].length === 2 && typeof n[0][0] === "number" && typeof n[0][1] === "number";

export class SnapshotStore {
  private readonly frames = new Map<string, RawSnapshot[]>();
  private readonly order: RawSnapshot[] = [];
  private readonly literal = new Map<RawSnapshot, SnapNode[]>();
  add(s: RawSnapshot): void {
    const list = this.frames.get(s.frame) ?? [];
    list.push(s);
    this.frames.set(s.frame, list);
    this.order.push(s);
  }
  get size(): number {
    return this.order.length;
  }
  private literalNodes(s: RawSnapshot): SnapNode[] {
    let out = this.literal.get(s);
    if (out) return out;
    out = [];
    const nodes = out;
    const visit = (n: unknown, depth: number): void => {
      if (depth > MAX_DEPTH) return;
      if (typeof n === "string") nodes.push(n);
      else if (isEl(n)) {
        nodes.push(n);
        for (const c of n.slice(2)) visit(c, depth + 1);
      }
    };
    visit(s.html, 0);
    this.literal.set(s, nodes);
    return out;
  }
  private readonly sizes = new WeakMap<El, number>();
  /**
   * The document of a snapshot as elements, references resolved; `memo` shares the referenced subtrees within one session. Shared
   * subtrees are walked as often as they are used, so the document is built within a budget of MAX_NODES; `cut` says it hit it.
   */
  private root(s: RawSnapshot, memo: Map<string, El | string | undefined>): { root: El | undefined; cut: boolean } {
    const list = this.frames.get(s.frame) as RawSnapshot[];
    let budget = MAX_NODES;
    const sizeOf = (x: El | string): number => (typeof x === "string" ? 1 : (this.sizes.get(x) ?? 1));
    const build = (n: unknown, si: number, depth: number): El | string | undefined => {
      if (depth > MAX_DEPTH || budget < 0) return undefined;
      if (typeof n === "string") return --budget < 0 ? undefined : n;
      if (isRef(n)) {
        const [back, at] = n[0];
        const ti = si - back;
        const target = Number.isInteger(back) && back >= 0 ? list[ti] : undefined;
        if (!target || !Number.isInteger(at) || at < 0) return undefined;
        const key = `${s.frame}:${ti}:${at}`;
        if (memo.has(key)) {
          const hit = memo.get(key);
          if (hit === undefined) return undefined;
          budget -= sizeOf(hit);
          return budget < 0 ? undefined : hit;
        }
        const node = this.literalNodes(target)[at];
        memo.set(key, undefined);
        const made = node === undefined ? undefined : build(node, ti, depth + 1);
        // a node the budget ran out in is this snapshot's cut, not the node: another snapshot builds it again
        if (budget < 0) memo.delete(key);
        else memo.set(key, made);
        return made;
      }
      if (!isEl(n)) return undefined;
      if (--budget < 0) return undefined;
      const rawAttrs = n[1];
      const attrs: Record<string, string> = {};
      if (typeof rawAttrs === "object" && rawAttrs !== null && !Array.isArray(rawAttrs)) for (const [k, v] of Object.entries(rawAttrs)) if (typeof v === "string" || typeof v === "number") attrs[k] = String(v);
      const kids: Array<El | string> = [];
      for (const c of n.slice(2)) {
        const k = build(c, si, depth + 1);
        if (k !== undefined) kids.push(k);
      }
      const el: El = { tag: String(n[0]).toUpperCase(), attrs, kids };
      this.sizes.set(el, 1 + kids.reduce((t, k) => t + sizeOf(k), 0));
      return el;
    };
    const r = build(s.html, list.indexOf(s), 0);
    return { root: typeof r === "object" ? r : undefined, cut: budget < 0 };
  }

  /** The followed element at every snapshot, grouped by snapshot name in time order; or why the selector cannot be followed. */
  follow(selector: string): SnapshotHit[] | { unsupported: string } {
    const plan = parseSelector(selector);
    if ("unsupported" in plan) return { unsupported: plan.unsupported };
    const memo = new Map<string, El | string | undefined>();
    const groups = new Map<string, { snaps: RawSnapshot[]; timestamp: number; callId?: string }>();
    for (const s of this.order) {
      const g = groups.get(s.name) ?? { snaps: [], timestamp: s.timestamp, ...(s.callId ? { callId: s.callId } : {}) };
      g.snaps.push(s);
      g.timestamp = Math.min(g.timestamp, s.timestamp);
      groups.set(s.name, g);
    }
    const hits: SnapshotHit[] = [];
    for (const [name, g] of groups) {
      let found: { el: El; path: El[]; n: number; ctx: Ctx } | undefined;
      let cut = false;
      for (const s of g.snaps) {
        const { root, cut: wasCut } = this.root(s, memo);
        cut ||= wasCut;
        if (!root) continue;
        const ctx = indexOf(root);
        const m = run(plan.steps, root, ctx);
        if (m.length > 0) {
          found = { el: (m[0] as Match).el, path: (m[0] as Match).path, n: m.length, ctx };
          break;
        }
      }
      hits.push({ name, ...(g.callId ? { callId: g.callId } : {}), timestamp: g.timestamp, ...(found ? { state: stateOf(found.el, found.path, found.ctx) } : {}), ...(!found && cut ? { tooLarge: true } : {}), matches: found?.n ?? 0 });
    }
    return hits.sort((a, b) => a.timestamp - b.timestamp);
  }
}

// ---- the document: ids and labels

interface Ctx {
  readonly byId: Map<string, El>;
  readonly labelFor: Map<string, El[]>;
}
function indexOf(root: El): Ctx {
  const byId = new Map<string, El>();
  const labelFor = new Map<string, El[]>();
  const walk = (e: El, depth: number): void => {
    if (depth > MAX_DEPTH) return;
    const id = e.attrs["id"];
    if (id && !byId.has(id)) byId.set(id, e);
    const f = e.tag === "LABEL" ? e.attrs["for"] : undefined;
    if (f) labelFor.set(f, [...(labelFor.get(f) ?? []), e]);
    for (const k of e.kids) if (typeof k !== "string") walk(k, depth + 1);
  };
  walk(root, 0);
  return { byId, labelFor };
}

const SKIP_TEXT = new Set(["SCRIPT", "STYLE", "NOSCRIPT", "TEMPLATE", "HEAD"]);
const norm = (s: string): string => s.replace(/\s+/g, " ").trim();
function textOf(e: El, depth = 0): string {
  if (depth > MAX_DEPTH || SKIP_TEXT.has(e.tag)) return "";
  return e.kids.map((k) => (typeof k === "string" ? k : textOf(k, depth + 1))).join(" ");
}

// ---- role, name, state

const INPUT_ROLE: Record<string, string> = { button: "button", submit: "button", reset: "button", image: "button", checkbox: "checkbox", radio: "radio", range: "slider", number: "spinbutton", search: "searchbox" };
const TAG_ROLE: Record<string, string> = {
  BUTTON: "button", A: "link", H1: "heading", H2: "heading", H3: "heading", H4: "heading", H5: "heading", H6: "heading", UL: "list", OL: "list", LI: "listitem", NAV: "navigation", MAIN: "main", TABLE: "table", TR: "row", TD: "cell", TH: "columnheader",
  OPTION: "option", DIALOG: "dialog", FORM: "form", ASIDE: "complementary", ARTICLE: "article", SECTION: "region", HEADER: "banner", FOOTER: "contentinfo", TEXTAREA: "textbox", SELECT: "combobox", IMG: "img", PROGRESS: "progressbar",
};
export function roleOf(e: El): string {
  const explicit = (e.attrs["role"] ?? "").trim().split(/\s+/)[0];
  if (explicit) return explicit.toLowerCase();
  if (e.tag === "INPUT") {
    const t = (e.attrs["type"] ?? "text").toLowerCase();
    return t === "hidden" ? "" : (INPUT_ROLE[t] ?? "textbox");
  }
  if (e.tag === "A" && e.attrs["href"] === undefined) return "";
  if (e.tag === "IMG" && e.attrs["alt"] === "") return "presentation";
  return TAG_ROLE[e.tag] ?? "";
}
const NAME_FROM_CONTENT = new Set(["button", "link", "heading", "tab", "option", "menuitem", "menuitemcheckbox", "menuitemradio", "treeitem", "listitem", "cell", "columnheader", "rowheader", "row", "checkbox", "radio", "switch", "tooltip", "gridcell", "label"]);

function nameOf(e: El, path: readonly El[], ctx: Ctx, role: string): string {
  const by = (e.attrs["aria-labelledby"] ?? "").split(/\s+/).filter(Boolean).map((id) => ctx.byId.get(id)).filter((x): x is El => !!x);
  if (by.length) return norm(by.map((x) => textOf(x)).join(" "));
  const label = norm(e.attrs["aria-label"] ?? "");
  if (label) return label;
  if (e.tag === "INPUT" || e.tag === "TEXTAREA" || e.tag === "SELECT") {
    const id = e.attrs["id"];
    const labels = [...(id ? (ctx.labelFor.get(id) ?? []) : []), ...path.filter((p) => p.tag === "LABEL")];
    if (labels.length) return norm(labels.map((l) => textOf(l)).join(" "));
    const t = (e.attrs["type"] ?? "").toLowerCase();
    if (e.tag === "INPUT" && (t === "button" || t === "submit" || t === "reset")) return norm(e.attrs["value"] ?? e.attrs["__playwright_value_"] ?? "") || (t === "submit" ? "Submit" : t === "reset" ? "Reset" : "");
    return norm(e.attrs["title"] ?? e.attrs["placeholder"] ?? "");
  }
  if (e.tag === "IMG") return norm(e.attrs["alt"] ?? e.attrs["title"] ?? "");
  if (NAME_FROM_CONTENT.has(role) || e.tag === "BUTTON" || e.tag === "A") {
    const t = norm(textOf(e));
    if (t) return t;
  }
  return norm(e.attrs["title"] ?? "");
}

function stateOf(e: El, path: readonly El[], ctx: Ctx): ElementState {
  const role = roleOf(e);
  const chain = [...path, e];
  const hiddenStyle = (x: El): boolean => /(^|;)\s*(display\s*:\s*none|visibility\s*:\s*hidden)/i.test(x.attrs["style"] ?? "");
  const visible = !chain.some((x) => (x.attrs["hidden"] !== undefined && x.attrs["hidden"] !== "false") || hiddenStyle(x));
  const enabled = !(e.attrs["disabled"] !== undefined || e.attrs["aria-disabled"] === "true" || chain.some((x) => x.tag === "FIELDSET" && x.attrs["disabled"] !== undefined));
  const isField = e.tag === "INPUT" || e.tag === "TEXTAREA";
  const masked = e.tag === "INPUT" && (e.attrs["type"] ?? "").toLowerCase() === "password";
  const aria: Record<string, string> = {};
  for (const [k, v] of Object.entries(e.attrs)) if (k.startsWith("aria-")) aria[k] = v;
  return {
    role,
    name: nameOf(e, path, ctx, role),
    // the text of an input is not its value: a field shows its value in the value column only
    text: isField ? "" : norm(textOf(e)).slice(0, 200),
    ...(isField ? { value: masked ? "" : (e.attrs["__playwright_value_"] ?? e.attrs["value"] ?? "") } : {}),
    masked,
    visible,
    enabled,
    aria,
  };
}

// ---- selectors

interface Match {
  readonly el: El;
  readonly path: El[];
}
type Step =
  | { kind: "role"; role: string; name?: { text: string; mode: "exact" | "contains" } }
  | { kind: "attr"; attr: string; text: string; mode: "exact" | "contains" }
  | { kind: "text"; text: string; mode: "exact" | "contains"; ci: boolean }
  | { kind: "nth"; n: number }
  | { kind: "css"; complex: CssCompound[] };
interface CssCompound {
  readonly combinator: " " | ">" | "";
  readonly tag?: string;
  readonly id?: string;
  readonly classes: string[];
  readonly attrs: Array<{ name: string; op: "" | "=" | "^=" | "$=" | "*=" | "~="; value: string }>;
}

function splitChain(s: string): string[] {
  const out: string[] = [];
  let cur = "";
  let q = "";
  for (let i = 0; i < s.length; i++) {
    const c = s[i] as string;
    if (q) {
      cur += c;
      if (c === "\\" && i + 1 < s.length) cur += s[++i];
      else if (c === q) q = "";
    } else if (c === '"' || c === "'") {
      q = c;
      cur += c;
    } else if (c === ">" && s[i + 1] === ">") {
      out.push(cur.trim());
      cur = "";
      i++;
    } else cur += c;
  }
  out.push(cur.trim());
  return out;
}

/** `"x"i`, `"x"s`, `"x"` → text, flag */
function quoted(s: string): { text: string; flag: string } | undefined {
  const m = /^(["'])((?:\\.|(?!\1).)*)\1([is]?)$/.exec(s.trim());
  return m ? { text: (m[2] as string).replace(/\\(.)/g, "$1"), flag: m[3] as string } : undefined;
}

/** `[name="x"i]` → attr, text, flag */
function attrBox(s: string): { name: string; text: string; flag: string } | undefined {
  const m = /^\[\s*([A-Za-z_][\w-]*)\s*=\s*((["']).*\3[is]?)\s*\]$/.exec(s.trim());
  const q = m ? quoted(m[2] as string) : undefined;
  return m && q ? { name: m[1] as string, ...q } : undefined;
}

function parseCss(s: string): CssCompound[] | string {
  if (s === "" || /[,:+~]/.test(s.replace(/\[[^\]]*\]/g, ""))) return "this selector uses a CSS feature that is not followed";
  const out: CssCompound[] = [];
  const re = /\s*(>?)\s*((?:[A-Za-z][\w-]*|\*)?(?:#[\w-]+|\.[\w-]+|\[[^\]]+\])*)/y;
  let pos = 0;
  while (pos < s.length) {
    re.lastIndex = pos;
    const m = re.exec(s);
    if (!m || m[0] === "") return "this selector uses a CSS feature that is not followed";
    pos = re.lastIndex;
    const body = m[2] as string;
    if (body === "") return "this selector uses a CSS feature that is not followed";
    const c: { combinator: " " | ">" | ""; tag?: string; id?: string; classes: string[]; attrs: CssCompound["attrs"] } = { combinator: out.length === 0 ? "" : m[1] === ">" ? ">" : " ", classes: [], attrs: [] };
    const tag = /^([A-Za-z][\w-]*|\*)/.exec(body)?.[1];
    if (tag && tag !== "*") c.tag = tag.toUpperCase();
    for (const t of body.slice(tag?.length ?? 0).match(/#[\w-]+|\.[\w-]+|\[[^\]]+\]/g) ?? []) {
      if (t[0] === "#") c.id = t.slice(1);
      else if (t[0] === ".") c.classes.push(t.slice(1));
      else {
        const a = /^\[\s*([A-Za-z_][\w-]*)\s*(?:(\^=|\$=|\*=|~=|=)\s*(?:"((?:\\.|[^"])*)"|'((?:\\.|[^'])*)'|([^\s\]]+))\s*)?\]$/.exec(t);
        if (!a) return "this selector uses a CSS feature that is not followed";
        c.attrs.push({ name: a[1] as string, op: (a[2] ?? "") as CssCompound["attrs"][number]["op"], value: (a[3] ?? a[4] ?? a[5] ?? "").replace(/\\(.)/g, "$1") });
      }
    }
    out.push(c);
  }
  return out;
}

export function parseSelector(selector: string): { steps: Step[] } | { unsupported: string } {
  const no = (why: string) => ({ unsupported: `${why}` });
  const steps: Step[] = [];
  for (const part of splitChain(selector.trim())) {
    if (part === "") return no("empty");
    let m: RegExpExecArray | null;
    if ((m = /^internal:role=([\w-]+)((?:\[[^\]]*\])*)$/.exec(part))) {
      const step: Step = { kind: "role", role: (m[1] as string).toLowerCase() };
      for (const box of (m[2] as string).match(/\[[^\]]*\]/g) ?? []) {
        const a = attrBox(box);
        if (!a || a.name !== "name") return no("a role selector with an option other than name");
        step.name = { text: a.text, mode: a.flag === "s" ? "exact" : a.flag === "i" ? "contains" : "exact" };
      }
      steps.push(step);
    } else if ((m = /^internal:(testid|attr)=(\[.*\])$/.exec(part))) {
      const a = attrBox(m[2] as string);
      if (!a) return no("an attribute selector in a form that is not followed");
      steps.push({ kind: "attr", attr: a.name, text: a.text, mode: a.flag === "i" ? "contains" : "exact" });
    } else if ((m = /^internal:text=(.*)$/.exec(part))) {
      const q = quoted(m[1] as string);
      if (!q) return no("a text selector in a form that is not followed");
      steps.push({ kind: "text", text: q.text, mode: q.flag === "s" ? "exact" : "contains", ci: q.flag !== "s" });
    } else if ((m = /^text=(.*)$/.exec(part))) {
      const q = quoted(m[1] as string);
      steps.push(q ? { kind: "text", text: q.text, mode: "exact", ci: false } : { kind: "text", text: (m[1] as string).trim(), mode: "contains", ci: true });
    } else if ((m = /^nth=(-?\d+)$/.exec(part))) {
      steps.push({ kind: "nth", n: Number(m[1]) });
    } else if ((m = /^css=(.*)$/i.exec(part))) {
      const css = parseCss((m[1] as string).trim());
      if (typeof css === "string") return no(css);
      steps.push({ kind: "css", complex: css });
    } else if ((m = /^(internal:[\w-]+|xpath|id|data-testid|data-test-id|data-test|role|react|vue|_react|_vue)=/i.exec(part))) {
      return no(`a ${m[1]} selector`);
    } else {
      const css = parseCss(part);
      if (typeof css === "string") return no(css);
      steps.push({ kind: "css", complex: css });
    }
  }
  return steps.length ? { steps } : no("empty");
}

function cssMatches(c: CssCompound, e: El): boolean {
  if (c.tag && e.tag !== c.tag) return false;
  if (c.id !== undefined && e.attrs["id"] !== c.id) return false;
  if (c.classes.length) {
    const have = (e.attrs["class"] ?? "").split(/\s+/);
    if (!c.classes.every((x) => have.includes(x))) return false;
  }
  return c.attrs.every((a) => {
    const v = e.attrs[a.name];
    if (v === undefined) return false;
    return a.op === "" ? true : a.op === "=" ? v === a.value : a.op === "^=" ? v.startsWith(a.value) : a.op === "$=" ? v.endsWith(a.value) : a.op === "*=" ? v.includes(a.value) : v.split(/\s+/).includes(a.value);
  });
}
/** Does `e` (with its ancestors `path`, root first) match the complex selector `parts[..i]`, `parts[i]` being the last compound. */
function complexMatches(parts: readonly CssCompound[], i: number, e: El, path: readonly El[]): boolean {
  const c = parts[i] as CssCompound;
  if (!cssMatches(c, e)) return false;
  if (i === 0) return true;
  if (c.combinator === ">") return path.length > 0 && complexMatches(parts, i - 1, path[path.length - 1] as El, path.slice(0, -1));
  for (let k = path.length - 1; k >= 0; k--) if (complexMatches(parts, i - 1, path[k] as El, path.slice(0, k))) return true;
  return false;
}

function stepMatches(step: Exclude<Step, { kind: "nth" }>, e: El, path: readonly El[], ctx: Ctx): boolean {
  switch (step.kind) {
    case "css":
      return complexMatches(step.complex, step.complex.length - 1, e, path);
    case "attr": {
      const v = e.attrs[step.attr];
      return v !== undefined && (step.mode === "exact" ? v === step.text : v.toLowerCase().includes(step.text.toLowerCase()));
    }
    case "role": {
      const role = roleOf(e);
      if (role !== step.role) return false;
      if (!step.name) return true;
      const n = nameOf(e, path, ctx, role);
      return step.name.mode === "exact" ? n === norm(step.name.text) : n.toLowerCase().includes(norm(step.name.text).toLowerCase());
    }
    case "text": {
      const own = norm(textOf(e));
      const want = norm(step.text);
      const [a, b] = step.ci ? [own.toLowerCase(), want.toLowerCase()] : [own, want];
      if (step.mode === "exact" ? a !== b : !a.includes(b)) return false;
      // the deepest elements: none of its child elements has the text itself
      return !e.kids.some((k) => typeof k !== "string" && (step.mode === "exact" ? (step.ci ? norm(textOf(k)).toLowerCase() === b : norm(textOf(k)) === b) : (step.ci ? norm(textOf(k)).toLowerCase() : norm(textOf(k))).includes(b)));
    }
  }
}

/** Run a chain: the first step looks at every element, each later one inside the elements the step before found. */
function run(steps: readonly Step[], root: El, ctx: Ctx): Match[] {
  let current: Match[] = [{ el: root, path: [] }];
  steps.forEach((step, si) => {
    if (step.kind === "nth") {
      const i = step.n < 0 ? current.length + step.n : step.n;
      current = current[i] ? [current[i] as Match] : [];
      return;
    }
    const next: Match[] = [];
    const seen = new Set<El>();
    for (const scope of current) {
      const visit = (e: El, path: El[], depth: number, self: boolean): void => {
        if (depth > MAX_DEPTH) return;
        if (self && !seen.has(e) && stepMatches(step, e, path, ctx)) {
          seen.add(e);
          next.push({ el: e, path });
        }
        for (const k of e.kids) if (typeof k !== "string") visit(k, [...path, e], depth + 1, true);
      };
      // the first step may match the root itself; a later step looks only below the match
      visit(scope.el, scope.path, 0, si === 0);
    }
    current = next;
  });
  return current;
}
