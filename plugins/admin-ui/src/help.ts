import { h, pictogram } from "./dom";
import { PICTOGRAMS } from "./icons";

// The help beside the editor: the keys a file may hold, drawn from the JSON
// Schema the server generates from its own definitions of the files
// (GET /api/config/schema). Nothing about the format is written down here, so
// the help cannot fall behind what the server accepts.

/** The parts of JSON Schema the server's schemas use. */
export interface Schema {
  title?: string;
  description?: string;
  type?: string;
  properties?: Record<string, Schema>;
  required?: string[];
  items?: Schema;
  anyOf?: Schema[];
  enum?: unknown[];
  enumDescriptions?: string[]; // one per enum value
  const?: unknown;
  examples?: unknown[];
}

/** What a value is, in a few words. */
function kindOf(s: Schema): string {
  if (s.const !== undefined) return JSON.stringify(s.const);
  if (s.anyOf) return [...new Set(s.anyOf.map((a) => a.title ?? kindOf(a)))].join(" or ");
  if (s.enum) return "one of " + s.enum.length;
  switch (s.type) {
    case "string": return "text";
    case "boolean": return "true or false";
    case "integer": return "whole number";
    case "array": return "list of " + (s.items?.anyOf || s.items?.properties ? "objects" : s.items ? kindOf(s.items) : "values");
    case "object": return "object";
    default: return "any value";
  }
}

/** The values of an enumeration, each with what it means. */
function values(s: Schema): HTMLElement | null {
  if (!s.enum) return null;
  return h("dl", { class: "values" }, ...s.enum.flatMap((v, i) => [
    h("dt", {}, JSON.stringify(v)),
    h("dd", {}, s.enumDescriptions?.[i] ?? ""),
  ]));
}

/** What is inside a value: the keys of an object, the entries of a list. */
function inside(s: Schema): HTMLElement[] {
  const out: HTMLElement[] = [];
  const v = values(s);
  if (v) out.push(v);
  if (s.properties) out.push(keys(s));
  // a list: what one entry is; several forms are shown one after the other
  for (const form of s.items?.anyOf ?? (s.items ? [s.items] : [])) {
    const body = inside(form);
    if (!form.title && !body.length) continue;
    out.push(h("div", { class: "form" },
      form.title ? h("div", { class: "form-title" }, form.title) : null,
      form.title && form.description ? h("p", { class: "desc" }, form.description) : null,
      ...body));
  }
  for (const form of s.anyOf ?? []) out.push(...inside(form));
  return out;
}

/** The keys of an object: name, what the value is, whether it is required; unfolding shows the rest. */
function keys(s: Schema): HTMLElement {
  return h("div", { class: "keys" }, ...Object.entries(s.properties ?? {}).map(([name, p]) => {
    const body = inside(p);
    const head = [
      h("code", { class: "key" }, name),
      h("span", { class: "kind" }, kindOf(p)),
      s.required?.includes(name) ? pictogram(PICTOGRAMS.required, "required", "Required") : null,
    ];
    const desc = p.description ? h("p", { class: "desc" }, p.description) : null;
    // a key with more to say unfolds; a simple one shows its description at once
    return body.length
      ? h("details", { class: "entry", "data-key": name }, h("summary", {}, ...head), desc, ...body)
      : h("div", { class: "entry", "data-key": name }, h("div", { class: "line" }, ...head), desc);
  }));
}

/** The help for a file: its keys, and an example to copy from. */
export function helpFor(schema: Schema): HTMLElement[] {
  const example = schema.examples?.[0];
  const text = example === undefined ? "" : JSON.stringify(example, null, 2);
  const copy = h("button", { class: "copy", "data-test": "copy-example", onclick: () => {
    void navigator.clipboard.writeText(text + "\n").then(() => { copy.textContent = "Copied"; window.setTimeout(() => (copy.textContent = "Copy"), 1500); });
  } }, "Copy");
  return [
    h("h3", {}, "Keys"),
    keys(schema),
    ...(text ? [h("h3", {}, "Example", copy), h("pre", { class: "example", "data-test": "example" }, text)] : []),
  ];
}
