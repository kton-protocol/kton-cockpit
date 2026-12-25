// Where the workbench writes the viewers of the installed packages, for a view's page to load them from.

/** The two calls of VS Code's `Uri` this needs, so it can be tested without VS Code. */
export interface UriCalls<U extends { readonly fsPath: string }> {
  file(path: string): U;
  joinPath(base: U, ...segments: string[]): U;
}

/**
 * The folder as a file address. In a desktop window whose extensions run on the same computer, VS Code hands the
 * extension its storage as `vscode-userdata:`; the viewers' modules are served as `file:`, and VS Code answers 401 for a
 * file outside a page's allowed folders, where the scheme counts too. So the allowed folder is named as the files are.
 */
export function viewerStoreOf<U extends { readonly fsPath: string }>(uri: UriCalls<U>, globalStorage: U): U {
  return uri.file(uri.joinPath(globalStorage, "viewers").fsPath);
}
