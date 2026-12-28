// rows: the workbench's one data block for the generic QM area. It shows a named query's answer as a
// table (or as one record's fields, option card), and knows nothing of any package: what to show comes from
// the plan's options, which the shell writes from the area declaration.
//   columns   the columns to show, in this order (default: every column the query answers)
//   pick      a row click emits `select` with this column's IRI (wired by the composition to a var)
//   open      a row click asks the host to open this column's IRI (with the row's claim): list → record
//   rules     keep only the rows whose ?rule is one of these (an area's findings.rules)
//   keys      keep only the rows whose ?key is one of these (an area's documents)
//   match     keep only the rows where one of these columns equals the subject's claim (a record's approvals:
//             ?record, the record claim the approval ?claim approves)
//   card      "yes": the first row as fields, not a table; a long-form answer (?field ?value, one row per field)
//             as all its rows' fields
//   tiles     "yes", with card: the fields as number tiles in one row (a label above its value); one row each at 440 px
//   caption   a line above the rows (a finding source's label)
//   ruleState rule ids this query checks: each is shown as passed, findings (n) or not run (the query failed)
//   emptyText what to say when no row is left (default: "No rows.")
//   atLeast   "column:n": keep only the rows whose column is at least n (e.g. agreement after 10 verdicts)
// A column `stamp` is shown as each row's source chip, and the row's numbers are marked as numbers.
//   page      "<param>=<column>": keyset paging over a refine param the use declares; "Next" asks again with the
//             param set to the last row's column (the query keeps the rows after it), "Previous" goes back
//   pageSize  the query's page size (its LIMIT): a full page offers "Next"
// A refine param the use declares with values (a reader's choice, ktonpkg refine) is a select above the table.
// The use's acts (sign / record through a control) are buttons; the host decides everything about them. With
//   target    the column naming what a row is about: each row gets the act buttons, about that row (the host checks it
//             is a row it served this block); without it the acts are one row of buttons below the table
//   subject   what an act on a row is about, when the row's target is no claim id (a git commit): "view" (the view's own place),
//             a column (that column of the row), or a literal sha256 id or http(s) IRI; the host decides it, the row still
//             gives the fields; a result that is no id or IRI is refused before the dialog. It is an option of this block,
//             a sibling of target and propose, not a field of the act:
//               "options": { "target": "commit", "propose": ["approvedCommit=commit"], "subject": "view" }
//   choices   "field=value|Button label": one button per choice and act; the value is proposed for the field.
//             "<control>:field=value|Button label" is a choice of that control's act only (an act without a choice of
//             its own is one plain button)
//   propose   "field=column": each row's act proposes that row's column for the field (never signed unseen: the shell
//             asks it, with the value as the default)
// The look:
//   title     a heading above the table; labels "column|Header": header text
//   numeric   columns that are numbers (also: typed xsd numbers, and values that read as one): right-aligned, tabular
//   group     a column: rows grouped under a header row per value (query order kept within a group), the column itself
//             not shown; groupLabels "value|Label"; groupSum a column summed in the header ("4 areas · 84 unsettled")
//   notCounted a column: a row with a value in it is not counted in its group's header (it is still drawn): a row that says why
//             a source could not be read is no item of the group
//   muted     a column: a row with a value there is drawn muted, not counted (as notCounted) and sorted last in its group; the value is the
//             first item of its line 2 (e.g. "replaced by 1a2b3c4d", "classification pending"). It has no details chevron when its details are empty
//   answerLine a line under the title, the answer first: "{n} commits waiting · oldest {oldest}": {n} the rows counted (not notCounted,
//             not muted) the filters keep, not only the chunk drawn; {oldest} the age of the oldest of them in the first `age` column ("6 d", "-" when
//             none). With server paging (pageSize) it counts the one page the query answered.
//             More counts over the same rows: {n:column=value} (rows whose column is that value), {n:column} (rows with a value in it),
//             {distinct:column} (how many different values); numbers have thousands separators.
//             "{n:needsWork} need work ({n:decision=open} open) · {n} elements · {distinct:spec} specs". A count ends in |singular|plural to read
//             with its word: "{n|commit|commits} waiting" is "1 commit waiting" or "3 commits waiting" ({n:column=value|one|many} and {distinct:column|one|many} too)
//   <column>Muted  a column answered beside another: a value there draws that column's cell muted (e.g. "not reviewed"), no column of its own
//   narrowValues a list of columns ("age", "review"), or ["yes"] for every one: below 560 px those of them on line 2 (moved there, or line 2 at every width) show their value only
//             ("6 d · not reviewed"), no label. Only for columns whose values say what they are; a bare number or a code keeps its label
//   groupCount "hide": the group header names no count of rows ("May be for you", not counted); groupSum stays
//   range     "rate,low,high,n": the rate cell is the value with a mini range bar on the scale "lo,hi,target" (scale),
//             the low column shows "low–high", n right-aligned; measurable a column: a row whose value is not "true"
//             reads "too few to measure" (muted, no bar)
//   total     a column summed in a footer row
//   short     columns shown short: a test id "repo:dir/File.kt#name" as "File.kt · name", an IRI with a label column
//             (<column>Label) as its label; the full value stays in the tooltip
//   evidence  a column (e.g. "cites": what a text cites, added by the shell's option cite) of packed artifacts (assertion, kind, sha256, run, name, mediaType, bytes, site, text[, thumb] per
//             line): assertion screenshots as thumbnails in assertion order (file:line and the assertion in the tooltip;
//             a click opens it full size, hash-checked), the error-context and the trace as links, "trace removed by
//             the token scan" (traceNote: a column saying so), "none" where nothing exists
//   groupNotes a column whose " | "-separated items repeat across a group's rows (e.g. the lane harness changes of a run): listed
//             once under the group's header; each row shows a small marker with the count and the items in its tooltip
//   filterBy  a column whose values are a choice above the table (filterAll: the label of "every row", default "All")
//   filters   several filters, each a select over one column, ANDed: a list of "column" or "column=default" (the default as for filterDefault:
//             "$me" or a literal), e.g. ["owner=$me", "decision=open"]. filterBy/filterDefault stay for one filter
//   tileFilter a count per value of one column as tiles that are that column's filter: a list of "key=value": column=<column>,
//             label=<a column holding each value's words>, tier1=<v1,v2> (full-size tiles; the rest are small, in one band), order=<v1,v2,...>
//             (else count descending). A tile counts the rows as filtered by the OTHER filters; a click sets the column's filter to that value
//             (aria-pressed), a second click goes back to All; a value with no rows stays, muted, with 0. Example:
//             "tileFilter": ["column=decision", "label=decisionLabel", "tier1=open,code-differs", "order=open,code-differs,agreed"]
//   filterDefault the choice the table opens on: "$me" (the value that is this window's person, which the host resolves: first the setting
//             kton.identity.personName (the short name packages write in owner fields), then the identity's name, its signer label,
//             the person key's names and id) or a literal value. When no row has it the table shows all, and says
//             "No rows for <it>, so showing all" (muted, next to the filter, gone once the reader picks); the reader can still pick All or another value. Example: "filterBy": "owner", "filterDefault": "$me"
//   <column>Warn  a line after the column's value in the warning colour (<column>WarnTip: its tooltip), e.g. a federation source whose last pull failed
//   narrowKeep the columns that stay on line 1 below 560 px (default: the first 2); the other line 1 columns move to line 2
//   narrowAlt "column|alt": below 560 px the cell of column shows the value of column alt when the row has one (e.g. "owner|ownerShort":
//             all names from 560 px, "first +n" below; the full list goes in <column>Tip)
//   narrowLine2 the order of line 2 below 560 px (moved columns and line2's own); columns it does not name follow, as they were.
//             Example: "narrowLine2": ["claims", "shared", "last"] puts a mark before a date. The last item of such a line is the
//             one that is cut: the items before it keep their width (they shrink only when they alone are wider than the line)
//   cols      the columns on line 1 of a row (about 3 to 5); no tier option at all: the first 4 shown columns
//   line2     "column|Label" (the label is optional): a muted second line under line 1, "label value · label value",
//             wrapping; a row never has a third line
//   details   "column|Label": the columns behind a chevron button in the first cell (aria-expanded) that opens a row
//             holding a definition list; with actsIn "details" the row's acts go there too. No tier option: the
//             shown columns beyond the 4th. A column is in one tier only (cols, then line2, then details).
//             Below 560 px the cols beyond the first 2 move into line2. Nothing scrolls sideways.
//   mono      columns (a list) whose values are drawn in the mono font and wrap anywhere, in the cells and in the details
//   chunk     a number: draw the first n rows, then a ghost button "Show n more" for the next n
//   openAct   a column naming what a row opens: each row with a value there has an "Open" act (read-only, through open@1)
//             The value is a claim (its IRI or sha256:…), or view:<package> for a view of another installed package, which opens in a
//             tab of its own (view:<package>/<the entry's file, e.g. ui/view.json> when that package has several views)
//   openLabel the openAct's label: a column of the answer (each row says its own; an empty value says "Open"), or, when
//             no such column exists, the text itself for every row ("Decide…"). Default "Open".
//   openArtifact  rows are run artifacts: a list "part=column" naming the columns that make the open intent's target, each part
//             optional with the default shown (run=run, name=name, sha256=sha256, mediaType=mediaType, test=test, unit=unitClaim,
//             and for a trace the run's assertions record and mapping: assertionsName, assertionsSha256, mappingName, mappingSha256, each pair
//             sent only when both have a value);
//             an empty list takes all the defaults, e.g. ["sha256=digest", "unit=u"]. A row with a name and a sha256 gets a "Look into" act (a trace archive) or "Open"
//             (any other file), through open@1 {artifact: {run, name, sha256, mediaType?, test?, unit?}}; the shell checks the
//             bytes against the sha256. A row whose name is a removed trace (trace*.zip.REMOVED) says "Trace removed: it held a
//             secret that couldn't be cleaned" and has no act.
//   pickArtifact  an act's field is picked from the run's artifacts, never typed (the shell asks, B12): a list of
//             "[control:]<field>|<package>/<query>|<param>=<column>[|many]", e.g. "evidence|runs.pkg/artifacts-of-run|run=run": the
//             query's $run is the row's `run` column; `many` is a list field. The shell reads it from the use's options.
//   age       columns that are times, shown as an age ("now", "45 min", "3 h", "6 d"; no weeks), right-aligned in tabular figures; the
//             tooltip is the local time then the value as given ("08.12.2026 14:03 · 2026-12-08T13:03:00Z"); a future or unparseable value
//             stays as given, with no age. The header says what the column is. The query's order stays.
//   actsAt    "last" (default) | "first": the column of the row's acts; it fits its buttons (one short button: about
//             60 px; two buttons stack, two lines at most, more sit two to a line), at most 14rem; the buttons never
//             break inside a word, and the column spans both lines of the row
//   ellipsis  a column kept on one line: it takes the width the other cells leave, a longer value is cut with an
//             ellipsis (in line 2 too, where the item is cut at the block's width), and its full text is the tooltip (the column's own <column>Tip when the answer has one). A
//             comma list names several columns. In a table that has other columns, this is the one that grows.
//   <column>Tip  a column answered beside another is that column's tooltip text (not shown as a column of its own)
//   a hex value of 16 or more characters (a hash) is shown as its first 8, the full value in the tooltip; a click or
//   Enter on it copies the full value
//   requireReviewed "[control:]repo|head|reviews[|base[|when]]" (when: a row column; only rows with a value there): the shell finds the commits a rerun at head would contain since
//             base (a query naming the commit the last run ran at; without one, the newest ancestor with an approval)
//             (each needs its own approval from the reviews query); while one has none, that control's act
//             is drawn disabled with the reason, and the commits are listed above the table
//   changesBetween "repo|from|to|path": the row's columns naming a mirrored repository, two commits and a test file; the
//             shell adds `changes` (the commits between them that touched the test or a helper it imports, each opening
//             its diff read-only, with its review from changesReviews "<query>": ?approvedCommit ?by ?when) and
//             `changesNote`; list "changes" among the columns to show them
//   stamp     column (default: a stamp column when the query answers one) | section (no column: each row keeps its
//             stamp, hidden when the part's source chip names it) | hide
export function mount(el, ctx) {
  const esc = ctx.kit.esc;
  const o = ctx.use.options ?? {};
  const allActs = ctx.use.blockActs ?? ctx.use.acts ?? [];
  // host acts (the window maps their command lines) are row buttons of their own; the other acts are the block's as before
  const acts = allActs.filter((a) => a.intent !== "host");
  const hostActs = allActs.filter((a) => a.intent === "host");
  const subjectClaim = ctx.subject?.claim ? `https://kton.dev/o/${String(ctx.subject.claim).replace(/^sha256:/, "")}` : null;
  const value = (b) => (b && typeof b.value === "string" ? b.value : "");
  const shortly = (v) => (/^https:\/\/kton\.dev\/o\/[0-9a-f]{64}$/.test(v) ? `sha256:${v.slice(19, 27)}…` : v);
  const refine = ctx.use.refine ?? {};
  const [pageParam, pageCol] = typeof o.page === "string" && o.page.includes("=") ? o.page.split("=", 2) : [undefined, undefined];
  const pageSize = Number(o.pageSize ?? 0) || 0;
  const paging = !!pageParam && !!refine[pageParam] && !!pageCol;
  // the reader's current refine values: a choice per declared values param, the page key; the plan's defaults first
  const cur = {};
  for (const [k, spec] of Object.entries(refine)) if (Array.isArray(spec.values)) cur[k] = value(ctx.use.params?.[k]) || String(spec.values[0] ?? "");
  const back = [];
  el.innerHTML = `${skeleton("lines")}`;

  const split = (x) => {
    const i = x.indexOf("|");
    return i < 0 ? [x, x] : [x.slice(0, i), x.slice(i + 1)];
  };
  const choices = (o.choices ?? []).map((c) => {
    const [cfv, label] = split(c);
    const k = cfv.indexOf("=");
    const left = cfv.slice(0, k);
    const colon = left.indexOf(":");
    return { control: colon < 0 ? undefined : left.slice(0, colon), field: colon < 0 ? left : left.slice(colon + 1), value: cfv.slice(k + 1), label };
  });
  const choicesOf = (a) => choices.map((c, ci) => ({ c, ci })).filter(({ c }) => c.control === undefined || c.control === a.control?.name);
  const proposes = (o.propose ?? []).map((p) => [p.slice(0, p.indexOf("=")), p.slice(p.indexOf("=") + 1)]).filter(([f]) => f);
  const perRow = (!!o.target && (acts.length > 0 || hostActs.length > 0)) || !!o.openAct || !!o.openArtifact;
  // requireReviewed (the shell's option): an act whose rerun contains a commit without a review is drawn disabled, with why
  const [blockedCtl, blockedWhy] = typeof o.blocked === "string" && o.blocked.includes("|") ? [o.blocked.slice(0, o.blocked.indexOf("|")), o.blocked.slice(o.blocked.indexOf("|") + 1)] : [undefined, undefined];
  // with blockedWhen (the rule's `when` column), only a row with a value there is under the rule
  const blockedFor = (a, r) => (blockedWhy && (blockedCtl === "*" || a.control?.name === blockedCtl) && (!o.blockedWhen || !r || value(r[o.blockedWhen])) ? blockedWhy : "");
  const reviewedNote = () =>
    Array.isArray(o.reviewed) && o.reviewed.length
      ? `<details class="reviewed" data-reviewed${blockedWhy ? " open" : ""}><summary>${blockedWhy ? `<b data-blocked-why>${esc(blockedWhy)}</b>` : esc(o.reviewed[0])}</summary><ul>${o.reviewed.map((l) => `<li>${esc(l)}</li>`).join("")}</ul></details>`
      : "";
  // openAct: a column naming what a row opens; each row with a value there gets an "Open" button (a read-only look, through open@1)
  // openLabel: a column naming the label per row (an empty value: "Open"), or, when the answer has no such column, the label itself
  let answered = null;
  const openLabelOf = (r) => (o.openLabel ? (answered && !answered.includes(o.openLabel) ? String(o.openLabel) : value(r[o.openLabel]) || "Open") : "Open");
  const openButton = (r, i) => (o.openAct && value(r[o.openAct]) ? `<button type="button" class="small ghost" data-row-open="${i}" data-testid="row-${i}-open">${esc(openLabelOf(r))}</button> ` : "");
  // openArtifact: the columns of the open intent's artifact target
  const artCols = o.openArtifact ? artifactColumns(o.openArtifact) : null;
  const artOf = (r) => (artCols ? artifactOf(artCols, r, value) : null);
  const artButton = (r, i) => {
    const a = artOf(r);
    if (!a) return "";
    if (isRemovedTrace(a.name)) return `<span class="kton-muted" data-art-removed data-testid="row-${i}-removed">${esc(REMOVED_TEXT)}</span> `;
    return `<button type="button" class="small ghost" data-row-art="${i}" data-testid="row-${i}-art">${esc(isTraceName(a.name) ? "Look into" : "Open")}</button> `;
  };
  const rowButtons = (r, i) =>
    openButton(r, i) + artButton(r, i) + (o.target ? rowActButtons(r, i) : openButton(r, i) || /data-row-art/.test(artButton(r, i)) ? `<span class="kton-muted" data-row-out="${i}"></span>` : "");
  // host acts: shown only on a row `when` allows; the tooltip ends with the command line, filled in with the row
  const hostButtons = (r, i) =>
    hostActs
      .map((a, hi) => (hostAllows(a, r, value) ? `<button type="button" class="small" data-row-host="${i}" data-host-i="${hi}" data-testid="row-${i}-host-${esc(a.id)}" data-tip="${esc(hostTip(a, r, value))}">${esc(a.label)}</button>` : ""))
      .filter(Boolean)
      .join(" ");
  const hostLine = (r) => (hostActs.some((a) => hostAllows(a, r, value)) && value(r[o.target]) ? `<span class="l2i host-out" data-host-out data-host-target="${esc(value(r[o.target]))}"></span>` : "");
  const rowActButtons = (r, i) =>
    value(r[o.target])
      ? hostButtons(r, i) + (hostButtons(r, i) ? " " : "") + acts
          .flatMap((a, ai) => {
            const own = choicesOf(a);
            return own.length ? own.map(({ c, ci }) => ({ a, ai, c, ci })) : [{ a, ai, c: null, ci: -1 }];
          })
          .map(({ a, ai, c, ci }) => {
            const why = blockedFor(a, r);
            return `<button type="button" class="small" data-row-act="${i}" data-act-i="${ai}" data-choice="${ci}" data-testid="row-${i}-${esc(c ? c.value : a.control?.name ?? a.intent)}"${why ? ` disabled data-blocked data-tip="${esc(why)}"` : ""}>${esc(c ? c.label : a.label ?? a.intent)}</button>`;
          })
          .join(" ") + ` <span class="kton-muted" data-row-out="${i}"></span>`
      : "";
  const wireRowActs = (rows) => {
    for (const b of el.querySelectorAll("button[data-row-open]")) {
      b.addEventListener("click", (ev) => {
        ev.stopPropagation();
        const row = rows[Number(b.dataset.rowOpen)];
        const out = el.querySelector(`[data-row-out="${b.dataset.rowOpen}"]`);
        b.disabled = true;
        ctx.intent({ kind: "open", uri: value(row[o.openAct]) }).then((res) => {
          b.disabled = false;
          if (out) out.textContent = res?.refused ? `Not opened: ${res.refused.why ?? res.refused}` : res?.result?.message ?? "";
        });
      });
    }
    for (const b of el.querySelectorAll("button[data-row-art]")) {
      b.addEventListener("click", (ev) => {
        ev.stopPropagation();
        const a = artOf(rows[Number(b.dataset.rowArt)]);
        const out = el.querySelector(`[data-row-out="${b.dataset.rowArt}"]`);
        if (!a || isRemovedTrace(a.name)) return;
        b.disabled = true;
        ctx.intent({ kind: "open", artifact: a }).then((res) => {
          b.disabled = false;
          if (!out) return;
          // a success writes nothing in the row; a refusal is one muted line (the full text is its title, and a toast says it whole)
          const o = openOutcome(res);
          out.textContent = o.line;
          out.className = o.line ? "kton-muted wb-refusal" : "kton-muted";
          if (o.full) out.setAttribute("title", o.full);
          else out.removeAttribute("title");
        });
      });
    }
    for (const b of el.querySelectorAll("button[data-row-act]")) {
      b.addEventListener("click", (ev) => {
        ev.stopPropagation();
        const row = rows[Number(b.dataset.rowAct)];
        const a = acts[Number(b.dataset.actI)];
        const c = choices[Number(b.dataset.choice)];
        const out = el.querySelector(`[data-row-out="${b.dataset.rowAct}"]`);
        const fields = {};
        for (const [f, col] of proposes) if (value(row[col])) fields[f] = value(row[col]);
        if (c) fields[c.field] = c.value;
        b.disabled = true;
        ctx.intent({ kind: a.intent, control: a.control, about: a.about, fields, target: value(row[o.target]) }).then((res) => {
          b.disabled = false;
          if (out) out.textContent = res?.refused ? `Not done: ${res.refused.why ?? res.refused}` : res?.result?.message ?? (res?.done ? "Done." : "");
          if (out && res?.result?.claim) out.dataset.claim = res.result.claim;
          announceAct(res, ctx.use.key);
        });
      });
    }
    wireHostActs(rows);
  };
  // ---- host acts: the window maps the command line; the block shows a running act, its result and a second click to confirm
  // row target -> the last state of a host act on it (hostStatusText). Kept per use outside this mount: the frame draws its
  // blocks anew when a host source is read again (after the act itself), and a result must survive that
  const hostStatus = hostStatusStore(ctx.use.key);
  const hostRunning = new Set(); // "<act id>|<row target>": one run per act and row at a time
  const gate = confirmGate();
  let hostTimer = null;
  const paintHost = () => {
    for (const span of el.querySelectorAll("[data-host-out]")) {
      const st = hostStatus.get(span.dataset.hostTarget);
      const text = st ? hostStatusText(st, Date.now()) : "";
      span.textContent = text;
      span.classList?.toggle("kton-error", !!st && st.phase === "failed");
      const tr = span.closest?.("tr");
      // a row with no line 2 of its own shows this one only while it has something to say
      if (tr && tr.dataset.hostL2 !== undefined) tr.hidden = !text;
    }
  };
  const tickHost = () => {
    paintHost();
    if (!hostRunning.size && hostTimer) {
      clearInterval(hostTimer);
      hostTimer = null;
    }
  };
  const wireHostActs = (rows) => {
    for (const b of el.querySelectorAll("button[data-row-host]")) {
      const row = rows[Number(b.dataset.rowHost)];
      const a = hostActs[Number(b.dataset.hostI)];
      const target = value(row[o.target]);
      const key = `${a.id}|${target}`;
      if (hostRunning.has(key)) b.disabled = true;
      b.addEventListener("click", (ev) => {
        ev.stopPropagation();
        if (hostRunning.has(key)) return;
        if (a.confirm) {
          if (gate.click(key) === "arm") {
            b.textContent = `Click again to ${a.label}`;
            b.dataset.armed = "";
            setTimeout(() => {
              if (b.dataset.armed === undefined) return;
              delete b.dataset.armed;
              b.textContent = a.label;
            }, CONFIRM_MS);
            return;
          }
          delete b.dataset.armed;
          b.textContent = a.label;
        }
        const terminal = a.kind === "terminal";
        if (!terminal) {
          hostRunning.add(key);
          hostStatus.set(target, { phase: "running", since: Date.now() });
          b.disabled = true;
          paintHost();
          if (!hostTimer) hostTimer = setInterval(tickHost, 1000);
        }
        ctx.intent({ kind: "host", act: a.id, target }).then((res) => {
          hostRunning.delete(key);
          b.disabled = false;
          const h = res?.result?.host;
          if (res?.refused) hostStatus.set(target, { phase: "failed", why: String(res.refused.why ?? res.refused) });
          else if (terminal) hostStatus.delete(target);
          else hostStatus.set(target, h?.ok ? { phase: "done", out: h.line ?? "", at: h.at ?? Date.now() } : { phase: "failed", why: h?.line ?? "no answer" });
          tickHost();
        });
      });
    }
    paintHost();
  };
  const actButtons = () =>
    acts.length && !perRow
      ? `<div class="kton-act" data-area-acts>${acts
          .map((a, i) => `<button type="button" class="${actClasses(acts)[i]}" data-act="${i}" data-testid="act-${esc(a.control?.name ?? a.intent)}"${blockedFor(a) ? ` disabled data-blocked data-tip="${esc(blockedFor(a))}"` : typeof a.tip === "string" && a.tip ? ` data-tip="${esc(a.tip)}"` : ""}>${esc(a.label ?? a.intent)}</button>`)
          .join("")}<span class="kton-muted" data-act-out></span></div>`
      : "";
  const wireActs = () => {
    for (const b of el.querySelectorAll("[data-act]")) {
      b.addEventListener("click", () => {
        const a = acts[Number(b.dataset.act)];
        const out = el.querySelector("[data-act-out]");
        b.disabled = true;
        ctx.intent({ kind: a.intent, control: a.control, about: a.about, fields: {} }).then((r) => {
          b.disabled = false;
          if (out) out.textContent = r?.refused ? `Not done: ${r.refused.why ?? r.refused}` : r?.result?.message ?? (r?.done ? "Done." : "");
          announceAct(r, ctx.use.key);
        });
      });
    }
  };

  // the rows drawn that carry a mark (an approval whose file changed since): "N with file changed since approval" (never counts a hidden row)
  const MARK_LINE = {
    element: (n) => `${n} changed since approval`,
    file: (n, gone) => `${n} with file changed${gone ? " or gone" : ""} since approval`,
  };
  const markLine = (rs) => {
    const marks = rs.flatMap((r) => Object.keys(r).filter((k) => k.endsWith("Mark") && value(r[k])).slice(0, 1).map((k) => value(r[k])));
    if (!marks.length) return "";
    // an element marker ("changed since": the lines of what was approved differ) and a whole-file marker ("file changed since", "file gone since")
    const element = marks.filter((m) => m === "changed since").length;
    const files = marks.filter((m) => m !== "changed since");
    const parts = [element ? MARK_LINE.element(element) : "", files.length ? MARK_LINE.file(files.length, files.some((m) => /\bgone\b/.test(m))) : ""].filter(Boolean);
    return `<p class="wb-mark" data-mark-count>${parts.join(" \u00b7 ")}</p>`;
  };
  // answerLine: the answer first, under the title, over the rows counted (not notCounted, not muted) after every filter
  const answerLine = (rs) => {
    if (typeof o.answerLine !== "string" || !o.answerLine) return "";
    const counted = rs.filter((r) => !(o.muted && value(r[o.muted])) && !(o.notCounted && value(r[o.notCounted])));
    const ageCol = Array.isArray(o.age) ? o.age[0] : o.age;
    const times = ageCol ? counted.map((r) => Date.parse(value(r[ageCol]))).filter(Number.isFinite) : [];
    const oldest = times.length ? ageOf(new Date(Math.min(...times)).toISOString(), Date.now()) || "-" : "-";
    return `<p class="answer-line" data-answer-line>${esc(answerText(o.answerLine, counted, oldest, value))}${cutN ? ` <span class="kton-muted" data-cut-of>(of the first ${cutOf(cutN)})</span>` : ""}${unread.length ? ` <span class="kton-muted" data-unread-of>${esc(withoutWords(unread))}</span>` : ""}</p>`;
  };
  const caption = () => (o.caption ? `<p class="kton-muted" data-area-caption>${esc(o.caption)}</p>` : "");
  // one line per rule this query checks: passed, findings (n), or not run (why)
  const ruleStates = (rows, why) =>
    o.ruleState && o.ruleState.length
      ? `<ul data-rule-states>${o.ruleState
          .map((id) => {
            const n = rows ? rows.filter((x) => value(x.rule) === id).length : 0;
            const state = !rows ? "not-run" : n ? "findings" : "passed";
            const text = !rows ? `not run (${why})` : n ? `findings (${n})` : "passed";
            return `<li data-rule-state="${esc(id)}" data-state="${state}" data-n="${n}"><strong>${esc(id)}</strong>: ${esc(text)}</li>`;
          })
          .join("")}</ul>`
      : "";
  const short = (v) => v.replace(/^.*[#/]/, "") || v;
  // narrow: the block is under 560 px wide (a resize observer redraws when that changes); open: the rows whose details are open
  let narrow = false;
  const openRows = new Set();
  const normName = (v) => String(v).replace(/\s*\([^)]*\)\s*$/, "").trim().toLowerCase();
  const chunkN = Math.max(0, Math.trunc(Number(o.chunk) || 0));
  let shownN = chunkN;
  let lastDraw = null;
  const measure = () => (el.clientWidth > 0 ? el.clientWidth < NARROW_PX : narrow);
  // filters: one select per column, ANDed. A column's choice is undefined until the reader picks (then "" is All); until then its default
  // decides, tried again at every draw. The tile column (tileFilter) is a filter too: its tiles and its select are one state.
  const tile = tileSpecOf(o.tileFilter);
  const filterSpecs = [];
  if (Array.isArray(o.filters)) {
    for (const e of o.filters) {
      const t = String(e);
      const i = t.indexOf("=");
      filterSpecs.push({ col: (i < 0 ? t : t.slice(0, i)).trim(), def: i < 0 ? "" : t.slice(i + 1).trim() });
    }
  } else if (o.filterBy) filterSpecs.push({ col: o.filterBy, def: o.filterDefault ?? "" });
  if (tile && !filterSpecs.some((f) => f.col === tile.column)) filterSpecs.push({ col: tile.column, def: "" });
  const legacyFilter = !Array.isArray(o.filters) && !tile && filterSpecs.length === 1;
  const filterVals = {};
  // the answer stopped at the query's limit: how many rows it holds (0: it is whole); the counts then are of those rows only
  let cutN = 0;
  // sources the cockpit left out of the answer (`unreadSources`, only code source.unreadable): said under the title, and on the counts
  let unread = [];
  const cutOf = (n) => Number(n).toLocaleString("en");
  const draw = (vars, rows) => {
    lastDraw = [vars, rows];
    answered = vars;
    narrow = measure();
    let filterHtml = "";
    const all = rows;
    const chosenOf = {};
    const picks = [];
    const active = filterSpecs.filter((f) => f.col && vars.includes(f.col));
    for (const f of active) {
      const values = [...new Set(all.map((r) => value(r[f.col])).filter(Boolean))].sort();
      let note = "";
      if (filterVals[f.col] === undefined && f.def) {
        const me = f.def === "$me";
        const wanted = (me ? (Array.isArray(o.filterMe) ? o.filterMe : []) : [String(f.def)]).map(normName);
        const hit = values.find((v) => wanted.includes(normName(v)));
        if (hit !== undefined) filterVals[f.col] = hit;
        else note = `No rows for ${me ? (o.filterMe?.[0] ?? "this window") : f.def}, so showing all`;
      }
      const chosen = filterVals[f.col] !== undefined && values.includes(filterVals[f.col]) ? filterVals[f.col] : "";
      if (filterVals[f.col] && !values.includes(filterVals[f.col])) filterVals[f.col] = ""; // a value that is gone: All
      chosenOf[f.col] = chosen;
      picks.push({ f, values, chosen, note });
    }
    // the tiles count the rows as the OTHER filters leave them, so a tile never shrinks because of its own choice
    const tileBase = tile && vars.includes(tile.column) ? all.filter((r) => active.every((f) => f.col === tile.column || !chosenOf[f.col] || value(r[f.col]) === chosenOf[f.col])) : [];
    // a select shows the words of the label column (<column>Label, or tileFilter's label) and keeps the raw value as the option's value; the
    // tileFilter column's select says what its tiles say, with the same counts: "Open (61)"
    for (const { f, values, chosen, note } of picks) {
      const isTile = !!tile && tile.column === f.col;
      const labelCol = isTile && tile.label ? tile.label : vars.includes(`${f.col}Label`) ? `${f.col}Label` : "";
      const words = (v) => (labelCol ? value((all.find((r) => value(r[f.col]) === v) ?? {})[labelCol]) : "") || v;
      const countOf = (v) => tileBase.filter((r) => value(r[f.col]) === v && !(o.muted && value(r[o.muted])) && !(o.notCounted && value(r[o.notCounted]))).length;
      const text = (v) => (isTile ? `${words(v)} (${cutOf(countOf(v))})` : words(v));
      // the tile column's options come in the tiles' order (the tileFilter order, then the count, then the words); the others stay as they were
      const rank = (v) => (tile.order.includes(v) ? tile.order.indexOf(v) : tile.order.length);
      const listed = isTile ? [...values].sort((a, b) => rank(a) - rank(b) || countOf(b) - countOf(a) || a.localeCompare(b)) : values;
      if (values.length > 1) filterHtml += `<label class="kton-muted">${esc(String(f.col).charAt(0).toUpperCase() + String(f.col).slice(1))} <select data-filter-by${legacyFilter ? "" : ` data-filter-col="${esc(f.col)}"`}><option value=""${chosen ? "" : " selected"}>${esc(o.filterAll || "All")}</option>${listed.map((v) => `<option value="${esc(v)}"${v === chosen ? " selected" : ""}>${esc(text(v))}</option>`).join("")}</select></label>`;
      if (note) filterHtml += `<span class="kton-muted" data-filter-note>${esc(note)}</span>`;
    }
    // the tiles count the rows as the OTHER filters leave them, so a tile never shrinks because of its own choice
    const tilesHtml = tile && vars.includes(tile.column) ? tilesFor(tile, tileBase, all, chosenOf[tile.column] ?? "", value, esc, o) : "";
    rows = all.filter((r) => active.every((f) => !chosenOf[f.col] || value(r[f.col]) === chosenOf[f.col]));
    // the answer line counts every row the filters keep, not only the chunk drawn below (kton-review F1 on #530)
    const answer = answerLine(rows);
    const stampMode = o.stamp === "section" || o.stamp === "hide" ? o.stamp : "column";
    const cols = (o.columns && o.columns.length ? o.columns : vars.filter((c) => !(c.endsWith("Label") && vars.includes(c.slice(0, -5))))).filter((c) => vars.includes(c)).filter((c) => !(stampMode !== "column" && c === "stamp") && c !== o.group);
    let body;
    if (!rows.length) body = `${emptyBox(esc, o.emptyText || "No rows.", o.emptyHow)}`;
    else if (o.card === "yes" && vars.includes("field") && vars.includes("value")) {
      // long form: one row per field (a field may repeat: a list of values)
      body = `<dl class="kton-card" data-area-card data-count="${rows.length}">${rows
        .map((r) => `<dt>${esc(short(value(r.field)))}</dt><dd data-col="${esc(short(value(r.field)))}">${esc(shortly(value(r.value)))}</dd>`)
        .join("")}</dl>`;
    } else if (o.card === "yes") {
      const r = rows[0];
      const tiles = o.tiles === "yes";
      const lab = new Map((o.labels ?? []).map((l) => (l.includes("|") ? [l.slice(0, l.indexOf("|")), l.slice(l.indexOf("|") + 1)] : [l, l])));
      body = `<dl class="kton-card${tiles ? " kton-tiles" : ""}" data-area-card>${cols
        .filter((c) => r[c])
        .map((c) => {
          const pair = `<dt>${esc(tiles ? lab.get(c) ?? c : c)}</dt><dd data-col="${esc(c)}">${esc(shortly(value(r[c])))}</dd>`;
          return tiles ? `<div>${pair}</div>` : pair;
        })
        .join("")}</dl>`;
    } else {
      const click = o.pick || o.open;
      // chunk: only the first n rows are drawn; a ghost button names the step ("Show 50 more") and draws the next n
      const all = rows.length;
      if (chunkN && !o.group) rows = rows.slice(0, shownN);
      const t = table(rows, cols, { o, esc, value, shortly, click, perRow, rowButtons, hostLine, vars, narrow, open: openRows });
      body = t.html;
      rows = t.rows; // grouped: the drawn order, which data-row indexes
      if (chunkN && !o.group && all > rows.length) body += `<div class="kton-pager" data-more-wrap><button type="button" class="ghost small" data-more>Show ${Math.min(chunkN, all - rows.length)} more</button> <span class="kton-muted">${rows.length} of ${all} shown</span></div>`;
    }
    const choices = Object.entries(refine)
      .filter(([, spec]) => Array.isArray(spec.values))
      .map(([k, spec]) => `<label class="kton-muted">${esc(k)} <select data-refine="${esc(k)}">${spec.values.map((v) => `<option${String(v) === cur[k] ? " selected" : ""}>${esc(String(v))}</option>`).join("")}</select></label>`)
      .join(" ");
    const page = paging
      ? `<div class="kton-pager" data-pager data-page="${back.length + 1}"><span class="kton-muted">Page ${back.length + 1} · rows ${back.length * pageSize + (rows.length ? 1 : 0)}–${back.length * pageSize + rows.length}</span>${back.length ? ` <button type="button" class="small" data-page-prev>Previous</button>` : ""}${pageSize && rows.length >= pageSize ? ` <button type="button" class="small" data-page-next>Next</button>` : ""}</div>`
      : "";
    el.innerHTML = `${o.title ? `<h3 data-block-title>${esc(o.title)}</h3>` : ""}${answer}${cutN ? `<p class="kton-muted" data-cut-note>Showing the first ${cutOf(cutN)} rows; the query has more</p>` : ""}${unread.length ? unreadNote(esc, unread) : ""}${reviewedNote()}${caption()}${filterHtml ? `<div class="kton-refine" data-filter>${filterHtml}</div>` : ""}${tilesHtml}${cutN && tilesHtml ? `<p class="kton-muted" data-cut-of-tiles>(counts of the first ${cutOf(cutN)})</p>` : ""}${unread.length && tilesHtml ? `<p class="kton-muted" data-unread-of-tiles>${esc(withoutWords(unread))}</p>` : ""}${markLine(rows)}${ruleStates(rows)}${choices ? `<div class="kton-refine" data-refines>${choices}</div>` : ""}${body}${page}${actButtons()}`;
    for (const mb of el.querySelectorAll(".mb[data-lo]")) for (const k of ["lo", "hi", "pt", "t"]) mb.style.setProperty(`--${k}`, mb.dataset[k]);
    for (const b of el.querySelectorAll("button[data-art]")) {
      b.addEventListener("click", (ev) => {
        ev.stopPropagation();
        const [run, name, sha256, mediaType] = JSON.parse(b.dataset.art);
        b.disabled = true;
        ctx.intent({ kind: "open", artifact: { run, name, sha256, ...(mediaType ? { mediaType } : {}) } }).then((res) => {
          b.disabled = false;
          if (res?.refused) b.title = `Not opened: ${res.refused.why ?? res.refused}`;
        });
      });
    }
    for (const b of el.querySelectorAll("button[data-src]")) {
      b.addEventListener("click", (ev) => {
        ev.stopPropagation();
        const [repo, commit] = JSON.parse(b.dataset.src);
        b.disabled = true;
        ctx.intent({ kind: "open", source: { repo, commit, diff: true } }).then((res) => {
          b.disabled = false;
          if (res?.refused) b.title = `Not opened: ${res.refused.why ?? res.refused}`;
        });
      });
    }
    el.querySelector("button[data-more]")?.addEventListener("click", () => {
      shownN += chunkN;
      if (lastDraw) draw(lastDraw[0], lastDraw[1]);
    });
    for (const b of el.querySelectorAll("button[data-disc]")) {
      b.addEventListener("click", (ev) => {
        ev.stopPropagation();
        const n = Number(b.dataset.disc);
        const open = b.getAttribute("aria-expanded") !== "true";
        b.setAttribute("aria-expanded", open ? "true" : "false");
        const det = el.querySelector(`tr[data-det="${n}"]`);
        if (det) det.hidden = !open;
        if (open) openRows.add(n);
        else openRows.delete(n);
      });
    }
    for (const h of el.querySelectorAll(".hash[data-copy]")) {
      const copy = (ev) => {
        ev.stopPropagation();
        try {
          globalThis.navigator?.clipboard?.writeText(h.dataset.copy);
        } catch {}
      };
      h.addEventListener("click", copy);
      h.addEventListener("keydown", (ev) => {
        if (ev.key === "Enter" || ev.key === " ") {
          ev.preventDefault();
          copy(ev);
        }
      });
    }
    fitColumns(el);
    for (const th of el.querySelectorAll("th.acts-h:not([data-actw='0'])")) th.style.setProperty("width", `${actsWidth(Number(th.dataset.actw), Number(th.dataset.actmin), el.clientWidth)}px`);
    const refilter = () => {
      shownN = chunkN;
      draw(lastDraw[0], lastDraw[1]);
    };
    if (legacyFilter) {
      el.querySelector("select[data-filter-by]")?.addEventListener("change", (ev) => {
        filterVals[filterSpecs[0].col] = ev.target.value;
        refilter();
      });
    } else {
      for (const sel of el.querySelectorAll("select[data-filter-col]")) {
        sel.addEventListener("change", (ev) => {
          filterVals[sel.dataset.filterCol] = ev.target.value;
          refilter();
        });
      }
    }
    // a tile is its column's filter: pressed = chosen, a second click goes back to All
    for (const b of el.querySelectorAll("button[data-tile]")) {
      b.addEventListener("click", () => {
        const v = b.dataset.tile;
        filterVals[tile.column] = filterVals[tile.column] === v ? "" : v;
        refilter();
      });
    }
    wireActs();
    wireRowActs(rows);
    for (const m of el.querySelectorAll("[data-mark-open]")) {
      const go = (ev) => {
        ev.stopPropagation();
        ctx.intent({ kind: "open", uri: m.dataset.markOpen, claimPage: true });
      };
      m.addEventListener("click", go);
      m.addEventListener("keydown", (ev) => { if (ev.key === "Enter") go(ev); });
    }
    for (const sel of el.querySelectorAll("select[data-refine]")) {
      sel.addEventListener("change", () => {
        cur[sel.dataset.refine] = sel.value;
        if (paging) delete cur[pageParam];
        back.length = 0;
        load();
      });
    }
    el.querySelector("[data-page-next]")?.addEventListener("click", () => {
      back.push(cur[pageParam] ?? "");
      cur[pageParam] = value(rows[rows.length - 1]?.[pageCol]);
      load();
    });
    el.querySelector("[data-page-prev]")?.addEventListener("click", () => {
      const prev = back.pop();
      if (prev) cur[pageParam] = prev;
      else delete cur[pageParam];
      load();
    });
    for (const tr of el.querySelectorAll("tr[data-target]")) {
      tr.addEventListener("click", () => {
        const row = rows[Number(tr.dataset.row ?? tr.dataset.l2)];
        if (o.pick) ctx.intent({ kind: "select", value: tr.dataset.target });
        else if (o.open) ctx.intent({ kind: "open", uri: tr.dataset.target, ...(row.claim ? { claim: value(row.claim) } : {}) });
      });
    }
  };

  const load = () => stamped(el, esc, ctx.request("query@1", Object.keys(cur).length ? { refine: { ...cur } } : {}), ctx.use.key).then(
    (r) => {
      // a text host source answers {text} (a failed read says so in the same text, failed: true): preformatted, textContent only
      if (typeof r?.text === "string") {
        if (r.text.trim() === "" && !r.failed) {
          el.innerHTML = `${caption()}${emptyBox(esc, o.emptyText || "No rows.", o.emptyHow)}`;
          return;
        }
        el.innerHTML = `${caption()}<pre class="host-text" data-host-text${r.failed ? " data-failed" : ""}></pre>`;
        const pre = el.querySelector("pre[data-host-text]");
        if (pre) pre.textContent = r.text;
        return;
      }
      const vars = r?.head?.vars ?? [];
      let rows = r?.results?.bindings ?? [];
      if (o.rules) rows = rows.filter((x) => o.rules.includes(value(x.rule)));
      if (o.keys) rows = rows.filter((x) => o.keys.includes(value(x.key)));
      if (o.match) rows = subjectClaim ? rows.filter((x) => [].concat(o.match).some((c) => value(x[c]) === subjectClaim)) : [];
      if (o.atLeast) {
        const [col, min] = o.atLeast.split(":");
        rows = rows.filter((x) => Number(value(x[col])) >= Number(min));
      }
      cutN = r?.truncated ? (r?.results?.bindings ?? []).length : 0;
      unread = unreadOf(r?.unreadSources);
      draw(vars, rows);
    },
    (e) => {
      failedBlock(el, e, { esc, use: ctx.use.key, before: `${caption()}${ruleStates(null, "the query failed")}`, retry: load });
    },
  );
  load();
  const ro = typeof globalThis.ResizeObserver === "function" ? new globalThis.ResizeObserver(() => {
    if (!lastDraw) return;
    if (measure() !== narrow) draw(lastDraw[0], lastDraw[1]);
    else fitColumns(el); // the same layout at a new width: the fixed column widths are fitted to it again (never sideways scrolling)
  }) : null;
  if (ro) ro.observe(el);
  return { set() {}, destroy() { ro?.disconnect(); } };
}

// ---- host acts (the window maps the command line; see src/host-actions.ts, which is the authority on all of this)

/** A confirm act's second click must come within this many ms of the first. */
export const CONFIRM_MS = 5000;

/**
 * The two-click gate of a `confirm` act: the first click arms it (the button reads "Click again to <label>"), a second
 * within CONFIRM_MS runs it, and after that the act is armed again from scratch. `now` is the clock (a fake in tests).
 */
export function confirmGate({ now = Date.now, ms = CONFIRM_MS } = {}) {
  const until = new Map();
  return {
    click(key) {
      const t = now();
      const u = until.get(key);
      if (u !== undefined && t <= u) {
        until.delete(key);
        return "run";
      }
      until.set(key, t + ms);
      return "arm";
    },
    isArmed(key) {
      const u = until.get(key);
      return u !== undefined && now() <= u;
    },
  };
}

/** Is the act shown on this row: with `when`, only a row whose column has one of the values (never shown disabled). */
export function hostAllows(act, row, value = (b) => (b && typeof b.value === "string" ? b.value : "")) {
  if (!act.when) return true;
  return act.when.in.includes(value(row[act.when.column]));
}

/** Shell quoting for display only (the same as host-actions.ts shellQuote). */
export function shellQuote(s) {
  if (s !== "" && /^[A-Za-z0-9_@%+=:,./-]+$/.test(s)) return s;
  return `'${s.replace(/'/g, "'\\''")}'`;
}

/** The act's line as the window maps it with the row's values in, for display (the host fills the real one). */
export function hostFilled(act, row, value = (b) => (b && typeof b.value === "string" ? b.value : "")) {
  if (!Array.isArray(act.argv)) return "";
  const vals = {};
  for (const [name, src] of Object.entries(act.holes ?? {})) vals[name] = typeof src === "string" && src.startsWith("row.") ? value(row[src.slice(4)]) : String(src);
  return act.argv.map((el) => shellQuote(el.replace(/\$\{([A-Za-z_][A-Za-z0-9_]*)\}/g, (_m, n) => (Object.prototype.hasOwnProperty.call(vals, n) ? vals[n] : "")))).join(" ");
}

/** The tooltip of a host act: what it does, and the command line it runs, last. */
export function hostTip(act, row, value) {
  const line = hostFilled(act, row, value);
  return line ? `${act.label}\nRuns: ${line}` : act.label;
}

const hhmm = (ms) => {
  const d = new Date(ms);
  return `${String(d.getHours()).padStart(2, "0")}:${String(d.getMinutes()).padStart(2, "0")}`;
};

/**
 * Line 2 of a row with a host act: "Running · 12 s", then "Done · <first stdout line> · 14:05", or
 * "Failed · <first stderr line or the exit code>" (the block draws that one in the error colour).
 */
const HOST_STATUS = new Map();
/** The host-act states of one use's rows (target → state), the same Map for every mount of that use. */
export function hostStatusStore(useKey) {
  const k = String(useKey ?? "");
  let m = HOST_STATUS.get(k);
  if (!m) HOST_STATUS.set(k, (m = new Map()));
  return m;
}

export function hostStatusText(st, now) {
  if (st.phase === "running") return `Running · ${Math.max(0, Math.floor((now - st.since) / 1000))} s`;
  if (st.phase === "done") return ["Done", st.out, hhmm(st.at)].filter(Boolean).join(" · ");
  return `Failed · ${st.why}`;
}

/** One primary per object: the first sign act is primary, every other act secondary (record included). */
export function actClasses(acts) {
  const first = acts.findIndex((a) => a.intent === "sign");
  return acts.map((_, i) => (i === first ? "primary" : "secondary"));
}

const NUM_RE = /^-?\d+(\.\d+)?%?$/;
const XSD_NUM = /XMLSchema#(integer|decimal|double|float|int|long|short|nonNegativeInteger|positiveInteger)$/;

/** Is a column numeric: named in `numeric`, typed as an xsd number in the rows, or every value reads as one. */
export function isNumeric(col, rows, numeric = []) {
  if (numeric.includes(col)) return true;
  const vals = rows.map((r) => r[col]).filter((b) => b && b.value !== "");
  return vals.length > 0 && vals.every((b) => XSD_NUM.test(b.datatype ?? "") || NUM_RE.test(b.value));
}

/** Rows grouped by a column's value, in first-seen order; query order kept within a group; sum of a column per group. */
export function groupRows(rows, col, sumCol) {
  const out = [];
  const at = new Map();
  for (const r of rows) {
    const g = r[col]?.value ?? "";
    if (!at.has(g)) {
      at.set(g, out.length);
      out.push({ group: g, rows: [], sum: 0 });
    }
    const e = out[at.get(g)];
    e.rows.push(r);
    if (sumCol) e.sum += Number(r[sumCol]?.value ?? 0) || 0;
  }
  return out;
}

/** "rate,low,high,n" and "lo,hi,target" → the range spec, or undefined. */
export function rangeSpec(range, scale) {
  if (typeof range !== "string") return undefined;
  const [rate, low, high, n] = range.split(",").map((x) => x.trim());
  const sc = String(scale ?? "0,20,5").split(",").map(Number);
  if (!rate || !low || !high || !(sc[1] > sc[0])) return undefined;
  return { rate, low, high, n, lo: sc[0], hi: sc[1], target: Number.isFinite(sc[2]) ? sc[2] : undefined };
}

/** A value's place on the mini bar, in percent, clamped. */
export function barPos(x, lo, hi) {
  return Math.round(Math.min(100, Math.max(0, ((Number(x) - lo) / (hi - lo)) * 100)) * 100) / 100;
}

const pct = (x) => `${Number(x).toFixed(1)} %`;

/** A test id "repo:dir/File.kt#name|ids" → "File.kt · name"; an IRI → its last segment; else as it is (decoded). */
export function shortId(v) {
  const s = String(v ?? "");
  if (/^https?:\/\//.test(s)) {
    if (/^https:\/\/kton\.dev\/o\/[0-9a-f]{64}$/.test(s)) return `sha256:${s.slice(19, 27)}…`;
    const tail = s.replace(/[#/]+$/, "").split(/[#/]/).pop() ?? s;
    return dec(tail) || s;
  }
  const m = /^(?:lane:)?[\w.-]+:(.+)$/.exec(s);
  if (!m) return s;
  const [body] = m[1].split("|");
  const h = body.indexOf("#");
  const file = dec((h < 0 ? body : body.slice(0, h)).split("/").pop() ?? body);
  return h < 0 ? file : `${file} · ${body.slice(h + 1)}`;
}
const dec = (x) => {
  try {
    return decodeURIComponent(x);
  } catch {
    return x;
  }
};

/** The items that repeat in a group (" | "-separated), in first-seen order, each once. */
export function groupNotes(values) {
  const out = [];
  for (const v of values) for (const x of String(v ?? "").split(" | ").map((y) => y.trim()).filter(Boolean)) if (!out.includes(x)) out.push(x);
  return out;
}
const notesLabel = (col) => (col === "harness" ? "Lane harness changes" : col);
function noteMarker(esc, v) {
  const items = groupNotes([v]);
  return items.length ? ` <span class="badge note-marker" tabindex="0" data-tip="${esc(items.join("\n"))}" data-notes="${items.length}">${items.length === 1 ? "1 harness change" : `${items.length} harness changes`}</span>` : "";
}

/** The packed evidence column → entries sorted by assertion: {assertion, kind, sha256, run, name, mediaType, bytes, site, text, thumb}. */
export function parseEvidence(packed) {
  return String(packed ?? "")
    .split("\n")
    .filter((l) => l.trim() !== "")
    .map((l) => {
      const [assertion, kind, sha256, run, name, mediaType, bytes, site, text, thumb] = l.split("\t");
      return { assertion, kind, sha256, run, name, mediaType, bytes, site, text, thumb };
    })
    .filter((e) => e.kind && /^sha256:[0-9a-f]{64}$/.test(e.sha256 ?? ""))
    .sort((a, b) => (Number(a.assertion) || 1e9) - (Number(b.assertion) || 1e9));
}

/** The commits a row's changes column lists (the shell's option changesBetween): each opens its diff read-only. */
export function changesCell(esc, json) {
  let list = [];
  try {
    list = JSON.parse(json || "[]");
  } catch {
    list = [];
  }
  if (!Array.isArray(list) || !list.length) return "";
  return `<ul class="changes">${list
    .map((x) => {
      const touched = (x.touched ?? []).map((t) => `${String(t.path).split("/").pop()} (${t.via})`).join("; ");
      const reviewed = /^approved by /.test(x.review ?? "");
      return `<li data-commit="${esc(x.sha)}"><button type="button" class="ghost small mono" data-src="${esc(JSON.stringify([x.repo, x.sha]))}" data-tip="${esc(`${x.sha} · open the change read-only`)}">${esc(String(x.sha).slice(0, 7))}</button> ${esc(x.subject ?? "")} <span class="muted">· ${esc(x.author ?? "")} · ${esc(String(x.date ?? "").slice(0, 10))}</span><div class="muted" data-touched>touched: ${esc(touched)}</div><span class="pill ${reviewed ? "ok" : "warn"}" data-review>${esc(x.review ?? "")}</span></li>`;
    })
    .join("")}</ul>`;
}

function evidenceCell(esc, packed, traceNote) {
  const es = parseEvidence(packed);
  const art = (e) => esc(JSON.stringify([e.run, e.name, e.sha256, e.mediaType || ""]));
  const shots = es.filter((e) => e.kind === "assertion-screenshot");
  const thumbs = shots
    .map((e, i) => {
      const tip = `${e.site || "assertion"}${e.text ? ` — ${e.text}` : ""}`;
      const img = e.thumb && /^data:image\/(png|jpeg|gif|webp);base64,[A-Za-z0-9+/=]+$/.test(e.thumb) ? `<img src="${e.thumb}" alt="">` : `<span class="n">${esc(e.assertion || String(i + 1))}</span>`;
      return `<button type="button" class="thumb" data-art="${art(e)}" data-tip="${esc(tip)}" aria-label="Assertion ${esc(e.assertion || String(i + 1))}: ${esc(tip)}">${img}${e.thumb ? `<span class="sr-only">assertion ${esc(e.assertion || String(i + 1))}</span>` : ""}</button>`;
    })
    .join("");
  const link = (e, label) => `<button type="button" class="ghost small" data-art="${art(e)}" data-tip="${esc(`${e.run}/${e.name}`)}">${esc(label)}</button>`;
  const ctx = es.filter((e) => e.kind === "error-context").map((e) => link(e, "error-context")).join("");
  const shot = es.filter((e) => e.kind === "screenshot").map((e) => link(e, "screenshot")).join("");
  const trace = es.filter((e) => e.kind === "trace").map((e) => link(e, "trace")).join("") || (traceNote ? `<span class="muted">${esc(traceNote)}</span>` : "");
  const other = es.filter((e) => !["assertion-screenshot", "error-context", "screenshot", "trace", "assertions"].includes(e.kind)).map((e) => link(e, e.kind === "cited" ? String(e.name ?? "").split("/").pop() || "cited" : e.kind)).join("");
  const any = thumbs || ctx || shot || trace || other;
  return any ? `<div class="ev-thumbs">${thumbs}</div><div class="ev-links">${shot}${ctx}${trace}${other}</div>` : `<span class="muted">none</span>`;
}

const NARROW_PX = 560;
const colName = (s) => String(s).split("|")[0];
const colLabel = (s) => (String(s).includes("|") ? String(s).slice(String(s).indexOf("|") + 1) : undefined);
const entry = (s) => (colLabel(s) === undefined ? { col: colName(s) } : { col: colName(s), label: colLabel(s) });

/**
 * The three tiers of a table's columns (DESIGN rows, "Fitting a wide table"): `cols` on line 1, `line2` as a muted second
 * line, `details` behind the disclosure. `shown` are the columns the table would show, `known` says which columns exist.
 * No tier option: the first 4 shown columns go to line 1, the rest to the details. A column is in one tier only (cols,
 * then line2, then details). `narrow`: the line 1 columns beyond the first 2 move to the front of line 2.
 * Returns { line1: [col], line2: [{col, label?}], details: [{col, label?}] }.
 */
export function tiers(shown, o = {}, narrow = false, known = () => true) {
  const list = (x) => (Array.isArray(x) ? x : x === undefined || x === null || x === "" ? [] : [x]).map(entry).filter((e) => e.col && known(e.col));
  const explicit = o.cols !== undefined || o.line2 !== undefined || o.details !== undefined;
  let line1;
  let line2 = list(o.line2);
  let details = list(o.details);
  if (!explicit) {
    line1 = shown.slice(0, 4);
    details = shown.slice(4).map((col) => ({ col }));
  } else {
    const taken = new Set([...line2, ...details].map((e) => e.col));
    line1 = o.cols !== undefined ? list(o.cols).map((e) => e.col) : shown.filter((c) => !taken.has(c));
  }
  const seen = new Set();
  const once = (e) => (seen.has(e.col) ? false : (seen.add(e.col), true));
  line1 = line1.filter((c) => once({ col: c }));
  line2 = line2.filter(once);
  details = details.filter(once);
  if (!line1.length && shown.length) line1 = [shown[0]];
  // narrowKeep: the columns that stay on line 1 when the block is narrow (in their order), the other line 1 columns go to the front of line 2
  const keep = Array.isArray(o.narrowKeep) && o.narrowKeep.length ? o.narrowKeep.filter((c) => line1.includes(c)) : null;
  if (narrow && keep && keep.length) {
    line2 = [...line1.filter((c) => !keep.includes(c)).map((col) => ({ col, moved: true })), ...line2];
    line1 = line1.filter((c) => keep.includes(c));
  } else if (narrow && line1.length > 2) {
    line2 = [...line1.slice(2).map((col) => ({ col, moved: true })), ...line2];
    line1 = line1.slice(0, 2);
  }
  // narrowLine2: the order of line 2 when narrow (the columns moved there and its own), the columns it does not name after them
  // as they were; the part that matters can come before one that may be cut (a date last)
  if (narrow && Array.isArray(o.narrowLine2) && o.narrowLine2.length) {
    const at = (e) => { const i = o.narrowLine2.indexOf(e.col); return i < 0 ? o.narrowLine2.length : i; };
    line2 = line2.map((e, i) => ({ e, i })).sort((a, b) => at(a.e) - at(b.e) || a.i - b.i).map((x) => x.e);
  }
  return { line1, line2, details };
}

/** How far ahead of this window's clock a time may be and still read "now": claims come from other machines' clocks. */
export const AGE_SKEW_MS = 60_000;
/** A time as an age: "now" under a minute (or up to AGE_SKEW_MS ahead), "N min", "N h", "N d" (no weeks); "" for a later or unparseable value (it is shown as given). */
export function ageOf(value, now) {
  const text = typeof value === "string" ? value.trim() : "";
  const t = /^\d{4}-\d{2}-\d{2}/.test(text) ? Date.parse(text) : NaN;
  if (!Number.isFinite(t) || t - now >= AGE_SKEW_MS) return "";
  if (t > now) return "now";
  const min = Math.floor((now - t) / 60_000);
  if (min < 1) return "now";
  if (min < 60) return `${min} min`;
  const h = Math.floor(min / 60);
  return h < 24 ? `${h} h` : `${Math.floor(h / 24)} d`;
}
/** The age cell's tooltip: the local time, then the value as given ("08.12.2026 14:03 · 2026-12-08T13:03:00Z"). */
export function ageTitle(value) {
  const d = new Date(Date.parse(String(value).trim()));
  const two = (n) => String(n).padStart(2, "0");
  return `${two(d.getDate())}.${two(d.getMonth() + 1)}.${d.getFullYear()} ${two(d.getHours())}:${two(d.getMinutes())} \u00b7 ${value}`;
}
export const REMOVED_TEXT = "Trace removed: it held a secret that couldn't be cleaned";
export const isRemovedTrace = (name) => /(^|\/)trace[^/]*\.zip\.REMOVED$/i.test(String(name));
export const isTraceName = (name) => /(^|\/)trace[^/]*\.zip$/i.test(String(name));
const ART_DEFAULTS = { run: "run", name: "name", sha256: "sha256", mediaType: "mediaType", test: "test", unit: "unitClaim", assertionsName: "assertionsName", assertionsSha256: "assertionsSha256", mappingName: "mappingName", mappingSha256: "mappingSha256" };
/** The column of each part of an artifact target: the defaults, then those the option's "part=column" entries name. */
export function artifactColumns(opt) {
  const named = Object.fromEntries((Array.isArray(opt) ? opt : []).filter((x) => typeof x === "string" && x.includes("=")).map((x) => [x.slice(0, x.indexOf("=")), x.slice(x.indexOf("=") + 1)]));
  return Object.fromEntries(Object.entries(ART_DEFAULTS).map(([k, d]) => [k, named[k] ? named[k] : d]));
}
/** The open intent's artifact target of a row, or null when it has no run, name or sha256. */
/** A sha256 in any form a query answers (bare hex, `sha256:<hex>`, the `https://kton.dev/o/<hex>` IRI) as `sha256:<hex>`; null for anything else. */
export function shaOf(v) {
  const hex = /^(?:sha256:|https:\/\/kton\.dev\/o\/)?([0-9a-fA-F]{64})$/.exec(String(v ?? "").trim())?.[1];
  return hex ? `sha256:${hex.toLowerCase()}` : null;
}
export function artifactOf(cols, row, value) {
  const get = (k) => value(row[cols[k]]);
  const [run, name] = [get("run"), get("name")];
  const sha = shaOf(get("sha256"));
  if (!run || !name || !sha) return null;
  const ref = (n) => {
    const h = shaOf(get(`${n}Sha256`));
    return get(`${n}Name`) && h ? { [n]: { name: get(`${n}Name`), sha256: h } } : {};
  };
  return { run, name, sha256: sha, ...(get("mediaType") ? { mediaType: get("mediaType") } : {}), ...(get("test") ? { test: get("test") } : {}), ...(get("unit") ? { unit: get("unit") } : {}), ...ref("assertions"), ...ref("mapping") };
}
/** What a row says after an artifact open: nothing for a success; for a refusal one line, "Refused: <first clause>", the full text as its title. */
export function openOutcome(res) {
  const text = res?.refused ? String(res.refused.why ?? res.refused) : String(res?.result?.message ?? "");
  if (!res?.refused && (text === "" || /^(Opened|Shown)\b/.test(text))) return { line: "", full: "" };
  const clause = text.replace(/^not opened:\s*/i, "").split(/[:;]\s|\s\(|\.\s/)[0]?.trim() || text;
  return { line: `Refused: ${clause.length > 60 ? `${clause.slice(0, 59)}…` : clause}`, full: text };
}
/** The tileFilter option's "key=value" list: column, label, tier1, order (lists are comma-separated); undefined without a column. */
export function tileSpecOf(list) {
  if (!Array.isArray(list)) return undefined;
  const kv = {};
  for (const e of list) {
    const t = String(e);
    const i = t.indexOf("=");
    if (i > 0) kv[t.slice(0, i).trim()] = t.slice(i + 1).trim();
  }
  if (!kv.column) return undefined;
  const csv = (x) => (x ? x.split(",").map((v) => v.trim()).filter(Boolean) : []);
  return { column: kv.column, label: kv.label ?? "", tier1: csv(kv.tier1), order: csv(kv.order) };
}
/**
 * answerLine: {n}, {n:column=value}, {n:column}, {distinct:column}, {oldest}; numbers with thousands separators. A count token may end in
 * |singular|plural: it then reads the number and the word that fits it, "1 commit" or "3 commits": {n|commit|commits},
 * {n:decision=open|case|cases}, {distinct:spec|spec|specs}.
 */
export function answerText(template, counted, oldest, value) {
  const num = (n) => Number(n).toLocaleString("en");
  return template
    .replace(/\{(n|distinct)(?::([^}|=]+)(?:=([^}|]*))?)?(?:\|([^}|]*)\|([^}|]*))?\}/g, (_m, kind, col, val, one, many) => {
      const c = col?.trim();
      const n =
        kind === "distinct" ? new Set(counted.map((r) => value(r[c])).filter(Boolean)).size
        : c === undefined ? counted.length
        : val !== undefined ? counted.filter((r) => value(r[c]) === val.trim()).length
        : counted.filter((r) => value(r[c]) !== "").length;
      return one === undefined ? num(n) : `${num(n)} ${n === 1 ? one : many}`;
    })
    .replace(/\{oldest\}/g, oldest);
}
/**
 * The tiles of tileFilter: a count per value of the column over `base` (the rows the other filters leave), the label column's words, the order
 * (order first, then count descending), tier1 values full size and the rest small in one band; the chosen value pressed; a value with no row in
 * `base` stays with a muted 0.
 */
