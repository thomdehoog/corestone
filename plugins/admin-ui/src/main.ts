import { api, type Folder, type Warning } from "./api";
import { h, pictogram } from "./dom";
import { helpFor, type Schema } from "./help";
import { PICTOGRAMS } from "./icons";
import { columns, folderLabel, ICONS, inside, isConfigName, starter, type Column, type FileRow, type Group } from "./model";

// The plain Corestone admin: a text editor for the configuration files of a folder.
//
// The page is a frontend plugin (docs/FRONTENDS.md): static files that
// Corestone serves under a mount, linked from the main app. Everything it
// shows and changes goes through the public API, which checks every save.
//
// Where the page is lives in the address: ?folder=<path>&file=<name>. The
// main app's link fills in the folder, and the browser's back button works.

interface TreeNode { folder: Folder; open: boolean; children?: TreeNode[] }

/** The file in the editor. The text area is kept across redraws, so typing is never lost. */
interface OpenFile {
  row: FileRow;
  area: HTMLTextAreaElement;
  loaded: string; // the text as it came in: what "changed" is measured against
  etag: string; // the version that was read; "" when the folder has no such file yet
  error: string;
  /** Where the server's verdict on the text as it stands is shown, before any save. */
  verdict: HTMLElement;
  /** The format of the file, for the help beside the editor; null for icons, which are no JSON. */
  schema: Schema | null;
}

const state = {
  folder: "",
  file: "", // the open file, such as "entries/types.json"; "" when none
  tree: { folder: { name: "Repository", path: "", hasConfig: false }, open: true } as TreeNode,
  columns: [] as Column[],
  error: "",
  open: null as OpenFile | null,
  /** What the last save or removal led to: a line, and the server's warnings. */
  result: null as null | { text: string; warnings: Warning[] },
  /** The headings the user folded, as "<column>/<title>"; kept between visits. */
  folded: new Set<string>(JSON.parse(localStorage.getItem("corestone.admin.folded") ?? "[]") as string[]),
  iconFilter: "", // what the icons are narrowed down to
  helpClosed: localStorage.getItem("corestone.admin.help") === "closed",
};

const app = document.getElementById("app")!;
let loads = 0; // answers of an earlier folder or file are dropped

function readAddress() {
  const p = new URLSearchParams(window.location.search);
  state.folder = (p.get("folder") ?? "").replace(/^\/+|\/+$/g, "");
  state.file = p.get("file") ?? "";
}

const changed = () => state.open !== null && state.open.area.value !== state.open.loaded;

/** Goes to a folder, or to a file of the current folder. Asks before typed text is lost. */
function go(folder: string, file = "", result: typeof state.result = null) {
  if (changed() && !window.confirm(`Discard your changes to ${state.open!.row.name}?`)) return;
  const p = new URLSearchParams();
  if (folder) p.set("folder", folder);
  if (file) p.set("file", file);
  const search = p.toString();
  window.history.pushState(null, "", window.location.pathname + (search ? "?" + search : ""));
  readAddress();
  void load(result);
}

// ---- loading -------------------------------------------------------------

async function loadChildren(node: TreeNode) {
  node.children = (await api.folders(node.folder.path)).map((folder) => ({ folder, open: false }));
}

/** Opens the tree down to the current folder, and reads its folders again. */
async function openTreeTo(folder: string) {
  let node = state.tree;
  for (;;) {
    const wasOpen = new Set((node.children ?? []).filter((c) => c.open).map((c) => c.folder.path));
    const old = new Map((node.children ?? []).map((c) => [c.folder.path, c]));
    await loadChildren(node);
    for (const c of node.children!) { c.open = wasOpen.has(c.folder.path); c.children = old.get(c.folder.path)?.children; }
    const next = node.children!.find((c) => inside(folder, c.folder.path));
    if (!next) return;
    if (next.folder.path !== folder) next.open = true;
    node = next;
  }
}

