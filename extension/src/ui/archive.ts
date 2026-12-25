// The Archive (kton.briefing.key, off by default): a pane of its own, closed at first, with the views the window opens by
// itself, the decisions and the messages. A window that names the key of the one who briefs its person has no Inbox and no Decisions
// pane, and Home has no count of messages. Everything stays readable here: closed threads and taken decisions too. Pure (no VS Code).
import type { TreeNode } from "./host.js";
import { CHANGES_HEADING, RISK_HEADING, detailsBlock, esc, pageShell, parseOptions, proposalText, saysUnder, signerLabel } from "./pages.js";
import { messageLabel, type Row } from "./queries.js";
import { ageText } from "./waiting.js";

/** A key id as claims carry it: 16 hex digits. */
export const isKeyId = (s: string | undefined): boolean => /^[0-9a-f]{16}$/i.test(s ?? "");

/** So many of the newest views stand in the open; the older ones are one level down. */
export const VIEWS_SHOWN_FIRST = 5;
/** So many rows a page shows at first; "Show all" shows the rest. */
export const PAGE_ROWS = 200;

/** The pane's rows: the views (newest first, as given), then the two pages. No counts: nothing here waits for the person. */
export function archiveNodes(views: readonly TreeNode[], open: { readonly decisions: string; readonly messages: string }): TreeNode[] {
  const older = views.slice(VIEWS_SHOWN_FIRST);
  return [
    ...(views.length
      ? [{ id: "archive:views", label: "Briefings", children: [...views.slice(0, VIEWS_SHOWN_FIRST), ...(older.length ? [{ id: "archive:older", label: "Older", collapsed: true, children: older }] : [])] }]
      : []),
    { id: "archive:decisions", label: "Decisions", tooltip: "Every decision: the waiting ones first, then those taken", command: { id: open.decisions, args: [] } },
    { id: "archive:messages", label: "Messages", tooltip: "Every message, also of closed threads", command: { id: open.messages, args: [] } },
  ];
}

/** One line of an Archive page. */
export interface ArchiveRow {
  readonly id: string;
  readonly title: string;
  readonly from: string;
  readonly state: string;
  readonly when?: string;
  /** for the page's filter: the rows of the first choice */
  readonly first: boolean;
}

const newestFirst = (a: Row, b: Row): number => (Date.parse(b["when"] ?? "") || 0) - (Date.parse(a["when"] ?? "") || 0);

/** Every message, newest first; `closed`: whether its thread has ended; `mine`: whether it names this person. */
export function messageRows(messages: readonly Row[], closed: (m: Row) => boolean, mine: (m: Row) => boolean): ArchiveRow[] {
  return [...messages].sort(newestFirst).map((m) => ({ id: m["msg"] ?? "", title: messageLabel(m), from: signerLabel(m["from"], m["fromTier"]), state: closed(m) ? "closed" : "open", ...(m["when"] ? { when: m["when"] } : {}), first: mine(m) }));
}

