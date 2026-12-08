// The trace tab (B5, DESIGN.md §9): the answer line, the calls list and t. Pure functions (tested without VS Code). Every value
// is escaped; the page's script sets text with textContent and classes only, and reads nothing from the trace but the calls the
// reader kept (no snapshot, no frame): the frame area is an empty placeholder until the next step.
import { esc, pageShell } from "../ui/pages.js";
import type { Trace, TraceCall } from "./reader.js";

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
.tr{display:grid;gap:12px;grid-template-columns:1fr} .tr .answer{font-size:15px;margin:0 0 8px}
.tr ol{list-style:none;margin:0;padding:0} .tr li{padding:4px 8px;border-left:3px solid transparent;cursor:default} .tr li:focus{outline:1px solid var(--vscode-focusBorder)}
.tr li.sel{background:var(--vscode-list-activeSelectionBackground);color:var(--vscode-list-activeSelectionForeground);border-left-color:var(--vscode-focusBorder)}
.tr .l1{display:flex;gap:8px;justify-content:space-between} .tr .l1 .what{min-width:0;overflow-wrap:anywhere} .tr .l1 .dur{white-space:nowrap}
.tr .l2{color:var(--vscode-errorForeground)} .tr li.sel .l2{color:inherit;font-weight:600}
.tr .frame{border:1px solid var(--vscode-panel-border);border-radius:6px;min-height:120px;padding:10px;color:var(--wb-muted)}
.tr .frame img{display:block;max-width:100%;max-height:60vh;margin:0 auto;border:1px solid var(--vscode-panel-border)} .tr .frame img[hidden]{display:none}
.tr .strip{width:100%;height:20px;display:block;margin-top:8px;cursor:pointer} .tr .tick{fill:var(--wb-muted)} .tr .tick.fail{fill:var(--vscode-errorForeground)} .tr .tick.sel{fill:var(--vscode-focusBorder)}
.tr #caption{color:var(--vscode-foreground);margin-top:6px}
@media (min-width:800px){.tr{grid-template-columns:40% 1fr}} @media (max-width:799px){.tr .frame{order:-1;max-height:40vh;overflow:hidden} .tr .frame img{max-height:calc(40vh - 90px)}}`;

const script = (): string => `(function(){var vscode=acquireVsCodeApi();var rows=[].slice.call(document.querySelectorAll('li[data-i]'));var ticks=[].slice.call(document.querySelectorAll('.tick'));var cap=document.getElementById('caption');
var img=document.getElementById('frame-img');var note=document.getElementById('frame-note');var strip=document.getElementById('strip');var starts=JSON.parse(strip.dataset.starts||'[]');var total=Number(strip.dataset.total)||1;var cur=0;
${nearestIndex.toString()}
function set(i){if(!rows.length)return;cur=Math.max(1,Math.min(rows.length,i));rows.forEach(function(r){r.classList.toggle('sel',Number(r.dataset.i)===cur);});ticks.forEach(function(t){t.classList.toggle('sel',Number(t.dataset.i)===cur);});var r=rows[cur-1];r.setAttribute('aria-current','true');rows.forEach(function(x){if(x!==r)x.removeAttribute('aria-current');});r.scrollIntoView({block:'nearest'});cap.textContent=r.dataset.caption;vscode.postMessage({kind:'frame',index:cur});}
window.addEventListener('message',function(e){var d=e.data||{};if(d.kind!=='frame'||d.index!==cur)return;if(typeof d.src==='string'&&d.src.indexOf('data:image/jpeg;base64,')===0){img.src=d.src;img.hidden=false;note.textContent='';}else{img.hidden=true;img.removeAttribute('src');note.textContent=String(d.none||'');}});
document.addEventListener('keydown',function(e){if(e.key==='ArrowDown'){e.preventDefault();set(cur+1);}else if(e.key==='ArrowUp'){e.preventDefault();set(cur-1);}});
rows.forEach(function(r){r.addEventListener('click',function(){set(Number(r.dataset.i));});});
strip.addEventListener('click',function(e){var b=strip.getBoundingClientRect();if(!b.width||!starts.length)return;set(nearestIndex(starts,(e.clientX-b.left)/b.width*total)+1);});
set(Number(document.body.dataset.t)||rows.length);})();`;

/** One call row: line 1 `#14 click <selector>` with the duration at the right, line 2 the error. */
function row(c: TraceCall, zero: number): string {
  const caption = `#${c.index} ${c.label}${c.selector ? ` ${c.selector}` : ""}`;
  const at = `${caption} · ${(Math.max(0, c.startMs - zero) / 1000).toFixed(1)} s`;
  const dur = c.durationMs !== undefined ? `<span class="dur">${esc(durationText(c.durationMs))}</span>` : "";
  return `<li tabindex="-1" data-i="${c.index}" data-caption="${esc(at)}" data-testid="trace-call"><div class="l1"><span class="what">${esc(caption)}</span>${dur}</div>${c.error ? `<div class="l2" data-testid="trace-error">${esc(c.error)}</div>` : ""}</li>`;
}

/** The time strip: a tick per call along the trace (a failed call's tick is taller and red). */
function strip(calls: readonly TraceCall[], zero: number, total: number): string {
  const starts = calls.map((c) => Math.round(c.startMs - zero));
  const ticks = calls.map((c, i) => {
    const x = (((starts[i] as number) / total) * 1000).toFixed(1);
    return c.error !== undefined ? `<rect class="tick fail" data-i="${c.index}" x="${x}" y="0" width="3" height="20"/>` : `<rect class="tick" data-i="${c.index}" x="${x}" y="6" width="2" height="8"/>`;
  });
  return `<svg id="strip" class="strip" data-testid="trace-strip" role="img" aria-label="Calls in time: a tall mark is a failed call" viewBox="0 0 1000 20" preserveAspectRatio="none" data-starts="${esc(JSON.stringify(starts))}" data-total="${total}">${ticks.join("")}</svg>`;
}

/** The tab: the answer line, the calls, the frame at t, the time strip. */
export function tracePage(test: string | undefined, trace: Trace, nonce: string, unit?: string): string {
  const zero = trace.calls[0]?.startMs ?? 0;
  const total = Math.max(1, Math.round(trace.durationMs));
  const title = traceTitle(test, trace.sha256, unit);
  const body = `<div class="tr" data-testid="trace-view"><div><p class="answer" data-testid="trace-answer" title="${esc(`trace ${trace.sha256}`)}">${esc(answerLine(test, trace))}</p>
<ol aria-label="Calls" data-testid="trace-calls">${trace.calls.map((c) => row(c, zero)).join("")}</ol></div>
<div class="frame" data-testid="trace-frame"><img id="frame-img" data-testid="trace-frame-img" alt="The page at the selected call" hidden><div id="frame-note" class="muted" data-testid="trace-frame-note"></div>${strip(trace.calls, zero, total)}<div id="caption" data-testid="trace-caption"></div></div></div>`;
  // this view alone may show an image, and only a data: URL (the one JPEG the host sends for the selected call)
  return pageShell(title, body, nonce, script(), STYLE).replace("<body>", `<body data-t="${startIndex(trace)}">`).replace("img-src 'none'", "img-src data:");
}