export function tilesFor(t, base, all, chosen, value, esc, o = {}) {
  const counted = (r) => !(o.muted && value(r[o.muted])) && !(o.notCounted && value(r[o.notCounted]));
  const counts = new Map();
  const words = new Map();
  for (const r of all) {
    const v = value(r[t.column]);
    if (!v) continue;
    if (!counts.has(v)) counts.set(v, 0);
    if (!words.has(v)) words.set(v, (t.label && value(r[t.label])) || v);
  }
  for (const r of base) {
    const v = value(r[t.column]);
    if (v && counted(r)) counts.set(v, (counts.get(v) ?? 0) + 1);
  }
  const rank = (v) => (t.order.includes(v) ? t.order.indexOf(v) : t.order.length);
  const values = [...counts.keys()].sort((a, b) => rank(a) - rank(b) || counts.get(b) - counts.get(a) || a.localeCompare(b));
  const one = (v, size) => `<button type="button" class="tile ${size}${counts.get(v) ? "" : " zero"}" data-tile="${esc(v)}" aria-pressed="${v === chosen ? "true" : "false"}"><span class="tn">${Number(counts.get(v)).toLocaleString("en")}</span><span class="tl">${esc(words.get(v))}</span></button>`;
  const big = values.filter((v) => t.tier1.includes(v));
  const small = values.filter((v) => !t.tier1.includes(v));
  if (!values.length) return "";
  return `<div class="wb-tiles" data-tiles>${big.length ? `<div class="tiles-big">${big.map((v) => one(v, "big")).join("")}</div>` : ""}${small.length ? `<div class="tiles-small">${small.map((v) => one(v, "small")).join("")}</div>` : ""}</div>`;
}
/** A line-2 item or a column of this many characters or fewer keeps its width; only longer ones shrink and ellipsize. */
export const SHORT_CHARS = 16;
export const isShort = (text) => String(text).trim().length <= SHORT_CHARS;
/** A column whose widest cell is this many px or fewer (its padding, chevron and chips included) keeps that width; longer ones share the rest. */
export const SHORT_PX = 144;
/**
 * Column widths in px from what the columns hold: a short column takes what its widest cell needs (a little over), the longest one stays
 * free to take what is left (the ellipsis column), and any other long column stays free too (they share the rest). `naturals[i]` is the
 * widest cell's width in px (padding, the details chevron and its gap, hash chips: as drawn), null for a column that has its own width (the acts).
 */
