// HTML of the panels (pure functions; tested without VS Code). Every value is escaped. Every page gets
// the host-owned CSP: default-src 'none', the style and the one script by nonce, connect-src 'none',
// no 'unsafe-inline' anywhere and no style= attributes. Scripts only post intents back to the shell.
// Elements a test needs carry a stable data-testid.

import type { Row } from "./queries.js";
import { idOf, kindOf } from "./queries.js";
import { commitLineText, commitSectionHtml, isCommitField } from "./commits.js";
import { isProseField, isRefField, refLineText, refLinesHtml, refsSectionHtml, REFS_STYLE, type RefLine } from "./refs.js";
import type { NoteAsk, SignPlan } from "../sign.js";
import type { ShownSigner } from "../identity.js";
import type { TemplateInfo } from "../transport/port.js";

export function esc(s: string): string {
  return s.replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" })[c] ?? c);
}

/** The CSP every shell page carries (asserted for each page in test/pages.test.ts). */
export function csp(nonce: string): string {
  return `default-src 'none'; style-src 'nonce-${nonce}'; script-src 'nonce-${nonce}'; connect-src 'none'; img-src 'none'; form-action 'none'; base-uri 'none'`;
}

/**
 * The muted colour of every shell page: the theme's descriptionForeground; for a theme that sets it equal to the foreground
 * (listed by id in MIX_THEMES), the foreground mixed toward the background. Not opacity (it would fade links and icons inside muted
 * text). In high contrast nothing is muted (the wording carries it). The same token as media/workbench/design/workbench.css.
 * VS Code puts the theme id on the webview's body (data-vscode-theme-id).
 */
export const MIX_THEMES: readonly string[] = ["Light Modern", "Default Light Modern"];
export const MUTED_STYLE = `:root{--wb-muted:var(--vscode-descriptionForeground,#616161)} ${MIX_THEMES.map((id) => `body[data-vscode-theme-id='${id}']`).join(",")}{--wb-muted:color-mix(in srgb,var(--vscode-foreground,#3b3b3b) 72%,var(--vscode-editor-background,#ffffff))} body.vscode-high-contrast,body.vscode-high-contrast-light{--wb-muted:var(--vscode-foreground)}`;

const STYLE = `${MUTED_STYLE}
body{font-family:var(--vscode-font-family);color:var(--vscode-foreground);background:var(--vscode-editor-background);padding:12px 18px;line-height:1.5;overflow-wrap:anywhere}
h1{font-size:18px;margin:0 0 8px} h2{font-size:15px} .muted{color:var(--wb-muted)} .box{border:1px solid var(--vscode-panel-border);border-radius:6px;padding:10px 12px;margin:10px 0}
.opt{display:flex;gap:10px;align-items:flex-start;margin:6px 0} .opt > *{min-width:0} .rec{font-size:11px;border:1px solid currentColor;border-radius:4px;padding:0 5px;margin-left:6px;white-space:nowrap}
button{font:inherit;max-width:100%;text-align:left;padding:4px 12px;border-radius:4px;border:1px solid var(--vscode-button-border,transparent);background:var(--vscode-button-background);color:var(--vscode-button-foreground);cursor:pointer}
button.secondary{background:var(--vscode-button-secondaryBackground);color:var(--vscode-button-secondaryForeground)}
button:disabled,textarea:disabled,input:not([type=radio],[type=checkbox]):disabled,select:disabled{opacity:.5;cursor:default}
input:not([type=radio],[type=checkbox]),textarea{font:inherit;padding:4px 6px;background:var(--vscode-input-background);color:var(--vscode-input-foreground);border:1px solid var(--vscode-input-border,var(--vscode-panel-border))} ::placeholder{color:var(--vscode-input-placeholderForeground);opacity:1}
select{font:inherit;padding:4px 6px;background:var(--vscode-dropdown-background);color:var(--vscode-dropdown-foreground);border:1px solid var(--vscode-dropdown-border,var(--vscode-panel-border))}
a:focus,input:focus,textarea:focus,select:focus{outline-color:var(--vscode-focusBorder)}
button:focus-visible,summary:focus-visible{outline:2px solid var(--vscode-focusBorder);outline-offset:2px}
[tabindex="0"]:focus-visible{outline:2px solid var(--vscode-focusBorder);outline-offset:0}
#conds li{margin:4px 0} #conds button{margin-left:8px} .cond-new{display:flex;flex-wrap:wrap;gap:8px;align-items:center} .cond-new > *{max-width:100%;box-sizing:border-box}
table{border-collapse:collapse;max-width:100%} td,th{border-bottom:1px solid var(--vscode-panel-border);padding:4px 8px;text-align:left;vertical-align:top} code{font-family:var(--vscode-editor-font-family)}
label.field{display:block;margin:8px 0} label.field span{display:block} input[type=text],textarea{width:100%;max-width:640px;box-sizing:border-box}
.error{color:var(--vscode-errorForeground)} .confirm{display:flex;gap:8px;align-items:center;margin:12px 0} .actions{display:flex;gap:8px}
img.art-img{max-width:100%;border:1px solid var(--vscode-panel-border)} .para{white-space:pre-line} h2.said{margin:14px 0 2px} .para + label.field{margin-top:14px} @media(max-width:520px){.opt{flex-direction:column-reverse;gap:4px;margin:12px 0}} details{margin:12px 0} summary{cursor:pointer} pre.box{white-space:pre-wrap;font-family:var(--vscode-editor-font-family)} .outcome{margin-top:10px;font-weight:600}
.warn{color:var(--vscode-editorWarning-foreground,#bf8803)} .nw{white-space:nowrap}`;


/** A 64-hex hash is shown as 8 hex (mono, the full value in the tooltip and for a screen reader; a click or Enter copies it). */
export function hashChip(full: string): string {
  const m = /^(?:https:\/\/kton\.dev\/o\/|sha256:)?([0-9a-f]{64})$/.exec(full);
  if (!m) return esc(full);
  return `<span class="hash mono" tabindex="0" role="button" title="${esc(full)}" data-copy="${esc(full)}">sha256:${m[1]?.slice(0, 8)}…<span class="hide"> ${esc(full)}</span></span>`;
}

/** A text with its 64-hex hashes (and kton.dev/o/ IRIs) shown as hash chips; the rest is escaped as it is. */
export function shortenHashes(text: string): string {
  let out = "";
  let at = 0;
  for (const m of text.matchAll(/(?:https:\/\/kton\.dev\/o\/|sha256:)[0-9a-f]{64}(?![0-9a-f])/g)) {
    out += esc(text.slice(at, m.index)) + hashChip(m[0]);
    at = (m.index ?? 0) + m[0].length;
  }
  return out + esc(text.slice(at));
}

/** The page script that copies a hash chip's full value (click or Enter). */
const COPY_JS = "document.addEventListener('click',(e)=>{const h=e.target&&e.target.closest&&e.target.closest('[data-copy]');if(h&&navigator.clipboard)navigator.clipboard.writeText(h.dataset.copy);});document.addEventListener('keydown',(e)=>{const h=e.target&&e.target.closest&&e.target.closest('[data-copy]');if(h&&e.key==='Enter'&&navigator.clipboard)navigator.clipboard.writeText(h.dataset.copy);});";
export const HASH_STYLE = ".hash{font-family:var(--vscode-editor-font-family);font-size:12px;cursor:copy;border-bottom:1px dotted var(--wb-muted);white-space:nowrap} .hide{position:absolute;width:1px;height:1px;overflow:hidden;clip:rect(0 0 0 0);white-space:nowrap}";

export function pageShell(title: string, body: string, nonce: string, script = "", style = ""): string {
  return page(title, body, nonce, script, style);
}

function page(title: string, body: string, nonce: string, script = "", style = ""): string {
  return `<!doctype html><html lang="en"><head><meta charset="utf-8">
<meta http-equiv="Content-Security-Policy" content="${csp(nonce)}">
<title>${esc(title)}</title>
<style nonce="${nonce}">${STYLE}${style}</style></head><body>${body}${script ? `<script nonce="${nonce}">${script}</script>` : ""}</body></html>`;
}

export interface DecisionOption {
  readonly id: string;
  readonly label: string;
  readonly consequence?: string;
}

/** The options field of a proposal: a JSON array of {id, label, consequence}. Anything else: no options. */
export function parseOptions(raw: string | undefined): DecisionOption[] {
  if (!raw) return [];
  try {
    const v = JSON.parse(raw) as unknown;
    if (!Array.isArray(v)) return [];
    return v
      .filter((o): o is Record<string, unknown> => typeof o === "object" && o !== null)
      .filter((o) => typeof o["id"] === "string" && typeof o["label"] === "string")
      .map((o) => ({ id: String(o["id"]), label: String(o["label"]), ...(typeof o["consequence"] === "string" ? { consequence: o["consequence"] } : {}) }));
  } catch {
    return [];
  }
}

