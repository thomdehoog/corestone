// A small helper for building DOM elements. Text always goes in as text,
// never as HTML, so nothing read from the repository can inject markup.

type Child = Node | string | null | undefined | false;

export function h<K extends keyof HTMLElementTagNameMap>(
  tag: K, attrs: Record<string, string | boolean | ((e: Event) => void)> = {}, ...children: Child[]
): HTMLElementTagNameMap[K] {
  const el = document.createElement(tag);
  for (const [name, value] of Object.entries(attrs)) {
    if (typeof value === "function") el.addEventListener(name.replace(/^on/, ""), value);
    else if (value === true) el.setAttribute(name, "");
    else if (value !== false) el.setAttribute(name, value);
  }
  for (const c of children) if (c) el.append(c);
  return el;
}

/** A pictogram from icons.ts in a span. The markup must be the plugin's own, never data. */
export function pictogram(markup: string, cls: string, title = ""): HTMLElement {
  const el = h("span", title ? { class: cls, title, role: "img", "aria-label": title } : { class: cls });
  el.innerHTML = markup;
  return el;
}
