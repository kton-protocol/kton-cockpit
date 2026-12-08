// The trace tab (B5, DESIGN.md §9): the answer line, the calls list and t. Pure functions (tested without VS Code). Every value
// is escaped; the page's script sets text with textContent and classes only, and reads nothing from the trace but the calls the
// reader kept (no snapshot, no frame): the frame area is an empty placeholder until the next step.
import { esc, pageShell } from "../ui/pages.js";
import type { Trace, TraceCall } from "./reader.js";
import { startWithMarks, type AssertionMark, type AssertionMarks } from "./assertions.js";

/** 12 ms, 1.2 s, 2 min 5 s */
export function durationText(ms: number): string {
  if (ms < 1000) return `${Math.round(ms)} ms`;
  if (ms < 60_000) return `${(ms / 1000).toFixed(1)} s`;
  return `${Math.floor(ms / 60_000)} min ${Math.round((ms % 60_000) / 1000)} s`;
}

/** `<test> · failed at call 14 of 52: expect toHaveText · 8.4 s`, or `passed · 52 calls · 8.4 s`. */
export function answerLine(test: string | undefined, t: Pick<Trace, "calls" | "durationMs" | "firstFailing">): string {
  const n = t.calls.length;
  const dur = durationText(t.durationMs);
  if (t.firstFailing !== undefined) {
    const c = t.calls[t.firstFailing - 1] as TraceCall;
    return [test, `failed at call ${c.index} of ${n}: ${c.label}`, dur].filter((x) => x !== undefined && x !== "").join(" · ");
  }
  return `passed · ${n} ${n === 1 ? "call" : "calls"} · ${dur}`;
}

/** Where t starts: the first failing call, else the end of the trace (the last call); 0 when there are no calls. */
export function startIndex(t: Pick<Trace, "calls" | "firstFailing">): number {
  return t.firstFailing ?? t.calls.length;
}

/** The tab's title: `Trace: <test> (<8 hex>)`: the run unit's claim id when the row gave it, else the trace's own hash. */
export function traceTitle(test: string | undefined, sha256: string, unit?: string): string {
  return `Trace: ${test ?? "trace"} (${(unit ?? sha256).replace(/^sha256:/, "").slice(0, 8)})`;
}

/** The index (0-based) of the start nearest to `ms`: a click on the time strip. Its source is also the page script's. */
export function nearestIndex(starts: readonly number[], ms: number): number {
  let best = 0;
  for (let i = 1; i < starts.length; i++) if (Math.abs((starts[i] as number) - ms) < Math.abs((starts[best] as number) - ms)) best = i;
  return best;
}

/** Up and down move t by one call, inside the list. */
export function moveT(i: number, key: string, n: number): number {
  if (n === 0) return 0;
  if (key === "ArrowDown") return Math.min(n, i + 1);
  if (key === "ArrowUp") return Math.max(1, i - 1);
  return i;
}

