// The Decisions view: the decisions waiting for this person, each with its options (the recommended one starred) and its
// acts (Reject, Answer differently, Open the lane's session) behind Actions…. A click on an option opens the one person sign
// dialog; nothing in this view signs by itself. Pure (no VS Code): the controller gives the rows and their acts.
import type { TreeNode } from "./host.js";
import type { Row } from "./queries.js";
import { parseOptions, signerLabel } from "./pages.js";
import { ageText } from "./waiting.js";

/** A click on an option: (proposal, option id) -> the sign dialog. */
export const DECIDE_OPTION_CMD = "ktonWorkbench.decideOption";
/** `Actions…` on a decision row: the pick of its acts. */
export const DECISION_ACTIONS_CMD = "ktonWorkbench.decisionActions";
/** The decision rows' contextValue: they have `Actions…`. */
export const DECISION_ROW = "decision";

/** What can be done on a decision besides choosing an option. */
export type DecisionAct = { readonly kind: "reject" } | { readonly kind: "answer" } | { readonly kind: "session"; readonly lane: string };

/** An act as the pick and the row's tooltip name it. */
export function actLabel(a: DecisionAct): string {
  return a.kind === "reject" ? "Reject…" : a.kind === "answer" ? "Answer differently…" : `Open the lane's session: ${a.lane}`;
}

export interface DecisionsViewInput {
  /** the open decisions for this person, in the window's areas, oldest first (Workbench.openDecisions) */
  readonly decisions: readonly Row[];
  readonly now: number;
  /** the acts of a decision (only those that would not be refused) */
  acts(row: Row): readonly DecisionAct[];
  /**
   * The package views that apply to the decision (its review-view and record-view entries), as Home shows them under it: a
   * review view that names its control is where the decision is taken, and an option click goes through it too.
   */
  slots?(row: Row): readonly TreeNode[];
  /** why the decision has no Open the lane's session (its signer has no session here): a muted row, no act; absent: none */
  noSession?(row: Row): { readonly label: string; readonly tooltip: string } | undefined;
  /** why decisions cannot be read in this window (no admitted package brings their queries) */
  readonly notRead?: string;
  /** why this window cannot sign a decision (no person key): the options are shown, disabled */
  readonly cannotSign?: string;
}

/** The view's rows: one per decision, its options below it; an empty view and a window without decisions say so. */
export function decisionsViewNodes(v: DecisionsViewInput): TreeNode[] {
  if (v.notRead) return [{ id: "dv:not-read", label: v.notRead }];
  if (!v.decisions.length) return [{ id: "dv:none", label: "No decisions waiting for you" }];
  return v.decisions.map((d) => decisionNode(d, v));
}

function decisionNode(d: Row, v: DecisionsViewInput): TreeNode {
  const msg = d["msg"] ?? "";
  const title = d["title"] || "(no title)";
  const opts = parseOptions(d["options"]);
  const acts = v.acts(d);
  const answers = acts.some((a) => a.kind === "answer");
  // never invented: a proposal without an option list shows none, and points at Answer differently where it is offered
  const children: TreeNode[] = opts.length
    ? opts.map((o): TreeNode => {
        const rec = o.id === d["recommended"];
        return {
          id: `dv:${msg}:${o.id}`,
          label: `${o.id} · ${o.label}`,
          ...(rec ? { description: "recommended", icon: "star-full" } : {}),
          accessibilityLabel: `${o.id} · ${o.label}${rec ? ", recommended" : ""}`,
          ...(v.cannotSign
            ? { disabled: true, tooltip: v.cannotSign }
            : { tooltip: `${o.consequence ? `${o.consequence}\n` : ""}Click: opens the sign dialog "Sign: ${o.label} on ${title}". Nothing is signed before you press Sign there.`, command: { id: DECIDE_OPTION_CMD, args: [msg, o.id] } }),
        };
      })
    : [{ id: `dv:${msg}:no-options`, label: "No options in this proposal", ...(answers ? { tooltip: "Actions… → Answer differently… to answer it in your own words" } : {}) }];
  // the package views for this decision, as on Home (ids kept apart from Home's: each tree has its own)
  for (const n of v.slots?.(d) ?? []) children.push({ ...n, id: `dv:${n.id}` });
  // the proposer's lane has no session here: said in a muted row (no command), never offered as an act
  const none = v.noSession?.(d);
  if (none) children.push({ id: `dv:${msg}:no-session`, label: none.label, tooltip: none.tooltip, icon: "circle-slash" });
  const line = [d["area"] ?? "", ageText(d["when"], v.now), `from ${signerLabel(d["from"], d["fromTier"])}`].filter(Boolean).join(" · ");
  const tip = [d["text"] ?? "", d["why"] ? `Why: ${d["why"]}` : "", acts.length ? `Actions…: ${acts.map(actLabel).join(", ")}` : ""].filter(Boolean).join("\n");
  return {
    id: `dv:${msg}`,
    label: title,
    description: line,
    ...(tip ? { tooltip: tip } : {}),
    children,
    ...(acts.length ? { contextValue: DECISION_ROW } : {}),
    accessibilityLabel: `${title}, ${line}, ${opts.length ? `${opts.length} option${opts.length === 1 ? "" : "s"}` : "no options"}${acts.length ? `; actions: ${acts.map(actLabel).join(", ")}` : ""}`,
  };
}

/** The badge's tooltip: what its count counts. */
export function decisionsBadgeTooltip(n: number): string {
  return n ? `${n} decision${n === 1 ? "" : "s"} waiting for you` : "";
}