async function load(result: typeof state.result = null) {
  const mine = ++loads;
  state.error = "";
  state.result = result;
  state.open = null;
  try {
    const [files, analysis] = await Promise.all([api.configFiles(state.folder), api.analysis(state.folder), openTreeTo(state.folder)]);
    if (mine !== loads) return;
    state.columns = columns(state.folder, files, analysis);
    // The root is marked like any folder that has configuration of its own.
    state.tree.folder.hasConfig = files.some((f) => f.scope === "");
    // The file to open: one of the list, or a new one that exists nowhere yet.
    const row = state.columns.flatMap((c) => c.groups).flatMap((g) => g.rows).find((r) => r.name === state.file)
      ?? (isConfigName(state.file) ? { name: state.file, label: state.file } : undefined);
    if (row) await openFile(row, mine);
    if (mine === loads) render();
  } catch (e) {
    if (mine !== loads) return;
    state.error = message(e);
    state.columns = [];
    render();
  }
}

/** Puts a file into the editor: the folder's own text, or else what a new file would start with. */
async function openFile(row: FileRow, mine: number) {
  const area = h("textarea", { class: "text", spellcheck: "false", "data-test": "text", "aria-label": row.name });
  const source = row.own ?? row.inherited;
  let text = starter(row.name), etag = "", error = "";
  if (source) {
    try {
      const read = await api.configText(source.scope, row.name);
      // A new file starts as a copy of the inherited one.
      text = readable(row.name, read.text);
      if (row.own) etag = read.etag;
    } catch (e) { error = message(e); }
  }
  const schema = row.name.endsWith(".json") ? await api.schema(row.name).catch(() => null) as Schema | null : null;
  if (mine !== loads) return;
  area.value = text;
  const o: OpenFile = { row, area, loaded: text, etag, error, schema, verdict: h("div", { class: "verdict", "data-test": "verdict", "aria-live": "polite" }) };
  state.open = o;
  // The text is checked as it is typed, a moment after the last key.
  let timer = 0;
  area.addEventListener("input", () => { window.clearTimeout(timer); timer = window.setTimeout(() => void check(o), 400); });
  void check(o);
}

/** Asks the server what it would say to the text, and shows the answer: what a save would
 *  be refused for, or the warnings it would leave. Nothing is written. */
async function check(o: OpenFile) {
  const text = o.area.value;
  let verdict: HTMLElement;
  try {
    const warnings = await api.check(state.folder, o.row.name, text);
    verdict = warnings.length
      ? h("ul", { class: "warnings" }, ...warnings.map(warning))
      : h("p", { class: "fine" }, "No problems found.");
  } catch (e) {
    verdict = h("p", { class: "error" }, "A save would be refused: " + message(e));
  }
  if (o.area.value === text) o.verdict.replaceChildren(verdict); // else a newer check is on its way
}

const warning = (w: Warning) => h("li", {}, h("span", { class: "path" }, w.path), " ", w.message);

/** A file stored on a single line is shown in the standard format: JSON indented, icons with
 *  one element per line. A file with line breaks has a layout of its own, which is shown and
 *  saved exactly as it is. */
function readable(name: string, text: string): string {
  if (text.trim().includes("\n")) return text;
  if (name.endsWith(".svg")) return formatSVG(text);
  try { return JSON.stringify(JSON.parse(text), null, 2) + "\n"; } catch { return text; }
}

/** An SVG document with one element per line, indented by depth. Text that is no well-formed
 *  SVG is left as it is. */