const STYLE = `
.tr{display:grid;gap:12px;grid-template-columns:1fr;grid-template-areas:"frame" "calls" "follow"} .tr .calls{grid-area:calls} .tr .frame{grid-area:frame} .tr .follow{grid-area:follow} .tr .answer{font-size:15px;margin:0 0 8px}
.tr ol{list-style:none;margin:0;padding:0} .tr li{padding:4px 8px;border-left:3px solid transparent;cursor:default} .tr li:focus{outline:1px solid var(--vscode-focusBorder)}
.tr li.sel{background:var(--vscode-list-activeSelectionBackground);color:var(--vscode-list-activeSelectionForeground);border-left-color:var(--vscode-focusBorder)}
.tr .l1{display:flex;gap:8px;justify-content:space-between} .tr .l1 .what{min-width:0;overflow-wrap:anywhere} .tr .l1 .dur{white-space:nowrap}
.tr .l2{color:var(--vscode-errorForeground)} .tr li.sel .l2{color:inherit;font-weight:600}
.tr .frame{border:1px solid var(--vscode-panel-border);border-radius:6px;min-height:120px;padding:10px;color:var(--wb-muted)}
.tr .frame img{display:block;max-width:100%;max-height:60vh;margin:0 auto;border:1px solid var(--vscode-panel-border)} .tr .frame img[hidden]{display:none}
.tr .amark.pass{color:var(--vscode-testing-iconPassed,currentColor)} .tr .amark.fail{color:var(--vscode-errorForeground)} .tr .amark.unknown{color:var(--wb-muted)} .tr polygon.amark{fill:var(--wb-muted)} .tr polygon.amark.fail{fill:var(--vscode-errorForeground)} .tr li.sel .amark{color:inherit}
.tr .strip{width:100%;height:32px;display:block;margin-top:8px;cursor:pointer} .tr .tick{fill:var(--wb-muted)} .tr .tick.fail{fill:var(--vscode-errorForeground)} .tr .tick.sel{fill:var(--vscode-focusBorder)}
.tr #caption{color:var(--vscode-foreground);margin-top:6px}
.tr .follow summary{cursor:pointer;font-weight:600} .tr .follow label{display:block;margin:6px 0 2px} .tr .follow input{width:100%;max-width:520px;box-sizing:border-box;font:inherit} .tr .follow .go{margin-top:6px}
.tr .fbtn{margin:2px 0 0;font-size:11px;padding:0 6px;background:transparent;color:var(--vscode-textLink-foreground);border:1px solid var(--vscode-panel-border);opacity:0} .tr li.sel .fbtn,.tr li:hover .fbtn,.tr li:focus-within .fbtn,.tr .fbtn:focus{opacity:1}
.tr table.el{border-collapse:collapse;width:100%;margin-top:6px} .tr table.el th,.tr table.el td{border-bottom:1px solid var(--vscode-panel-border);padding:2px 6px;text-align:left;vertical-align:top;overflow-wrap:anywhere}
.tr table.el td.chg{border-left:3px solid var(--vscode-focusBorder);font-weight:600} .tr table.el .muted{color:var(--wb-muted)} .tr .el-error{color:var(--wb-muted)}
@media (min-width:800px){.tr{grid-template-columns:40% 1fr;grid-template-areas:"calls frame" "calls follow";align-items:start}} @media (max-width:799px){.tr .extra{display:none} .tr .frame{max-height:40vh;overflow:hidden} .tr .frame img{max-height:calc(40vh - 90px)}}`;

/** The part of the page script that asks for an element and draws its table: every string goes in through textContent. */
const followScript = `var sel=document.getElementById('sel-input');var box=document.getElementById('el-table');var det=document.getElementById('follow');var asked='';
function h(tag,cls,text){var n=document.createElement(tag);if(cls)n.className=cls;if(text!==undefined)n.textContent=text;return n;}
function follow(){var v=sel.value;if(!v.trim())return;asked=v;box.textContent='';box.appendChild(h('p','muted','Following…'));vscode.postMessage({kind:'follow',selector:v});}
function draw(m){box.textContent='';if(m.error){var er=h('p','el-error',m.error);er.setAttribute('data-testid','trace-el-error');box.appendChild(er);return;}var t=m.table;
if(t.unchanged.length){var u=h('p','muted','unchanged: '+t.unchanged.join(' · '));u.setAttribute('data-testid','trace-unchanged');box.appendChild(u);}
if(t.ambiguous){box.appendChild(h('p','muted','The selector matches more than one element in '+t.ambiguous+' snapshots: the first is followed.'));}
var tb=h('table','el');tb.setAttribute('data-testid','trace-el-table');var hr=h('tr');hr.appendChild(h('th','','time'));hr.appendChild(h('th','','call'));
t.columns.forEach(function(c){hr.appendChild(h('th',c.core?'core':'extra',c.label));});tb.appendChild(hr);
t.rows.forEach(function(r){var tr=h('tr');tr.title=r.tip;tr.setAttribute('data-testid','trace-el-row');tr.appendChild(h('td','',r.at));tr.appendChild(h('td','',(r.call?'#'+r.call+' ':'')+r.phase));
if(r.absent){var a=h('td','muted',r.note||'not in the page');a.colSpan=Math.max(1,t.columns.length);tr.appendChild(a);}
else r.cells.forEach(function(c,i){var td=h('td',(t.columns[i].core?'core':'extra')+(c.kind!=='value'?' muted':'')+(c.changed?' chg':''),c.kind==='empty'?'—':c.text);if(c.changed)td.title=c.prev||'';tr.appendChild(td);});
tb.appendChild(tr);});box.appendChild(tb);if(t.more)box.appendChild(h('p','muted',t.more+' more snapshots are not shown.'));}
document.getElementById('follow-go').addEventListener('click',follow);sel.addEventListener('keydown',function(e){if(e.key==='Enter'){e.preventDefault();follow();}});
[].slice.call(document.querySelectorAll('button[data-follow]')).forEach(function(b){b.addEventListener('click',function(e){e.stopPropagation();sel.value=b.dataset.follow;det.open=true;follow();});});
window.addEventListener('message',function(e){var d=e.data||{};if(d.kind==='element'&&d.input===asked)draw(d);});
if(window.innerWidth&&window.innerWidth<800)det.open=false;`;