export function fitPx(naturals) {
  const anyLong = naturals.some((n) => n !== null && n > SHORT_PX);
  const longest = naturals.reduce((best, n, i) => (n !== null && (best < 0 || n > naturals[best]) ? i : best), -1);
  return naturals.map((n, i) => (n === null ? null : n <= SHORT_PX && (anyLong || i !== longest) ? Math.ceil(n) + 6 : null));
}
const FIT_FREE_MIN_PX = 128;
// what a cell's content needs when nothing wraps: the browser's own measure of its content (chevron, chips, text) plus its padding and the
// gap after the first item; a stand-in without layout is measured by its characters (8 px each) and a padding of 16
const cellPx = (c) => {
  if (!c) return 0;
  try {
    const r = c.ownerDocument?.createRange?.();
    if (r) {
      r.selectNodeContents(c);
      const w = r.getBoundingClientRect().width;
      const cs = globalThis.getComputedStyle?.(c);
      const pad = cs ? (parseFloat(cs.paddingLeft) || 0) + (parseFloat(cs.paddingRight) || 0) : 16;
      if (w > 0) return w + pad + 8;
    }
  } catch {}
  return textLen(c) * 8 + 16;
};
const textLen = (c) => {
  if (!c) return 0;
  // the screen-reader copy of a hash chip is not drawn: it is no part of the width
  let n = String(c.textContent ?? "").trim().split("\n")[0].length;
  for (const h of c.querySelectorAll?.(".hide") ?? []) n -= String(h.textContent ?? "").length;
  return Math.max(0, n);
};
/** Set the head cells' widths from what the columns hold (fitPx): short columns at their drawn content width, the ellipsis column free. */
function fitColumns(el) {
  const ths = [...(el.querySelectorAll("thead th") ?? [])];
  if (!ths.length) return;
  const trs = [...(el.querySelectorAll("tr[data-row]") ?? [])];
  el.classList?.add("fit-measure"); // nothing wraps while the cells are measured
  const naturals = ths.map((th, i) => (th.classList?.contains("acts-h") || th.dataset?.actw !== undefined ? null : Math.max(cellPx(th), ...trs.map((tr) => cellPx(tr.children?.[i])))));
  el.classList?.remove("fit-measure");
  const widths = fitPx(naturals);
  // never sideways scrolling: the fixed widths and the acts column, plus a minimum for the free column, must fit the container; when they do
  // not (a narrow pane), no width is set and the columns share the table as they did before
  const cw = Number(el.clientWidth) || 0;
  const acts = ths.reduce((n, th) => n + (th.dataset?.actw !== undefined ? Number(th.dataset.actw) || 0 : 0), 0);
  const fixed = widths.reduce((n, w) => n + (w === null ? 0 : w), 0);
  const fits = cw === 0 || fixed + acts + FIT_FREE_MIN_PX <= cw;
  widths.forEach((w, i) => {
    const th = ths[i];
    if (!th || naturals[i] === null) return;
    if (w === null || !fits) {
      th.style.removeProperty("width");
      th.style.removeProperty("box-sizing");
    } else {
      th.style.setProperty("box-sizing", "border-box");
      th.style.setProperty("width", `${w}px`);
    }
  });
}
/** A hex string of 16 or more characters (a hash or a commit id, with or without "sha256:"). */
export const isLongHex = (v) => /^(sha256:)?[0-9a-f]{16,}$/i.test(String(v));
/** Its short form: the first 8 hex characters and an ellipsis. */
export const shortHex = (v) => `${String(v).replace(/^(?:sha256:|https:\/\/kton\.dev\/o\/)/, "").slice(0, 8)}…`;

