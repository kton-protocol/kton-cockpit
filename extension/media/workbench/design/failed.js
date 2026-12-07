// A block whose query failed or timed out says so in the block, and offers Retry: "no results" (the empty text) and
// "could not be read" are different things. The host posts the structured failure of a use before it refuses the
// request ({type: "kton-workbench:failed", use, failed: true, reason, timedOutAfterS?}); the frame keeps it by use and the
// block's one call here draws it. Pure but for the element it draws into: the unit tests check it.

/** The failure a block was told about, by use: put() takes the host's message, take(use) returns it once. */
export function failureStore() {
  const got = new Map();
  return {
    put(msg) {
      if (!msg || msg.failed !== true || typeof msg.use !== "string") return false;
      got.set(msg.use, { failed: true, reason: String(msg.reason ?? ""), ...(Number.isFinite(msg.timedOutAfterS) ? { timedOutAfterS: msg.timedOutAfterS } : {}) });
      return true;
    },
    take(use) {
      const f = got.get(use);
      got.delete(use);
      return f;
    },
    /** Forget a use's note (or every note): a note no block took must not outlive the request it belonged to. */
    clear(use) {
      if (use === undefined) got.clear();
      else got.delete(use);
    },
  };
}

/**
 * What a host message does to the store. A failure is kept for the block that draws it; a use that gets a good answer or
 * is asked again (a refreshing mark, a new set that draws the blocks anew) drops its old note, so a later failure
 * detected only in the frame never shows an earlier request's reason. Returns true for the failure message itself.
 */
export function routeFailure(store, m) {
  if (!m || typeof m.type !== "string") return false;
  if (m.type === "kton-workbench:failed") return store.put(m);
  if (m.type === "kton-workbench:answer" && typeof m.use === "string" && m.error === undefined) store.clear(m.use);
  else if (m.type === "kton-workbench:refreshing" && typeof m.use === "string") store.clear(m.use);
  else if (m.type === "kton:set") store.clear();
  return false;
}

/** What a failure is: the host's note, else read from the error's own text ("… timed out after 120 s"). */
export function failureOf(e, note) {
  if (note && note.failed === true) return note;
  const reason = String(e?.message ?? e ?? "").replace(/\s+/g, " ").trim();
  const m = /timed out after (\d+) s/i.exec(reason);
  return { failed: true, reason, ...(m ? { timedOutAfterS: Number(m[1]) } : {}) };
}

/** "Timed out after 120 s", or "Could not be read: <short reason>". */
export function failedText(f) {
  if (Number.isFinite(f?.timedOutAfterS)) return `Timed out after ${f.timedOutAfterS} s`;
  const why = String(f?.reason ?? "").replace(/\s+/g, " ").trim();
  if (/^timed out\b/i.test(why)) return "Timed out";
  return why ? `Could not be read: ${why.length > 140 ? `${why.slice(0, 139)}…` : why}` : "Could not be read";
}

/** The callout (error colour, role alert) with Retry as a ghost button; no toast. */
export function failedHtml(esc, f, retry = true) {
  return `<div class="callout error" data-area-error data-failed role="alert"><p>${esc(failedText(f))}</p>${retry ? `<button type="button" class="ghost small" data-retry data-testid="block-retry">Retry</button>` : ""}</div>`;
}

const SKELETON = `<div class="wb-skel lines" data-area-loading aria-busy="true" role="status"><span class="sr-only">Loading…</span><i></i><i></i><i></i></div>`;

/**
 * Draw the failure into a block: o = {esc, use, before (html kept above it: heading, caption), retry (asks this block's
 * query again), note (the host's structured failure)}. Retry shows the loading state at once, then asks.
 */
export function showFailed(el, e, o) {
  const f = failureOf(e, o.note);
  el.innerHTML = `${o.before ?? ""}${failedHtml(o.esc, f, typeof o.retry === "function")}`;
  const b = el.querySelector?.("[data-retry]");
  if (b && typeof b.addEventListener === "function") {
    b.addEventListener("click", () => {
      el.innerHTML = `${o.before ?? ""}${SKELETON}`;
      o.retry();
    });
  }
  return f;
}