function formatSVG(text: string): string {
  const doc = new DOMParser().parseFromString(text, "image/svg+xml");
  if (doc.querySelector("parsererror")) return text;
  const attr = (v: string) => v.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/"/g, "&quot;");
  const write = (el: Element, depth: number): string => {
    const pad = "  ".repeat(depth);
    const open = `${pad}<${el.tagName}` + [...el.attributes].map((a) => ` ${a.name}="${attr(a.value)}"`).join("");
    const children = [...el.childNodes].filter((n) => n.nodeType === Node.ELEMENT_NODE || n.textContent?.trim());
    if (!children.length) return open + "/>\n";
    // text stays on the element's line: line breaks inside it would change what is drawn
    if (children.every((n) => n.nodeType !== Node.ELEMENT_NODE)) return `${open}>${new XMLSerializer().serializeToString(el).replace(/^<[^>]*>|<\/[^>]*>$/g, "")}</${el.tagName}>\n`;
    return `${open}>\n` + children.map((n) => (n.nodeType === Node.ELEMENT_NODE ? write(n as Element, depth + 1) : `${pad}  ${n.textContent!.trim()}\n`)).join("") + `${pad}</${el.tagName}>\n`;
  };
  return write(doc.documentElement, 0);
}

const message = (e: unknown) => (e instanceof Error ? e.message : String(e));

// ---- changing ------------------------------------------------------------

async function save() {
  const o = state.open;
  if (!o) return;
  try {
    const warnings = await api.save(state.folder, o.row.name, o.area.value, o.etag || null);
    o.loaded = o.area.value; // nothing to lose any more
    await load({ text: o.row.own ? `Saved ${o.row.name}.` : `Created ${o.row.name} in ${folderLabel(state.folder)}.`, warnings });
  } catch (e) {
    // Refused: the text stays in the editor, with the server's reason.
    o.error = message(e);
    state.result = null;
    render();
  }
}

async function remove() {
  const o = state.open;
  if (!o?.row.own || !window.confirm(`Remove ${o.row.name} from ${folderLabel(state.folder)}? What the folders above define applies again.`)) return;
  try {
    const warnings = await api.remove(state.folder, o.row.name, o.etag);
    o.loaded = o.area.value;
    go(state.folder, "", { text: `Removed ${o.row.name} from ${folderLabel(state.folder)}.`, warnings });
  } catch (e) {
    o.error = message(e);
    render();
  }
}

/** Asks for the id of a new file of a group and opens it in the editor; saving creates it. */
function addFile(g: Group) {
  const id = window.prompt(g.add!.ask)?.trim();
  if (!id) return;
  if (!/^[A-Za-z0-9][A-Za-z0-9_-]*$/.test(id)) { window.alert("Use letters, digits, - and _ only."); return; }
  go(state.folder, g.add!.name(id));
}

function fold(key: string) {
  if (!state.folded.delete(key)) state.folded.add(key);
  localStorage.setItem("corestone.admin.folded", JSON.stringify([...state.folded]));
  render();
}

// ---- drawing -------------------------------------------------------------

function render() {
  document.title = `Configuration of ${folderLabel(state.folder)} · Corestone`;
  app.replaceChildren(
    h("header", { class: "top" },
      h("a", { class: "back", href: mainAppAddress(state.folder), "data-test": "back" }, "← Corestone"),
      h("h1", {}, "Configuration"),
      h("span", { class: "where", "data-test": "folder" }, folderLabel(state.folder))),
    h("nav", { class: "tree", "aria-label": "Folders" }, h("ul", {}, treeItem(state.tree))),
    h("main", {},
      state.error ? h("p", { class: "error", role: "alert" }, state.error) : null,
      h("div", { class: "columns" }, ...state.columns.map(column)),
      result(),
      editor()),
  );
}

/** The folder in the main app: where "← Corestone" leads. */
const mainAppAddress = (folder: string) => (folder ? "/folder/" + folder.split("/").map(encodeURIComponent).join("/") : "/");