/** A signer as the trust config names it, or "unknown signer" when the view gives no tier for it. */
export function signerLabel(label: string | undefined, tier: string | undefined): string {
  return label && tier ? `${label} (${tier})` : "unknown signer";
}

/** What "linked" means, for the record box's tooltip. */
export const LINKED_TOOLTIP = "linked = both keys signed that they belong together, not withdrawn";

/**
 * Why a recorded decides is no decision (decisions@1 revision 3: a person key, the proposal's decider, or a key linked
 * to the decider decides). With names when the signer and the proposal's decider are known, else the general rule.
 */
export function notADecision(signer: string | undefined, decider: string | undefined): string {
  const d = (decider ?? "").trim();
  if (signer && d) return `Not a decision: ${signer} is not a person key, and not ${d} or a key linked to it.`;
  return "Not a decision: only a person key, the decider, or a key linked to the decider decides.";
}

export const RULES_LABEL = "Rules are shown for information only: they are not enforced until the cockpit's rule gate exists.";

export interface DecisionView {
  /** Why signing is not possible in this window (no person key, no identity file), if it is not. */
  readonly cannotSign?: string;
  /** Claims of the decision's template about this proposal by signers that are not a person: records. */
  readonly records?: readonly Row[];
  /** Which template a decision here signs and why, or why none can be signed (the proposal's vocabulary is not installed). */
  readonly decidesWith?: { readonly template: string; readonly why: string } | { readonly cannot: string };
  /**
   * The decision's template has a `conditions` field: the page lets the person add conditions to the chosen option, each
   * {text, owner, when} with `when` one of these values (sent as a JSON list in the field; the dialog shows them).
   */
  readonly conditions?: { readonly when: readonly string[] };
  /** The outcome an option signs, from the decision template (Workbench optionOutcome); absent: the intent carries none. */
  readonly optionOutcome?: string;
  /**
   * The person answers on the page (a window with kton.briefing.key): options to choose from, none chosen beforehand, and one
   * Sign, off until one is chosen, in place of a button per option. The sign dialog then shows the answer again.
   */
  readonly answer?: {
    /** the decision's template has a field a comment is signed in: the page has a comment field */
    readonly comment: boolean;
    /** the template takes an answer that is none of the options */
    readonly differently: boolean;
    /** a comment typed here before and not signed: it is back in the field, and the page says so */
    readonly draft?: string;
    /** the window has not read yet what a decision here can take: the answer is off, and the page is drawn again when it has */
    readonly reading?: boolean;
  };
}

/** A proposal's own words: its paragraphs stay. */
export const proposalText = (row: Row): string => `<div class="box para" data-testid="proposal-text">${esc(row["text"] ?? "")}</div>`;

/** What a proposal says in a field of its own (a query's column; not every package has it), under its heading; nothing when it says nothing. */
export const saysUnder = (heading: string, id: string, said: string | undefined): string =>
  (said ?? "").trim() ? `<h2 class="said">${heading}</h2><div class="para" data-testid="${id}">${esc((said ?? "").trim())}</div>` : "";
export const CHANGES_HEADING = "What changes";
export const RISK_HEADING = "If the recommendation is wrong";

/** After the options: the recommended one with its reason (the reason alone, under Why, when none is recommended), and the risk. */
export const adviceOf = (row: Row): string => {
  const best = parseOptions(row["options"]).find((o) => o.id === row["recommended"]);
  const why = (row["why"] ?? "").trim();
  const head = best ? `Recommended: ${esc(best.id)} · ${esc(best.label)}` : "Why";
  return `${best || why ? `<h2 class="said">${head}</h2>${why ? `<div class="para" data-testid="why">${esc(why)}</div>` : ""}` : ""}${saysUnder(RISK_HEADING, "risk", row["risk"])}`;
};

/** What a decision does not need read first, closed: the proposal's full text and what the window adds. The closed line names a full text: it is the proposer's own words. */
export const detailsBlock = (row: Row, more = ""): string => {
  const full = (row["fullText"] ?? "").trim();
  return full || more ? `<details data-testid="details"><summary>${full ? "Full text and details" : "Details"}</summary>${full ? `<div class="para" data-testid="full-text">${esc(full)}</div>` : ""}${more}</details>` : "";
};

/** Screen 3: a decision with its options. A button posts a sign intent; the shell opens the sign dialog. */
export function decisionPage(row: Row, nonce: string, view: DecisionView = {}): string {
  const id = idOf(row["msg"] ?? "");
  const opts = parseOptions(row["options"]);
  const rec = row["recommended"];
  const cannot = view.cannotSign ?? (view.decidesWith && "cannot" in view.decidesWith ? view.decidesWith.cannot : undefined);
  const off = cannot || view.answer?.reading ? " disabled" : "";
  const list = opts
    .map(
      (o) => `<div class="opt" data-testid="option-${esc(o.id)}"><button data-choice="${esc(o.id)}" data-testid="choose-${esc(o.id)}" aria-label="Choose ${esc(o.id)}"${off}>Choose ${esc(o.id)}</button>
<div><b>${esc(o.id)} · ${esc(o.label)}</b>${o.id === rec ? '<span class="rec" data-testid="recommended">recommended</span>' : ""}<div class="muted" data-testid="consequence-${esc(o.id)}">${esc(o.consequence ?? "")}</div></div></div>`,
    )
    .join("");
  const advice = adviceOf(row);
  // before Sign… where the page has it; where a click on an option opens the sign dialog at once, above the options
  const conditions = view.conditions && !cannot ? `<div class="box" data-testid="conditions"><b>Conditions</b> <span class="muted">${view.answer ? "(optional: what must hold for the option you choose; signed with it)" : "(optional). Read the options below first. Choosing one opens the sign dialog, so add your conditions before you choose."}</span><ol id="conds" data-testid="conditions-list"></ol>
<div class="cond-new"><input id="cond-text" data-testid="condition-text" placeholder="Condition" aria-label="Condition"> <input id="cond-owner" data-testid="condition-owner" placeholder="Owner (lane or person)" aria-label="Owner"> <select id="cond-when" data-testid="condition-when" aria-label="When">${view.conditions.when.map((w) => `<option value="${esc(w)}">${esc(w)}</option>`).join("")}</select> <button id="cond-add" class="secondary" data-testid="condition-add">Add condition</button></div></div>` : "";
  const choice = view.answer ? answerForm(opts, rec, view.answer, off, conditions, advice) : "";
  const records = (view.records ?? [])
    .map((r) => `<div class="box" data-testid="agent-record">Recorded by ${esc(signerLabel(r["by"], r["byTier"]))}: <b>${esc(r["choice"] ?? r["outcome"] ?? "")}</b>. <span class="muted" title="${esc(LINKED_TOOLTIP + (row["deciderKey"] ? `; ${row["decider"] ?? ""} = key ${row["deciderKey"]}` : ""))}">${esc(notADecision(r["by"], row["decider"]))}</span></div>`)
    .join("");
  // information only
  const info = `<div class="box" data-testid="guard"><b>Rules</b><div class="muted">${esc(RULES_LABEL)}</div></div>
${view.decidesWith && "template" in view.decidesWith ? `<div class="muted" data-testid="decides-with">A decision here signs <b>${esc(view.decidesWith.template)}</b>: ${esc(view.decidesWith.why)}.</div>` : ""}
`;
  const hint = cannot ? "" : `<div class="muted">${view.answer ? "Sign…" : "Choosing"} opens the sign dialog. Nothing is signed before you confirm there and press Sign.</div>`;
  // what stops the person or changes what is signed stands above the choice, never in the details
  const body = `<h1>${esc(row["title"] ?? "Decision")}</h1>
<div class="muted">${esc(row["area"] ?? "")} · from ${esc(signerLabel(row["from"], row["fromTier"]))} · ${esc(row["when"] ?? "")} · ${/^(?:https:\/\/kton\.dev\/o\/|sha256:)?[0-9a-f]{64}$/.test(id) ? hashChip(id) : `<code>${esc(id)}</code>`}</div>
${proposalText(row)}
${saysUnder(CHANGES_HEADING, "changes", row["changes"])}
${cannot ? `<div class="error" data-testid="cannot-sign">${esc(cannot)}</div>` : ""}
${view.answer ? "" : conditions}
${choice || `<div class="box"><b>Options</b>${list || '<div class="muted">This proposal has no options.</div>'}${opts.length ? hint : ""}</div>${advice}`}
${records}
${view.answer ? hint : ""}
${detailsBlock(row, info)}`;
  // a condition typed but not added yet goes with the choice too: the person believes it is in (extra() adds it). A number is given once.
  const conds = view.conditions && !cannot
    ? `const conds=[];let given=0;let saved=()=>{};const ol=document.getElementById('conds');const draw=()=>{ol.textContent='';conds.forEach((c,i)=>{const li=document.createElement('li');li.dataset.condition=String(i);li.textContent=c.text+(c.owner?' · owner '+c.owner:'')+(c.when?' · '+c.when:'');const x=document.createElement('button');x.textContent='Remove';x.className='secondary';x.dataset.testid='condition-remove';x.addEventListener('click',()=>{conds.splice(i,1);draw();});li.append(x);ol.append(li);});};const addTyped=()=>{const t=document.getElementById('cond-text');const text=t.value.trim();if(!text)return;const owner=document.getElementById('cond-owner').value.trim();const when=document.getElementById('cond-when').value;conds.push(Object.assign({id:'c'+(++given),text},owner?{owner}:{},when?{when}:{}));t.value='';document.getElementById('cond-owner').value='';draw();saved();};document.getElementById('cond-add').addEventListener('click',addTyped);const extra=()=>{addTyped();return conds.length?{conditions:JSON.stringify(conds)}:{};};`
    : "const extra=()=>({});";
  const script = `const vscode=acquireVsCodeApi();${COPY_JS}${conds}const intent=(choice)=>({kind:'sign',about:${JSON.stringify(id)},fields:Object.assign({answers:${JSON.stringify(id)}${view.optionOutcome !== undefined ? `,outcome:${JSON.stringify(view.optionOutcome).replace(/</g, "\\u003c")}` : ""},choice},extra())});${view.answer ? (cannot ? "" : answerJs(nonce, !!view.conditions)) : "for(const b of document.querySelectorAll('button[data-choice]')){b.addEventListener('click',()=>vscode.postMessage(intent(b.dataset.choice)));}" + (view.conditions && !cannot ? conditionsKeptJs(nonce) : "")}`;
  return page(row["title"] ?? "Decision", body, nonce, script, HASH_STYLE + (view.answer ? ANSWER_STYLE : ""));
}

