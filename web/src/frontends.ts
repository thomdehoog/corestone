import { api } from "./api";
import { store, type Route } from "./store";

// Links to separate frontends — the admin, further views — that the server
// operator declared (docs/FRONTENDS.md). The server says which links the
// user may see; the main app draws them itself, label and icon only, into
// the place a link names as its target.

export interface FrontendLink {
  frontend: string;
  target: string;
  label: string;
  icon?: string;
  href: string;
  order: number;
  /** Folders where the link appears (none: everywhere) and where it never does. "" is the root. */
  scopes: string[];
  excludedScopes: string[];
}

/** The places of the main app a link can be drawn into. */
export const ADMIN_TARGET = "cs-ext-admin"; // the profile menu
export const VIEWS_TARGET = "cs-ext-views"; // the sidebar, between the folders and the types
const TARGETS = [ADMIN_TARGET, VIEWS_TARGET];

/** Fetches the link list. Called when the page loads and when the session
 *  connects again, so a changed definition file shows without a forced reload. */
export function loadFrontendLinks(): void {
  api.frontends().then((r) => {
    for (const l of r.links) {
      if (!TARGETS.includes(l.target)) console.warn(`frontend ${l.frontend}: no place "${l.target}" in this app; the link "${l.label}" is not shown`);
    }
    store.set({ frontendLinks: r.links });
  }).catch(() => store.set({ frontendLinks: [] }));
}

const inside = (folder: string, scope: string) => scope === "" || folder === scope || folder.startsWith(scope + "/");

/** The links of a target that are active in the current folder, with their
 *  placeholders filled in from the current view. */
export function linksFor(target: string, links: FrontendLink[], route: Route): { label: string; icon?: string; href: string; key: string }[] {
  return links
    .filter((l) => l.target === target
      && !l.excludedScopes.some((s) => inside(route.folder, s))
      && (!l.scopes.length || l.scopes.some((s) => inside(route.folder, s))))
    .map((l) => ({ label: l.label, icon: iconAddress(l.icon, route.folder), href: fillHref(l.href, route), key: l.frontend + "\n" + l.label }));
}

/** A link's icon is a repository icon (icons/<name>.svg), looked up from the
 *  current folder like a type's icon. Returns its address, or undefined for
 *  no icon or a name that cannot be one. */
function iconAddress(name: string | undefined, folder: string): string | undefined {
  if (!name || !/^[A-Za-z0-9_-]{1,255}$/.test(name)) return undefined;
  return `/api/icons/${name}?path=${encodeURIComponent(folder)}`;
}

/** The markup of a link's icon for a menu item. The address is built above
 *  from a checked name and an encoded folder; an icon that does not exist
 *  leaves its place empty. */
export const iconMarkup = (address: string) => `<img class="ext-icon" src="${address}" alt="">`;

/** {folder} and {guid} become the current folder and artifact (empty when
 *  there is none); {context} becomes a query string of everything known
 *  about the current view, without the keys that have no value. */
export function fillHref(href: string, route: Route): string {
  const known: Record<string, string> = { folder: route.folder, guid: route.guid ?? "", kind: route.kind, type: route.type };
  const context = Object.entries(known).filter(([, v]) => v).map(([k, v]) => `${k}=${encodeURIComponent(v)}`).join("&");
  return href.replace(/\{(folder|guid|context)\}/g, (_, name: string) => (name === "context" ? context : encodeURIComponent(known[name])));
}