function treeItem(node: TreeNode): HTMLElement {
  const { folder } = node;
  const leaf = node.children !== undefined && node.children.length === 0;
  const toggle = h("button", {
    class: "toggle", "aria-label": node.open ? "Close" : "Open", "aria-expanded": String(node.open), disabled: leaf || folder.path === "",
    onclick: async () => {
      node.open = !node.open;
      if (node.open && !node.children) await loadChildren(node).catch(() => (node.children = []));
      render();
    },
  }, leaf ? "" : node.open ? "▾" : "▸");
  const name = h("a", {
    class: "folder" + (folder.path === state.folder ? " current" : ""), href: "?" + new URLSearchParams(folder.path ? { folder: folder.path } : {}),
    "data-folder": folder.path, "aria-current": folder.path === state.folder ? "page" : "false",
    onclick: (e) => { e.preventDefault(); go(folder.path); },
  }, folder.name, folder.hasConfig ? pictogram(PICTOGRAMS.config, "mark", "This folder has configuration of its own") : null);
  return h("li", {}, h("div", { class: "line" }, toggle, name),
    node.open && node.children?.length ? h("ul", {}, ...node.children.map(treeItem)) : null);
}

function column(c: Column): HTMLElement {
  // The files scroll inside the column, so that a long list does not push the editor away.
  const body = h("div", { class: "body" },
    c.cutOff ? h("p", { class: "note" }, "Inheritance is off: nothing from the folders above applies.") : null,
    ...c.groups.map((g) => group(c, g)));
  // The icons are many: a field narrows them down while typing, without a redraw.
  const narrow = () => {
    for (const a of body.querySelectorAll<HTMLElement>("[data-file]")) a.parentElement!.hidden = !a.dataset.file!.toLowerCase().includes(state.iconFilter.toLowerCase());
  };
  const filter = c.dir === ICONS ? h("input", {
    class: "filter", type: "search", placeholder: "Filter icons", "aria-label": "Filter icons", "data-test": "icon-filter", value: state.iconFilter,
    oninput: (e) => { state.iconFilter = (e.target as HTMLInputElement).value; narrow(); },
  }) : null;
  if (filter) narrow();
  return h("section", { class: "column", "data-kind": c.dir },
    h("h2", {}, pictogram(PICTOGRAMS[c.dir], "kind-icon"), c.label),
    filter, body);
}

/** A heading that folds its files away, and the files. */
function group(c: Column, g: Group): HTMLElement {
  const key = `${c.dir}/${g.title}`, closed = state.folded.has(key);
  return h("div", { class: "group", "data-group": g.title },
    h("div", { class: "group-head" },
      h("button", { class: "fold", "aria-expanded": String(!closed), title: closed ? "Show these files" : "Hide these files", onclick: () => fold(key) },
        g.title, h("span", { class: "count" }, String(g.rows.length))),
      g.add ? h("button", { class: "add", title: `New file in ${g.title.toLowerCase()}`, "aria-label": `New file in ${g.title.toLowerCase()}`, "data-test": "add", onclick: () => addFile(g) }, "+") : null),
    closed ? null : h("ul", {}, ...g.rows.map((r) => fileRow(c, r))));
}

function fileRow(c: Column, r: FileRow): HTMLElement {
  const source = r.own ?? r.inherited;
  const status = r.own ? "own" : r.inherited ? "inherited" : "missing";
  return h("li", {},
    h("a", {
      class: `file ${status}` + (r.name === state.file ? " current" : ""), "data-file": r.name, "data-status": status,
      href: "?" + new URLSearchParams({ ...(state.folder ? { folder: state.folder } : {}), file: r.name }),
      onclick: (e) => { e.preventDefault(); go(state.folder, r.name); },
    },
      c.dir === ICONS && source ? h("img", { class: "preview", alt: "", src: api.iconAddress(source.scope, r.name, source.etag) }) : null,
      h("span", { class: "name" }, r.label),
      r.inherited ? h("span", { class: "from" }, "from " + folderLabel(r.inherited.scope)) : null,
      !source ? h("span", { class: "from" }, "not defined") : null,
      source && !source.valid ? h("span", { class: "invalid", title: source.error ?? "" }, "invalid") : null));
}