/** What a taken decision chose: the option's label, else its word, else the outcome. */
export function chosen(proposal: Row, decides: Row): string {
  const c = decides["choice"] ?? "";
  const o = parseOptions(proposal["options"]).find((x) => x.id === c);
  return o ? `${o.id} · ${o.label}` : c || (decides["outcome"] ?? "").replace(/^.*[/#]/, "");
}

/** The waiting decisions first (as given: oldest first), then the taken ones, the last taken first. */
export function decisionRows(waiting: readonly Row[], taken: ReadonlyArray<{ readonly proposal: Row; readonly decides: Row }>): ArchiveRow[] {
  const row = (p: Row, state: string, first: boolean, when: string | undefined): ArchiveRow => ({ id: p["msg"] ?? "", title: p["title"] ?? "(no title)", from: signerLabel(p["from"], p["fromTier"]), state, ...(when ? { when } : {}), first });
  return [
    ...waiting.map((p) => row(p, "waiting", true, p["when"])),
    ...[...taken].sort((a, b) => newestFirst(a.decides, b.decides)).map(({ proposal, decides }) => row(proposal, chosen(proposal, decides), false, decides["when"])),
  ];
}

export interface ArchivePage {
  readonly title: string;
  readonly intro: string;
  /** the columns after the title */
  readonly columns: readonly [string, string, string];
  /** the filter's two choices: the rows marked `first`, and all; which one stands at first */
  readonly filter: { readonly first: string; readonly all: string; readonly start: "first" | "all" };
  readonly rows: readonly ArchiveRow[];
  readonly now: number;
  readonly asOf: string;
}

const STYLE = `.arch{max-width:900px} .arch table{width:100%;table-layout:fixed} .arch th{font-weight:normal;color:var(--wb-muted)} .arch th:first-child{width:50%}
.arch a{color:var(--vscode-textLink-foreground);cursor:pointer} .arch select{font:inherit;color:var(--vscode-dropdown-foreground);background:var(--vscode-dropdown-background);border:1px solid var(--vscode-dropdown-border,var(--vscode-panel-border));padding:3px 6px;margin:10px 0}
@media (max-width:600px){.arch table,.arch tbody,.arch tr,.arch td{display:block;width:auto} .arch tr:first-child{display:none} .arch tr{border-bottom:1px solid var(--vscode-panel-border);padding:6px 0} .arch td{border:0;padding:0 0 2px} .arch td+td{display:inline;color:var(--wb-muted)} .arch td+td:not(:last-child)::after{content:" · "}}
.arch tr[hidden]{display:none}`;

/**
 * A page of the Archive: one table, a filter, a click opens the row. It posts {kind: "open", id}; the controller checks the id.
 * The filter, "Show all" and the place on the page are the tab's state: kept when it was hidden and when it is drawn again.
 * A row's link names a place that is not there: at a click on a plain "#" VS Code scrolls the page to its top.
 */
export function archivePage(p: ArchivePage, nonce: string): string {
  const line = (r: ArchiveRow, i: number): string =>
    `<tr data-row="${i}" data-first="${r.first ? "1" : "0"}"><td><a href="#open" data-open="${esc(r.id)}">${esc(r.title)}</a></td><td>${esc(r.from)}</td><td>${esc(r.state)}</td><td title="${esc(r.when ?? "")}">${esc(ageText(r.when, p.now) || "–")}</td></tr>`;
  const opt = (v: "first" | "all"): string => `<option value="${v}"${p.filter.start === v ? " selected" : ""}>${esc(p.filter[v])}</option>`;
  const body = `<div class="arch"><div class="muted">Archive</div><h1>${esc(p.title)}</h1><div class="muted">${esc(p.intro)} As of ${esc(p.asOf)} UTC.</div>
<select id="filter" data-testid="archive-filter" aria-label="Show">${opt("first")}${opt("all")}</select>
<table data-testid="archive-rows"><tr><th>${esc(p.title.replace(/s$/, ""))}</th>${p.columns.map((c) => `<th>${esc(c)}</th>`).join("")}</tr>${p.rows.map(line).join("")}</table>
<div class="muted" id="none" data-testid="archive-none" hidden>Nothing here.</div><button id="more" data-testid="archive-more" hidden></button></div>`;
  const script = `const vscode=acquireVsCodeApi();const rows=[...document.querySelectorAll('tr[data-row]')];const f=document.getElementById('filter');const more=document.getElementById('more');const was=vscode.getState()||{};let all=was.all===true;if(was.filter==='first'||was.filter==='all')f.value=was.filter;
const keep=()=>vscode.setState({filter:f.value,all,top:window.scrollY});
const draw=()=>{const hit=rows.filter((r)=>f.value==='all'||r.dataset.first==='1');const show=new Set(all?hit:hit.slice(0,${PAGE_ROWS}));for(const r of rows)r.hidden=!show.has(r);document.getElementById('none').hidden=hit.length>0;more.hidden=show.size===hit.length;more.textContent='Show all '+hit.length;};
f.addEventListener('change',()=>{all=false;draw();keep();});more.addEventListener('click',()=>{all=true;draw();keep();});window.addEventListener('scroll',keep,{passive:true});
document.addEventListener('click',(e)=>{const a=e.target&&e.target.closest&&e.target.closest('a[data-open]');if(a){e.preventDefault();vscode.postMessage({kind:'open',id:a.dataset.open});}});draw();if(was.top>0)window.scrollTo(0,was.top);`;
  return pageShell(p.title, body, nonce, script, STYLE);
}

/** A decision that was taken, read only: the question, its options with the chosen one marked, who took it and when. */
export function takenPage(proposal: Row, decides: readonly Row[], nonce: string): string {
  const picks = new Set(decides.map((d) => d["choice"] ?? ""));
  const opts = parseOptions(proposal["options"])
    .map((o) => `<div class="opt" data-testid="option-${esc(o.id)}"><div><b>${esc(o.id)} · ${esc(o.label)}</b>${picks.has(o.id) ? '<span class="rec" data-testid="chosen">chosen</span>' : ""}<div class="muted">${esc(o.consequence ?? "")}</div></div></div>`)
    .join("");
  const taken = decides
    .map((d) => `<div class="box" data-testid="taken"><b>${esc(chosen(proposal, d))}</b> · ${esc(signerLabel(d["by"], d["byTier"]))} · ${esc(d["when"] ?? "")}${d["text"] ? `<div>${esc(d["text"])}</div>` : ""}</div>`)
    .join("");
  return pageShell(
    proposal["title"] ?? "Decision",
    `<h1>${esc(proposal["title"] ?? "Decision")}</h1>
<div class="muted">${esc(proposal["area"] ?? "")} · from ${esc(signerLabel(proposal["from"], proposal["fromTier"]))} · ${esc(proposal["when"] ?? "")}</div>
<div class="muted" data-testid="taken-note">This decision was taken. It can be read here, not changed.</div>
${taken}
${proposalText(proposal)}
${saysUnder(CHANGES_HEADING, "changes", proposal["changes"])}
${opts ? `<div class="box"><b>Options</b>${opts}</div>` : ""}
${proposal["why"] ? `<div class="muted para" data-testid="why">Why: ${esc(proposal["why"])}</div>` : ""}
${saysUnder(RISK_HEADING, "risk", proposal["risk"])}
${detailsBlock(proposal)}`,
    nonce,
  );
}