const ANSWER_STYLE = " fieldset.choices{border:0;margin:12px 0 0;padding:0} fieldset.choices legend{font-weight:600;padding:0} label.choice{display:flex;gap:8px;align-items:flex-start;margin:8px 0} label.choice > span{min-width:0} .answer-actions{display:flex;flex-wrap:wrap;gap:8px;margin:8px 0}";

/** The answer on the page: the options as radio buttons (none chosen, the recommended one only marked), the conditions, the comment, and Sign. */
function answerForm(opts: ReturnType<typeof parseOptions>, rec: string | undefined, a: NonNullable<DecisionView["answer"]>, off: string, conditions: string, advice: string): string {
  const radios = opts
    .map((o) => `<label class="choice" data-testid="option-${esc(o.id)}"><input type="radio" name="choice" value="${esc(o.id)}" data-testid="choose-${esc(o.id)}"${off}><span><b>${esc(o.id)} · ${esc(o.label)}</b>${o.id === rec ? '<span class="rec" data-testid="recommended">recommended</span>' : ""}<span class="muted" data-testid="consequence-${esc(o.id)}"><br>${esc(o.consequence ?? "")}</span></span></label>`)
    .join("");
  const draft = a.comment ? (a.draft ?? "") : "";
  const reading = a.reading ? '<div class="muted" data-testid="answer-reading">You can answer here in a moment: the window is still reading what a decision can take.</div>' : "";
  return `<fieldset class="choices" data-testid="choices"><legend>Your choice</legend>${radios || '<div class="muted">This proposal has no options.</div>'}</fieldset>
${advice}${reading}${conditions}${a.comment ? `<label class="field"><span>Comment (optional)</span><textarea id="comment" rows="3" data-testid="answer-comment"${off}>${esc(draft)}</textarea></label>${draft ? '<div class="muted" id="kept" data-testid="comment-kept">You typed this comment before. It is not signed yet.</div>' : ""}` : ""}
<div class="answer-actions">${opts.length ? '<button id="sign" type="button" data-testid="answer-sign" disabled>Sign…</button>' : ""}${a.differently ? `<button id="differently" type="button" class="secondary" data-testid="answer-differently"${off}>Answer differently…</button>` : ""}</div>${conditions && a.differently ? '<div class="error" id="differently-stop" role="status" data-testid="differently-stop" hidden>Conditions go with an option. Remove them, or choose an option.</div>' : ""}`;
}

/**
 * Sign is on once an option is chosen. Every change of the comment goes to the window, which keeps it until it is signed.
 * VS Code throws a hidden page away (the sign dialog hides this one) and builds it again from the same html: what was typed
 * since is kept as the page's state, under this html's nonce. A page drawn anew takes the window's kept comment instead.
 */
const answerJs = (nonce: string, conditions: boolean): string => `const chosen=()=>document.querySelector('input[name=choice]:checked');const sign=document.getElementById('sign');const comment=document.getElementById('comment');const said=()=>comment?comment.value:'';const stop=document.getElementById('differently-stop');
const typed=()=>{const k=document.getElementById('kept');if(k)k.remove();};
const keep=()=>{if(stop)stop.hidden=true;vscode.setState({drawn:${JSON.stringify(nonce)},comment:said()${conditions ? ",conds,given" : ""}});};
const was=vscode.getState();if(was&&was.drawn===${JSON.stringify(nonce)}){if(comment&&comment.value!==was.comment){comment.value=was.comment;typed();}${conditions ? "conds.push(...was.conds);given=was.given;draw();" : ""}}
${conditions ? "saved=keep;document.getElementById('conds').addEventListener('click',keep);" : ""}
for(const r of document.querySelectorAll('input[name=choice]')){r.checked=false;r.addEventListener('change',()=>{if(stop)stop.hidden=true;if(sign)sign.disabled=!chosen();});}
if(comment)comment.addEventListener('input',()=>{typed();keep();vscode.postMessage({kind:'draft',comment:said()});});
if(sign)sign.addEventListener('click',()=>{const c=chosen();if(c)vscode.postMessage(Object.assign(intent(c.value),{comment:said()}));});
const other=document.getElementById('differently');if(other)other.addEventListener('click',()=>{if(stop&&extra().conditions){stop.hidden=false;return;}vscode.postMessage({kind:'differently',comment:said()});});`;

/** The page with a button per option: its conditions are kept as the page's state in the same way, for this html only. */
const conditionsKeptJs = (nonce: string): string => `const was=vscode.getState();if(was&&was.drawn===${JSON.stringify(nonce)}){conds.push(...was.conds);given=was.given;draw();}
saved=()=>vscode.setState({drawn:${JSON.stringify(nonce)},conds,given});document.getElementById('conds').addEventListener('click',saved);`;

export interface ThreadView {
  readonly cannotSign?: string;
  /** The message is still open: it can be answered on its thread, by a reply or by ending the thread (S2.3, ADR-035). */
  readonly answerable?: boolean;
  /** what an answer is about: the thread's root (absent: the message itself) */
  readonly about?: string;
  /** An answer text kept after a cancelled dialog. */
  readonly draft?: string;
  /** the kept answer ends the thread (else it replies) */
  readonly end?: boolean;
  readonly error?: string;
  /** "noted by <signer label> · 2 h": who noted the message (muted, under its text) */
  readonly noted?: readonly string[];
  /** the meta line's " · in branch b, also written by …" (markup from src/ui/writers.ts), only when another key's head came before */
  readonly alsoWritten?: string;
}

/** Screen 2: one message, what answered it, and (while open) the answer form. */
/** the answer form: its label visually hidden in Reply, the secondary action a text button */
const THREAD_STYLE = " .sr-only{position:absolute;width:1px;height:1px;overflow:hidden;clip:rect(0 0 0 0);white-space:nowrap} .answer-actions{display:flex;gap:8px;align-items:center;margin-top:6px} button.ghost{background:none;color:var(--vscode-textLink-foreground);border:none}";