const script = (): string => `(function(){var vscode=acquireVsCodeApi();var rows=[].slice.call(document.querySelectorAll('li[data-i]'));var ticks=[].slice.call(document.querySelectorAll('.tick'));var cap=document.getElementById('caption');
var img=document.getElementById('frame-img');var note=document.getElementById('frame-note');var strip=document.getElementById('strip');var starts=JSON.parse(strip.dataset.starts||'[]');var total=Number(strip.dataset.total)||1;var cur=0;
${nearestIndex.toString()}
function set(i){if(!rows.length)return;cur=Math.max(1,Math.min(rows.length,i));rows.forEach(function(r){r.classList.toggle('sel',Number(r.dataset.i)===cur);});ticks.forEach(function(t){t.classList.toggle('sel',Number(t.dataset.i)===cur);});var r=rows[cur-1];r.setAttribute('aria-current','true');rows.forEach(function(x){if(x!==r)x.removeAttribute('aria-current');});r.scrollIntoView({block:'nearest'});cap.textContent=r.dataset.caption;vscode.postMessage({kind:'frame',index:cur});}
window.addEventListener('message',function(e){var d=e.data||{};if(d.kind!=='frame'||d.index!==cur)return;if(typeof d.src==='string'&&d.src.indexOf('data:image/jpeg;base64,')===0){img.src=d.src;img.hidden=false;note.textContent='';}else{img.hidden=true;img.removeAttribute('src');note.textContent=String(d.none||'');}});
document.addEventListener('keydown',function(e){if(e.target&&e.target.tagName==='INPUT')return;if(e.key==='ArrowDown'){e.preventDefault();set(cur+1);}else if(e.key==='ArrowUp'){e.preventDefault();set(cur-1);}});
rows.forEach(function(r){r.addEventListener('click',function(){set(Number(r.dataset.i));});});
strip.addEventListener('click',function(e){var b=strip.getBoundingClientRect();if(!b.width||!starts.length)return;set(nearestIndex(starts,(e.clientX-b.left)/b.width*total)+1);});
${followScript}
set(Number(document.body.dataset.t)||rows.length);})();`;

/** One call row: line 1 `#14 click <selector>` with the duration at the right, line 2 the error. */
/** What one assertion says in a tooltip: its text, with its outcome when that is not a plain pass or fail. */
const markLine = (m: AssertionMark): string => `${m.failed ? "✗" : m.unknown ? "?" : "✓"} ${m.unknown ? `outcome unknown: ${m.outcome}: ` : ""}${m.text || m.site}`;

/** The mark of a call row: ✗ when any assertion on it failed, else ? (muted) when one has an outcome that is neither pass nor fail, else ✓; the tooltip lists all. */
function callMark(marks: readonly AssertionMark[]): string {
  const state = marks.some((m) => m.failed) ? "fail" : marks.some((m) => m.unknown) ? "unknown" : "pass";
  const glyph = state === "fail" ? "✗" : state === "unknown" ? "?" : "✓";
  const label = state === "fail" ? "assertion failed" : state === "unknown" ? "assertion outcome unknown" : "assertion passed";
  return `<span class="amark ${state}" role="img" aria-label="${label}" title="${esc(marks.map(markLine).join("\n"))}" data-testid="trace-assertion">${glyph}</span> `;
}

function row(c: TraceCall, zero: number, marks: readonly AssertionMark[] = []): string {
  const caption = `#${c.index} ${c.label}${c.selector ? ` ${c.selector}` : ""}`;
  const at = `${caption} · ${(Math.max(0, c.startMs - zero) / 1000).toFixed(1)} s`;
  const dur = c.durationMs !== undefined ? `<span class="dur">${esc(durationText(c.durationMs))}</span>` : "";
  return `<li tabindex="-1" data-i="${c.index}" data-caption="${esc(at)}" data-testid="trace-call"><div class="l1"><span class="what">${marks.length ? callMark(marks) : ""}${esc(caption)}</span>${dur}</div>${c.selector ? `<button type="button" class="fbtn" data-follow="${esc(c.selector)}" aria-label="${esc(`Follow this element: ${c.selector}`)}" title="${esc(`Follow this element: ${c.selector}`)}" data-testid="trace-follow-call">Follow</button>` : ""}${c.error ? `<div class="l2" data-testid="trace-error">${esc(c.error)}</div>` : ""}</li>`;
}