/** What the last save or removal led to, with the server's warnings. */
function result(): HTMLElement | null {
  const r = state.result;
  if (!r) return null;
  return h("div", { class: "result", role: "status", "data-test": "result" },
    h("p", {}, r.text),
    r.warnings.length ? h("ul", { class: "warnings", "data-test": "warnings" }, ...r.warnings.map(warning)) : null);
}

function editor(): HTMLElement | null {
  const o = state.open;
  if (!o) return h("p", { class: "hint" }, "Choose a file to read or change it.");
  const { row } = o;
  const here = folderLabel(state.folder);
  const source = row.own ?? row.inherited;
  const about = row.own ? `A file of ${here}.`
    : row.inherited ? `Inherited from ${folderLabel(row.inherited.scope)}: ${here} has no file of its own. Saving creates one here, starting as this copy; changes made above then no longer reach it.`
    : `Not defined in ${here} or above. Saving creates it here.`;
  const isIcon = row.name.startsWith(ICONS + "/");
  // An icon can be picked from disk: its text goes into the editor, and is saved like typed text.
  const upload = h("input", { type: "file", accept: ".svg,image/svg+xml", "data-test": "upload", "aria-label": "Load an SVG file", onchange: async () => {
    const f = upload.files?.[0];
    if (f) { o.area.value = readable(row.name, await f.text()); void check(o); }
  } });
  return h("section", { class: "editor" + (state.helpClosed ? " help-closed" : ""), "data-test": "editor" },
    h("div", { class: "edit" },
      h("h2", {}, row.name),
      h("p", { class: "about", "data-test": "about" }, about),
      source && !source.valid ? h("p", { class: "error" }, "The server ignores this file: " + (source.error ?? "it is invalid")) : null,
      o.area,
      o.verdict,
      o.error ? h("p", { class: "error", role: "alert", "data-test": "save-error" }, o.error) : null,
      h("div", { class: "actions" },
        h("button", { class: "primary", "data-test": "save", onclick: () => void save() }, row.own ? "Save" : `Create in ${here}`),
        row.own ? h("button", { class: "danger", "data-test": "remove", onclick: () => void remove() }, "Remove this file") : null,
        isIcon ? upload : null)),
    help(o));
}

/** The help beside the editor: folds to a narrow strip, and stays so between visits. */
function help(o: OpenFile): HTMLElement {
  const closed = state.helpClosed;
  const toggle = h("button", {
    class: "help-toggle", "aria-expanded": String(!closed), title: closed ? "Show the help" : "Hide the help", "data-test": "help-toggle",
    onclick: () => {
      state.helpClosed = !closed;
      localStorage.setItem("corestone.admin.help", state.helpClosed ? "closed" : "open");
      render();
    },
  }, "Help");
  const body = o.schema ? helpFor(o.schema) : [
    h("p", { class: "desc" }, "An icon is an SVG file. Types, enumeration options and workflow states use it by its name, without \".svg\", in their presentation: { \"icon\": \"" + o.row.label.replace(/\.svg$/, "") + "\" }."),
    h("p", { class: "desc" }, "The server refuses scripts, event handlers, embedded HTML and references to other files. It is drawn at 16 by 16 pixels."),
  ];
  return h("aside", { class: "help", "data-test": "help", "aria-label": "Help" }, toggle, closed ? null : h("div", { class: "help-body" }, ...body));
}

// ---- start ---------------------------------------------------------------

window.addEventListener("popstate", () => { readAddress(); void load(); });
window.addEventListener("beforeunload", (e) => { if (changed()) e.preventDefault(); });
// Ctrl+S / Cmd+S saves the open file.
window.addEventListener("keydown", (e) => {
  if ((e.ctrlKey || e.metaKey) && e.key === "s" && state.open) { e.preventDefault(); void save(); }
});
readAddress();
void load();
