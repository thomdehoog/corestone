import type { Kind } from "./types";
import type { Input } from "./query-model";

// The built-in fields of artifacts, once: the query builder and the tables of
// artifacts (the overview, the picker) both take their names and labels from
// here, so what can be asked for is shown and sorted under the same name
// (query language specification, section 4.7). A name is written in a query
// as it is and is the table column with "$" in front.

/** Where a name belongs: what every artifact has, or what only an entry, a link or a comment has. */
export type BuiltinGroup = "General" | "Entry" | "Link" | "Comment";

export interface Builtin {
  /** The name: the query field, and with "$" in front the table column. "" is the full text. */
  name: string;
  label: string;
  group: BuiltinGroup;
  /** How the query builder asks for it; without it the name is no criterion (a column only). */
  input?: Input;
  /** The criterion when it is written differently from the column: "~base" for base_of. */
  query?: string;
  /** False: a criterion only, no table column. */
  column?: false;
}

const b = (name: string, label: string, group: BuiltinGroup, more: Partial<Builtin> = {}): Builtin => ({ name, label, group, ...more });

/** Every built-in name, by name. */
export const BUILTINS: Record<string, Builtin> = Object.fromEntries([
  b("", "Text", "General", { input: "text", column: false }),
  b("hid", "ID", "General", { input: "text" }),
  b("title", "Title", "General", { input: "text" }),
  b("kind", "Kind", "General", { input: "enum" }),
  b("type", "Type", "General", { input: "enum" }),
  b("state", "State", "General"),
  b("folder", "Folder", "General", { input: "text" }),
  b("link_count", "Links", "General"),
  b("comment_count", "Comments", "General"),
  b("created", "Created", "General", { input: "date" }),
  b("author", "Author", "General", { input: "text" }),
  b("modified", "Modified", "General", { input: "date" }),
  b("modified_by", "Modified by", "General", { input: "text" }),
  b("finished", "Finished", "General", { input: "bool", column: false }),
  b("base", "Based on", "Entry", { input: "artifact" }),
  b("base_of", "Base of", "Entry", { input: "artifact", query: "~base" }),
  b("source", "From", "Link", { input: "query" }),
  b("target", "To", "Link", { input: "query" }),
  b("subject", "On", "Comment", { input: "query" }),
  b("excerpt", "Comment", "Comment"),
  b("parent", "Reply to", "Comment", { input: "empty" }),
  b("reply_count", "Replies", "Comment", { input: "empty", query: "~parent" }),
].map((x) => [x.name, x]));

/** Where the columns of the configured fields stand among the built-in ones. */
export const FIELDS = "*";

/** The built-in names a kind has, in the order they are offered ("": entries and documents). */
const OFFERED: Record<"" | "link" | "comment", string[]> = {
  // (what a table shows from the start comes first, so that moving a column by one place in the
  // columns dialog does not step over columns that are not shown)
  "": ["", "hid", "title", "type", "state", FIELDS, "folder", "link_count", "comment_count", "modified", "modified_by", "created", "author", "kind", "finished", "base", "base_of"],
  link: ["source", "type", "target", FIELDS, "author", "created", "modified", "modified_by", "kind", "folder", "comment_count"],
  comment: ["type", "subject", "", "excerpt", "reply_count", "parent", FIELDS, "author", "created", "modified", "modified_by", "kind", "folder"],
};

/** A link's type is its role, and belongs to what only a link has. */
const LINK_TYPE: Builtin = { ...BUILTINS.type, label: "Role", group: "Link" };

/** The built-in names of a kind in their order ("": entries and documents together); FIELDS marks
 *  the place of the configured fields. Documents alone are without what only an entry has. */
export function builtinsOf(kind: Kind | ""): (Builtin | typeof FIELDS)[] {
  const key = kind === "link" || kind === "comment" ? kind : "";
  return OFFERED[key].map((name) => name === FIELDS ? FIELDS : key === "link" && name === "type" ? LINK_TYPE : BUILTINS[name])
    .filter((def) => def === FIELDS || kind !== "document" || def.group !== "Entry");
}

/** The groups in the order they are listed: what only the kind shown has, what every artifact
 *  has, then the configured fields. */
export const GROUPS = ["Link", "Comment", "General", "Entry", "Field", "Entry field", "Document field"];

/** The group of a configured field. In a table of entries and documents together (mixed): "Entry
 *  field" or "Document field" when only types of that kind have it, "Field" when both have it; in
 *  a table of one kind always "Field". */
export function fieldGroup(id: string, schemas: { kind: Kind; fields?: { id: string }[] }[], mixed: boolean): string {
  const having = new Set(schemas.filter((s) => s.fields?.some((f) => f.id === id)).map((s) => s.kind));
  if (!mixed || having.size !== 1) return "Field";
  const [only] = having;
  return `${only[0].toUpperCase()}${only.slice(1)} field`;
}