export function threadPage(row: Row, answers: readonly Row[], nonce: string, view: ThreadView = {}): string {
  const id = idOf(row["msg"] ?? "");
  const about = view.about ?? id;
  const ans = answers
    .map((a) => `<div class="box" data-testid="answer"><b>${esc(a["kind"] ? kindOf(a["kind"]) : "closed")}</b> · ${esc(signerLabel(a["by"], a["byTier"]))} · ${esc(a["when"] ?? "")}<div>${esc(a["outcome"] ?? a["text"] ?? "")}</div></div>`)
    .join("");
  // ADR-035 and the design guide: one form on the thread. Reply is the default; "End thread…" switches the same form in
  // place to the outcome (that two-step is the confirm, no extra dialog); Cancel goes back to Reply with the text kept.
  const end = view.end === true;
  const disabled = view.cannotSign ? " disabled" : "";
  const form = view.answerable
    ? `<div class="box" data-testid="answer-form" data-mode="${end ? "end" : "reply"}">
<label class="field"><span id="answer-label" class="${end ? "" : "sr-only"}">${end ? "Outcome" : "Reply"}</span><textarea id="outcome" rows="3" aria-labelledby="answer-label" placeholder="${end ? "What was decided or done…" : "Write a reply…"}"${end ? " required" : ""} data-testid="answer-outcome">${esc(view.draft ?? "")}</textarea></label>
${view.error ? `<div class="error" data-testid="answer-error">${esc(view.error)}</div>` : ""}
<div class="answer-actions"><button id="answer" data-testid="answer-send"${view.cannotSign || !(view.draft ?? "").trim() ? " disabled" : ""}>${end ? "End thread" : "Reply"}</button>
<button id="answer-switch" type="button" class="ghost" data-testid="${end ? "answer-cancel" : "answer-end"}"${disabled}>${end ? "Cancel" : "End thread…"}</button></div>
${view.cannotSign ? `<div class="error" data-testid="cannot-sign">${esc(view.cannotSign)}</div>` : ""}</div>`
    : "";
  // the thread head: ended, with what its end said (the form is gone then)
  const ended = answers.length ? `<div class="muted" data-testid="ended">Ended · ${esc(answers[0]?.["outcome"] ?? answers[0]?.["text"] ?? "")}</div>` : "";
  const body = `<h1>${esc(row["title"] ?? "Message")}</h1>
<div class="muted">${esc(kindOf(row["kind"] ?? ""))} · ${esc(row["area"] ?? "")} · from ${esc(signerLabel(row["from"], row["fromTier"]))} · ${esc(row["when"] ?? "")} · <code data-testid="claim-id">${esc(id)}</code>${view.alsoWritten ? ` ${view.alsoWritten}` : ""}</div>
${ended}
<div class="box" data-testid="message-text">${esc(row["text"] ?? "")}</div>
${(view.noted ?? []).map((n) => `<div class="muted" data-testid="noted">${esc(n)}</div>`).join("")}
${row["why"] ? `<div class="muted">Why: ${esc(row["why"])}</div>` : ""}
<h2>Answers</h2>${ans || '<div class="muted">No answer yet.</div>'}${form}`;
  const can = view.cannotSign ? "false" : "true";
  const script = view.answerable
    ? `const vscode=acquireVsCodeApi();const f=document.querySelector('[data-testid=answer-form]');const t=document.getElementById('outcome');const go=document.getElementById('answer');const sw=document.getElementById('answer-switch');const lb=document.getElementById('answer-label');
const draw=()=>{const e=f.dataset.mode==='end';lb.textContent=e?'Outcome':'Reply';lb.className=e?'':'sr-only';t.placeholder=e?'What was decided or done…':'Write a reply…';t.required=e;go.textContent=e?'End thread':'Reply';sw.textContent=e?'Cancel':'End thread…';sw.dataset.testid=e?'answer-cancel':'answer-end';go.disabled=!${can}||!t.value.trim();};
t.addEventListener('input',draw);sw.addEventListener('click',()=>{f.dataset.mode=f.dataset.mode==='end'?'reply':'end';draw();t.focus();});
go.addEventListener('click',()=>{if(!t.value.trim())return;vscode.postMessage({kind:'sign',about:${JSON.stringify(about)},fields:{text:t.value,end:f.dataset.mode==='end'?'yes':''}});});`
    : "";
  return page(row["title"] ?? "Message", body, nonce, script, THREAD_STYLE);
}

export interface ComposeView {
  readonly values: Readonly<Record<string, string>>;
  readonly error?: string;
  readonly missing?: readonly string[];
  readonly cannotSign?: string;
  /** the references already found in each prose field's text (a re-drawn page shows them at once) */
  readonly refs?: Readonly<Record<string, readonly RefLine[]>>;
  /** the name of the item picked into a ref field, shown before it (the sign dialog's picked label) */
  readonly picked?: Readonly<Record<string, string>>;
  /** the scopes of this folder's config, offered for about in the field's list (never prefilled) */
  readonly aboutChoices?: readonly { readonly name: string; readonly id: string }[];
}

/** Compose a claim with a listed template: its fields from the cockpit's listing, plus what it is about. */
export function composePage(tpl: TemplateInfo, nonce: string, view: ComposeView): string {
  const names = ["about", ...Object.keys(tpl.fields)];
  const choices = view.aboutChoices ?? [];
  // the config's scopes for about: a list on the field (any other id can still be typed), named below it
  const aboutScopes = choices.length
    ? `<datalist id="about-scopes">${choices.map((c) => `<option value="${esc(c.id)}" label="${esc(c.name)}">`).join("")}</datalist>
<div class="muted" data-testid="about-scopes">Scopes of this folder: ${choices.map((c) => esc(c.name)).join(", ")}. Pick one from the field's list or type another id.</div>`
    : "";
  const field = (k: string) => {
    const f = k === "about" ? { type: "ref", required: true } : tpl.fields[k];
    const miss = view.missing?.includes(k);
    return `<label class="field"><span>${esc(k)}${f?.required ? " (required)" : ""}${f?.values ? ` — one of ${esc(f.values.join(" | "))}` : ""}${miss ? ' <b class="error" data-testid="missing-' + esc(k) + '">is required</b>' : ""}</span>
${isRef(k) ? `<span class="ref-pick"><span class="evlabel" data-picked-for="${esc(k)}" data-testid="picked-${esc(k)}">${esc(view.picked?.[k] ?? "")}</span>` : ""}<input type="text" data-field="${esc(k)}"${prose(k) ? " data-prose" : ""}${isRef(k) ? " data-reffield" : ""} data-testid="field-${esc(k)}"${k === "about" && choices.length ? ' list="about-scopes"' : ""} value="${esc(view.values[k] ?? "")}">${isRef(k) ? `<button type="button" class="ghost small" data-pick="${esc(k)}" data-testid="pick-${esc(k)}">Pick…</button></span>` : ""}</label>${isRef(k) ? `
<div class="refs" data-refs-for="${esc(k)}" data-testid="refs-${esc(k)}" aria-live="polite">${refLinesHtml(view.refs?.[k] ?? [])}</div>` : ""}${prose(k) ? `
<div class="ref-tools"><button type="button" class="ghost small" data-insert="${esc(k)}" data-testid="insert-${esc(k)}">Insert reference…</button></div>
<div class="refs" data-refs-for="${esc(k)}" data-testid="refs-${esc(k)}" aria-live="polite">${refLinesHtml(view.refs?.[k] ?? [])}</div>` : ""}`;
  };
  // prose: a string field named text, note or why (the rule of refs.ts): it gets the button and the live check
  const prose = (k: string) => k !== "about" && isProseField(k, tpl.fields[k]);
  // a ref field (not about): one full id, picked with "Pick…" (the same pick as Insert reference…, replacing the value) or typed; the check runs on it too
  const isRef = (k: string) => isRefField(k, tpl.fields[k]) || isCommitField(tpl.name, k);
  const body = `<h1>Compose ${esc(tpl.name)}</h1>
<div class="muted">The fields come from the cockpit's template listing. "about" is the sha256 id of what the claim is about.</div>
${names.map((k) => (k === "about" && aboutScopes ? `${field(k)}\n${aboutScopes}` : field(k))).join("")}
${view.error ? `<div class="error" data-testid="compose-error">${esc(view.error)}</div>` : ""}
<div class="actions"><button id="send" data-testid="compose-send"${view.cannotSign ? " disabled" : ""}>Send…</button></div>
${view.cannotSign ? `<div class="error" data-testid="cannot-sign">${esc(view.cannotSign)}</div>` : '<div class="muted">Send opens the sign dialog; cancelling it keeps this draft.</div>'}`;
  // the live check: after 600 ms without typing the host resolves the ids in the field and answers with the lines; Insert reference… asks the
  // host for the pick and puts its answer at the cursor
  const script = `const vscode=acquireVsCodeApi();document.getElementById('send').addEventListener('click',()=>{const v={};for(const i of document.querySelectorAll('input[data-field]'))v[i.dataset.field]=i.value;vscode.postMessage({kind:'compose',values:v});});
const fld=(k)=>document.querySelector('input[data-field="'+k+'"]');const timers={};
for(const i of document.querySelectorAll('input[data-prose],input[data-reffield]'))i.addEventListener('input',()=>{const k=i.dataset.field;clearTimeout(timers[k]);timers[k]=setTimeout(()=>vscode.postMessage({kind:'refs',field:k,text:i.value,about:(fld('about')||{}).value}),600);});
for(const i of document.querySelectorAll('input[data-reffield]'))i.addEventListener('input',()=>{const l=document.querySelector('[data-picked-for="'+i.dataset.field+'"]');if(l&&!i.dataset.filling)l.textContent='';});
for(const b of document.querySelectorAll('button[data-pick]'))b.addEventListener('click',()=>vscode.postMessage({kind:'pick',field:b.dataset.pick,about:(fld('about')||{}).value}));
for(const b of document.querySelectorAll('button[data-insert]'))b.addEventListener('click',()=>{const i=fld(b.dataset.insert);vscode.postMessage({kind:'insert',field:b.dataset.insert,from:i.selectionStart,to:i.selectionEnd,text:i.value,about:(fld('about')||{}).value});});
window.addEventListener('message',(e)=>{const m=e.data;if(!m)return;if(m.type==='refs'){const d=document.querySelector('[data-refs-for="'+m.field+'"]');if(d)d.innerHTML=m.html;}if(m.type==='fill'){const i=fld(m.field);if(!i)return;i.dataset.filling='1';i.value=m.value;i.dispatchEvent(new Event('input'));delete i.dataset.filling;const l=document.querySelector('[data-picked-for="'+m.field+'"]');if(l)l.textContent=m.label;i.focus();}if(m.type==='insert'){const i=fld(m.field);if(!i)return;i.focus();i.setRangeText(m.insert,Math.min(m.from,i.value.length),Math.min(m.to,i.value.length),'end');i.dispatchEvent(new Event('input'));}});`;
  return page(`Compose ${tpl.name}`, body, nonce, script, REFS_STYLE);
}