/** The time strip: a tick per call along the trace (a failed call's tick is taller and red). */
function strip(calls: readonly TraceCall[], zero: number, total: number, marks: readonly AssertionMark[] = []): string {
  const starts = calls.map((c) => Math.round(c.startMs - zero));
  const ticks = calls.map((c, i) => {
    const x = (((starts[i] as number) / total) * 1000).toFixed(1);
    return c.error !== undefined ? `<rect class="tick fail" data-i="${c.index}" x="${x}" y="0" width="3" height="20"/>` : `<rect class="tick" data-i="${c.index}" x="${x}" y="6" width="2" height="8"/>`;
  });
  // an assertion is a diamond under the ticks at its time; a failed one is red and larger. Never tied to a call here.
  const diamonds = marks.filter((m) => m.ms !== undefined).map((m) => {
    const x = Math.min(1000, Math.max(0, (((m.ms as number) - zero) / total) * 1000));
    const r = m.failed ? 7 : 5;
    return `<polygon class="amark ${m.failed ? "fail" : m.unknown ? "unknown" : "pass"}" data-assertion="${m.index}" points="${(x - r).toFixed(1)},${24} ${x.toFixed(1)},${24 - r} ${(x + r).toFixed(1)},${24} ${x.toFixed(1)},${24 + r}"><title>${esc(m.unknown ? `outcome unknown: ${m.outcome}: ${m.text || m.site}` : `${m.failed ? "failed" : "passed"}: ${m.text || m.site}`)}</title></polygon>`;
  });
  return `<svg id="strip" class="strip" data-testid="trace-strip" role="img" aria-label="Calls in time: a tall mark is a failed call; a diamond is an assertion" viewBox="0 0 1000 32" preserveAspectRatio="none" data-starts="${esc(JSON.stringify(starts))}" data-total="${total}">${ticks.join("")}${diamonds.join("")}</svg>`;
}

/** The tab: the answer line, the calls, the frame at t, the time strip. */
export function tracePage(test: string | undefined, trace: Trace, nonce: string, unit?: string, assertions?: AssertionMarks): string {
  const zero = trace.calls[0]?.startMs ?? 0;
  const total = Math.max(1, Math.round(trace.durationMs));
  const title = traceTitle(test, trace.sha256, unit);
  const byCall = new Map<number, AssertionMark[]>();
  for (const m of assertions?.marks ?? []) if (m.call !== undefined) byCall.set(m.call, [...(byCall.get(m.call) ?? []), m]);
  const body = `<div class="tr" data-testid="trace-view"><div class="calls"><p class="answer" data-testid="trace-answer" title="${esc(`trace ${trace.sha256}${assertions?.note ? `\n${assertions.note}` : ""}`)}">${esc(answerLine(test, trace))}</p>
<ol aria-label="Calls" data-testid="trace-calls">${trace.calls.map((c) => row(c, zero, byCall.get(c.index))).join("")}</ol></div>
<div class="frame" data-testid="trace-frame"><img id="frame-img" data-testid="trace-frame-img" alt="The page at the selected call" hidden><div id="frame-note" class="muted" data-testid="trace-frame-note"></div>${strip(trace.calls, zero, total, assertions?.marks)}<div id="caption" data-testid="trace-caption"></div></div>
<details class="follow" id="follow" data-testid="trace-follow" open><summary>Follow an element</summary><label for="sel-input">Selector, or role and name</label><input id="sel-input" type="text" list="sels" autocomplete="off" spellcheck="false" data-testid="trace-follow-input" placeholder="button Save"><datalist id="sels">${[...new Set(trace.calls.map((c) => c.selector).filter((x): x is string => !!x))].slice(0, 300).map((x) => `<option value="${esc(x)}"></option>`).join("")}</datalist> <button type="button" class="go" id="follow-go" data-testid="trace-follow-go">Follow</button><div id="el-table" data-testid="trace-el"></div></details></div>`;
  // this view alone may show an image, and only a data: URL (the one JPEG the host sends for the selected call)
  return pageShell(title, body, nonce, script(), STYLE).replace("<body>", `<body data-t="${startWithMarks(trace, assertions)}">`).replace("img-src 'none'", "img-src data:");
}
