import type { Analysis, ConfigFile } from "./api";

// What the page shows for one folder: per kind of artifact, the
// configuration files that apply, each either the folder's own or inherited
// from a folder above. No DOM in here, so the rules are easy to read.

/** The four kinds of artifacts; each has a folder of this name inside a config folder. */
export const KINDS = [
  { dir: "entries", label: "Entries" },
  { dir: "documents", label: "Documents" },
  { dir: "links", label: "Links" },
  { dir: "comments", label: "Comments" },
];
/** The icons types refer to by name: shared by all kinds, one SVG file each. */
export const ICONS = "icons";

export interface FileRow {
  name: string; // inside the config folder: "entries/types.json"
  label: string; // without the kind's folder: "types.json"
  own?: ConfigFile; // the file of this folder
  inherited?: ConfigFile; // the nearest file of the same name above, when the folder has none
}

export interface Group {
  title: string;
  rows: FileRow[];
  /** Given, files can be added to the group: what to ask for, and the file's name for an id. */
  add?: { ask: string; name: (id: string) => string };
}
export interface Column { dir: string; label: string; cutOff: boolean; groups: Group[] }

/** Whether a folder is the given scope or lies below it. */
export const inside = (folder: string, scope: string) => scope === "" || folder === scope || folder.startsWith(scope + "/");

/** How a folder is named to the user; the root has no path. */
export const folderLabel = (folder: string) => (folder === "" ? "Repository" : "/" + folder);

/**
 * The columns for a folder. files are the repository's configuration files,
 * of which those of the folder and of the folders above it count; the analysis tells where a kind stops
 * inheriting ("inheritance": "off" in a types.json).
 */
export function columns(folder: string, files: ConfigFile[], analysis: Analysis): Column[] {
  // Icons: the nearest file of a name wins; they are never cut off.
  const icons = new Map<string, FileRow>();
  for (const f of files.filter((f) => f.name.startsWith(ICONS + "/") && inside(folder, f.scope))) {
    const r = icons.get(f.name) ?? { name: f.name, label: f.name.slice(ICONS.length + 1) };
    icons.set(f.name, r);
    if (f.scope === folder) r.own = f;
    else if (!r.inherited || f.scope.length > r.inherited.scope.length) r.inherited = f;
  }
  for (const r of icons.values()) if (r.own) delete r.inherited;
  const iconColumn: Column = {
    dir: ICONS, label: "Icons", cutOff: false,
    groups: [{
      title: "Icons", rows: [...icons.values()].sort((a, b) => a.label.localeCompare(b.label)),
      add: { ask: "Name of the new icon (letters, digits, - and _)", name: (id) => `${ICONS}/${id}.svg` },
    }],
  };
  return [...kindColumns(folder, files, analysis), iconColumn];
}

function kindColumns(folder: string, files: ConfigFile[], analysis: Analysis): Column[] {
  return KINDS.map(({ dir, label }) => {
    // Files above the folder that switched inheritance off do not apply.
    const cut = analysis.kinds.find((k) => k.dir === dir)?.inheritanceOff ?? null;
    // A file applies when it belongs to this folder or to a folder above it (the list may hold
    // files of other folders too), and is not above the cut-off.
    const applies = (f: ConfigFile) => f.name.startsWith(dir + "/") && inside(folder, f.scope) && (cut === null || inside(f.scope, cut));
    const rows = new Map<string, FileRow>();
    const row = (name: string) => {
      let r = rows.get(name);
      if (!r) rows.set(name, (r = { name, label: name.slice(dir.length + 1) }));
      return r;
    };
    // The two files every kind can have are always listed, so that they can be created.
    row(dir + "/types.json");
    row(dir + "/fields.json");
    for (const f of files.filter(applies)) {
      const r = row(f.name);
      if (f.scope === folder) r.own = f;
      else if (!r.inherited || f.scope.length > r.inherited.scope.length) r.inherited = f; // the nearest wins
    }
    for (const r of rows.values()) if (r.own) delete r.inherited;
    const all = [...rows.values()].sort((a, b) => a.label.localeCompare(b.label));
    const pick = (test: (label: string) => boolean) => all.filter((r) => test(r.label));
    return {
      dir, label, cutOff: cut === folder,
      groups: [
        { title: "Types", rows: pick((l) => l === "types.json") },
        // fields.json (for every type) before the files of single types
        {
          title: "Fields", rows: [...pick((l) => l === "fields.json"), ...pick((l) => l.endsWith("-fields.json"))],
          add: { ask: "Id of the type whose own fields the new file defines", name: (id) => `${dir}/${id}-fields.json` },
        },
        {
          title: "Enumerations", rows: pick((l) => l.startsWith("enums/")),
          add: { ask: "Id of the new enumeration", name: (id) => `${dir}/enums/${id}-enum.json` },
        },
        {
          title: "Workflows", rows: pick((l) => l.startsWith("workflows/")),
          add: { ask: "Id of the new workflow", name: (id) => `${dir}/workflows/${id}-workflow.json` },
        },
      ],
    };
  });
}

/** Whether a name can be a configuration file at all: what the address may ask to open. */
export const isConfigName = (name: string) =>
  new RegExp(`^(${KINDS.map((k) => k.dir).join("|")})/([\\w-]+/)?[\\w-]+\\.json$`).test(name) || new RegExp(`^${ICONS}/[\\w-]+\\.svg$`).test(name);

/** What a new file starts with: the smallest valid text of its kind. */
export function starter(name: string): string {
  const json = (v: unknown) => JSON.stringify(v, null, 2) + "\n";
  if (name.startsWith(ICONS + "/")) return '<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 16 16">\n  <circle cx="8" cy="8" r="6" fill="#3b5bdb"/>\n</svg>\n';
  if (name.endsWith("/types.json")) return json({ types: [] });
  if (name.endsWith("fields.json")) return json({ fields: [] });
  if (name.includes("/enums/")) return json({ name: "", options: [{ value: "" }] });
  if (name.includes("/workflows/")) return json({ name: "", initial: "open", states: [{ id: "open", name: "Open" }], transitions: [] });
  return json({});
}