export function resultsPage(title: string, rows: readonly Row[], nonce: string): string {
  const vars = [...new Set(rows.flatMap((r) => Object.keys(r)))];
  const table = rows.length
    ? `<table data-testid="results"><tr>${vars.map((v) => `<th>${esc(v)}</th>`).join("")}</tr>${rows.map((r) => `<tr>${vars.map((v) => `<td>${esc(r[v] ?? "")}</td>`).join("")}</tr>`).join("")}</table>`
    : '<div class="muted">No rows.</div>';
  return page(title, `<h1>${esc(title)}</h1><div class="muted">${rows.length} rows</div>${table}`, nonce);
}

/** What the structured sign dialog shows: one plan, or several signed behind one confirmation (a batch, in order). */
/**
 * Words an act gives its own dialog (ui-design: an answer on a thread): the primary button's label, the statement shown as
 * written (the reply text or the outcome), and the toast after signing. Without them the dialog says Sign, as every other.
 */
export interface SignWording {
  readonly signLabel?: string;
  readonly statement?: string;
  readonly signed?: string;
}
/** With a note: a note field in the dialog itself (a decision's note, or the answer of Answer differently), signed in its field when Sign is pressed. */
export type SignView = { readonly plan: SignPlan; readonly signer: ShownSigner; readonly wording?: SignWording; readonly note?: NoteAsk } | { readonly batch: readonly SignPlan[]; readonly signer: ShownSigner };

/** The text of a batch dialog: every plan as the single dialog's text shows it, numbered, then the one signer. */
export function signBatchDetail(plans: readonly SignPlan[], signer: ShownSigner): string {
  return [`You sign ${plans.length} claims with one confirmation:`, ...plans.map((p, i) => `--- ${i + 1} of ${plans.length} ---\n${signDialogDetail(p, signer)}`)].join("\n");
}

/**
 * The batch dialog's body: one section per claim, in the order they are signed, each with what the single dialog shows
 * (template, control, subject, fields, scope, checks), and the one signer. The confirmation below covers all of them.
 */
export function signBatchBody(plans: readonly SignPlan[], signer: ShownSigner, title: string): string {
  const who = signer.verified ? `${signer.name} (${signer.tier})` : `${signer.hint} — unverified: ${signer.why}`;
  const first = plans[0];
  const items = plans
    .map((p, i) => {
      const about = /^(?:https:\/\/kton\.dev\/o\/|sha256:)([0-9a-f]{64})$/.exec(p.subject);
      const fields = Object.entries(p.fields).map(([k, v]) => `<div class="ln" data-field="${esc(k)}"><span class="k">${esc(k)}<span class="hide"> = </span></span><span class="v mono">${esc(v)}</span></div>`).join("");
      const checks = p.checks?.differs.length ? `<div class="callout warn" role="status">${p.checks.differs.length} difference${p.checks.differs.length === 1 ? "" : "s"} from the signed claims: ${esc(p.checks.differs.join("; "))}</div>` : "";
      return `<section class="blk" data-batch-item="${i + 1}"><h2>${i + 1} of ${plans.length} · ${esc(p.control.title ?? `${p.control.package}/${p.control.name}`)}</h2>
<div class="ln"><span class="k">About<span class="hide">: </span></span><span class="v">${about ? `<span class="hide">${esc(p.subject)} </span><span class="chip" title="${esc(p.subject)}" tabindex="0">claim <span class="mono">${esc((about[1] ?? "").slice(0, 12))}</span></span>` : `<span class="mono">${esc(p.subject)}</span>`}</span></div>
<div class="ln"><span class="k">Signs in<span class="hide">: </span></span><span class="v"><b>${esc(p.template)}</b></span></div>
${p.control.why ? `<div class="ln" data-signs-why><span class="k">Why this template<span class="hide">: </span></span><span class="v">${esc(p.control.why)}</span></div>` : ""}
${p.predicate !== undefined ? `<div class="ln"><span class="k">Says<span class="hide">: </span></span><span class="v mono">${esc(p.predicate)}</span></div>` : ""}
${p.expect.template ? `<div class="ln"><span class="k">Template as listed<span class="hide">: </span></span><span class="v mono" title="${esc(p.expect.template)}">${esc(p.expect.template.slice(0, 19))}…</span></div>` : ""}
${p.meaning !== undefined ? `<div class="ln" data-act-meaning><span class="k">${p.meaningField ? "Meaning" : "Act"}<span class="hide">: </span></span><span class="v"><b>${esc(p.meaning)}</b></span></div>` : ""}
${p.scope !== undefined ? `<div class="ln" data-into-scope><span class="k">Into scope<span class="hide">: </span></span><span class="v mono">${esc(p.scope)}</span></div>` : ""}
${fields}${checks}</section>`;
    })
    .join("");
  return `<p class="runbar"><b>Test keys</b><span>${esc(first?.footer ?? "")}</span></p>
<div class="dlg" data-testid="sign-detail" data-batch="${plans.length}">
<div class="eyebrow">${esc(title)}</div>
<h1>Sign ${plans.length} claim${plans.length === 1 ? "" : "s"}</h1>
<div class="callout" role="status" data-batch-note>One confirmation signs all ${plans.length}, in this order. If one of them fails, the ones after it are not signed.</div>
${items}
<section class="blk"><h2>Signs as</h2><div class="ln" data-signer><span class="k">Signs with<span class="hide">: </span></span><span class="v"><b>${esc(first?.as ?? "")}</b> <span class="muted">${esc(first?.keyRole ?? "")} key</span> <span class="hide">· ${esc(who)}</span><span class="pill ${signer.verified ? "ok" : "warn"}">${signer.verified ? esc(who) : "unverified"}</span></span></div>${signer.verified ? "" : `<div class="muted">${esc(signer.why)}</div>`}</section>
<div class="info">${esc(first?.rules ?? "")}</div>
</div>`;
}

