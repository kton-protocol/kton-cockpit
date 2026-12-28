import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { join } from "node:path";
import { test } from "node:test";
import { viewerStoreOf } from "../src/ui/viewer-store.js";

interface U {
  readonly scheme: string;
  readonly fsPath: string;
}
const uri = {
  file: (path: string): U => ({ scheme: "file", fsPath: path }),
  // as VS Code's: the scheme of the base is kept
  joinPath: (base: U, ...s: string[]): U => ({ scheme: base.scheme, fsPath: [base.fsPath, ...s].join("/") }),
};
/** VS Code serves a file to a page only under an allowed folder of the same scheme. */
const served = (root: U, file: U): boolean => root.scheme === file.scheme && file.fsPath.startsWith(`${root.fsPath}/`);

test("a view's page may load the viewers written for it, whatever scheme the window's storage has", () => {
  for (const scheme of ["vscode-userdata", "file"]) {
    const store = viewerStoreOf(uri, { scheme, fsPath: "/storage/kton-protocol.kton-workbench" });
    assert.equal(store.fsPath, "/storage/kton-protocol.kton-workbench/viewers", scheme);
    assert.ok(served(store, uri.file(`${store.fsPath}/abc/rows.js`)), `served with a storage of scheme ${scheme}`);
  }
});

test("the window's allowed folders name the store that way", () => {
  const src = readFileSync(join(import.meta.dirname, "..", "..", "src", "extension.ts"), "utf8");
  assert.match(src, /private viewerStore\(\): vscode\.Uri \{\s*return viewerStoreOf\(vscode\.Uri, this\.ctx\.globalStorageUri\);/);
  // the storage's own address reaches no page: every other use of it is a path on disk
  assert.doesNotMatch(src, /joinPath\((this\.)?ctx\.globalStorageUri/);
});