// One button's width in px: its text (about 6.6 px a character at 12 px) and its padding and border; the gap between two is 4.
const BTN_PAD = 18;
const CHAR_PX = 6.6;
const CELL_PAD = 8;
/**
 * What a row's acts need: `one` the widest button, `row` all of them: one or two buttons stack (two lines at most),
 * more sit two to a line. Both in px, the cell's padding included. `html` is the row's buttons as the block drew them.
 */
export function actsFit(html) {
  const w = [...String(html).matchAll(/<button[^>]*>([^<]*)<\/button>/g)].map((m) => Math.ceil(m[1].replace(/&[a-z#0-9]+;/gi, "x").length * CHAR_PX + BTN_PAD));
  if (!w.length) return { one: 0, row: 0 };
  const sorted = w.slice().sort((a, b) => b - a);
  const one = sorted[0] + CELL_PAD;
  return { one, row: w.length <= 2 ? one : sorted[0] + sorted[1] + 4 + CELL_PAD };
}
/** The acts column's width: what the buttons need, at most 14rem (224 px) and 40% of the block, never less than the widest button. */
export function actsWidth(row, one, block = 0) {
  const cap = Math.min(224, block > 0 ? Math.floor(block * 0.4) : 224);
  return Math.max(one, Math.min(row, cap));
}

let tableSeq = 0;
function table(rows, cols, { o, esc, value, shortly, click, perRow, rowButtons, hostLine = () => "", vars = cols, narrow = false, open = new Set() }) {
  const labels = new Map((o.labels ?? []).map((l) => (l.includes("|") ? [l.slice(0, l.indexOf("|")), l.slice(l.indexOf("|") + 1)] : [l, l])));
  const rg = rangeSpec(o.range, o.scale);
  const numeric = new Set(cols.filter((c) => isNumeric(c, rows, o.numeric ?? [])));
  const ages = new Set(o.age ?? []);
  const now = Date.now();
  // muted rows (a value in the `muted` column) are drawn muted, not counted and last in their group; notCounted rows are only not counted
  const isMuted = (r) => !!(o.muted && value(r[o.muted]));
  const isUncounted = (r) => isMuted(r) || !!(o.notCounted && value(r[o.notCounted]));
  const lastMuted = (rs) => (o.muted ? [...rs.filter((r) => !isMuted(r)), ...rs.filter(isMuted)] : rs);
  if (!o.group) rows = lastMuted(rows);
  if (rg) for (const c of [rg.rate, rg.low, rg.n]) numeric.add(c);
  const section = o.stamp === "section" || o.stamp === "hide";
  const label = (c) => labels.get(c) ?? c;
  const known = (c) => vars.includes(c) && c !== o.group && !(c === "stamp" && section) && !(c.endsWith("Label") && vars.includes(c.slice(0, -5)));
  const T = tiers(cols, o, narrow, known);
  const line1 = T.line1;
  const actsFirst = o.actsAt === "first";
  const th = (c) => {
    if (rg && c === rg.rate) return `<th scope="col" data-head="${esc(c)}">${esc(labels.get(c) ?? "Rate")} <span class="muted">(scale ${rg.lo}–${rg.hi} %${rg.target !== undefined ? `, dashed = target ${rg.target} %` : ""})</span></th>`;
    if (rg && c === rg.low) return `<th scope="col" class="r" data-head="${esc(c)}">${esc(labels.get(c) ?? "Range %")}</th>`;
    return `<th scope="col"${ages.has(c) ? ' class="r wb-age"' : numeric.has(c) ? ' class="r"' : ""} data-head="${esc(c)}">${esc(label(c))}</th>`;
  };
  const stampSpan = (r) => {
    const st = value(r.stamp);
    if (!section || o.stamp === "hide" || !("stamp" in r)) return "";
    return st ? `<span class="kton-stamp wb-rowstamp" data-stamp="${esc(st)}"${value(r.stampLabel) ? ` data-stamp-label="${esc(value(r.stampLabel))}"` : ""}${value(r.stampFull) ? ` data-stamp-full="${esc(value(r.stampFull))}"` : ""}${value(r.stampScope) ? ` data-stamp-scope="${esc(value(r.stampScope))}"` : ""}>${esc(st)}</span>` : `<span class="kton-stamp kton-error" data-stamp-missing>no source</span>`;
  };
  const measurable = (r) => !o.measurable || value(r[o.measurable]) === "true";
  const ell = new Set((Array.isArray(o.ellipsis) ? o.ellipsis : String(o.ellipsis ?? "").split(",")).map((x) => String(x).trim()).filter(Boolean));
  // the marker sits in the second shown column (the result)
  const k1 = (c) => line1[1] === c;
  // one column's value: the td's attributes after data-col, and its inner html (the same in a cell, a line 2 item, a detail)
  const monoCols = new Set(Array.isArray(o.mono) ? o.mono : []);
  const part = (r, c, first) => {
    const x = partRaw(r, c, first);
    // mono: the column's values in the mono font, wrapping anywhere (a path or an id has no spaces to break at), in the cells and in the details
    return monoCols.has(c) && value(r[c]) ? { ...x, inner: `<span class="mono wb-mono" data-mono>${x.inner}</span>` } : x;
  };
  const narrowAltOf = (c) => {
    const e = [].concat(o.narrowAlt ?? []).map(String).find((x) => colName(x) === c);
    return e ? (colLabel(e) ?? "") : "";
  };
  const partRaw = (r, c, first) => {
    const lead = first ? stampSpan(r) : "";
    if (c === "stamp") return { attrs: "", inner: `<span class="kton-stamp" data-stamp="${esc(value(r[c]))}">${esc(value(r[c]))}</span>` };
    if (rg && c === rg.rate) {
      if (!value(r[rg.rate])) return { attrs: ' class="few"', inner: `not measured${lead}` };
      if (!measurable(r)) return { attrs: ' class="few"', inner: `too few to measure${lead}` };
      const lo = barPos(value(r[rg.low]), rg.lo, rg.hi), hi = barPos(value(r[rg.high]), rg.lo, rg.hi), pt = barPos(value(r[rg.rate]), rg.lo, rg.hi);
      const t = rg.target !== undefined ? barPos(rg.target, rg.lo, rg.hi) : 100;
      const above = rg.target !== undefined && Number(value(r[rg.rate])) > rg.target;
      return { attrs: " data-number", inner: `<div class="ratecell"><span class="rv${above ? " above" : ""}">${esc(pct(value(r[rg.rate])))}</span><span class="mb" aria-hidden="true" data-lo="${lo}" data-hi="${hi}" data-pt="${pt}" data-t="${t}"><i class="band"></i><i class="over"></i>${rg.target !== undefined ? '<i class="tg"></i>' : ""}<i class="pt${above ? " above" : ""}"></i></span></div>${lead}` };
    }
    if (rg && c === rg.low) return { attrs: ' class="r muted"', inner: `${value(r[rg.low]) && measurable(r) ? `${esc(pct(value(r[rg.low])).slice(0, -2))}–${esc(pct(value(r[rg.high])).slice(0, -2))}` : ""}${lead}` };
    if (rg && c === rg.n) return { attrs: ` class="r${measurable(r) ? "" : " muted"}" data-number`, inner: `${esc(value(r[c]))}${lead}` };
    if (o.changesBetween && c === "changes") return { attrs: ' class="ch-cell"', inner: `${changesCell(esc, value(r[c]))}${lead}` };
    if (o.evidence && c === o.evidence) return { attrs: ' class="ev-cell"', inner: `${evidenceCell(esc, value(r[c]), o.traceNote ? value(r[o.traceNote]) : "")}${lead}` };
    const num = numeric.has(c);
    // narrowAlt "column|alt": below 560 px the cell shows the alt column's value when the row has one (a list of names as "first +n")
    const alt = narrow ? narrowAltOf(c) : "";
    const full = alt && value(r[alt]) ? value(r[alt]) : value(r[c]);
    // age: the time as "3 h", the exact time in the tooltip; a value that is no past time stays as it is
    const age = ages.has(c) ? ageOf(full, now) : "";
    if (age) return { attrs: ' class="r wb-age" data-number data-age', inner: `<span data-tip="${esc(ageTitle(full))}">${esc(age)}</span>${lead}` };
    const lbl = value(r[`${c}Label`]);
    // a column with a label beside it (<column>Label) shows the label, the IRI in the tooltip
    const shown = lbl || ((o.short ?? []).includes(c) ? shortId(full) : shortly(full));
    const hex = !lbl && (isLongHex(full) || /^https:\/\/kton\.dev\/o\/[0-9a-f]{64}$/.test(full));
    // <column>Tip: the text of the column's tooltip (e.g. who signed or verified), in place of the full value
    const own = value(r[`${c}Tip`]);
    const tip = own ? ` data-tip="${esc(own)}"` : hex ? "" : shown !== full || (ell.has(c) && full) ? ` data-tip="${esc(full)}"` : "";
    const marker = o.groupNotes && k1(c) ? noteMarker(esc, value(r[o.groupNotes])) : "";
    // a long hash is shown short, the full value in the tooltip; a click or Enter copies it
    // <column>Mark: a warning the shell adds after the value (e.g. an approval whose file changed since): the words carry it, the tooltip is
    // <column>MarkTip, a click opens the row's claim page (read-only)
    const mk = value(r[`${c}Mark`]);
    const mark = mk ? ` <span class="wb-mark wb-mark-inline" data-mark${value(r.claim) ? ` data-mark-open="${esc(value(r.claim))}" tabindex="0" role="button"` : ""} data-tip="${esc(value(r[`${c}MarkTip`]))}">\u00b7 ${esc(mk)}</span>` : "";
    // <column>Warn: a line the shell adds after the value in the warning colour (a failed pull: the words carry it); <column>WarnTip is its tooltip
    const wn = value(r[`${c}Warn`]);
    const warn = wn ? ` <span class="wb-mark" data-warn${value(r[`${c}WarnTip`]) ? ` data-tip="${esc(value(r[`${c}WarnTip`]))}"` : ""}>\u00b7 ${esc(wn)}</span>` : "";
    const text0 = hex ? `<span class="hash" tabindex="0" role="button" title="${esc(full)}" data-copy="${esc(full)}">${esc(shortHex(full))}</span>` : `<span${tip}>${esc(shown)}</span>`;
    // <column>Muted: a value there draws this cell muted (a state that is not a warning: "not reviewed")
    const text = value(r[`${c}Muted`]) ? `<span class="kton-muted" data-muted>${text0}</span>` : text0;
    return { attrs: `${num ? ' class="r" data-number' : ""}${o.group ? " data-ind" : ""}`, inner: `${text}${mark}${warn}${marker}${lead}` };
  };
  const anyDetail = (r) => T.details.some((d) => value(r[d.col])) || (o.actsIn === "details" && perRow && !!value(r[o.target]));
  const anyDetails = rows.some(anyDetail);
  const detailRow = (r, n, width) => {
    const items = T.details.filter((d) => value(r[d.col])).map((d) => `<dt>${esc(d.label ?? label(d.col))}</dt><dd data-col="${esc(d.col)}" data-detail="${esc(d.col)}">${part(r, d.col, false).inner}</dd>`);
    const acts = o.actsIn === "details" && perRow ? `<div class="actions">${rowButtons(r, n)}</div>` : "";
    return `<tr class="det" id="det-${tableSeq}-${n}" data-det="${n}"${open.has(n) ? "" : " hidden"}><td colspan="${width}"><dl class="kv det-dl">${items.join("")}</dl>${acts}</td></tr>`;
  };
  // narrowLine2 orders line 2 so that its last item is the one that may be cut: below 560 px the items before it keep their width
  const cutLast = narrow && Array.isArray(o.narrowLine2) && o.narrowLine2.length > 0;
  const line2Of = (r) =>
    T.line2
      .filter((d) => value(r[d.col]))
      .map((d, i, shownL2) => {
        const inner = part(r, d.col, false).inner;
        // a short item ("Age 6 d") keeps its width; only a long one shrinks and ellipsizes (S3)
        const plain = String(inner).replace(/<[^>]*>/g, "").replace(/&(amp|lt|gt|quot|#39);/g, (_m, e) => ({ amp: "&", lt: "<", gt: ">", quot: '"', "#39": "'" })[e]); // the text, not its escaped form
        const short = isShort(`${d.label ?? label(d.col)} ${plain}`) && !ell.has(d.col);
        // narrowValues: below 560 px a column of line 2 (one that moved up from line 1, or one that is line 2 at every width) shows its value only
        const nv = [].concat(o.narrowValues ?? []);
        const lead = (d.moved || narrow) && (nv.includes("yes") || nv.includes(d.col)) ? "" : `<span class="l2l">${esc(d.label ?? label(d.col))}</span> `;
        // the item that gives way first in a line ordered by narrowLine2: named, never :last-child (the host's own items follow it)
        const cut = cutLast && i === shownL2.length - 1 ? " l2-cut" : "";
        return `<span class="l2i${short ? " l2-short" : ""}${cut}" data-col="${esc(d.col)}"${ell.has(d.col) ? " data-ell" : ""}>${lead}${inner}</span>`;
      })
      .join("");
  const inlineActs = perRow && o.actsIn !== "details";
  const width = line1.length + (inlineActs ? 1 : 0);
  let i = 0;
  let actW = 0; // the widest row's acts, px
  let actMin = 0; // the widest single button, px
  // the text of a line 2's markup, for its tooltip: line 2 is one line and ellipsizes, so the whole of it is here
  const plainText = (html) => html.replace(/<[^>]*>/g, " ").replace(/&lt;/g, "<").replace(/&gt;/g, ">").replace(/&quot;/g, '"').replace(/&#39;/g, "'").replace(/&amp;/g, "&").replace(/\s+/g, " ").trim();
  // the first marker of a row (a `<column>Mark` the shell added), as line 2's first item
  const markL2Of = (r) => {
    // One leading copy per marked column, in column order (line 1's, then line 2's), so no marker is ever dropped: a line-1 column's copy
    // shows when the cell has no room for it (narrow); a column that sits on line 2 at every width has its copy at every width
    // (`wb-mark-l2-always`), because its own inline copy would end the line, where the ellipsis may cut it
    const on2 = new Set(T.line2.map((d) => d.col));
    let out = "";
    for (const c of [...line1, ...on2]) {
      const mk = value(r[`${c}Mark`]);
      if (mk) out += `<span class="l2i wb-mark wb-mark-l2${on2.has(c) ? " wb-mark-l2-always" : ""}" data-mark${value(r.claim) ? ` data-mark-open="${esc(value(r.claim))}" tabindex="0" role="button"` : ""} data-tip="${esc(value(r[`${c}MarkTip`]))}">${esc(mk)}</span>`;
    }
    return out;
  };
  const tr = (r) => {
    const n = i++;
    // a muted row: its value is the first item of line 2
    const note = isMuted(r) ? `<span class="l2i l2-note" data-muted-note>${esc(value(r[o.muted]))}</span>` : "";
    const l2own = note + line2Of(r);
    const hl = hostLine(r);
    // a marker (an approval whose file or lines changed since) that the cell has no room for starts line 2 instead, still in the warning
    // colour, with the same words and tooltip: a container query on the block shows one place or the other, so a row never gets a third line
    const markL2 = markL2Of(r);
    const l2 = markL2 + l2own + hl;
    const det = anyDetail(r);
    const btn = det
      ? `<button type="button" class="disc" data-disc="${n}" aria-expanded="${open.has(n) ? "true" : "false"}" aria-controls="det-${tableSeq}-${n}" aria-label="Details"><svg class="i" viewBox="0 0 16 16" aria-hidden="true"><path d="M5.5 3.5 10 8l-4.5 4.5"/></svg></button>`
      : anyDetails ? '<span class="disc ph" aria-hidden="true"></span>' : "";
    const cells = line1.map((c, k) => {
      const p = part(r, c, k === 0);
      return `<td data-col="${esc(c)}"${ell.has(c) ? " data-ell" : ""}${p.attrs}>${k === 0 ? btn : ""}${p.inner}</td>`;
    });
    let acts = "";
    if (inlineActs) {
      const b = rowButtons(r, n);
      const fit = actsFit(b);
      actW = Math.max(actW, fit.row);
      actMin = Math.max(actMin, fit.one);
      acts = `<td data-acts class="acts"${l2 ? ' rowspan="2"' : ""}><div class="acts-stack">${b}</div></td>`;
    }
    const target = click && value(r[click]) ? value(r[click]) : "";
    const rowCls = [l2 ? "has2" : "", target ? "kton-clickable" : "", isMuted(r) ? "row-muted" : ""].filter(Boolean).join(" ");
    const main = `<tr data-row="${n}"${rowCls ? ` class="${rowCls}"` : ""}${target ? ` tabindex="0" data-target="${esc(target)}"` : ""}>${actsFirst ? acts : ""}${cells.join("")}${actsFirst ? "" : acts}</tr>`;
    return `${main}${l2 ? `<tr class="l2${l2own || hl ? "" : " l2-mark-only"}${isMuted(r) ? " row-muted" : ""}${target ? " kton-clickable" : ""}" data-l2="${n}"${l2own || markL2 ? "" : " hidden data-host-l2"}${target ? ` data-target="${esc(target)}"` : ""}><td colspan="${line1.length}"><div class="l2g"${cutLast ? " data-cut-last" : ""} title="${esc(plainText(l2.replace(/<span class="wb-mark wb-mark-inline"[\s\S]*?<\/span>/g, "")))}">${l2}</div></td></tr>` : ""}${det ? detailRow(r, n, width) : ""}`;
  };
  tableSeq++;
  let tbody;
  if (o.group) {
    const glabels = new Map((o.groupLabels ?? []).map((l) => (l.includes("|") ? [l.slice(0, l.indexOf("|")), l.slice(l.indexOf("|") + 1)] : [l, l])));
    const unit = label(cols[0] ?? "").toLowerCase();
    const sumName = o.groupSum ? label(o.groupSum).toLowerCase() : "";
    const ordered = rows.slice();
    const groups = groupRows(ordered, o.group, o.groupSum);
    for (const g of groups) g.rows = lastMuted(g.rows);
    rows = groups.flatMap((g) => g.rows); // the row index follows the drawn order
    tbody = groups
      .map((g) => {
        const name = glabels.get(g.group) ?? (/^[a-z][a-z -]*$/.test(g.group) ? g.group.charAt(0).toUpperCase() + g.group.slice(1) : g.group || "—");
        const counted = g.rows.filter((x) => !isUncounted(x)).length;
        const count = o.groupCount === "hide" || (counted === 0 && g.rows.length > 0) ? "" : `${counted} ${unit}${counted === 1 ? "" : "s"}`;
        const sum = o.groupSum ? `${g.sum.toLocaleString("en")} ${sumName}` : "";
        const meta = [count, sum].filter(Boolean).join(" · ");
        const notes = o.groupNotes ? groupNotes(g.rows.map((x) => value(x[o.groupNotes]))) : [];
        const list = notes.length ? `<div class="grp-notes"><span class="muted">${esc(notesLabel(o.groupNotes))} (${notes.length}), the same for every row below:</span><ol>${notes.map((x) => `<li>${esc(x)}</li>`).join("")}</ol></div>` : "";
        return `<tr class="grp" data-group="${esc(g.group)}"><th colspan="${width}" scope="colgroup">${esc(name)}${meta ? ` <span class="muted">${esc(meta)}</span>` : ""}${list}</th></tr>${g.rows.map(tr).join("")}`;
      })
      .join("");
  } else tbody = rows.map(tr).join("");
  const foot = o.total && line1.includes(o.total)
    ? `<tfoot><tr>${actsFirst && inlineActs ? "<th></th>" : ""}${line1.map((c, k) => (k === 0 ? '<th scope="row">Total</th>' : c === o.total ? `<th class="r" data-total>${esc(rows.reduce((a, r) => a + (Number(value(r[c])) || 0), 0).toLocaleString("en"))}</th>` : "<th></th>")).join("")}${!actsFirst && inlineActs ? "<th></th>" : ""}</tr></tfoot>`
    : "";
  // the acts column fits its buttons (see actsFit); the block sets the width once it is in the page (actsWidth)
  const actsTh = inlineActs ? `<th class="acts-h" data-actw="${actW}" data-actmin="${actMin}"><span class="sr-only">Actions</span></th>` : "";
  return { html: `<div class="tbl-wrap${narrow ? " narrow" : ""}"><table class="kton-table t" data-area-table data-count="${rows.length}"><thead><tr>${actsFirst ? actsTh : ""}${line1.map(th).join("")}${actsFirst ? "" : actsTh}</tr></thead><tbody>${tbody}</tbody>${foot}</table></div>`, rows };
}

/** Loading: a skeleton of the block's own shape (lines or a tile row), busy for assistive tech. */
export function skeleton(shape = "lines") {
  return `<div class="wb-skel ${shape}" data-area-loading aria-busy="true" role="status"><span class="sr-only">Loading…</span><i></i><i></i><i></i></div>`;
}

/** Empty: what will appear (bold) and how it will (muted), never a bare "No data". */
export function emptyBox(esc, text, how) {
  return `<div class="empty" data-area-empty><svg class="i" viewBox="0 0 16 16" aria-hidden="true"><circle cx="8" cy="8" r="6.3"/><path d="M8 7.2v4M8 4.8v.4"/></svg><div><b>${esc(text)}</b>${how ? `<p>${esc(how)}</p>` : ""}</div></div>`;
}

// An answer the host ran with a declared optional param unbound says so (`unfiltered`: the params): its FILTER did not
// apply, so the block is stamped "unfiltered: <param> not set" above what it drew (the unbound-parameter guard).
// An answer the host gave from memory while it asks again after a signature (`refreshing`: {since, token})
// is drawn at once, and the fresh answer is drawn over it when the frame has it (ktonWorkbench.fresh, frame-design.js).
// A failed refresh leaves the drawn answer (the frame marks it stale, with the reason): never a skeleton after an answer.
function stamped(el, esc, asked, use) {
  return {
    then(ok, err) {
      const mark = (r) => {
        const u = Array.isArray(r?.unfiltered) ? r.unfiltered.filter((x) => typeof x === "string") : [];
        if (u.length) el.insertAdjacentHTML("afterbegin", `<p class="kton-stamp kton-unfiltered" data-unfiltered>unfiltered: ${esc(u.join(", "))} not set</p>`);
      };
      const follow = (r) => {
        const token = r?.refreshing?.token;
        const wb = globalThis.ktonWorkbench;
        if (token === undefined || !use || typeof wb?.fresh !== "function") return;
        wb.fresh(use, token).then(
          (x) => {
            if (x && x.result) {
              ok(x.result);
              mark(x.result);
            }
          },
          () => {},
        );
      };
      return asked.then((r) => {
        const out = ok(r);
        mark(r);
        follow(r);
        return out;
      }, err);
    },
  };
}

// One frame holds all blocks of a view. After an act of the view signed or recorded a claim, the block announces it in
// the frame, and every requests block of the same view asks again: what it lists may have changed (an act in another
// block, e.g. a row act in a table, records the request it shows). Nothing leaves the frame.
export const ACTED = "kton-workbench:acted";
export function announceAct(res, from) {
  if (res?.result?.signed !== true) return false;
  const d = globalThis.document;
  if (!d || typeof d.dispatchEvent !== "function") return false;
  d.dispatchEvent(new CustomEvent(ACTED, { detail: { from: from ?? null, claim: res.result.claim ?? null } }));
  return true;
}

// A failed or timed-out query: the frame's one helper draws the text and Retry (design/failed.js); without a frame the plain callout.
function failedBlock(el, e, o) {
  const f = globalThis.ktonWorkbench?.failed;
  if (f) return f(el, e, o);
  el.innerHTML = `${o.before ?? ""}<div class="callout error" data-area-error role="alert"><p>${o.esc(e?.message ?? String(e))}</p></div>`;
}

// ---- sources the cockpit could not read (kton-cockpit #554, ui-design 09.12.)

/** The sources an answer left out: only code source.unreadable counts (a source the window may not read is never named: the visibility rule). */
export function unreadOf(list) {
  return (Array.isArray(list) ? list : []).filter((u) => u && typeof u === "object" && u.code === "source.unreadable" && typeof u.name === "string" && u.name).map((u) => ({ name: u.name, reason: typeof u.reason === "string" ? u.reason : "" }));
}
/** The first clause of a reason: up to the first ";", ": " or newline ("git fetch failed: remote hung up" is "git fetch failed"). */
export function firstClause(reason) {
  return String(reason ?? "").split(/;|: |\n/)[0].trim();
}
/** The names as the line says them: "a", "a and b", "3 sources". */
export function sourceWords(list) {
  return list.length === 1 ? list[0].name : list.length === 2 ? `${list[0].name} and ${list[1].name}` : `${list.length} sources`;
}
/** The suffix of the answer line and the tile counts: "· without a", "· without a and b", "· without 3 sources". */
export function withoutWords(list) {
  return `\u00b7 without ${sourceWords(list)}`;
}
/** The line under the block title and its tooltip: one source says its reason (first clause); two or more name themselves or count; the tooltip has every full reason. */
export function unreadLine(list) {
  const why = list.length === 1 && firstClause(list[0].reason) ? ` (${firstClause(list[0].reason)})` : "";
  const text = list.length === 1 ? `${list[0].name} couldn't be read${why}: these rows may be incomplete` : `${sourceWords(list)} couldn't be read: these rows may be incomplete`;
  const tip = list.map((u) => `${u.name}: ${u.reason || "couldn't be read"}`).join("\n");
  return { text, tip };
}
function unreadNote(esc, list) {
  const l = unreadLine(list);
  return `<p class="wb-unread" data-unread-note title="${esc(l.tip)}">${esc(l.text)}</p>`;
}