/** The sign dialog's text (C1.4): exactly what `cockpit say` will sign, the signer, footer and rules note. */
export function signDialogDetail(p: SignPlan, signer: ShownSigner): string {
  const who = signer.verified ? `${signer.name} (${signer.tier})` : `${signer.hint} — unverified: ${signer.why}`;
  const fields = Object.entries(p.fields)
    .map(([k, v]) => `  ${k} = ${p.picked?.labels[k] ? `${p.picked.labels[k]}  ` : ""}${v}`)
    .join("\n");
  return [
    `Template: ${p.template}  (control ${p.control.package}/${p.control.name})`,
    ...(p.control.title ? [`Control: ${p.control.title}`] : []),
    ...(p.predicate !== undefined ? [`Says: ${p.predicate}`] : []),
    ...(vocabularyLine(p) ? [`Signs in: ${vocabularyLine(p)}`] : []),
    ...(p.control.why ? [`Why this template: ${p.control.why}`] : []),
    `About: ${p.subject}`,
    `Fields:\n${fields || "  (none)"}`,
    ...(p.meaning !== undefined ? [p.meaningField ? `Meaning: ${p.meaning} (signed as ${p.meaningField} = ${p.meaning})` : `Act: ${p.meaning} (the control's meaning, not a field of the claim)`] : []),
    ...(p.expect.template ? [`Template as listed: ${p.expect.template.slice(0, 19)}…${p.expect.revision ? ` · package revision ${p.expect.revision.slice(0, 19)}…` : ""}`] : []),
    ...(p.scope !== undefined ? [`Into scope: ${p.scope}`] : []),
    ...(p.checks ? [`Checked against ${p.checks.query}: ${p.checks.differs.length ? `${p.checks.differs.length} difference(s)\n${p.checks.differs.map((d) => `  ${d}`).join("\n")}` : "no difference"}`, ...(p.checks.values.length ? [`  ${p.checks.query}: ${p.checks.values.join(" · ")}`] : [])] : []),
    ...(p.opened?.length ? [`Evidence you opened in this view (${p.opened.length}):\n${p.opened.map((r) => `  ${r}${(p.fields["lookedAt"] ?? "").split(/\s+/).includes(r) ? "  (in lookedAt)" : "  (not in lookedAt: you took it out)"}`).join("\n")}`] : []),
    ...(p.picked?.refs.length ? [`Evidence you picked, not opened (${p.picked.refs.length}):\n${p.picked.refs.map((r) => `  ${r}`).join("\n")}${p.picked.notes.length ? `\n${p.picked.notes.map((n) => `  ${n}`).join("\n")}` : ""}`] : []),
    ...(p.commit ? [`Commit referenced:\n  ${commitLineText(p.commit)}`] : []),
    ...(p.references?.length ? [`References in this text:\n${p.references.map((l) => `  ${refLineText(l)}`).join("\n")}`] : []),
    `Signs with: ${p.keyRole} key "${p.as}" · ${who}`,
    "",
    p.rules,
    p.footer,
  ].join("\n");
}

/** The vocabulary a plan's predicate belongs to (up to its last "/" or "#"), if the listing names a predicate. */
function vocabularyOfPlan(p: SignPlan): string | undefined {
  const pr = p.predicate;
  if (!pr) return undefined;
  const i = Math.max(pr.lastIndexOf("/"), pr.lastIndexOf("#"));
  return i > 0 && i < pr.length - 1 ? pr.slice(0, i + 1) : undefined;
}
function vocabularyLine(p: SignPlan): string | undefined {
  const v = vocabularyOfPlan(p);
  return v ? `${p.template} (vocabulary ${v})` : undefined;
}

/** A decision's conditions (a JSON list of {id?, text, owner?, when?}), one line each; anything else as it is. */
export function parseConditions(v: string | undefined): Array<{ id?: string; text: string; owner?: string; when?: string }> | undefined {
  if (!v) return undefined;
  try {
    const a = JSON.parse(v) as unknown;
    if (!Array.isArray(a)) return undefined;
    const out = a.filter((c): c is Record<string, unknown> => !!c && typeof c === "object" && typeof (c as Record<string, unknown>)["text"] === "string").map((c) => ({ text: String(c["text"]), ...(typeof c["id"] === "string" ? { id: c["id"] } : {}), ...(typeof c["owner"] === "string" && c["owner"] ? { owner: c["owner"] } : {}), ...(typeof c["when"] === "string" && c["when"] ? { when: c["when"] } : {}) }));
    return out.length === a.length ? out : undefined;
  } catch {
    return undefined;
  }
}
function conditionsBlock(v: string | undefined): string {
  const cs = parseConditions(v);
  if (!cs?.length) return "";
  return `<div class="ln" data-conditions="${cs.length}"><span class="k">With conditions (${cs.length})<span class="hide">: </span></span><span class="v"><ol class="conds">${cs.map((c) => `<li data-condition><b>${esc(c.text)}</b>${c.owner ? ` <span class="muted">· owner ${esc(c.owner)}</span>` : ""}${c.when ? ` <span class="muted">· ${esc(c.when)}</span>` : ""}</li>`).join("")}</ol></span></div>`;
}

