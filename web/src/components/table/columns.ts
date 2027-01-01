import { html } from "lit";
import { fmtTime, relTime } from "@corestone/ui";
import type { Kind, Schema, Summary } from "../types";
import type { TableColumn, TableContext } from "./table";
import { BUILTINS, FIELDS, builtinsOf } from "../builtins";
import { kindLabel } from "../artifact";
import "../type-icon";
import "../ref";

// The columns every artifact has, shared by the tables of artifacts: the
// overview and the picker build their columns from these. What a table shows
// of them, in which order, is its view (views.ts).

type Column = TableColumn<Summary>;

/** The ID: the HID, or the start of the GUID when there is none. */
export function hidColumn(more: Partial<Column> = {}): Column {
  return { id: "$hid", name: BUILTINS.hid.label,
    render: (row) => row.hid ? html`<span class="hid">${row.hid}</span>` : html`<span class="muted mono">${row.guid.slice(0, 8)}</span>`, ...more };
}

/** The title, after the icon of its type (schemaOf: the type's schema when known; undefined: the icon looks it up). */
export function titleColumn(schemaOf: (row: Summary) => Schema | null | undefined = () => undefined, more: Partial<Column> = {}): Column {
  return { id: "$title", name: BUILTINS.title.label, title: (row) => row.title ?? "",
    render: (row) => html`<corestone-type-icon .kind=${row.kind} .type=${row.type} .folder=${row.folder} .schema=${schemaOf(row)}></corestone-type-icon>${row.title || html`<span class="muted">${row.kind}</span>`}`, ...more };
}

/** The type, by its display name. */
export function typeColumn(more: Partial<Column> = {}): Column {
  return { id: "$type", name: BUILTINS.type.label, render: (row, ctx) => ctx.typeName(row), ...more };
}

/** The folder ("/": the repository root). */
export function folderColumn(more: Partial<Column> = {}): Column {
  return { id: "$folder", name: BUILTINS.folder.label, cls: "muted", title: (row) => row.folder || "/", render: (row) => row.folder || "/", ...more };
}

/** The base of an overlay as "HID - title"; its GUID when it is not known. */
function baseLabel(row: Summary, ctx: TableContext): string {
  if (!row.base) return "";
  const base = ctx.related[row.base];
  return [base?.hid, base?.title].filter(Boolean).join(" - ") || row.base;
}

/** The comment a reply answers, as its author and excerpt; empty for a top-level comment. */
function parentLabel(row: Summary, ctx: TableContext): string {
  if (!row.parent) return "";
  const parent = ctx.related[row.parent];
  return [parent?.author, parent?.excerpt].filter(Boolean).join(": ") || "a comment";
}

const count = (n: number, one: string, many: string) => `${n} ${n === 1 ? one : many}`;
/** A click on a reference in a cell does not select the row. */
const quiet = (e: Event) => e.stopPropagation();

/** How the built-in columns show their value, by name; a table may replace or extend each (builtinColumns). */
const SHOWS: Record<string, Partial<Column>> = {
  hid: hidColumn(),
  title: titleColumn(),
  kind: { cls: "muted", render: (row) => kindLabel[row.kind] },
  type: typeColumn(),
  folder: folderColumn(),
  link_count: { cls: "social link-count", title: (row) => count(row.links, "link", "links"), render: (row) => `⇄ ${row.links}` },
  comment_count: { cls: "social comment-count", title: (row) => count(row.comments, "comment", "comments"), render: (row) => `✎ ${row.comments}` },
  created: { cls: "muted", title: (row) => fmtTime(row.createdAt), render: (row) => relTime(row.createdAt) },
  author: { render: (row) => row.author || "—" },
  modified: { cls: "muted", title: (row) => fmtTime(row.modifiedAt), render: (row) => relTime(row.modifiedAt) },
  modified_by: { render: (row) => row.modifiedBy || "—" },
  base: { title: baseLabel,
    render: (row, ctx) => row.base ? html`<corestone-ref icon .artifact=${ctx.related[row.base]} guid=${row.base} .text=${baseLabel(row, ctx)} @click=${quiet}></corestone-ref>` : "" },
  base_of: { cls: "muted", title: (row) => row.baseOf ? "Other entries are based on this one" : "", render: (row) => row.baseOf ? "Yes" : "No" },
  excerpt: { title: (row) => row.excerpt ?? "", render: (row) => row.excerpt ?? "" },
  reply_count: { cls: "social reply-count", title: (row) => row.replies ? count(row.replies, "reply", "replies") : "Not answered", render: (row) => `↩ ${row.replies ?? 0}` },
  parent: { cls: "muted", title: parentLabel, render: parentLabel },
};

/**
 * The built-in columns of a kind ("": entries and documents), from the one
 * list of built-in names (builtins.ts): the column of a name is "$name", under
 * the name's label and group. `shown` names those a table shows unless its view
 * says otherwise; `own` replaces or adds to how a column shows its value. A
 * name nobody can show here (it needs something only the table knows) is left
 * out. Returned as the columns before and after the configured fields.
 */
export function builtinColumns(kind: Kind | "", shown: string[], own: Record<string, Partial<Column>> = {}): { before: Column[]; after: Column[] } {
  const before: Column[] = [], after: Column[] = [];
  let into = before;
  for (const def of builtinsOf(kind)) {
    if (def === FIELDS) { into = after; continue; }
    const show = { ...SHOWS[def.name], ...own[def.name] };
    if (def.column === false || !show.render) continue;
    into.push({ ...show, id: "$" + def.name, name: def.label, group: def.group, hidden: !shown.includes(def.name), render: show.render });
  }
  return { before, after };
}