/** A looked-at reference as a person reads it: the decoded file name and where it is; the full reference stays. */
export function refLabel(ref: string): { title: string; sub: string; loc: string } {
  const dec = (x: string) => {
    try {
      return decodeURIComponent(x);
    } catch {
      return x;
    }
  };
  let m = /^kton-src:\/([^/]+)\/(.+?)\?([0-9a-f]{7,40})(?:#L(\d+))?$/.exec(ref);
  if (m) {
    const path = dec(m[2] ?? "");
    const file = path.split("/").pop() ?? path;
    const dir = path.slice(0, path.length - file.length);
    return { title: file, sub: m[4] ? `line ${m[4]}` : "", loc: `${m[1]}${dir ? ` · ${dir}` : ""} · at ${(m[3] ?? "").slice(0, 12)}` };
  }
  m = /^run-artifact:([^/]+)\/(.+)@sha256:([0-9a-f]{64})$/.exec(ref);
  if (m) {
    const name = dec(m[2] ?? "");
    const file = name.split("/").pop() ?? name;
    return { title: file, sub: /\.(png|jpe?g|gif|webp)$/i.test(file) ? "screenshot, hash checked" : "run artifact, hash checked", loc: `run ${m[1]} · ${name.slice(0, name.length - file.length)} · sha256 ${(m[3] ?? "").slice(0, 12)}` };
  }
  return { title: ref, sub: "", loc: "" };
}

const DIALOG_STYLE = `body{padding:0 0 12px;max-width:760px} .runbar{display:flex;flex-wrap:wrap;gap:2px 10px;align-items:center;margin:0;padding:4px 18px;font-size:12px;background:var(--vscode-inputValidation-warningBackground,#f6f5d2);border-bottom:1px solid var(--vscode-inputValidation-warningBorder,#b89500)}
.runbar b{letter-spacing:.06em;font-size:11px;color:var(--vscode-editorWarning-foreground,#bf8803);text-transform:uppercase}
.dlg{padding:14px 18px 0} .eyebrow{font-size:12px;color:var(--wb-muted)} .dlg h1{margin:4px 0 4px}
.blk{padding:12px 0;border-top:1px solid var(--vscode-widget-border,var(--vscode-panel-border))} .blk:first-of-type{border-top:0}
.blk h2{font-size:11px;text-transform:uppercase;letter-spacing:.06em;color:var(--wb-muted);font-weight:600;margin:0 0 6px}
.ln{display:grid;grid-template-columns:minmax(9em,max-content) minmax(0,1fr);gap:0 12px;font-size:13px;margin:2px 0} .ln .k{color:var(--wb-muted)} .ln .v{overflow-wrap:anywhere}
.hide{position:absolute;width:1px;height:1px;overflow:hidden;clip:rect(0 0 0 0);white-space:nowrap}
.mono{font-family:var(--vscode-editor-font-family);font-size:12px} .big{font-size:20px;font-weight:600}
.badge{font-size:11px;padding:1px 7px;border-radius:9px;background:var(--vscode-badge-background);color:var(--vscode-badge-foreground);font-weight:400;letter-spacing:0}
.pill{font-size:11px;padding:0 7px;border-radius:9px;border:1px solid currentColor;white-space:nowrap}
.ok{color:var(--vscode-testing-iconPassed,#388a34)} .warn{color:var(--vscode-editorWarning-foreground,#bf8803)}
.chip{font-size:11px;padding:1px 7px;border-radius:9px;border:1px solid var(--vscode-widget-border,#ccc);color:var(--wb-muted)}
ul.ev{list-style:none;margin:0;padding:0} ul.ev li{display:grid;grid-template-columns:minmax(0,1fr) auto;gap:2px 8px;padding:6px 0;border-bottom:1px solid var(--vscode-widget-border,var(--vscode-panel-border))}
ul.ev .t{font-weight:600;overflow-wrap:anywhere} ul.ev .pill{align-self:start} .blk > .muted{font-size:12px;margin-top:4px} ul.ev .t .muted{font-weight:400} .loc{display:block;font-family:var(--vscode-editor-font-family);font-size:11px;color:var(--wb-muted);overflow-wrap:anywhere}
.info{display:flex;gap:8px;margin:8px 0 0;padding:6px 10px;font-size:12px;border-left:3px solid var(--vscode-focusBorder);background:var(--vscode-editorWidget-background)}
.foot{position:sticky;bottom:0;background:var(--vscode-editor-background);padding:10px 18px 4px;border-top:1px solid var(--vscode-widget-border,var(--vscode-panel-border))}
#cancel{background:var(--vscode-button-secondaryBackground);color:var(--vscode-button-secondaryForeground)} #sign:not(:disabled){background:var(--vscode-button-background);color:var(--vscode-button-foreground)}
.statement,.ln[data-field] .v{white-space:pre-wrap} @media(max-width:420px){.ln{grid-template-columns:minmax(0,1fr);margin:6px 0}} .foot .actions{flex-wrap:wrap} .foot .actions button{overflow-wrap:normal} #sign:disabled{background:var(--vscode-button-background);color:var(--vscode-button-foreground);opacity:.5}`;

/**
 * The sign dialog's structure, from the same plan the text detail is made from: the test-key banner,
 * what you sign (act, scope), what it is about, the fields, the evidence opened in this view (decoded names, the full
 * reference in the tooltip), the signer, the record (template, says, hashes) and the rules note. Every line keeps its
 * text ("Template: …", "choice = a", "Into scope: …"): only the look changes, nothing that is signed.
 */
export function signDialogBody(p: SignPlan, signer: ShownSigner, title: string, wording?: SignWording): string {
  // a line keeps its text ("Template: x", "choice = a") for anyone reading it as text; the separator is only hidden
  const ln = (k: string, v: string, attrs = "", sep = ": ") => `<div class="ln"${attrs}><span class="k">${esc(k)}<span class="hide">${esc(sep)}</span></span><span class="v">${v}</span></div>`;
  const looked = (p.fields["lookedAt"] ?? "").split(/\s+/).filter(Boolean);
  const shownRefs = [...(p.opened ?? []), ...(p.picked?.refs ?? [])];
  const allOpened = looked.length > 0 && shownRefs.length > 0 && looked.every((r) => shownRefs.includes(r));
  const fields = Object.entries(p.fields)
    .map(([k, v]) => ln(k, k === "lookedAt" && allOpened ? `${looked.length} references: the evidence below<span class="hide"> ${esc(v)}</span>` : `${p.picked?.labels[k] ? `<span class="evlabel" data-testid="picked-label">${esc(p.picked.labels[k] as string)}</span> ` : ""}<span class="mono">${shortenHashes(v)}</span>`, ` data-field="${esc(k)}"`, " = "))
    .join("");
  const who = signer.verified ? `${signer.name} (${signer.tier})` : `${signer.hint} — unverified: ${signer.why}`;
  const about = /^(?:https:\/\/kton\.dev\/o\/|sha256:)([0-9a-f]{64})$/.exec(p.subject);
  const opened = p.opened?.length
    ? `<section class="blk"><h2>Evidence you opened in this view <span class="badge" data-opened-count="${p.opened.length}"><span class="hide">(</span>${p.opened.length}<span class="hide">)</span></span></h2><ul class="ev">${p.opened
        .map((r) => {
          const l = refLabel(r);
          const inLooked = looked.includes(r);
          return `<li><div><div class="t" title="${esc(r)}" tabindex="0">${esc(l.title)}${l.sub ? ` <span class="muted">· ${esc(l.sub)}</span>` : ""}<span class="hide"> ${esc(r)}</span></div>${l.loc ? `<span class="loc">${esc(l.loc)}</span>` : ""}</div><span class="pill ${inLooked ? "ok" : "warn"}"${inLooked ? " data-in-lookedat" : ""}><span class="hide">(</span>${inLooked ? "in lookedAt" : "not in lookedAt: you took it out"}<span class="hide">)</span></span></li>`;
        })
        .join("")}</ul></section>`
    : "";
  const pickedBlock = p.picked?.refs.length
    ? `<section class="blk" data-testid="picked-evidence"><h2>Evidence you picked, not opened <span class="badge"><span class="hide">(</span>${p.picked.refs.length}<span class="hide">)</span></span></h2><ul class="ev">${p.picked.refs.map((r) => { const l = refLabel(r); return `<li><div><div class="t" title="${esc(r)}" tabindex="0">${esc(l.title)}${l.sub ? ` <span class="muted">· ${esc(l.sub)}</span>` : ""}<span class="hide"> ${esc(r)}</span></div></div><span class="pill warn">picked, not opened</span></li>`; }).join("")}</ul>${p.picked.notes.map((n) => `<div class="muted" data-testid="picked-note">${esc(n)}</div>`).join("")}</section>`
    : "";
  return `<p class="runbar"><b>Test keys</b><span>${esc(p.footer)}</span></p>
<div class="dlg" data-testid="sign-detail">
<div class="eyebrow">${esc(title)}</div>
<h1>${esc(p.control.title ?? "Sign")}</h1>
<section class="blk"><h2>You sign</h2>
${p.meaning !== undefined ? (p.meaningField ? ln("Meaning", `<b>${esc(p.meaning)}</b> <span class="muted">(signed as ${esc(p.meaningField)} = ${esc(p.meaning)})</span>`, " data-act-meaning") : ln("Act", `<b>${esc(p.meaning)}</b> <span class="muted">(the control's meaning, not a field of the claim)</span>`, " data-act-meaning")) : ""}
${p.scope !== undefined ? ln("Into scope", `<span class="mono">${esc(p.scope)}</span>`, " data-into-scope") : ""}
${ln("Signs in", `<b>${esc(p.template)}</b>${vocabularyLine(p) ? ` <span class="muted">· vocabulary <span class="mono">${esc(vocabularyOfPlan(p) ?? "")}</span></span>` : ""}`, ' data-signs-in data-testid="signs-in"')}
${p.control.why ? ln("Why this template", esc(p.control.why), ' data-signs-why data-testid="signs-why"') : ""}
${conditionsBlock(p.fields["conditions"])}</section>
${wording?.statement !== undefined ? `<section class="blk" data-testid="sign-statement"><h2>Statement</h2><div class="box statement">${esc(wording.statement)}</div></section>` : ""}
<section class="blk"><h2>About</h2>${ln("About", about ? `<span class="hide">${esc(p.subject)} </span><span class="chip" title="${esc(p.subject)}" tabindex="0">claim <span class="mono">${esc((about[1] ?? "").slice(0, 12))}</span></span>` : `<span class="mono">${esc(p.subject)}</span>`)}</section>
${p.checks ? `<section class="blk" data-checks="${p.checks.differs.length}" data-testid="sign-checks"><h2>Checked against ${esc(p.checks.query)}</h2>${p.checks.differs.length ? `<div class="callout warn" role="status"><b>${p.checks.differs.length} difference${p.checks.differs.length === 1 ? "" : "s"} from the signed claims.</b> You can still sign; the differences are recorded with it.</div><ul class="diffs">${p.checks.differs.map((d) => `<li data-difference>${esc(d)}</li>`).join("")}</ul>` : '<div class="muted" data-no-difference>No difference from the signed claims.</div>'}${p.checks.values.length ? `<div class="muted" data-check-values>${esc(p.checks.values.join(" · "))}</div>` : ""}</section>` : ""}
<section class="blk"><h2>Fields</h2>${fields || '<div class="muted">(none)</div>'}</section>
${opened}${pickedBlock}${refsSectionHtml(p.references)}${commitSectionHtml(p.commit)}
<section class="blk"><h2>Signs as</h2>${ln("Signs with", `<b>${esc(p.as)}</b> <span class="muted">${esc(p.keyRole)} key "${esc(p.as)}"</span> <span class="hide">· ${esc(who)}</span><span class="pill ${signer.verified ? "ok" : "warn"}">${signer.verified ? esc(who) : "unverified"}</span>`, " data-signer")}${signer.verified ? "" : `<div class="muted">${esc(signer.why)}</div>`}</section>
<section class="blk"><h2>Record</h2>
${ln("Template", `${esc(p.template)} <span class="muted">(control ${esc(p.control.package)}/${esc(p.control.name)})</span>`)}
${p.control.title ? ln("Control", esc(p.control.title)) : ""}
${p.predicate !== undefined ? ln("Says", `<span class="mono">${esc(p.predicate)}</span>`) : ""}
${p.expect.template ? ln("Template as listed", `<span class="mono" title="${esc(p.expect.template)}">${esc(p.expect.template.slice(0, 19))}…</span>${p.expect.revision ? `<span class="hide"> · package revision ${esc(p.expect.revision.slice(0, 19))}…</span>` : ""}`) : ""}
${p.expect.revision ? ln("Package revision", `<span class="mono" title="${esc(p.expect.revision)}">${esc(p.expect.revision.slice(0, 19))}…</span>`) : ""}
<div class="info">${esc(p.rules)}</div></section>
</div>`;
}

/**
 * The sign dialog for a person-key signature (C1.4, O1: "I know I signed this now").
 * Sign is not the default and stays disabled until the person ticks the confirmation. Enter never
 * activates anything here; Escape and Cancel close without signing. The page posts
 * {type: "sign", confirmed: true} only from a click on the enabled Sign button; then it shows
 * "Signing…" and, when the shell reports it, what became of the signature (ok or failed).
 * With `view` (the plan and the shown signer) the dialog is structured; without it, the text detail.
 * Cancel takes the focus when the page opens and until it holds (a script, not autofocus: CANCEL_FOCUS_JS); Sign is the primary, Cancel secondary.
 */
/**
 * Cancel takes the focus, and keeps getting it until it holds: a focus call while the webview's frame is still hidden does nothing
 * (the page loads before VS Code shows it, more so on a slow machine), so it is given again when the page gets the focus, when it
 * becomes visible, and on each drawn frame until it holds (at most 120 frames). Only while nothing in the page has the focus: what
 * the person chose (the checkbox, the note) is never taken from them.
 */
export const CANCEL_FOCUS_JS = `const focusCancel=()=>{const a=document.activeElement;if(!a||a===document.body)cancelBtn.focus();};focusCancel();
window.addEventListener('focus',focusCancel);document.addEventListener('visibilitychange',focusCancel);
if(window.requestAnimationFrame){let frames=0;const again=()=>{focusCancel();if(document.activeElement!==cancelBtn&&++frames<120)window.requestAnimationFrame(again);};window.requestAnimationFrame(again);}`;
/** How long a clean success stays before the sign dialog closes itself (DESIGN §6.10). */
export const SIGN_CLOSE_MS = 2000;
/**
 * A clean success closes the sign dialog: "Closing… · Keep open" shows, and after SIGN_CLOSE_MS the page asks the host to
 * close it ({type:'close'}). Keep open, any click in the tab, or a non-empty selection (someone copying the id) stops
 * it, and the line goes.
 */
const SIGN_CLOSE_JS = `let closeTimer=null;const closing=document.getElementById('closing');
const keepOpen=()=>{if(closeTimer===null)return;clearTimeout(closeTimer);closeTimer=null;closing.hidden=true;};
function closeSoon(){closing.hidden=false;closeTimer=setTimeout(()=>{closeTimer=null;vscode.postMessage({type:'close'});},${SIGN_CLOSE_MS});}
document.getElementById('keep-open').addEventListener('click',keepOpen);
document.addEventListener('click',keepOpen,true);
document.addEventListener('selectionchange',()=>{const sel=document.getSelection();if(sel&&String(sel)!=='')keepOpen();});`;
const SIGN_CLOSE_STYLE = ` button.keep,button.keep:hover{background:none;border:0;padding:0;margin:0;color:var(--vscode-textLink-foreground);text-decoration:underline;cursor:pointer;font:inherit}`;
export function signDialogPage(title: string, detail: string, person: string, nonce: string, view?: SignView): string {
  const top = view ? ("batch" in view ? signBatchBody(view.batch, view.signer, title) : signDialogBody(view.plan, view.signer, title, view.wording)) : `<h1>${esc(title)}</h1>
<pre class="box" data-testid="sign-detail">${esc(detail)}</pre>`;
  const note = view && "plan" in view ? view.note : undefined;
  // the note is part of this one dialog (one step): typed here, signed with the rest when Sign is pressed; Escape or Cancel signs nothing.
  // It sits in the sticky footer, above the confirmation: below the plan it was covered by that footer on a page taller than the tab
  const noteBlock = note
    ? `<div class="note-field" data-testid="sign-note-field"><label class="field"><span id="note-label">${esc(note.label)}</span><input id="note-text" type="text" data-testid="sign-note-input" aria-labelledby="note-label"${note.required ? " required" : ""}></label>
<div class="muted">Signed as ${esc(note.field)} with this decision${note.required ? "; Sign stays off until it has text" : "; leave it empty for none"}.</div></div>`
    : "";
  const body = `${top}
<div class="${view ? "foot dlg" : ""}">${noteBlock}
<label class="confirm"><input type="checkbox" id="iknow" data-testid="sign-confirm"> I know I sign this now as ${esc(person)}</label>
<div class="actions"><button id="sign" type="button" data-testid="sign-button" disabled>${esc((view && "plan" in view && view.wording?.signLabel) || "Sign")}</button><button id="cancel" type="button" data-testid="sign-cancel">Cancel</button></div>
<div class="muted">Enter does not sign. Escape or Cancel closes without signing.</div>
<div class="outcome" id="outcome" data-testid="sign-outcome" role="status"></div><div id="outcome-note" data-testid="sign-note" hidden></div>
<div id="closing" class="muted" data-testid="sign-closing" hidden>Closing… · <button id="keep-open" type="button" class="keep" data-testid="sign-keep-open">Keep open</button></div></div>`;
  const script = `const vscode=acquireVsCodeApi();${COPY_JS}const box=document.getElementById('iknow');const signBtn=document.getElementById('sign');const cancelBtn=document.getElementById('cancel');const out=document.getElementById('outcome');
box.checked=false;signBtn.disabled=true;${CANCEL_FOCUS_JS}
box.addEventListener('change',()=>{signBtn.disabled=!box.checked;});
document.addEventListener('keydown',(e)=>{if(e.key==='Enter'){e.preventDefault();e.stopPropagation();}if(e.key==='Escape'){e.preventDefault();vscode.postMessage({type:'cancel'});}},true);
${note ? `const note=document.getElementById('note-text');const ready=()=>box.checked&&(!${note.required ? "true" : "false"}||note.value.trim()!=='');box.addEventListener('change',()=>{signBtn.disabled=!ready();});note.addEventListener('input',()=>{signBtn.disabled=!ready();});
signBtn.addEventListener('click',()=>{if(ready()&&!signBtn.disabled){signBtn.disabled=true;box.disabled=true;cancelBtn.disabled=true;note.disabled=true;out.textContent='Signing…';out.dataset.state='signing';vscode.postMessage({type:'sign',confirmed:true,note:note.value});}});` : `signBtn.addEventListener('click',()=>{if(box.checked&&!signBtn.disabled){signBtn.disabled=true;box.disabled=true;cancelBtn.disabled=true;out.textContent='Signing…';out.dataset.state='signing';vscode.postMessage({type:'sign',confirmed:true});}});`}
cancelBtn.addEventListener('click',()=>vscode.postMessage({type:'cancel'}));
window.addEventListener('message',(e)=>{const m=e.data;if(m&&m.type==='outcome'){out.textContent='';String(m.text).split(/((?:https:\\/\\/kton\\.dev\\/o\\/|sha256:)[0-9a-f]{64})/).forEach((t,i)=>{if(i%2===0){out.append(t);return;}const h=document.createElement('span');h.className='hash';h.tabIndex=0;h.setAttribute('role','button');h.title=t;h.dataset.copy=t;h.append('sha256:'+t.slice(-64,-56)+'…');const f=document.createElement('span');f.className='hide';f.textContent=' '+t;h.append(f);out.append(h);});out.dataset.state=m.ok?'signed':'failed';const n=document.getElementById('outcome-note');if(m.note&&m.note.text){n.textContent=m.note.text;n.className=m.note.tone==='warning'?'warn':'muted';n.hidden=false;}else{n.hidden=true;}if(m.ok&&m.close)closeSoon();}});
${SIGN_CLOSE_JS}`;
  return page(title, body, nonce, script, (view ? DIALOG_STYLE : "") + HASH_STYLE + SIGN_CLOSE_STYLE);
}

/**
 * A run artifact's image, read-only: the bytes (already checked against the claim's sha256) inlined as a data URI. The
 * page's CSP allows images from data: only; no script.
 */
export function artifactImagePage(title: string, info: string, mediaType: string, base64: string, nonce: string): string {
  const type = /^image\/(png|jpeg|gif|webp)$/.test(mediaType) ? mediaType : "image/png";
  const body = `<h1>${esc(title)}</h1><div class="muted" data-testid="artifact-info">${esc(info)}</div>
<img class="art-img" data-testid="artifact-image" alt="${esc(title)}" src="data:${type};base64,${base64}">`;
  return page(title, body, nonce).replace("img-src 'none'", "img-src data:");
}
